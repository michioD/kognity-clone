from __future__ import annotations

import asyncio
import json
import time
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

import aiosqlite

from app.config import settings
from app.db import parse_iso, utcnow_iso
from app.services.agent1_grader import (
    grade_with_agent1,
    transcribe_handwritten_image,
    try_deterministic_grade,
)
from app.services.agent2_solver import solve_problem_blind
from app.services.difficulty_scorer import (
    compute_review_mode,
    recalibrate_conceptual_difficulty,
    update_estimated_minutes_ema,
)
from app.services.llm_router import LLMRouter, llm_router
from app.services.local_ocr import convert_problem_crop_local_ocr
from app.services.mastery import apply_problem_review_and_fire
from app.services.socratic_hints import compute_hint_gate


def _as_utc(val: str | None) -> datetime:
    dt = parse_iso(val)
    if dt is None:
        return datetime.now(timezone.utc)
    return dt if dt.tzinfo is not None else dt.replace(tzinfo=timezone.utc)


async def _ensure_agent2_ready(
    db: aiosqlite.Connection,
    *,
    problem_id: int,
    variant_id: int,
    router: LLMRouter = llm_router,
) -> tuple[dict[str, Any], list[dict[str, Any]]]:
    cur = await db.execute("SELECT ocr_status FROM problems WHERE id = ?", (problem_id,))
    row = await cur.fetchone()
    if row and row["ocr_status"] == "pending":
        await convert_problem_crop_local_ocr(db, problem_id)
    ref, trace = await solve_problem_blind(db, problem_id=problem_id, variant_id=variant_id, router=router)
    if ref.get("status") != "READY":
        raise RuntimeError(f"Agent 2 failed to produce READY reference for problem {problem_id}")
    return ref, trace


async def _post_grade_updates(
    db: aiosqlite.Connection,
    *,
    problem: dict[str, Any],
    reference: dict[str, Any],
    verdict: str | None,
    score: float,
    is_correct: bool,
    active_seconds: int,
) -> dict[str, Any]:
    """
    Post-solve updates adhering strictly to the Patch Override:
    1. Update `estimated_minutes` via EMA from active stopwatch (`0.6 * actual + 0.4 * prev`).
    2. NEVER promote/demote `difficulty_tier` from stopwatch duration; only update tier via
       conceptual signals (|KC|, rubric depth, 1PL IRT ignoring EXECUTION_SLIP).
    3. Flag `review_mode = 'setup_only'` when |KC| <= 1 and estimated_minutes >= 15.
    4. Update FSRS-6 + FIRe + `mastery_rollups`.
    """
    pid = problem["id"]
    kc_cur = await db.execute("SELECT COUNT(*) FROM problem_kcs WHERE problem_id = ?", (pid,))
    kc_count = max(1, int((await kc_cur.fetchone())[0]))

    try:
        rubric = json.loads(reference.get("rubric_json") or "[]")
    except Exception:
        rubric = []

    new_est_min = update_estimated_minutes_ema(int(problem["estimated_minutes"]), active_seconds)
    new_elo, new_score, new_tier = recalibrate_conceptual_difficulty(
        current_tier=problem["difficulty_tier"],
        current_elo=float(problem["difficulty_elo"]),
        current_score=float(problem["difficulty_score"]),
        kc_count=kc_count,
        rubric_milestone_count=len(rubric),
        verdict=verdict,
        attempt_score=score,
        hints_used=int(problem["hints_used_current"]),
    )
    new_review_mode = compute_review_mode(kc_count, new_est_min)

    await db.execute(
        """
        UPDATE problems SET
            estimated_minutes = ?,
            review_mode = ?,
            difficulty_elo = ?,
            difficulty_score = ?,
            difficulty_tier = ?,
            updated_at = ?
        WHERE id = ?
        """,
        (new_est_min, new_review_mode, new_elo, new_score, new_tier, utcnow_iso(), pid),
    )

    fire_info = await apply_problem_review_and_fire(
        db,
        problem_id=pid,
        is_correct=is_correct,
        score=score,
        active_seconds=active_seconds,
    )
    return fire_info


