from __future__ import annotations

import aiosqlite
from fastapi import APIRouter, Depends, Query

from app.db import get_db
from app.services.remediation import generate_micro_drills_stage3, get_related_easy_problems

router = APIRouter(prefix="/api/remediation", tags=["remediation"])


@router.get("/{problem_id}")
async def get_remediation_problems(
    problem_id: int,
    failed_kc_ids: str | None = Query(default=None, description="Comma-separated KC slugs from Agent 1"),
    limit: int = Query(default=8, ge=1, le=20),
    db: aiosqlite.Connection = Depends(get_db),
):
    kc_list = [s.strip() for s in failed_kc_ids.split(",") if s.strip()] if failed_kc_ids else None
    return await get_related_easy_problems(db, problem_id=problem_id, failed_kc_slugs=kc_list, limit=limit)


@router.post("/{problem_id}/generate-micro-drills")
async def generate_stage3_micro_drills(
    problem_id: int,
    kc_slug: str | None = None,
    db: aiosqlite.Connection = Depends(get_db),
):
    items = await generate_micro_drills_stage3(db, problem_id=problem_id, kc_slug=kc_slug)
    return {"created": items}
