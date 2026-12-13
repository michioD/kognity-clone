from __future__ import annotations

from fastapi import APIRouter, Depends
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from app.config import settings
from app.database import get_db
from app.models import ApiUsageLedger, AppSetting, utcnow
from app.schemas import ModelSettingsOut, ModelSettingsUpdate, UsageSummaryOut
from app.services.llm_router import MODEL_PRICING_PER_M, llm_router

router = APIRouter(prefix="/api/usage", tags=["usage"])


@router.get("/summary", response_model=UsageSummaryOut)
async def get_usage_summary(db: AsyncSession = Depends(get_db)):
    rows = (await db.execute(select(ApiUsageLedger).order_by(ApiUsageLedger.id.desc()))).scalars().all()

    total_cost = 0.0
    total_in = 0
    total_cached = 0
    total_out = 0
    total_think = 0
    est_savings = 0.0

    by_model: dict[str, dict] = {}
    by_task: dict[str, dict] = {}

    for r in rows:
        total_cost += r.cost_usd
        total_in += r.input_tokens
        total_cached += r.cached_input_tokens
        total_out += r.output_tokens
        total_think += r.thinking_tokens

        in_rate, _ = MODEL_PRICING_PER_M.get(r.model, (0.30, 1.80))
        if r.tier != "local":
            est_savings += (r.cached_input_tokens / 1_000_000.0) * (in_rate * 0.95)
            if r.tier in ("flex", "batch"):
                est_savings += r.cost_usd  # Paid 50%, saved equal amount

        m = by_model.setdefault(
            r.model,
            {"model": r.model, "calls": 0, "input_tokens": 0, "cached_input_tokens": 0, "output_tokens": 0, "cost_usd": 0.0},
        )
        m["calls"] += 1
        m["input_tokens"] += r.input_tokens
        m["cached_input_tokens"] += r.cached_input_tokens
        m["output_tokens"] += r.output_tokens
        m["cost_usd"] = round(m["cost_usd"] + r.cost_usd, 6)

        t = by_task.setdefault(r.task_type, {"task_type": r.task_type, "calls": 0, "cost_usd": 0.0})
        t["calls"] += 1
        t["cost_usd"] = round(t["cost_usd"] + r.cost_usd, 6)

    cache_hit_rate = round((total_cached / total_in), 4) if total_in > 0 else 0.0
    recent = [
        {
            "id": r.id,
            "task_type": r.task_type,
            "model": r.model,
            "tier": r.tier,
            "thinking_level": r.thinking_level,
            "input_tokens": r.input_tokens,
            "cached_input_tokens": r.cached_input_tokens,
            "output_tokens": r.output_tokens,
            "thinking_tokens": r.thinking_tokens,
            "cost_usd": r.cost_usd,
            "latency_ms": r.latency_ms,
            "created_at": r.created_at.isoformat() if r.created_at else None,
        }
        for r in rows[:40]
    ]

    return UsageSummaryOut(
        total_cost_usd=round(total_cost, 6),
        total_calls=len(rows),
        total_input_tokens=total_in,
        total_cached_input_tokens=total_cached,
        total_output_tokens=total_out,
        total_thinking_tokens=total_think,
        cache_hit_rate=cache_hit_rate,
        estimated_savings_usd=round(est_savings, 6),
        by_model=sorted(by_model.values(), key=lambda x: x["cost_usd"], reverse=True),
        by_task=sorted(by_task.values(), key=lambda x: x["cost_usd"], reverse=True),
        recent_calls=recent,
    )


@router.get("/settings", response_model=ModelSettingsOut)
async def get_model_settings(db: AsyncSession = Depends(get_db)):
    cfg = await llm_router.get_runtime_settings(db)
    return ModelSettingsOut(
        ocr_provider=cfg["ocr_provider"],
        ollama_base_url=cfg["ollama_base_url"],
        ocr_model=cfg["ocr_model"],
        openai_compat_base_url=cfg["openai_compat_base_url"],
        scorer_model=cfg["scorer_model"],
        scorer_fallback_model=cfg["scorer_fallback_model"],
        scorer_tier=cfg["scorer_tier"],
        fast_reasoner_model=cfg["fast_reasoner_model"],
        frontier_reasoner_model=cfg["frontier_reasoner_model"],
        max_output_tokens=cfg["max_output_tokens"],
        gemini_api_key_set=bool(cfg["gemini_api_key"]),
        course_dir=str(settings.resolved_course_dir),
    )


@router.put("/settings", response_model=ModelSettingsOut)
async def update_model_settings(payload: ModelSettingsUpdate, db: AsyncSession = Depends(get_db)):
    updates = payload.model_dump(exclude_none=True)
    for k, v in updates.items():
        val_str = str(v)
        existing = (await db.execute(select(AppSetting).where(AppSetting.key == k))).scalar_one_or_none()
        if existing is None:
            db.add(AppSetting(key=k, value=val_str, updated_at=utcnow()))
        else:
            existing.value = val_str
            existing.updated_at = utcnow()
    await db.commit()
    return await get_model_settings(db)