async def submit_text_attempt(
    db: aiosqlite.Connection,
    *,
    problem_id: int,
    user_answer_text: str,
    active_seconds: int = 0,
    router: LLMRouter = llm_router,
) -> tuple[dict[str, Any], dict[str, Any]]:
    t_start = time.perf_counter()
    cur = await db.execute("SELECT * FROM problems WHERE id = ?", (problem_id,))
    row = await cur.fetchone()
    if row is None:
        raise ValueError(f"Problem {problem_id} not found")
    prob = dict(row)

    variant_id = int(prob["active_variant_index"])
    det_override = None
    if variant_id > 0:
        v_cur = await db.execute(
            "SELECT * FROM problem_variants WHERE problem_id = ? AND variant_index = ?",
            (problem_id, variant_id),
        )
        vrow = await v_cur.fetchone()
        if vrow:
            prob["title"] = vrow["title"]
            prob["problem_markdown"] = vrow["problem_markdown"]
            prob["chapter_notation"] = vrow["chapter_notation"] or prob["chapter_notation"]
            det_override = vrow["deterministic_answer_json"]

    # Step 1: Hard Dependency Gate — Agent 2 MUST be READY first
    ref, agent2_trace = await _ensure_agent2_ready(db, problem_id=problem_id, variant_id=variant_id, router=router)
    agent2_completed_dt = _as_utc(ref.get("completed_at"))

    # Step 2: Enforce strictly agent2_completed_at < agent1_started_at
    agent1_started_dt = datetime.now(timezone.utc)
    if agent1_started_dt <= agent2_completed_dt:
        await asyncio.sleep(0.002)
        agent1_started_dt = datetime.now(timezone.utc)

    pipeline_trace = list(agent2_trace)
    total_cost = sum(float(s.get("cost_usd", 0.0)) for s in agent2_trace)
    attempt_number = int(prob["failed_attempts_current"]) + 1
    review_mode = prob["review_mode"]

    # Step 3: Deterministic-First ($0, <10ms)
    det = try_deterministic_grade(
        user_answer_text,
        problem=prob,
        reference=ref,
        deterministic_answer_json=det_override,
        review_mode=review_mode,
    )

    if det.resolved:
        agent1_completed_iso = utcnow_iso()
        latency_ms = int((time.perf_counter() - t_start) * 1000)
        pipeline_trace.append(
            {
                "step": "deterministic_grader",
                "status": "completed",
                "method": det.method,
                "model": "deterministic",
                "verdict": det.verdict,
                "score": det.score,
                "cost_usd": 0.0,
                "latency_ms": latency_ms,
            }
        )
        ins = await db.execute(
            """
            INSERT INTO attempts (
                problem_id, variant_id, course_id, subtopic_id, attempt_number, review_mode,
                submission_mode, user_answer_text, active_seconds, status, verdict, score, is_correct,
                rubric_breakdown_json, feedback_markdown, socratic_hint, failed_kc_ids_json,
                grader_model, agent2_completed_at, agent1_started_at, agent1_completed_at,
                pipeline_trace_json, total_cost_usd, latency_ms, created_at
            ) VALUES (?, ?, ?, ?, ?, ?, 'deterministic', ?, ?, 'graded', ?, ?, ?, '[]', ?, ?, '[]', 'deterministic', ?, ?, ?, ?, ?, ?, ?)
            """,
            (
                problem_id,
                variant_id,
                prob["course_id"],
                prob["subtopic_id"],
                attempt_number,
                review_mode,
                user_answer_text,
                active_seconds,
                det.verdict,
                det.score,
                1 if det.is_correct else 0,
                det.feedback_markdown,
                None if det.is_correct else "Review the governing formula in the right sidebar.",
                agent2_completed_dt.isoformat(),
                agent1_started_dt.isoformat(),
                agent1_completed_iso,
                json.dumps(pipeline_trace),
                round(total_cost, 8),
                latency_ms,
                agent1_completed_iso,
            ),
        )
        attempt_id = ins.lastrowid
        verdict = det.verdict
        score = det.score
        is_correct = det.is_correct
    else:
        ins = await db.execute(
            """
            INSERT INTO attempts (
                problem_id, variant_id, course_id, subtopic_id, attempt_number, review_mode,
                submission_mode, user_answer_text, active_seconds, status,
                agent2_completed_at, agent1_started_at, created_at
            ) VALUES (?, ?, ?, ?, ?, ?, 'worded', ?, ?, 'graded', ?, ?, ?)
            """,
            (
                problem_id,
                variant_id,
                prob["course_id"],
                prob["subtopic_id"],
                attempt_number,
                review_mode,
                user_answer_text,
                active_seconds,
                agent2_completed_dt.isoformat(),
                agent1_started_dt.isoformat(),
                utcnow_iso(),
            ),
        )
        attempt_id = ins.lastrowid
        grade_out, agent1_trace = await grade_with_agent1(
            db,
            problem=prob,
            reference=ref,
            user_submission_markdown=user_answer_text,
            review_mode=review_mode,
            attempt_id=attempt_id,
            router=router,
        )
        pipeline_trace.append(agent1_trace)
        total_cost += float(grade_out["cost_usd"])
        latency_ms = int((time.perf_counter() - t_start) * 1000)
        await db.execute(
            """
            UPDATE attempts SET
                verdict = ?, score = ?, is_correct = ?, rubric_breakdown_json = ?,
                error_location = ?, feedback_markdown = ?, socratic_hint = ?,
                failed_kc_ids_json = ?, grader_model = ?, agent1_completed_at = ?,
                pipeline_trace_json = ?, total_cost_usd = ?, latency_ms = ?
            WHERE id = ?
            """,
            (
                grade_out["verdict"],
                grade_out["score"],
                1 if grade_out["is_correct"] else 0,
                json.dumps(grade_out["rubric_breakdown"]),
                grade_out["error_location"],
                grade_out["feedback_markdown"],
                grade_out["socratic_hint"],
                json.dumps(grade_out["failed_kc_ids"]),
                grade_out["grader_model"],
                utcnow_iso(),
                json.dumps(pipeline_trace),
                round(total_cost, 8),
                latency_ms,
                attempt_id,
            ),
        )
        verdict = grade_out["verdict"]
        score = grade_out["score"]
        is_correct = grade_out["is_correct"]

    await _post_grade_updates(
        db,
        problem=prob,
        reference=ref,
        verdict=verdict,
        score=score,
        is_correct=is_correct,
        active_seconds=active_seconds,
    )
    await db.commit()

    a_cur = await db.execute("SELECT * FROM attempts WHERE id = ?", (attempt_id,))
    att_dict = dict(await a_cur.fetchone())
    p_cur = await db.execute(
        "SELECT failed_attempts_current, hints_used_current, steps_revealed_current FROM problems WHERE id = ?",
        (problem_id,),
    )
    p_state = await p_cur.fetchone()
    unlocked, tiers = compute_hint_gate(
        int(p_state["failed_attempts_current"]),
        int(p_state["hints_used_current"]),
        int(p_state["steps_revealed_current"]),
    )
    att_dict["hint_gate_unlocked"] = unlocked
    att_dict["hint_tiers_unlocked"] = tiers
    return att_dict, ref


