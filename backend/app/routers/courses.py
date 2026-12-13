from __future__ import annotations

import json
import re
from typing import Any

import aiosqlite
from fastapi import APIRouter, Depends, HTTPException, Query

from app.db import get_db, utcnow_iso
from app.schemas import (
    CourseAccordionDetail,
    CourseCreateRequest,
    CourseDocumentOut,
    CourseSummary,
    ProblemListItem,
    SubtopicSummary,
    TopicAccordionItem,
)
from app.services.mastery import (
    compute_retrievability,
    compute_subtopic_mastery,
    get_course_rollups_fast,
    mastery_color,
    recompute_course_rollups,
)
from app.services.variants import should_trigger_variant_reset

router = APIRouter(prefix="/api/courses", tags=["courses"])


@router.get("", response_model=list[CourseSummary])
async def list_courses(
    simulate_days: float = Query(default=0.0, ge=0.0, le=30.0),
    db: aiosqlite.Connection = Depends(get_db),
):
    """<5ms single-query indexed read over mastery_rollups when simulate_days == 0."""
    return await get_course_rollups_fast(db, simulate_days=simulate_days)


@router.post("", response_model=CourseSummary)
async def create_course(payload: CourseCreateRequest, db: aiosqlite.Connection = Depends(get_db)):
    slug = re.sub(r"[^a-z0-9-]+", "-", payload.code.strip().lower()).strip("-") or "custom-course"
    cur = await db.execute("SELECT id FROM courses WHERE slug = ?", (slug,))
    if await cur.fetchone():
        slug = f"{slug}-{abs(hash(payload.title)) % 10000}"

    now_iso = utcnow_iso()
    ins = await db.execute(
        """
        INSERT INTO courses (slug, code, title, description, notation_sheet, created_at, updated_at)
        VALUES (?, ?, ?, ?, ?, ?, ?)
        """,
        (slug, payload.code.strip().upper(), payload.title.strip(), payload.description, payload.notation_sheet, now_iso, now_iso),
    )
    course_id = ins.lastrowid

    # Seed Topic 1 -> Subtopic 1.1 & default KC
    t_ins = await db.execute(
        "INSERT INTO topics (course_id, slug, title, description, order_index) VALUES (?, 'topic-1', 'Topic 1: Core Concepts', '', 0)",
        (course_id,),
    )
    await db.execute(
        "INSERT INTO subtopics (course_id, topic_id, slug, title, order_index) VALUES (?, ?, 'topic-1-1', '1.1 Foundations', 0)",
        (course_id, t_ins.lastrowid),
    )
    await db.execute(
        "INSERT INTO knowledge_components (course_id, slug, name) VALUES (?, 'core-foundations', 'Core Foundations')",
        (course_id,),
    )
    await recompute_course_rollups(db, course_id)
    await db.commit()

    rows = await get_course_rollups_fast(db)
    return next(r for r in rows if r["id"] == course_id)


async def _resolve_course_row(db: aiosqlite.Connection, course_id_or_slug: str) -> aiosqlite.Row | None:
    if course_id_or_slug.isdigit():
        cur = await db.execute("SELECT * FROM courses WHERE id = ?", (int(course_id_or_slug),))
        row = await cur.fetchone()
        if row:
            return row
    cur = await db.execute("SELECT * FROM courses WHERE slug = ?", (course_id_or_slug,))
    return await cur.fetchone()


