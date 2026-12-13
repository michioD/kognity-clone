from __future__ import annotations

import aiosqlite
from fastapi import APIRouter, Depends

from app.config import settings
from app.db import get_db, utcnow_iso
from app.schemas import ModelSettingsOut, ModelSettingsUpdate
from app.services.llm_router import MODEL_PRICING_PER_M, llm_router

router = APIRouter(prefix="/api/usage", tags=["usage"])


@router.get("/summary")
async def get_usage_summary(db: aiosqlite.Connection = Depends(get_db)):
    rows = await (await db.execute("SELECT * FROM api_usage_ledger ORDER BY id DESC")).fetchall()
    total_cost = 0.0
    total_in = total_cached = total_out = total_think = 0
    est_savings = 0.0
    by_model: dict[str, dict] = {}
    by_task: dict[str, dict] = {}

    for r in rows:
        total_cost += float(r["cost_usd"])
        total_in += int(r["input_tokens"])
        total_cached += int(r["cached_input_tokens"])
        total_out += int(r["output_tokens"])
        total_think += int(r["thinking_tokens"])
        in_rate, _ = MODEL_PRICING_PER_M.get(r["model"], (0.30, 1.80))
        if r["tier"] != "local":
            est_savings += (int(r["cached_input_tokens"]) / 1_000_000.0) * (in_rate * 0.95)
            if r["tier"] in ("flex", "batch"):
                est_savings += float(r["cost_usd"])

        m = by_model.setdefault(
            r["model"],
            {"model": r["model"], "calls": 0, "input_tokens": 0, "cached_input_tokens": 0, "output_tokens": 0, "cost_usd": 0.0},
        )
        m["calls"] += 1
        m["input_tokens"] += int(r["input_tokens"])
        m["cached_input_tokens"] += int(r["cached_input_tokens"])
        m["output_tokens"] += int(r["output_tokens"])
        m["cost_usd"] = round(m["cost_usd"] + float(r["cost_usd"]), 6)

        t = by_task.setdefault(r["task_type"], {"task_type": r["task_type"], "calls": 0, "cost_usd": 0.0})
        t["calls"] += 1
        t["cost_usd"] = round(t["cost_usd"] + float(r["cost_usd"]), 6)

    hit_rate = round(total_cached / total_in, 4) if total_in > 0 else 0.0
    return {
        "total_cost_usd": round(total_cost, 6),
        "total_calls": len(rows),
        "total_input_tokens": total_in,
        "total_cached_input_tokens": total_cached,
        "total_output_tokens": total_out,
        "total_thinking_tokens": total_think,
        "cache_hit_rate": hit_rate,
        "estimated_savings_usd": round(est_savings, 6),
        "by_model": sorted(by_model.values(), key=lambda x: x["cost_usd"], reverse=True),
        "by_task": sorted(by_task.values(), key=lambda x: x["cost_usd"], reverse=True),
        "recent_calls": [dict(r) for r in rows[:40]],
    }


@router.get("/settings", response_model=ModelSettingsOut)
async def get_model_settings(db: aiosqlite.Connection = Depends(get_db)):
    cfg = await llm_router.get_runtime_settings(db)
    return ModelSettingsOut(
        ocr_provider=cfg["ocr_provider"],
        ollama_base_url=cfg["ollama_base_url"],
        ocr_model=cfg["ocr_model"],
        openai_compat_base_url=cfg["openai_compat_base_url"],
        solution_model=cfg["solution_model"],
        solution_thinking_level=cfg["solution_thinking_level"],
        escalate_on_sympy_fail=cfg["escalate_on_sympy_fail"],
        socratic_hint_model=cfg["socratic_hint_model"],
        socratic_hint_thinking_level=cfg["socratic_hint_thinking_level"],
        grader_standard_model=cfg["grader_standard_model"],
        grader_hard_model=cfg["grader_hard_model"],
        transcriber_model=cfg["transcriber_model"],
        scorer_model=cfg["scorer_model"],
        scorer_fallback_model=cfg["scorer_fallback_model"],
        scorer_tier=cfg["scorer_tier"],
        max_output_tokens=cfg["max_output_tokens"],
        gemini_api_key_set=bool(cfg["gemini_api_key"]),
        course_dir=str(settings.resolved_course_dir),
    )


@router.put("/settings", response_model=ModelSettingsOut)
async def update_model_settings(payload: ModelSettingsUpdate, db: aiosqlite.Connection = Depends(get_db)):
    updates = payload.model_dump(exclude_none=True)
    now_iso = utcnow_iso()
    for k, v in updates.items():
        val_str = str(v).lower() if isinstance(v, bool) else str(v)
        await db.execute(
            """
            INSERT INTO app_settings (key, value, updated_at) VALUES (?, ?, ?)
            ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
            """,
            (k, val_str, now_iso),
        )
    await db.commit()
    return await get_model_settings(db)
