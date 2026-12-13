from __future__ import annotations

import json
import re
from pathlib import Path

from fastapi import APIRouter, Depends, HTTPException
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from app.config import settings
from app.database import get_db
from app.models import Course, SocraticMessage, Topic
from app.schemas import SkillOut, SkillUpsert, SocraticChatRequest, SocraticMessageOut
from app.services.course_sync import search_course_passages_fts5
from app.services.llm_router import build_cached_prefix, llm_router

router = APIRouter(prefix="/api/skills", tags=["skills"])

BUILTIN_SKILLS = {
    "socratic-tutor.md",
    "agent2-blind-solver.md",
    "agent1-grader.md",
    "diagram-transcriber.md",
}


def _safe_skill_filename(name: str) -> str:
    clean = re.sub(r"[^a-zA-Z0-9._-]", "", name.strip())
    if not clean:
        raise HTTPException(status_code=400, detail="Invalid skill filename")
    if not clean.endswith(".md"):
        clean += ".md"
    return clean


@router.get("", response_model=list[SkillOut])
async def list_skills():
    settings.ensure_dirs()
    out: list[SkillOut] = []
    for p in sorted(settings.resolved_skills_dir.glob("*.md")):
        out.append(
            SkillOut(
                name=p.stem,
                filename=p.name,
                content=p.read_text(encoding="utf-8"),
                builtin=p.name in BUILTIN_SKILLS,
            )
        )
    return out


@router.put("/{filename}", response_model=SkillOut)
async def upsert_skill(filename: str, payload: SkillUpsert):
    settings.ensure_dirs()
    safe_name = _safe_skill_filename(filename)
    path = settings.resolved_skills_dir / safe_name
    path.write_text(payload.content, encoding="utf-8")
    return SkillOut(
        name=path.stem,
        filename=path.name,
        content=payload.content,
        builtin=path.name in BUILTIN_SKILLS,
    )


@router.delete("/{filename}")
async def delete_custom_skill(filename: str):
    safe_name = _safe_skill_filename(filename)
    if safe_name in BUILTIN_SKILLS:
        raise HTTPException(status_code=400, detail="Cannot delete built-in skill; edit it instead.")
    path = settings.resolved_skills_dir / safe_name
    if not path.exists():
        raise HTTPException(status_code=404, detail="Skill not found")
    path.unlink()
    return {"deleted": safe_name}


@router.get("/socratic/history/{course_id}", response_model=list[SocraticMessageOut])
async def get_socratic_history(
    course_id: int,
    topic_id: int | None = None,
    db: AsyncSession = Depends(get_db),
):
    q = select(SocraticMessage).where(SocraticMessage.course_id == course_id).order_by(SocraticMessage.id.asc())
    if topic_id is not None:
        q = q.where(SocraticMessage.topic_id == topic_id)
    msgs = (await db.execute(q.limit(60))).scalars().all()
    return [
        SocraticMessageOut(
            id=m.id,
            course_id=m.course_id,
            topic_id=m.topic_id,
            role=m.role,
            content_markdown=m.content_markdown,
            citations=json.loads(m.citations_json or "[]"),
            flagged_weak=json.loads(m.flagged_weak_json or "[]"),
            cost_usd=m.cost_usd,
            created_at=m.created_at,
        )
        for m in msgs
    ]


