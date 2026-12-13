from __future__ import annotations

import base64
import hashlib
import json
import mimetypes
import re
import time
from collections.abc import AsyncGenerator
from dataclasses import dataclass
from pathlib import Path
from typing import Any, Literal

import aiosqlite
import httpx

from app.config import settings
from app.db import utcnow_iso

HARD_MAX_OUTPUT_TOKENS = 16384

MODEL_PRICING_PER_M: dict[str, tuple[float, float]] = {
    "gemini-3.8-flash": (0.15, 0.60),
    "gemini-4-hydrogen": (0.30, 1.80),
    "gemini-4-neon": (1.25, 10.00),
    "gemini-2.5-flash": (0.15, 0.60),
    "gemini-2.5-pro": (1.25, 10.00),
    "glm-ocr": (0.0, 0.0),
}

SlotType = Literal[
    "solution",
    "socratic_hint",
    "grader_standard",
    "grader_hard",
    "transcriber",
    "scorer",
]


def estimate_cost_usd(
    model: str,
    input_tokens: int,
    cached_input_tokens: int,
    output_tokens: int,
    thinking_tokens: int,
    tier: str,
) -> float:
    if tier == "local":
        return 0.0
    in_rate, out_rate = MODEL_PRICING_PER_M.get(model, (0.30, 1.80))
    uncached_in = max(0, input_tokens - cached_input_tokens)
    in_cost = (uncached_in / 1_000_000.0) * in_rate + (cached_input_tokens / 1_000_000.0) * (in_rate * 0.05)
    out_cost = ((output_tokens + thinking_tokens) / 1_000_000.0) * out_rate
    total = in_cost + out_cost
    if tier in ("flex", "batch"):
        total *= 0.5
    return round(total, 8)


def build_cached_prefix(
    skill_markdown: str,
    course_notation: str,
    retrieved_passages: list[str],
) -> tuple[str, str]:
    """Strictly deterministic byte-identical prefix FIRST for Gemini 4 implicit context caching."""
    normalized_skill = (skill_markdown or "").strip()
    normalized_notation = (course_notation or "").strip()
    passages_block = "\n\n---\n\n".join(p.strip() for p in retrieved_passages if p and p.strip())
    if not passages_block:
        passages_block = "(No retrieved passages)"

    prefix = (
        "=== SYSTEM SKILL INSTRUCTIONS ===\n"
        f"{normalized_skill}\n\n"
        "=== COURSE NOTATION & FORMULA SHEET ===\n"
        f"{normalized_notation}\n\n"
        "=== RETRIEVED COURSE PASSAGES ===\n"
        f"{passages_block}\n"
        "=== END STATIC CONTEXT ==="
    )
    prefix_hash = hashlib.sha256(prefix.encode("utf-8")).hexdigest()
    return prefix, prefix_hash


def parse_json_response(raw_text: str) -> dict[str, Any]:
    text = (raw_text or "").strip()
    if not text:
        return {}
    fenced = re.search(r"```(?:json)?\s*([\s\S]*?)```", text, re.IGNORECASE)
    if fenced:
        text = fenced.group(1).strip()
    try:
        return json.loads(text)
    except json.JSONDecodeError:
        start = text.find("{")
        end = text.rfind("}")
        if start != -1 and end != -1 and end > start:
            try:
                return json.loads(text[start : end + 1])
            except json.JSONDecodeError:
                pass
    return {"raw_text": raw_text}


@dataclass
class LLMCallResult:
    text: str
    parsed_json: dict[str, Any]
    model: str
    tier: str
    thinking_level: str
    input_tokens: int
    cached_input_tokens: int
    output_tokens: int
    thinking_tokens: int
    cost_usd: float
    prefix_hash: str
    latency_ms: int


