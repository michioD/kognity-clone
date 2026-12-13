from __future__ import annotations

import asyncio
import hashlib
import json
from pathlib import Path
from typing import Any

import aiosqlite
from fastapi import APIRouter, BackgroundTasks, Depends, HTTPException, Query

from app.db import get_db, open_db, utcnow_iso
from app.config import settings
from app.schemas import (
    AssignedReadingOut,
    DrillGenerateRequest,
    KeyWordKC,
    ManualCropCreate,
    ManualProblemCreate,
    ProblemDetailOut,
)
from app.services.agent2_solver import solve_problem_blind
from app.services.difficulty_batch_scorer import calibrate_unscored_bank_batch
from app.services.difficulty_scorer import score_problem_cold_start, tier_to_base_elo
from app.services.drill_generators import generate_drills
from app.services.local_ocr import convert_problem_crop_local_ocr
from app.services.mastery import compute_retrievability, recompute_course_rollups
from app.services.pdf_cropper import crop_manual_region
from app.services.socratic_hints import compute_hint_gate
from app.services.variants import activate_or_generate_variant

router = APIRouter(prefix="/api/problems", tags=["problems"])


async def _prefetch_next_ocr_bg(next_problem_id: int) -> None:
    try:
        db = await open_db(settings.resolved_db_path)
        try:
            await convert_problem_crop_local_ocr(db, next_problem_id)
        finally:
            await db.close()
    except Exception:
        pass


