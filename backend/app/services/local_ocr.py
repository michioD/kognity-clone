from __future__ import annotations

import base64
import time
from pathlib import Path

import httpx
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from app.config import settings
from app.models import ApiUsageLedger, AppSetting, Exercise


OCR_PROMPT = (
    "Transcribe this STEM exercise screenshot into clean Markdown with KaTeX-compatible LaTeX "
    "($...$ for inline math, $$...$$ for display math). Preserve exact numbering, sub-parts (a)(b)(c), "
    "point values, and tables. Do NOT solve the problem. Output ONLY the transcribed problem statement."
)


async def _get_runtime_ocr_config(db: AsyncSession) -> tuple[str, str, str, str]:
    rows = (
        await db.execute(
            select(AppSetting).where(
                AppSetting.key.in_(
                    ["ocr_provider", "ollama_base_url", "ocr_model", "openai_compat_base_url"]
                )
            )
        )
    ).scalars().all()
    overrides = {r.key: r.value for r in rows if r.value}
    provider = overrides.get("ocr_provider", settings.ocr_provider)
    ollama_url = overrides.get("ollama_base_url", settings.ollama_base_url).rstrip("/")
    model = overrides.get("ocr_model", settings.ocr_model)
    openai_url = overrides.get("openai_compat_base_url", settings.openai_compat_base_url).rstrip("/")
    return provider, ollama_url, model, openai_url


async def check_local_ocr_health(db: AsyncSession) -> dict:
    provider, ollama_url, model, openai_url = await _get_runtime_ocr_config(db)
    base_url = openai_url if provider == "openai_compat" and openai_url else ollama_url
    try:
        async with httpx.AsyncClient(timeout=3.0) as client:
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
        return {
            "available": False,
            "provider": provider,
            "base_url": base_url,
            "model": model,
            "error": str(exc),
        }
    return {"available": False, "provider": provider, "base_url": base_url, "model": model}


def _attach_figure_embed(markdown_text: str, crop_rel_path: str | None, has_figure: bool) -> str:
    clean = (markdown_text or "").strip()
    if has_figure and crop_rel_path:
        embed = f"![Exercise Figure](/api/uploads/{crop_rel_path})"
        if embed not in clean:
            return f"{clean}\n\n{embed}" if clean else embed
    return clean


async def convert_exercise_crop_local_ocr(
    db: AsyncSession,
    exercise: Exercise,
    force: bool = False,
) -> Exercise:
    """Lazily convert a cropped exercise image to Markdown+LaTeX via local GLM-OCR ($0 API cost)."""
    if not force and exercise.ocr_status in ("done", "not_needed") and exercise.problem_markdown.strip():
        return exercise

    if not exercise.crop_image_path:
        if exercise.raw_extracted_text and not exercise.problem_markdown:
            exercise.problem_markdown = exercise.raw_extracted_text
        exercise.ocr_status = "not_needed"
        await db.commit()
        return exercise

    img_path = settings.resolved_uploads_dir / exercise.crop_image_path
    if not img_path.exists():
        exercise.problem_markdown = exercise.raw_extracted_text or exercise.problem_markdown
        exercise.ocr_status = "fallback_text"
        await db.commit()
        return exercise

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
                payload = {
                    "model": model,
                    "messages": [
                        {
                            "role": "user",
                            "content": [
                                {"type": "text", "text": OCR_PROMPT},
                                {
                                    "type": "image_url",
                                    "image_url": {"url": f"data:image/png;base64,{b64_img}"},
                                },
                            ],
                        }
                    ],
                    "max_tokens": 2048,
                    "temperature": 0.0,
                }
                resp = await client.post(f"{openai_url}/v1/chat/completions", json=payload, headers=headers)
                resp.raise_for_status()
                transcribed = resp.json()["choices"][0]["message"]["content"]
            else:
                payload = {
                    "model": model,
                    "prompt": OCR_PROMPT,
                    "images": [b64_img],
                    "stream": False,
                    "options": {"temperature": 0.0},
                }
                resp = await client.post(f"{ollama_url}/api/generate", json=payload)
                resp.raise_for_status()
                transcribed = resp.json().get("response", "")
    except Exception:
        transcribed = None

    latency_ms = int((time.perf_counter() - t0) * 1000)

    if transcribed and transcribed.strip():
        exercise.problem_markdown = _attach_figure_embed(transcribed, exercise.crop_image_path, exercise.has_figure)
        exercise.ocr_status = "done"
        db.add(
            ApiUsageLedger(
                task_type="ocr",
                model=model,
                tier="local",
                thinking_level="none",
                input_tokens=0,
                cached_input_tokens=0,
                output_tokens=len(transcribed.split()),
                thinking_tokens=0,
                cost_usd=0.0,
                course_id=exercise.course_id,
                exercise_id=exercise.id,
                latency_ms=latency_ms,
            )
        )
    else:
        fallback = exercise.raw_extracted_text.strip() or f"*(Local OCR `{model}` offline — view cropped image below)*"
        # Always embed crop image on fallback so user can immediately see formulas/figures
        exercise.problem_markdown = _attach_figure_embed(fallback, exercise.crop_image_path, True)
        exercise.ocr_status = "fallback_text"

    await db.commit()
    await db.refresh(exercise)
    return exercise