@router.post("/socratic/chat", response_model=SocraticMessageOut)
async def socratic_lecture_chat(payload: SocraticChatRequest, db: AsyncSession = Depends(get_db)):
    course = (await db.execute(select(Course).where(Course.id == payload.course_id))).scalar_one_or_none()
    if course is None:
        raise HTTPException(status_code=404, detail="Course not found")

    topic = (
        (await db.execute(select(Topic).where(Topic.id == payload.topic_id))).scalar_one_or_none()
        if payload.topic_id
        else None
    )

    user_msg = SocraticMessage(
        course_id=course.id,
        topic_id=payload.topic_id,
        role="user",
        content_markdown=payload.message,
    )
    db.add(user_msg)
    await db.flush()

    passages = await search_course_passages_fts5(
        db,
        course_id=course.id,
        query_text=f"{topic.title if topic else ''} {payload.message}",
        limit=5,
    )
    passage_strings = [f"[{p['source_file']}, p. {p['page_number']}]\n{p['content']}" for p in passages]

    skill_path = settings.resolved_skills_dir / "socratic-tutor.md"
    skill_md = skill_path.read_text(encoding="utf-8") if skill_path.exists() else "Act as a Socratic tutor."

    all_topics = (
        await db.execute(select(Topic).where(Topic.course_id == course.id).order_by(Topic.order_index.asc()))
    ).scalars().all()
    topic_catalog = "\n".join(f"- {t.slug}: {t.title}" for t in all_topics)

    static_prefix, prefix_hash = build_cached_prefix(
        skill_markdown=skill_md,
        course_notation=f"{course.notation_sheet}\n\nCOURSE TOPIC SLUGS:\n{topic_catalog}",
        retrieved_passages=passage_strings,
    )

    recent_msgs = (
        await db.execute(
            select(SocraticMessage)
            .where(SocraticMessage.course_id == course.id)
            .order_by(SocraticMessage.id.desc())
            .limit(8)
        )
    ).scalars().all()
    history_block = "\n".join(f"{m.role.upper()}: {m.content_markdown}" for m in reversed(recent_msgs))

    variable_prompt = (
        f"Active Topic: {topic.title if topic else 'General Course'}\n"
        f"Active Page: {payload.active_page or 'N/A'}\n\n"
        f"Recent Dialogue:\n{history_block}\n\n"
        f"Student Message:\n{payload.message}\n\n"
        "Respond strictly with the required JSON object."
    )

    try:
        res = await llm_router.generate(
            db,
            task_type="socratic_tutor",
            slot="fast",
            thinking_level="low",
            static_prefix=static_prefix,
            prefix_hash=prefix_hash,
            variable_prompt=variable_prompt,
            response_mime_type="application/json",
            max_output_tokens=2048,
            course_id=course.id,
        )
        data = res.parsed_json or {}
        reply_md = str(data.get("reply_markdown") or res.text or "").strip()
        citations = data.get("citations") or [
            {"source_file": p["source_file"], "page": p["page_number"], "excerpt": p["content"][:160]}
            for p in passages[:2]
        ]
        flagged = data.get("flagged_weak_topics") or []
        cost_usd = res.cost_usd
    except Exception as exc:
        # Offline fallback citing real FTS5 passages if API key isn't configured yet
        cites_md = "\n".join(
            f"- **{p['source_file']} (p. {p['page_number']})**: {p['content'][:220]}..." for p in passages[:2]
        )
        reply_md = (
            f"*(LLM offline: {exc})*\n\nRelevant retrieved passages from `{course.code}`:\n{cites_md or 'No passages indexed yet.'}\n\n"
            "Configure `GEMINI_API_KEY` in Settings to enable interactive Socratic probing."
        )
        citations = [
            {"source_file": p["source_file"], "page": p["page_number"], "excerpt": p["content"][:160]}
            for p in passages[:2]
        ]
        flagged = []
        cost_usd = 0.0

    # Flag weak topics on prerequisite DAG
    if flagged:
        for t in all_topics:
            if t.slug in flagged:
                t.flagged_weak = True

    assistant_msg = SocraticMessage(
        course_id=course.id,
        topic_id=payload.topic_id,
        role="assistant",
        content_markdown=reply_md,
        citations_json=json.dumps(citations),
        flagged_weak_json=json.dumps(flagged),
        cost_usd=cost_usd,
    )
    db.add(assistant_msg)
    await db.commit()
    await db.refresh(assistant_msg)

    return SocraticMessageOut(
        id=assistant_msg.id,
        course_id=assistant_msg.course_id,
        topic_id=assistant_msg.topic_id,
        role=assistant_msg.role,
        content_markdown=assistant_msg.content_markdown,
        citations=citations,
        flagged_weak=flagged,
        cost_usd=assistant_msg.cost_usd,
        created_at=assistant_msg.created_at,
    )