async def _build_problem_detail(
    db: aiosqlite.Connection,
    prob: dict[str, Any],
    *,
    simulate_days: float = 0.0,
    variant_info: dict[str, Any] | None = None,
) -> ProblemDetailOut:
    pid = int(prob["id"])
    course_id = int(prob["course_id"])
    v_id = int(variant_info["variant_id"]) if variant_info else int(prob["active_variant_index"])

    crow = await (await db.execute("SELECT code, title FROM courses WHERE id = ?", (course_id,))).fetchone()
    trow = await (await db.execute("SELECT title FROM topics WHERE id = ?", (prob["topic_id"],))).fetchone() if prob["topic_id"] else None
    srow = await (await db.execute("SELECT title FROM subtopics WHERE id = ?", (prob["subtopic_id"],))).fetchone() if prob["subtopic_id"] else None

    ref = await (
        await db.execute(
            "SELECT status, sympy_verified, steps_json FROM reference_solutions WHERE problem_id = ? AND variant_id = ?",
            (pid, v_id),
        )
    ).fetchone()

    kc_rows = await (
        await db.execute(
            """
            SELECT kc.id AS kc_id, kc.slug, kc.name, kc.description, kc.notation, kc.mastery_score, pk.role
            FROM problem_kcs pk
            JOIN knowledge_components kc ON kc.id = pk.kc_id
            WHERE pk.problem_id = ?
            ORDER BY CASE pk.role WHEN 'primary' THEN 0 ELSE 1 END, kc.id ASC
            """,
            (pid,),
        )
    ).fetchall()
    key_words = [
        KeyWordKC(
            kc_id=r["kc_id"],
            slug=r["slug"],
            name=r["name"],
            description=r["description"],
            notation=r["notation"],
            role=r["role"],
            mastery_score=round(float(r["mastery_score"]), 4),
        )
        for r in kc_rows
    ]

    rd_rows = await (
        await db.execute(
            """
            SELECT pr.*, cd.relative_path
            FROM problem_readings pr
            JOIN course_documents cd ON cd.id = pr.doc_id
            WHERE pr.problem_id = ?
            ORDER BY pr.id ASC
            """,
            (pid,),
        )
    ).fetchall()
    readings: list[AssignedReadingOut] = []
    for r in rd_rows:
        if r["reading_type"] in ("pdf_slice", "slides"):
            sp = r["start_page"] or 1
            ep = r["end_page"] or sp
            url = f"/api/materials/{r['doc_id']}/slice?start={sp}&end={ep}"
        elif r["reading_type"] == "media":
            url = f"/api/materials/{r['doc_id']}/media"
        else:
            url = f"/api/materials/{r['doc_id']}/page/1"
        readings.append(
            AssignedReadingOut(
                id=r["id"],
                doc_id=r["doc_id"],
                label=r["label"],
                reading_type=r["reading_type"],
                start_page=r["start_page"],
                end_page=r["end_page"],
                start_sec=r["start_sec"],
                end_sec=r["end_sec"],
                source_file=r["relative_path"],
                url=url,
            )
        )

    # Determine prev/next problem in same course ordered easiest-to-hardest within subtopics
    seq_rows = await (
        await db.execute(
            """
            SELECT id FROM problems
            WHERE course_id = ?
            ORDER BY COALESCE(subtopic_id, 0) ASC,
                     CASE difficulty_tier WHEN 'easy' THEN 0 WHEN 'medium' THEN 1 ELSE 2 END,
                     id ASC
            """,
            (course_id,),
        )
    ).fetchall()
    seq_ids = [r["id"] for r in seq_rows]
    prev_id = next_id = None
    if pid in seq_ids:
        idx = seq_ids.index(pid)
        if idx > 0:
            prev_id = seq_ids[idx - 1]
        if idx + 1 < len(seq_ids):
            next_id = seq_ids[idx + 1]

    r_p = compute_retrievability(prob["fsrs_stability"], prob["fsrs_last_reviewed_at"], simulate_days=simulate_days)
    unlocked, tiers = compute_hint_gate(
        int(prob["failed_attempts_current"]),
        int(prob["hints_used_current"]),
        int(prob["steps_revealed_current"]),
    )

    revealed_steps: list[dict[str, Any]] = []
    if ref and int(prob["steps_revealed_current"]) > 0:
        all_steps = json.loads(ref["steps_json"] or "[]")
        revealed_steps = all_steps[: int(prob["steps_revealed_current"])]

    title = variant_info["title"] if variant_info else prob["title"]
    problem_md = variant_info["problem_markdown"] if variant_info else (prob["problem_markdown"] or prob["raw_extracted_text"])
    chap_not = variant_info["chapter_notation"] if variant_info else prob["chapter_notation"]
    has_det = bool(variant_info.get("deterministic_answer_json") if variant_info else prob["deterministic_answer_json"])

    return ProblemDetailOut(
        id=pid,
        course_id=course_id,
        course_code=crow["code"] if crow else "",
        course_title=crow["title"] if crow else "",
        topic_id=prob["topic_id"],
        topic_title=trow["title"] if trow else None,
        subtopic_id=prob["subtopic_id"],
        subtopic_title=srow["title"] if srow else None,
        source_type=prob["source_type"],
        title=title,
        crop_image_url=f"/api/uploads/{prob['crop_image_path']}" if prob["crop_image_path"] else None,
        has_figure=bool(prob["has_figure"]),
        problem_markdown=problem_md,
        ocr_status=prob["ocr_status"],
        chapter_notation=chap_not,
        difficulty_tier=prob["difficulty_tier"],
        estimated_minutes=int(prob["estimated_minutes"]),
        review_mode=prob["review_mode"],
        difficulty_elo=float(prob["difficulty_elo"]),
        exam_points=prob["exam_points"],
        has_deterministic_grader=has_det,
        earned_credit=float(prob["earned_credit"]),
        retrievability=r_p,
        live_mastery=round(float(prob["earned_credit"]) * r_p, 4),
        conquered=bool(prob["conquered"]),
        failed_attempts_current=int(prob["failed_attempts_current"]),
        hints_used_current=int(prob["hints_used_current"]),
        steps_revealed_current=int(prob["steps_revealed_current"]),
        solution_revealed=bool(prob["solution_revealed"]),
        hint_gate_unlocked=unlocked,
        hint_tiers_unlocked=tiers,
        active_variant_index=v_id,
        variant_banner=variant_info["banner"] if variant_info else None,
        active_seconds=int(prob["active_seconds"]),
        reference_status=ref["status"] if ref else "NONE",
        reference_sympy_verified=bool(ref["sympy_verified"]) if ref else False,
        key_words=key_words,
        assigned_readings=readings,
        prev_problem_id=prev_id,
        next_problem_id=next_id,
        revealed_steps=revealed_steps,
    )


@router.get("/{problem_id}", response_model=ProblemDetailOut)
async def get_problem(
    problem_id: int,
    background_tasks: BackgroundTasks,
    lazy_ocr: bool = Query(default=True),
    simulate_days: float = Query(default=0.0, ge=0.0, le=30.0),
    db: aiosqlite.Connection = Depends(get_db),
):
    row = await (await db.execute("SELECT * FROM problems WHERE id = ?", (problem_id,))).fetchone()
    if row is None:
        raise HTTPException(status_code=404, detail="Problem not found")

    if lazy_ocr and row["ocr_status"] == "pending":
        prob = await convert_problem_crop_local_ocr(db, problem_id)
    else:
        prob = dict(row)

    variant_info = await activate_or_generate_variant(db, problem_id=problem_id, force_new=False, simulate_days=simulate_days)
    # Reload prob after potential variant update
    prob = dict(await (await db.execute("SELECT * FROM problems WHERE id = ?", (problem_id,))).fetchone())
    detail = await _build_problem_detail(db, prob, simulate_days=simulate_days, variant_info=variant_info)

    if detail.next_problem_id:
        background_tasks.add_task(_prefetch_next_ocr_bg, detail.next_problem_id)

    return detail