async def submit_photo_step_a(
    db: aiosqlite.Connection,
    *,
    problem_id: int,
    image_rel_path: str,
    active_seconds: int = 0,
    router: LLMRouter = llm_router,
) -> tuple[dict[str, Any], dict[str, Any]]:
    cur = await db.execute(
        """
        SELECT p.*, c.notation_sheet
        FROM problems p JOIN courses c ON c.id = p.course_id
        WHERE p.id = ?
        """,
        (problem_id,),
    )
    row = await cur.fetchone()
    if row is None:
        raise ValueError(f"Problem {problem_id} not found")
    prob = dict(row)
    variant_id = int(prob["active_variant_index"])
    img_abs = settings.resolved_uploads_dir / image_rel_path

    trans_data, trans_trace = await transcribe_handwritten_image(
        db,
        course_notation=prob["notation_sheet"] or "",
        problem=prob,
        image_path=img_abs,
        router=router,
    )
    ref, agent2_trace = await _ensure_agent2_ready(db, problem_id=problem_id, variant_id=variant_id, router=router)

    trace = [trans_trace, *agent2_trace]
    total_cost = sum(float(s.get("cost_usd", 0.0)) for s in trace)
    now_iso = utcnow_iso()

    ins = await db.execute(
        """
        INSERT INTO attempts (
            problem_id, variant_id, course_id, subtopic_id, attempt_number, review_mode,
            submission_mode, user_answer_text, uploaded_image_path, transcription_markdown,
            transcription_confirmed, transcription_meta_json, active_seconds, status,
            agent2_completed_at, pipeline_trace_json, total_cost_usd, created_at
        ) VALUES (?, ?, ?, ?, ?, ?, 'photo_diagram', ?, ?, ?, 0, ?, ?, 'pending_confirm', ?, ?, ?, ?)
        """,
        (
            problem_id,
            variant_id,
            prob["course_id"],
            prob["subtopic_id"],
            int(prob["failed_attempts_current"]) + 1,
            prob["review_mode"],
            str(trans_data.get("extracted_final_answer") or ""),
            image_rel_path,
            str(trans_data.get("transcribed_markdown") or ""),
            json.dumps(
                {
                    "diagram_type": trans_data.get("diagram_type", "mixed"),
                    "confidence": trans_data.get("confidence", 0.9),
                    "uncertain_spans": trans_data.get("uncertain_spans", []),
                }
            ),
            active_seconds,
            ref.get("completed_at") or now_iso,
            json.dumps(trace),
            round(total_cost, 8),
            now_iso,
        ),
    )
    await db.commit()
    a_cur = await db.execute("SELECT * FROM attempts WHERE id = ?", (ins.lastrowid,))
    return dict(await a_cur.fetchone()), ref