class LLMRouter:
    """Task-aware multi-tier router using google-genai with thinking_level and OpenAI-compatible fallbacks."""

    async def get_runtime_settings(self, db: aiosqlite.Connection) -> dict[str, Any]:
        cur = await db.execute("SELECT key, value FROM app_settings")
        rows = await cur.fetchall()
        overrides = {r["key"]: r["value"] for r in rows if r["value"] != ""}
        max_out = int(overrides.get("max_output_tokens", settings.max_output_tokens))
        max_out = max(256, min(HARD_MAX_OUTPUT_TOKENS, max_out))
        esc_raw = overrides.get("escalate_on_sympy_fail", str(settings.escalate_on_sympy_fail)).lower()
        return {
            "gemini_api_key": overrides.get("gemini_api_key", settings.gemini_api_key),
            "ocr_provider": overrides.get("ocr_provider", settings.ocr_provider),
            "ollama_base_url": overrides.get("ollama_base_url", settings.ollama_base_url),
            "ocr_model": overrides.get("ocr_model", settings.ocr_model),
            "openai_compat_base_url": overrides.get("openai_compat_base_url", settings.openai_compat_base_url),
            "openai_compat_api_key": overrides.get("openai_compat_api_key", settings.openai_compat_api_key),
            "solution_model": overrides.get("solution_model", settings.solution_model),
            "solution_thinking_level": overrides.get("solution_thinking_level", settings.solution_thinking_level),
            "escalate_on_sympy_fail": esc_raw in ("true", "1", "yes"),
            "socratic_hint_model": overrides.get("socratic_hint_model", settings.socratic_hint_model),
            "socratic_hint_thinking_level": overrides.get(
                "socratic_hint_thinking_level", settings.socratic_hint_thinking_level
            ),
            "grader_standard_model": overrides.get("grader_standard_model", settings.grader_standard_model),
            "grader_hard_model": overrides.get("grader_hard_model", settings.grader_hard_model),
            "transcriber_model": overrides.get("transcriber_model", settings.transcriber_model),
            "scorer_model": overrides.get("scorer_model", settings.scorer_model),
            "scorer_fallback_model": overrides.get("scorer_fallback_model", settings.scorer_fallback_model),
            "scorer_tier": overrides.get("scorer_tier", settings.scorer_tier),
            "max_output_tokens": max_out,
        }

    def _resolve_slot(
        self,
        cfg: dict[str, Any],
        slot: SlotType,
        thinking_override: str | None,
        tier_override: str | None,
    ) -> tuple[str, str | None, str, str]:
        if slot == "solution":
            return (
                cfg["solution_model"],
                None,
                thinking_override or cfg["solution_thinking_level"] or "medium",
                tier_override or "standard",
            )
        if slot == "socratic_hint":
            return (
                cfg["socratic_hint_model"],
                None,
                thinking_override or cfg["socratic_hint_thinking_level"] or "high",
                tier_override or "standard",
            )
        if slot == "grader_hard":
            return (cfg["grader_hard_model"], None, thinking_override or "medium", tier_override or "standard")
        if slot == "grader_standard":
            return (cfg["grader_standard_model"], None, thinking_override or "medium", tier_override or "standard")
        if slot == "transcriber":
            return (cfg["transcriber_model"], None, thinking_override or "low", tier_override or "standard")
        # scorer
        return (
            cfg["scorer_model"],
            cfg["scorer_fallback_model"],
            thinking_override or "medium",
            tier_override or cfg["scorer_tier"] or "flex",
        )

    async def _log_usage(
        self,
        db: aiosqlite.Connection,
        *,
        task_type: str,
        model: str,
        tier: str,
        thinking_level: str,
        input_tokens: int,
        cached_input_tokens: int,
        output_tokens: int,
        thinking_tokens: int,
        cost_usd: float,
        prefix_hash: str,
        course_id: int | None,
        problem_id: int | None,
        attempt_id: int | None,
        latency_ms: int,
    ) -> None:
        await db.execute(
            """
            INSERT INTO api_usage_ledger (
                task_type, model, tier, thinking_level, input_tokens, cached_input_tokens,
                output_tokens, thinking_tokens, cost_usd, prefix_hash,
                course_id, problem_id, attempt_id, latency_ms, created_at
            ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
            """,
            (
                task_type,
                model,
                tier,
                thinking_level,
                input_tokens,
                cached_input_tokens,
                output_tokens,
                thinking_tokens,
                cost_usd,
                prefix_hash,
                course_id,
                problem_id,
                attempt_id,
                latency_ms,
                utcnow_iso(),
            ),
        )

    async def generate(
        self,
        db: aiosqlite.Connection,
        *,
        task_type: str,
        slot: SlotType,
        thinking_level: Literal["none", "low", "medium", "high"] | None = None,
        static_prefix: str,
        prefix_hash: str,
        variable_prompt: str,
        image_paths: list[Path] | None = None,
        response_mime_type: str | None = "application/json",
        max_output_tokens: int = 8192,
        tier: Literal["standard", "flex", "batch", "local"] | None = None,
        course_id: int | None = None,
        problem_id: int | None = None,
        attempt_id: int | None = None,
    ) -> LLMCallResult:
        cfg = await self.get_runtime_settings(db)
        clamped_max_tokens = min(max_output_tokens, cfg["max_output_tokens"], HARD_MAX_OUTPUT_TOKENS)
        primary_model, fallback_model, eff_thinking, eff_tier = self._resolve_slot(cfg, slot, thinking_level, tier)

        # Implicit prefix caching layout: deterministic prefix FIRST, variable task LAST
        full_prompt = f"{static_prefix}\n\n=== CURRENT TASK ===\n{variable_prompt}"

        t0 = time.perf_counter()
        api_key = cfg["gemini_api_key"]
        used_model = primary_model

        if api_key:
            try:
                text_out, in_tok, cached_tok, out_tok, think_tok = await self._call_gemini(
                    api_key=api_key,
                    model=primary_model,
                    prompt=full_prompt,
                    image_paths=image_paths or [],
                    thinking_level=eff_thinking,
                    max_output_tokens=clamped_max_tokens,
                    response_mime_type=response_mime_type,
                    tier=eff_tier,
                )
            except Exception as primary_exc:
                if fallback_model and fallback_model != primary_model:
                    used_model = fallback_model
                    text_out, in_tok, cached_tok, out_tok, think_tok = await self._call_gemini(
                        api_key=api_key,
                        model=fallback_model,
                        prompt=full_prompt,
                        image_paths=image_paths or [],
                        thinking_level=eff_thinking,
                        max_output_tokens=clamped_max_tokens,
                        response_mime_type=response_mime_type,
                        tier=eff_tier,
                    )
                else:
                    raise RuntimeError(f"Gemini call failed ({primary_model}): {primary_exc}") from primary_exc
        elif cfg["openai_compat_base_url"]:
            eff_tier = "local"
            cached_tok = 0
            think_tok = 0
            text_out, in_tok, out_tok = await self._call_openai_compat(
                base_url=cfg["openai_compat_base_url"],
                api_key=cfg["openai_compat_api_key"],
                model=primary_model,
                prompt=full_prompt,
                image_paths=image_paths or [],
                max_output_tokens=clamped_max_tokens,
            )
        else:
            raise RuntimeError(
                "No GEMINI_API_KEY (or OPENAI_COMPAT_BASE_URL) configured. Add your key in .env or Settings."
            )

        latency_ms = int((time.perf_counter() - t0) * 1000)
        cost_usd = estimate_cost_usd(
            model=used_model,
            input_tokens=in_tok,
            cached_input_tokens=cached_tok,
            output_tokens=out_tok,
            thinking_tokens=think_tok,
            tier=eff_tier,
        )

        await self._log_usage(
            db,
            task_type=task_type,
            model=used_model,
            tier=eff_tier,
            thinking_level=eff_thinking,
            input_tokens=in_tok,
            cached_input_tokens=cached_tok,
            output_tokens=out_tok,
            thinking_tokens=think_tok,
            cost_usd=cost_usd,
            prefix_hash=prefix_hash,
            course_id=course_id,
            problem_id=problem_id,
            attempt_id=attempt_id,
            latency_ms=latency_ms,
        )

        parsed = parse_json_response(text_out) if response_mime_type == "application/json" else {}
        return LLMCallResult(
            text=text_out,
            parsed_json=parsed,
            model=used_model,
            tier=eff_tier,
            thinking_level=eff_thinking,
            input_tokens=in_tok,
            cached_input_tokens=cached_tok,
            output_tokens=out_tok,
            thinking_tokens=think_tok,
            cost_usd=cost_usd,
            prefix_hash=prefix_hash,
            latency_ms=latency_ms,
        )

    async def stream_generate(
        self,
        db: aiosqlite.Connection,
        *,
        task_type: str,
        slot: SlotType,
        thinking_level: Literal["none", "low", "medium", "high"] | None = None,
        static_prefix: str,
        prefix_hash: str,
        variable_prompt: str,
        max_output_tokens: int = 4096,
        course_id: int | None = None,
        problem_id: int | None = None,
    ) -> AsyncGenerator[dict[str, Any], None]:
        """Stream chunks via google-genai async stream, yielding delta events and a final done metadata event."""
        cfg = await self.get_runtime_settings(db)
        clamped_max_tokens = min(max_output_tokens, cfg["max_output_tokens"], HARD_MAX_OUTPUT_TOKENS)
        model, _, eff_thinking, eff_tier = self._resolve_slot(cfg, slot, thinking_level, "standard")
        full_prompt = f"{static_prefix}\n\n=== CURRENT TASK ===\n{variable_prompt}"

        t0 = time.perf_counter()
        api_key = cfg["gemini_api_key"]
        if not api_key:
            raise RuntimeError("No GEMINI_API_KEY configured for streaming.")

        from google import genai
        from google.genai import types

        client = genai.Client(api_key=api_key)
        config = self._build_gemini_config(
            thinking_level=eff_thinking,
            max_output_tokens=clamped_max_tokens,
            response_mime_type=None,
            tier=eff_tier,
            types=types,
        )

        full_text_parts: list[str] = []
        in_tok = 0
        cached_tok = 0
        out_tok = 0
        think_tok = 0

        stream = await client.aio.models.generate_content_stream(
            model=model,
            contents=[full_prompt],
            config=config,
        )
        async for chunk in stream:
            delta = getattr(chunk, "text", None) or ""
            if delta:
                full_text_parts.append(delta)
                yield {"event": "delta", "text": delta}
            usage = getattr(chunk, "usage_metadata", None)
            if usage:
                in_tok = int(getattr(usage, "prompt_token_count", 0) or in_tok)
                cached_tok = int(getattr(usage, "cached_content_token_count", 0) or cached_tok)
                out_tok = int(getattr(usage, "candidates_token_count", 0) or out_tok)
                think_tok = int(getattr(usage, "thoughts_token_count", 0) or think_tok)

        latency_ms = int((time.perf_counter() - t0) * 1000)
        cost_usd = estimate_cost_usd(
            model=model,
            input_tokens=in_tok,
            cached_input_tokens=cached_tok,
            output_tokens=out_tok,
            thinking_tokens=think_tok,
            tier=eff_tier,
        )
        await self._log_usage(
            db,
            task_type=task_type,
            model=model,
            tier=eff_tier,
            thinking_level=eff_thinking,
            input_tokens=in_tok,
            cached_input_tokens=cached_tok,
            output_tokens=out_tok,
            thinking_tokens=think_tok,
            cost_usd=cost_usd,
            prefix_hash=prefix_hash,
            course_id=course_id,
            problem_id=problem_id,
            attempt_id=None,
            latency_ms=latency_ms,
        )
        await db.commit()
        yield {
            "event": "done",
            "full_text": "".join(full_text_parts),
            "model": model,
            "thinking_level": eff_thinking,
            "cost_usd": cost_usd,
            "latency_ms": latency_ms,
        }

    def _build_gemini_config(
        self,
        *,
        thinking_level: str,
        max_output_tokens: int,
        response_mime_type: str | None,
        tier: str,
        types: Any,
    ) -> Any:
        config_kwargs: dict[str, Any] = {
            "max_output_tokens": min(max_output_tokens, HARD_MAX_OUTPUT_TOKENS),
        }
        if response_mime_type:
            config_kwargs["response_mime_type"] = response_mime_type
        if thinking_level and thinking_level != "none":
            # Always use thinking_level (never thinking_budget, unsupported on Gemini 4)
            config_kwargs["thinking_config"] = types.ThinkingConfig(thinking_level=thinking_level.upper())
        if tier == "flex":
            with_tier = dict(config_kwargs, service_tier="flex")
            try:
                return types.GenerateContentConfig(**with_tier)
            except Exception:
                pass
        try:
            return types.GenerateContentConfig(**config_kwargs)
        except Exception:
            config_kwargs.pop("thinking_config", None)
            return types.GenerateContentConfig(**config_kwargs)

    async def _call_gemini(
        self,
        *,
        api_key: str,
        model: str,
        prompt: str,
        image_paths: list[Path],
        thinking_level: str,
        max_output_tokens: int,
        response_mime_type: str | None,
        tier: str,
    ) -> tuple[str, int, int, int, int]:
        from google import genai
        from google.genai import types

        client = genai.Client(api_key=api_key)
        contents: list[Any] = [prompt]
        for img_path in image_paths:
            if img_path and img_path.exists():
                mime = mimetypes.guess_type(str(img_path))[0] or "image/png"
                contents.append(types.Part.from_bytes(data=img_path.read_bytes(), mime_type=mime))

        config = self._build_gemini_config(
            thinking_level=thinking_level,
            max_output_tokens=max_output_tokens,
            response_mime_type=response_mime_type,
            tier=tier,
            types=types,
        )
        response = await client.aio.models.generate_content(
            model=model,
            contents=contents,
            config=config,
        )
        text_out = response.text or ""
        usage = getattr(response, "usage_metadata", None)
        in_tok = int(getattr(usage, "prompt_token_count", 0) or 0)
        cached_tok = int(getattr(usage, "cached_content_token_count", 0) or 0)
        out_tok = int(getattr(usage, "candidates_token_count", 0) or 0)
        think_tok = int(getattr(usage, "thoughts_token_count", 0) or 0)
        return text_out, in_tok, cached_tok, out_tok, think_tok

    async def _call_openai_compat(
        self,
        *,
        base_url: str,
        api_key: str,
        model: str,
        prompt: str,
        image_paths: list[Path],
        max_output_tokens: int,
    ) -> tuple[str, int, int]:
        content_parts: list[dict[str, Any]] = [{"type": "text", "text": prompt}]
        for img_path in image_paths:
            if img_path and img_path.exists():
                mime = mimetypes.guess_type(str(img_path))[0] or "image/png"
                b64 = base64.b64encode(img_path.read_bytes()).decode("ascii")
                content_parts.append({"type": "image_url", "image_url": {"url": f"data:{mime};base64,{b64}"}})

        headers = {"Content-Type": "application/json"}
        if api_key:
            headers["Authorization"] = f"Bearer {api_key}"

        async with httpx.AsyncClient(timeout=120.0) as client:
            resp = await client.post(
                f"{base_url.rstrip('/')}/v1/chat/completions",
                headers=headers,
                json={
                    "model": model,
                    "messages": [{"role": "user", "content": content_parts}],
                    "max_tokens": min(max_output_tokens, HARD_MAX_OUTPUT_TOKENS),
                },
            )
            resp.raise_for_status()
            data = resp.json()
            text_out = data["choices"][0]["message"]["content"]
            usage = data.get("usage", {})
            return text_out, int(usage.get("prompt_tokens", 0)), int(usage.get("completion_tokens", 0))


llm_router = LLMRouter()