@router.post("/{problem_id}/prefetch")
async def prefetch_agent2_solution(problem_id: int, db: aiosqlite.Connection = Depends(get_db)):
    """Dwell-triggered background prefetch for Agent 2 blind solve (gemini-4-neon medium)."""
    row = await (await db.execute("SELECT active_variant_index, ocr_status FROM problems WHERE id = ?", (problem_id,))).fetchone()
    if row is None:
        raise HTTPException(status_code=404, detail="Problem not found")
    if row["ocr_status"] == "pending":
        await convert_problem_crop_local_ocr(db, problem_id)
    ref, trace = await solve_problem_blind(db, problem_id=problem_id, variant_id=int(row["active_variant_index"]))
    return {
        "status": ref["status"],
        "model_used": ref["model_used"],
        "thinking_level": ref["thinking_level"],
        "sympy_verified": bool(ref["sympy_verified"]),
        "pipeline_trace": trace,
    }


@router.post("/{problem_id}/variant", response_model=ProblemDetailOut)
async def request_new_variant(problem_id: int, db: aiosqlite.Connection = Depends(get_db)):
    variant_info = await activate_or_generate_variant(db, problem_id=problem_id, force_new=True)
    prob = dict(await (await db.execute("SELECT * FROM problems WHERE id = ?", (problem_id,))).fetchone())
    return await _build_problem_detail(db, prob, variant_info=variant_info)


@router.post("/{problem_id}/reveal")
async def reveal_full_solution(problem_id: int, db: aiosqlite.Connection = Depends(get_db)):
    """Explicitly reveal full Agent 2 solution (caps earned credit E_p at 0.25)."""
    row = await (await db.execute("SELECT * FROM problems WHERE id = ?", (problem_id,))).fetchone()
    if row is None:
        raise HTTPException(status_code=404, detail="Problem not found")
    v_id = int(row["active_variant_index"])
    ref, trace = await solve_problem_blind(db, problem_id=problem_id, variant_id=v_id)
    await db.execute(
        "UPDATE problems SET solution_revealed = 1, earned_credit = MIN(CASE WHEN conquered=1 THEN earned_credit ELSE 0.25 END, 0.25) WHERE id = ?",
        (problem_id,),
    )
    await db.commit()
    return {
        "solution_markdown": ref["solution_markdown"],
        "steps": json.loads(ref["steps_json"] or "[]"),
        "final_answer": ref["final_answer"],
        "sympy_verified": bool(ref["sympy_verified"]),
        "model_used": ref["model_used"],
        "pipeline_trace": trace,
    }


@router.post("/manual")
async def create_manual_problem(payload: ManualProblemCreate, db: aiosqlite.Connection = Depends(get_db)):
    crow = await (await db.execute("SELECT id FROM courses WHERE id = ?", (payload.course_id,))).fetchone()
    if crow is None:
        raise HTTPException(status_code=404, detail="Course not found")

    sub_id = payload.subtopic_id
    topic_id = None
    if sub_id is None:
        srow = await (await db.execute("SELECT id, topic_id FROM subtopics WHERE course_id = ? ORDER BY id ASC LIMIT 1", (payload.course_id,))).fetchone()
        if srow:
            sub_id, topic_id = srow["id"], srow["topic_id"]
    else:
        srow = await (await db.execute("SELECT topic_id FROM subtopics WHERE id = ?", (sub_id,))).fetchone()
        topic_id = srow["topic_id"] if srow else None

    kc_count = max(1, len(payload.kc_slugs))
    cold = score_problem_cold_start(payload.problem_markdown, kc_count=kc_count)
    tier = payload.difficulty_tier or cold.difficulty_tier
    est_min = payload.estimated_minutes or cold.estimated_minutes
    det_json = json.dumps({"canonical": payload.canonical_answer.strip(), "grader_type": "exact_string"}) if payload.canonical_answer else None
    source_hash = hashlib.sha256(f"manual:{payload.course_id}:{payload.title}:{payload.problem_markdown}".encode()).hexdigest()[:32]
    now_iso = utcnow_iso()

    ins = await db.execute(
        """
        INSERT INTO problems (
            course_id, topic_id, subtopic_id, source_type, title, problem_markdown,
            ocr_status, chapter_notation, difficulty_tier, estimated_minutes, review_mode,
            difficulty_score, difficulty_elo, difficulty_calibrated, deterministic_answer_json,
            source_hash, created_at, updated_at
        ) VALUES (?, ?, ?, 'manual_text', ?, ?, 'not_needed', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
        """,
        (
            payload.course_id,
            topic_id,
            sub_id,
            payload.title.strip(),
            payload.problem_markdown,
            payload.chapter_notation,
            tier,
            est_min,
            cold.review_mode,
            cold.difficulty_score,
            tier_to_base_elo(tier),
            1 if payload.difficulty_tier else 0,
            det_json,
            source_hash,
            now_iso,
            now_iso,
        ),
    )
    pid = ins.lastrowid
    for ks in payload.kc_slugs:
        krow = await (await db.execute("SELECT id FROM knowledge_components WHERE course_id = ? AND slug = ?", (payload.course_id, ks))).fetchone()
        if krow:
            await db.execute("INSERT OR IGNORE INTO problem_kcs (problem_id, kc_id, role) VALUES (?, ?, 'primary')", (pid, krow["id"]))
    await recompute_course_rollups(db, payload.course_id)
    await db.commit()
    return {"id": pid, "title": payload.title, "difficulty_tier": tier, "estimated_minutes": est_min}


