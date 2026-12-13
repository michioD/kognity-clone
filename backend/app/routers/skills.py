from __future__ import annotations

import json
import re

import aiosqlite
from fastapi import APIRouter, Depends, HTTPException

from app.config import settings
from app.db import get_db
from app.schemas import SkillOut, SkillUpsert

router = APIRouter(prefix="/api/skills", tags=["skills"])

BUILTIN_SKILLS = {
    "socratic-tutor.md",
    "agent2-blind-solver.md",
    "agent1-grader.md",
    "diagram-transcriber.md",
    "variant-mutator.md",
}


def _safe_filename(name: str) -> str:
    clean = re.sub(r"[^a-zA-Z0-9._-]", "", name.strip())
    if not clean:
        raise HTTPException(status_code=400, detail="Invalid skill filename")
    if not clean.endswith(".md"):
        clean += ".md"
    return clean


@router.get("", response_model=list[SkillOut])
async def list_skills():
    settings.ensure_dirs()
    return [
        SkillOut(
            name=p.stem,
            filename=p.name,
            content=p.read_text(encoding="utf-8"),
            builtin=p.name in BUILTIN_SKILLS,
        )
        for p in sorted(settings.resolved_skills_dir.glob("*.md"))
    ]


@router.put("/{filename}", response_model=SkillOut)
async def upsert_skill(filename: str, payload: SkillUpsert):
    settings.ensure_dirs()
    safe_name = _safe_filename(filename)
    path = settings.resolved_skills_dir / safe_name
    path.write_text(payload.content, encoding="utf-8")
    return SkillOut(name=path.stem, filename=path.name, content=payload.content, builtin=path.name in BUILTIN_SKILLS)


@router.delete("/{filename}")
async def delete_skill(filename: str):
    safe_name = _safe_filename(filename)
    if safe_name in BUILTIN_SKILLS:
        raise HTTPException(status_code=400, detail="Cannot delete built-in skill; edit it instead.")
    path = settings.resolved_skills_dir / safe_name
    if not path.exists():
        raise HTTPException(status_code=404, detail="Skill not found")
    path.unlink()
    return {"deleted": safe_name}


@router.get("/socratic/history/{course_id}")
async def get_socratic_history(course_id: int, db: aiosqlite.Connection = Depends(get_db)):
    rows = await (
        await db.execute("SELECT * FROM socratic_messages WHERE course_id = ? ORDER BY id ASC LIMIT 60", (course_id,))
    ).fetchall()
    return [
        {
            "id": r["id"],
            "course_id": r["course_id"],
            "subtopic_id": r["subtopic_id"],
            "problem_id": r["problem_id"],
            "role": r["role"],
            "content_markdown": r["content_markdown"],
            "citations": json.loads(r["citations_json"] or "[]"),
            "flagged_kc_slugs": json.loads(r["flagged_kc_slugs_json"] or "[]"),
            "cost_usd": float(r["cost_usd"]),
            "created_at": r["created_at"],
        }
        for r in rows
    ]