@router.get("/{course_id_or_slug}", response_model=CourseAccordionDetail)
async def get_course_accordion(
    course_id_or_slug: str,
    simulate_days: float = Query(default=0.0, ge=0.0, le=30.0),
    db: aiosqlite.Connection = Depends(get_db),
):
    crow = await _resolve_course_row(db, course_id_or_slug)
    if crow is None:
        raise HTTPException(status_code=404, detail=f"Course '{course_id_or_slug}' not found")
    course_id = int(crow["id"])

    topics_rows = await (
        await db.execute("SELECT * FROM topics WHERE course_id = ? ORDER BY order_index ASC, id ASC", (course_id,))
    ).fetchall()
    subs_rows = await (
        await db.execute("SELECT * FROM subtopics WHERE course_id = ? ORDER BY order_index ASC, id ASC", (course_id,))
    ).fetchall()
    probs_rows = [
        dict(r)
        for r in await (
            await db.execute(
                """
                SELECT p.*,
                       COALESCE(rs.status, 'NONE') AS ref_status
                FROM problems p
                LEFT JOIN reference_solutions rs
                  ON rs.problem_id = p.id AND rs.variant_id = p.active_variant_index
                WHERE p.course_id = ?
                ORDER BY CASE p.difficulty_tier WHEN 'easy' THEN 0 WHEN 'medium' THEN 1 ELSE 2 END, p.id ASC
                """,
                (course_id,),
            )
        ).fetchall()
    ]
    docs_rows = await (
        await db.execute("SELECT * FROM course_documents WHERE course_id = ? ORDER BY relative_path ASC", (course_id,))
    ).fetchall()

    probs_by_sub: dict[int, list[dict[str, Any]]] = {}
    for p in probs_rows:
        if p["subtopic_id"] is not None:
            probs_by_sub.setdefault(p["subtopic_id"], []).append(p)

    subs_by_topic: dict[int, list[SubtopicSummary]] = {}
    course_tot_w = 0.0
    course_w_sum = 0.0
    c_ec = c_et = c_mc = c_mt = c_hc = c_ht = c_act = 0

    for st in subs_rows:
        sid = st["id"]
        st_probs = probs_by_sub.get(sid, [])
        st_stats = compute_subtopic_mastery(st_probs, simulate_days=simulate_days)
        st_active = max(int(st["active_seconds"]), sum(int(p["active_seconds"]) for p in st_probs))

        problem_items: list[ProblemListItem] = []
        for p in st_probs:
            r_p = compute_retrievability(p["fsrs_stability"], p["fsrs_last_reviewed_at"], simulate_days=simulate_days)
            due_reset, _ = should_trigger_variant_reset(p, simulate_days=simulate_days)
            conquered = bool(p["conquered"])
            if due_reset:
                status_label = "Due for Variant Reset"
            elif conquered:
                status_label = "Conquered"
            elif int(p["failed_attempts_current"]) > 0 or int(p["active_seconds"]) > 0:
                status_label = "In Progress"
            else:
                status_label = "Unseen"

            problem_items.append(
                ProblemListItem(
                    id=p["id"],
                    course_id=course_id,
                    topic_id=p["topic_id"],
                    subtopic_id=p["subtopic_id"],
                    title=p["title"],
                    source_type=p["source_type"],
                    difficulty_tier=p["difficulty_tier"],
                    estimated_minutes=int(p["estimated_minutes"]),
                    review_mode=p["review_mode"],
                    conquered=conquered,
                    earned_credit=float(p["earned_credit"]),
                    retrievability=r_p,
                    live_mastery=round(float(p["earned_credit"]) * r_p, 4),
                    due_for_variant_reset=due_reset,
                    status_label=status_label,
                    failed_attempts_current=int(p["failed_attempts_current"]),
                    active_seconds=int(p["active_seconds"]),
                    has_figure=bool(p["has_figure"]),
                    reference_status=p["ref_status"],
                )
            )

        sub_summary = SubtopicSummary(
            id=sid,
            course_id=course_id,
            topic_id=st["topic_id"],
            slug=st["slug"],
            title=st["title"],
            description=st["description"],
            order_index=int(st["order_index"]),
            formula_notes=st["formula_notes"],
            mastery_pct=st_stats["mastery_pct"],
            strength_color=mastery_color(st_stats["mastery_pct"]),
            hours_spent=round(st_active / 3600.0, 2),
            active_seconds=st_active,
            easy_conquered=st_stats["easy_conquered"],
            easy_total=st_stats["easy_total"],
            medium_conquered=st_stats["medium_conquered"],
            medium_total=st_stats["medium_total"],
            hard_conquered=st_stats["hard_conquered"],
            hard_total=st_stats["hard_total"],
            problems=problem_items,
        )
        subs_by_topic.setdefault(st["topic_id"], []).append(sub_summary)
        # Keep raw total_weight alongside for topic/course weighted rollup
        sub_summary.__dict__["_weight"] = st_stats["total_weight"]

    topic_items: list[TopicAccordionItem] = []
    for t in topics_rows:
        tid = t["id"]
        child_subs = subs_by_topic.get(tid, [])
        t_w = sum(getattr(s, "_weight", 0.0) if hasattr(s, "_weight") else (s.__dict__.get("_weight", 0.0)) for s in child_subs)
        t_pct = round(sum(s.mastery_pct * s.__dict__.get("_weight", 0.0) for s in child_subs) / t_w, 2) if t_w > 0 else 0.0
        ec = sum(s.easy_conquered for s in child_subs)
        et = sum(s.easy_total for s in child_subs)
        mc = sum(s.medium_conquered for s in child_subs)
        mt = sum(s.medium_total for s in child_subs)
        hc = sum(s.hard_conquered for s in child_subs)
        ht = sum(s.hard_total for s in child_subs)
        act = sum(s.active_seconds for s in child_subs)

        course_tot_w += t_w
        course_w_sum += t_pct * t_w
        c_ec += ec
        c_et += et
        c_mc += mc
        c_mt += mt
        c_hc += hc
        c_ht += ht
        c_act += act

        topic_items.append(
            TopicAccordionItem(
                id=tid,
                course_id=course_id,
                slug=t["slug"],
                title=t["title"],
                description=t["description"],
                order_index=int(t["order_index"]),
                mastery_pct=t_pct,
                strength_color=mastery_color(t_pct),
                hours_spent=round(act / 3600.0, 2),
                easy_conquered=ec,
                easy_total=et,
                medium_conquered=mc,
                medium_total=mt,
                hard_conquered=hc,
                hard_total=ht,
                subtopics=child_subs,
            )
        )

    course_pct = round(course_w_sum / course_tot_w, 2) if course_tot_w > 0 else 0.0
    documents = [
        CourseDocumentOut(
            id=d["id"],
            course_id=d["course_id"],
            relative_path=d["relative_path"],
            file_type=d["file_type"],
            page_count=int(d["page_count"]),
            size_bytes=int(d["size_bytes"]),
            toc=json.loads(d["toc_json"] or "[]"),
            ingested_at=d["ingested_at"],
        )
        for d in docs_rows
    ]

    return CourseAccordionDetail(
        id=course_id,
        slug=crow["slug"],
        code=crow["code"],
        title=crow["title"],
        description=crow["description"],
        source_folder=crow["source_folder"],
        notation_sheet=crow["notation_sheet"],
        mastery_pct=course_pct,
        strength_color=mastery_color(course_pct),
        hours_spent=round(c_act / 3600.0, 2),
        file_count=len(documents),
        problem_count=len(probs_rows),
        easy_conquered=c_ec,
        easy_total=c_et,
        medium_conquered=c_mc,
        medium_total=c_mt,
        hard_conquered=c_hc,
        hard_total=c_ht,
        topics=topic_items,
        documents=documents,
    )