@router.post("/crop")
async def create_manual_crop(payload: ManualCropCreate, db: aiosqlite.Connection = Depends(get_db)):
    doc = await (await db.execute("SELECT * FROM course_documents WHERE id = ?", (payload.doc_id,))).fetchone()
    if doc is None or doc["file_type"] != "pdf":
        raise HTTPException(status_code=404, detail="PDF document not found")
    course = await (await db.execute("SELECT slug FROM courses WHERE id = ?", (doc["course_id"],))).fetchone()
    pdf_path = Path(doc["abs_path"])
    crop = crop_manual_region(
        pdf_path=pdf_path,
        course_slug=course["slug"],
        rel_pdf_path=doc["relative_path"],
        page_number=payload.page_number,
        x0_norm=payload.x0,
        y0_norm=payload.y0,
        x1_norm=payload.x1,
        y1_norm=payload.y1,
        title=payload.title,
    )
    sub_id = payload.subtopic_id
    topic_id = None
    if sub_id:
        srow = await (await db.execute("SELECT topic_id FROM subtopics WHERE id = ?", (sub_id,))).fetchone()
        topic_id = srow["topic_id"] if srow else None
    else:
        srow = await (await db.execute("SELECT id, topic_id FROM subtopics WHERE course_id = ? ORDER BY id ASC LIMIT 1", (doc["course_id"],))).fetchone()
        if srow:
            sub_id, topic_id = srow["id"], srow["topic_id"]

    cold = score_problem_cold_start(crop.raw_text, has_figure=crop.has_figure)
    now_iso = utcnow_iso()
    ins = await db.execute(
        """
        INSERT OR IGNORE INTO problems (
            course_id, topic_id, subtopic_id, source_type, source_doc_id, source_page,
            title, crop_image_path, has_figure, raw_extracted_text, ocr_status,
            difficulty_tier, estimated_minutes, review_mode, difficulty_score, difficulty_elo,
            exam_points, subpart_count, source_hash, created_at, updated_at
        ) VALUES (?, ?, ?, 'manual_snip', ?, ?, ?, ?, ?, ?, 'pending', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
        """,
        (
            doc["course_id"],
            topic_id,
            sub_id,
            doc["id"],
            crop.page_number,
            crop.title,
            crop.crop_rel_path,
            1 if crop.has_figure else 0,
            crop.raw_text,
            cold.difficulty_tier,
            cold.estimated_minutes,
            cold.review_mode,
            cold.difficulty_score,
            tier_to_base_elo(cold.difficulty_tier),
            cold.exam_points,
            cold.subpart_count,
            crop.source_hash,
            now_iso,
            now_iso,
        ),
    )
    pid = ins.lastrowid
    if not pid:
        existing = await (await db.execute("SELECT id FROM problems WHERE course_id = ? AND source_hash = ?", (doc["course_id"], crop.source_hash))).fetchone()
        pid = existing["id"]
    await recompute_course_rollups(db, doc["course_id"])
    await db.commit()
    if payload.run_ocr_now:
        await convert_problem_crop_local_ocr(db, pid)
    return {"id": pid, "title": crop.title, "difficulty_tier": cold.difficulty_tier, "estimated_minutes": cold.estimated_minutes}


