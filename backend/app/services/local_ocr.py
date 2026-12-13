from __future__ import annotations

import base64
import time

import aiosqlite
import httpx

from app.config import settings
from app.db import utcnow_iso

OCR_PROMPT = (
    "Transcribe this STEM exercise screenshot into clean Markdown with KaTeX-compatible LaTeX "
    "($...$ for inline math, $$...$$ for display math). Preserve exact numbering, sub-parts (a)(b)(c), "
    "point values, and tables. Do NOT solve the problem. Output ONLY the transcribed problem statement."
)


async def _get_runtime_ocr_config(db: aiosqlite.Connection) -> tuple[str, str, str, str]:
    cur = await db.execute(
        "SELECT key, value FROM app_settings WHERE key IN ('ocr_provider','ollama_base_url','ocr_model','openai_compat_base_url')"
    )
    overrides = {r["key"]: r["value"] for r in await cur.fetchall() if r["value"]}
    provider = overrides.get("ocr_provider", settings.ocr_provider)
    ollama_url = overrides.get("ollama_base_url", settings.ollama_base_url).rstrip("/")
    model = overrides.get("ocr_model", settings.ocr_model)
    openai_url = overrides.get("openai_compat_base_url", settings.openai_compat_base_url).rstrip("/")
    return provider, ollama_url, model, openai_url


async def check_local_ocr_health(db: aiosqlite.Connection) -> dict:
    provider, ollama_url, model, openai_url = await _get_runtime_ocr_config(db)
    base_url = openai_url if provider == "openai_compat" and openai_url else ollama_url
    try:
        async with httpx.AsyncClient(timeout=2.5) as client:
            if provider == "openai_compat" and openai_url:
                resp = await client.get(f"{openai_url}/v1/models")
                return {
                    "available": resp.status_code == 200,
                    "provider": provider,
                    "base_url": base_url,
                    "model": model,
                }
            resp = await client.get(f"{ollama_url}/api/tags")
            if resp.status_code == 200:
                models = [m.get("name", "") for m in resp.json().get("models", [])]
                has_model = any(m == model or m.startswith(f"{model}:") for m in models)
                return {
                    "available": True,
                    "model_installed": has_model,
                    "provider": provider,
                    "base_url": base_url,
                    "model": model,
                    "installed_models": models,
                }
    except Exception as exc:
        return {"available": False, "provider": provider, "base_url": base_url, "model": model, "error": str(exc)}
    return {"available": False, "provider": provider, "base_url": base_url, "model": model}


def _attach_figure_embed(markdown_text: str, crop_rel_path: str | None, has_figure: bool) -> str:
    clean = (markdown_text or "").strip()
    if has_figure and crop_rel_path:
        embed = f"![Exercise Figure](/api/uploads/{crop_rel_path})"
        if embed not in clean:
            return f"{clean}\n\n{embed}" if clean else embed
    return clean


async def convert_problem_crop_local_ocr(
    db: aiosqlite.Connection,
    problem_id: int,
    force: bool = False,
) -> dict:
    """Lazily convert a cropped problem image into Markdown+LaTeX via local GLM-OCR ($0 API cost)."""
    cur = await db.execute("SELECT * FROM problems WHERE id = ?", (problem_id,))
    row = await cur.fetchone()
    if row is None:
        raise ValueError(f"Problem {problem_id} not found")
    prob = dict(row)

    if not force and prob["ocr_status"] in ("done", "not_needed") and (prob["problem_markdown"] or "").strip():
        return prob

    if not prob["crop_image_path"]:
        md = prob["problem_markdown"] or prob["raw_extracted_text"] or prob["title"]
        await db.execute(
            "UPDATE problems SET problem_markdown = ?, ocr_status = 'not_needed' WHERE id = ?",
            (md, problem_id),
        )
        await db.commit()
        prob["problem_markdown"] = md
        prob["ocr_status"] = "not_needed"
        return prob

    img_path = settings.resolved_uploads_dir / prob["crop_image_path"]
    if not img_path.exists():
        md = prob["raw_extracted_text"] or prob["problem_markdown"] or prob["title"]
        await db.execute(
            "UPDATE problems SET problem_markdown = ?, ocr_status = 'fallback_text' WHERE id = ?",
            (md, problem_id),
        )
        await db.commit()
        prob["problem_markdown"] = md
        prob["ocr_status"] = "fallback_text"
        return prob

    provider, ollama_url, model, openai_url = await _get_runtime_ocr_config(db)
    b64_img = base64.b64encode(img_path.read_bytes()).decode("ascii")
    t0 = time.perf_counter()
    transcribed: str | None = None

    try:
        async with httpx.AsyncClient(timeout=45.0) as client:
            if provider == "openai_compat" and openai_url:
                headers = {}
                if settings.openai_compat_api_key:
                    headers["Authorization"] = f"Bearer {settings.openai_compat_api_key}"
                resp = await client.post(
                    f"{openai_url}/v1/chat/completions",
                    headers=headers,
                    json={
                        "model": model,
                        "messages": [
                            {
                                "role": "user",
                                "content": [
                                    {"type": "text", "text": OCR_PROMPT},
                                    {"type": "image_url", "image_url": {"url": f"data:image/png;base64,{b64_img}"}},
                                ],
                            }
                        ],
                        "max_tokens": 2048,
                        "temperature": 0.0,
                    },
                )
                resp.raise_for_status()
                transcribed = resp.json()["choices"][0]["message"]["content"]
            else:
                resp = await client.post(
                    f"{ollama_url}/api/generate",
                    json={
                        "model": model,
                        "prompt": OCR_PROMPT,
                        "images": [b64_img],
                        "stream": False,
                        "options": {"temperature": 0.0},
                    },
                )
                resp.raise_for_status()
                transcribed = resp.json().get("response", "")
    except Exception:
        transcribed = None

    latency_ms = int((time.perf_counter() - t0) * 1000)

    if transcribed and transcribed.strip():
        final_md = _attach_figure_embed(transcribed, prob["crop_image_path"], bool(prob["has_figure"]))
        status = "done"
        await db.execute(
            """
            INSERT INTO api_usage_ledger (
                task_type, model, tier, thinking_level, input_tokens, cached_input_tokens,
                output_tokens, thinking_tokens, cost_usd, course_id, problem_id, latency_ms, created_at
            ) VALUES ('ocr', ?, 'local', 'none', 0, 0, ?, 0, 0.0, ?, ?, ?, ?)
            """,
            (model, len(transcribed.split()), prob["course_id"], problem_id, latency_ms, utcnow_iso()),
        )
    else:
        fallback = (prob["raw_extracted_text"] or "").strip() or f"*(Local OCR `{model}` offline — view cropped image below)*"
        final_md = _attach_figure_embed(fallback, prob["crop_image_path"], True)
        status = "fallback_text"

    await db.execute(
        "UPDATE problems SET problem_markdown = ?, ocr_status = ?, updated_at = ? WHERE id = ?",
        (final_md, status, utcnow_iso(), problem_id),
    )
    await db.commit()
    prob["problem_markdown"] = final_md
    prob["ocr_status"] = status
    return prob