async def confirm_photo_step_b(
    db: aiosqlite.Connection,
    *,
    attempt_id: int,
    confirmed_transcription_markdown: str,
    active_seconds: int | None = None,
    router: LLMRouter = llm_router,
) -> tuple[dict[str, Any], dict[str, Any]]:
    a_cur = await db.execute("SELECT * FROM attempts WHERE id = ?", (attempt_id,))
    arow = await a_cur.fetchone()
    if arow is None:
        raise ValueError(f"Attempt {attempt_id} not found")
    att = dict(arow)

    p_cur = await db.execute("SELECT * FROM problems WHERE id = ?", (att["problem_id"],))
    prob = dict(await p_cur.fetchone())

    ref, _ = await _ensure_agent2_ready(
        db, problem_id=prob["id"], variant_id=int(att["variant_id"]), router=router
    )
    agent2_completed_dt = _as_utc(ref.get("completed_at"))
    agent1_started_dt = datetime.now(timezone.utc)
    if agent1_started_dt <= agent2_completed_dt:
        await asyncio.sleep(0.002)
        agent1_started_dt = datetime.now(timezone.utc)

    img_abs = settings.resolved_uploads_dir / att["uploaded_image_path"] if att["uploaded_image_path"] else None
    grade_out, agent1_trace = await grade_with_agent1(
        db,
        problem=prob,
        reference=ref,
        user_submission_markdown=confirmed_transcription_markdown,
        review_mode=att["review_mode"],
        uploaded_image_path=img_abs,
        attempt_id=attempt_id,
        router=router,
    )

    prior_trace = json.loads(att["pipeline_trace_json"] or "[]")
    full_trace = [*prior_trace, agent1_trace]
    eff_seconds = max(int(att["active_seconds"]), int(active_seconds or 0))
    total_cost = round(float(att["total_cost_usd"]) + float(grade_out["cost_usd"]), 8)

    await db.execute(
        """
        UPDATE attempts SET
            transcription_markdown = ?, transcription_confirmed = 1, active_seconds = ?,
            status = 'graded', verdict = ?, score = ?, is_correct = ?,
            rubric_breakdown_json = ?, error_location = ?, feedback_markdown = ?,
            socratic_hint = ?, failed_kc_ids_json = ?, grader_model = ?,
            agent2_completed_at = ?, agent1_started_at = ?, agent1_completed_at = ?,
            pipeline_trace_json = ?, total_cost_usd = ?
        WHERE id = ?
        """,
        (
            confirmed_transcription_markdown,
            eff_seconds,
            grade_out["verdict"],
            grade_out["score"],
            1 if grade_out["is_correct"] else 0,
            json.dumps(grade_out["rubric_breakdown"]),
            grade_out["error_location"],
            grade_out["feedback_markdown"],
            grade_out["socratic_hint"],
            json.dumps(grade_out["failed_kc_ids"]),
            grade_out["grader_model"],
            agent2_completed_dt.isoformat(),
            agent1_started_dt.isoformat(),
            utcnow_iso(),
            json.dumps(full_trace),
            total_cost,
            attempt_id,
        ),
    )

    await _post_grade_updates(
        db,
        problem=prob,
        reference=ref,
        verdict=grade_out["verdict"],
        score=grade_out["score"],
        is_correct=grade_out["is_correct"],
        active_seconds=eff_seconds,
    )
    await db.commit()

    updated = dict(await (await db.execute("SELECT * FROM attempts WHERE id = ?", (attempt_id,))).fetchone())
    p_state = await (
        await db.execute(
            "SELECT failed_attempts_current, hints_used_current, steps_revealed_current FROM problems WHERE id = ?",
            (prob["id"],),
        )
    ).fetchone()
    unlocked, tiers = compute_hint_gate(
        int(p_state["failed_attempts_current"]),
        int(p_state["hints_used_current"]),
        int(p_state["steps_revealed_current"]),
    )
    updated["hint_gate_unlocked"] = unlocked
    updated["hint_tiers_unlocked"] = tiers
    return updated, ref