@router.post("/drills/generate")
async def generate_drills_endpoint(payload: DrillGenerateRequest, db: aiosqlite.Connection = Depends(get_db)):
    crow = await (await db.execute("SELECT id FROM courses WHERE slug = ?", (payload.course_slug,))).fetchone()
    if crow is None:
        raise HTTPException(status_code=404, detail=f"Course '{payload.course_slug}' not found")
    course_id = crow["id"]

    drills = generate_drills(
        course_slug=payload.course_slug,
        subtopic_slug=payload.subtopic_slug,
        difficulty_tier=payload.difficulty_tier,
        count=payload.count,
        seed=payload.seed,
    )
    sub_map = {r["slug"]: (r["id"], r["topic_id"]) for r in await (await db.execute("SELECT id, topic_id, slug FROM subtopics WHERE course_id = ?", (course_id,))).fetchall()}
    kc_map = {r["slug"]: r["id"] for r in await (await db.execute("SELECT id, slug FROM knowledge_components WHERE course_id = ?", (course_id,))).fetchall()}
    now_iso = utcnow_iso()
    created = []
    for d in drills:
        sub_id, topic_id = sub_map.get(d.subtopic_slug, (None, None))
        ins = await db.execute(
            """
            INSERT OR IGNORE INTO problems (
                course_id, topic_id, subtopic_id, source_type, title, problem_markdown,
                ocr_status, chapter_notation, difficulty_tier, estimated_minutes, review_mode,
                difficulty_score, difficulty_elo, difficulty_calibrated, deterministic_answer_json,
                drill_family, source_hash, created_at, updated_at
            ) VALUES (?, ?, ?, 'drill', ?, ?, 'not_needed', ?, ?, ?, 'full', ?, ?, 1, ?, ?, ?, ?, ?)
            """,
            (
                course_id,
                topic_id,
                sub_id,
                d.title,
                d.problem_markdown,
                d.chapter_notation,
                d.difficulty_tier,
                d.estimated_minutes,
                d.difficulty_score,
                tier_to_base_elo(d.difficulty_tier),
                json.dumps(d.deterministic_answer),
                d.drill_family,
                d.source_hash,
                now_iso,
                now_iso,
            ),
        )
        if ins.lastrowid:
            pid = ins.lastrowid
            for ks in d.kc_slugs:
                if ks in kc_map:
                    await db.execute("INSERT OR IGNORE INTO problem_kcs (problem_id, kc_id, role) VALUES (?, ?, 'primary')", (pid, kc_map[ks]))
            await db.execute(
                """
                INSERT OR IGNORE INTO reference_solutions (
                    problem_id, variant_id, status, model_used, thinking_level, solution_markdown,
                    steps_json, final_answer, acceptable_equivalents_json, rubric_json,
                    sympy_code, sympy_verified, sympy_stdout, completed_at, created_at
                ) VALUES (?, 0, 'READY', 'deterministic-generator', 'none', ?, ?, ?, ?, ?, ?, 1, 'VERIFIED: OK', ?, ?)
                """,
                (pid, d.solution_markdown, json.dumps(d.steps), d.final_answer, json.dumps(d.acceptable_equivalents), json.dumps(d.rubric), d.sympy_code, now_iso, now_iso),
            )
            created.append({"id": pid, "title": d.title, "difficulty_tier": d.difficulty_tier, "estimated_minutes": d.estimated_minutes})

    await recompute_course_rollups(db, course_id)
    await db.commit()
    return created


@router.post("/ocr/convert-bank")
async def convert_bank_locally(course_id: int | None = None, limit: int = Query(default=25, ge=1, le=100), db: aiosqlite.Connection = Depends(get_db)):
    if course_id is not None:
        rows = await (await db.execute("SELECT id FROM problems WHERE course_id = ? AND ocr_status IN ('pending','fallback_text') LIMIT ?", (course_id, limit))).fetchall()
    else:
        rows = await (await db.execute("SELECT id FROM problems WHERE ocr_status IN ('pending','fallback_text') LIMIT ?", (limit,))).fetchall()
    done = fallback = 0
    for r in rows:
        res = await convert_problem_crop_local_ocr(db, r["id"], force=True)
        if res["ocr_status"] == "done":
            done += 1
        else:
            fallback += 1
    return {"processed": len(rows), "ocr_done": done, "fallback_text": fallback}


@router.post("/calibrate-batch")
async def calibrate_difficulty_batch(course_id: int | None = None, db: aiosqlite.Connection = Depends(get_db)):
    return await calibrate_unscored_bank_batch(db, course_id=course_id, chunk_size=25)
