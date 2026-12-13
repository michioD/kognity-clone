from __future__ import annotations

import asyncio
import json
from datetime import datetime, timezone
from pathlib import Path
from typing import Any


def _as_utc(dt: datetime | None) -> datetime:
    if dt is None:
        return utcnow()
    return dt if dt.tzinfo is not None else dt.replace(tzinfo=timezone.utc)

from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from app.config import settings
from app.models import Attempt, Course, Exercise, ReferenceSolution, Topic, utcnow
from app.services.agent1_grader import (
    grade_with_agent1,
    transcribe_handwritten_image,
    try_deterministic_grade,
)
from app.services.agent2_solver import solve_exercise_blind
from app.services.difficulty_scorer import recalibrate_exercise_difficulty
from app.services.fsrs import apply_review_with_fire
from app.services.llm_router import LLMRouter, llm_router
from app.services.local_ocr import convert_exercise_crop_local_ocr


async def _ensure_agent2_ready(
    db: AsyncSession,
    exercise: Exercise,
    router: LLMRouter = llm_router,
) -> tuple[ReferenceSolution, list[dict[str, Any]]]:
    """Ensure Agent 2 reference solution is persisted with status == 'READY' BEFORE Agent 1 starts."""
    if exercise.ocr_status == "pending":
        await convert_exercise_crop_local_ocr(db, exercise)

    ref, trace = await solve_exercise_blind(db, exercise, router=router)
    if ref.status != "READY":
        raise RuntimeError(f"Agent 2 failed to produce READY reference solution for exercise {exercise.id}")
    return ref, trace


async def _post_grade_updates(
    db: AsyncSession,
    *,
    exercise: Exercise,
    reference: ReferenceSolution,
    attempt: Attempt,
) -> None:
    """Zero-cost post-solve updates: 1PL IRT/Elo difficulty recalibration + FSRS-6 / FIRe updates."""
    try:
        rubric = json.loads(reference.rubric_json or "[]")
    except Exception:
        rubric = []

    new_elo, new_score, new_tier = recalibrate_exercise_difficulty(
        current_elo=exercise.difficulty_elo,
        current_score=exercise.difficulty_score,
        attempt_score=attempt.score,
        active_seconds=attempt.active_seconds,
        rubric_milestone_count=len(rubric),
    )
    exercise.difficulty_elo = new_elo
    exercise.difficulty_score = new_score
    exercise.difficulty_tier = new_tier

    if exercise.topic_id is not None:
        await apply_review_with_fire(
            db,
            topic_id=exercise.topic_id,
            score=attempt.score,
            is_correct=attempt.is_correct,
            difficulty_tier=exercise.difficulty_tier,
        )

    # Flag weak concepts on DAG if Agent 1 diagnosed conceptual gaps
    try:
        weak_slugs = json.loads(attempt.weak_concepts_json or "[]")
    except Exception:
        weak_slugs = []
    if weak_slugs and not attempt.is_correct:
        topics = (
            await db.execute(select(Topic).where(Topic.course_id == exercise.course_id))
        ).scalars().all()
        for t in topics:
            if any(w.lower() in (t.slug.lower(), t.title.lower()) for w in weak_slugs):
                t.flagged_weak = True


async def submit_text_attempt(
    db: AsyncSession,
    *,
    exercise_id: int,
    user_answer_text: str,
    active_seconds: int = 0,
    router: LLMRouter = llm_router,
) -> tuple[Attempt, ReferenceSolution]:
    """
    Full isolated two-agent grading pipeline for typed / symbolic / worded answers:
    1. Ensure Agent 2 ReferenceSolution is READY (isolated, cached permanently).
    2. Record agent2_completed_at < agent1_started_at.
    3. Try deterministic-first grading ($0 API cost).
    4. Fall back to Agent 1 anti-sycophancy rubric grading only if deterministic grading cannot resolve.
    """
    exercise = (await db.execute(select(Exercise).where(Exercise.id == exercise_id))).scalar_one_or_none()
    if exercise is None:
        raise ValueError(f"Exercise {exercise_id} not found")

    # Step 1: Hard Dependency Gate — Agent 2 MUST complete and commit READY first
    ref, agent2_trace = await _ensure_agent2_ready(db, exercise, router=router)
    agent2_completed_at = _as_utc(ref.completed_at)

    # Step 2: Agent 1 strictly starts AFTER Agent 2 completed
    agent1_started_at = utcnow()
    if agent1_started_at <= agent2_completed_at:
        await asyncio.sleep(0.002)
        agent1_started_at = utcnow()

    pipeline_trace = list(agent2_trace)
    total_cost = sum(float(step.get("cost_usd", 0.0)) for step in agent2_trace)

    # Step 3: Deterministic-First ($0 API cost)
    det = try_deterministic_grade(user_answer_text, exercise, ref)
    if det.resolved:
        agent1_completed_at = utcnow()
        pipeline_trace.append(
            {
                "step": "deterministic_grader",
                "status": "completed",
                "method": det.method,
                "model": "deterministic",
                "verdict": det.verdict,
                "score": det.score,
                "cost_usd": 0.0,
            }
        )
        attempt = Attempt(
            exercise_id=exercise.id,
            course_id=exercise.course_id,
            topic_id=exercise.topic_id,
            submission_mode="deterministic",
            user_answer_text=user_answer_text,
            active_seconds=active_seconds,
            status="graded",
            verdict=det.verdict,
            score=det.score,
            is_correct=det.is_correct,
            rubric_breakdown_json="[]",
            feedback_markdown=det.feedback_markdown,
            socratic_hint=None if det.is_correct else "Check your intermediate steps against the course formula sheet.",
            weak_concepts_json="[]",
            grader_model="deterministic",
            agent2_completed_at=agent2_completed_at,
            agent1_started_at=agent1_started_at,
            agent1_completed_at=agent1_completed_at,
            pipeline_trace_json=json.dumps(pipeline_trace),
            total_cost_usd=round(total_cost, 8),
        )
        db.add(attempt)
        await db.flush()
    else:
        # Step 4: Agent 1 LLM grading against Agent 2 reference
        attempt = Attempt(
            exercise_id=exercise.id,
            course_id=exercise.course_id,
            topic_id=exercise.topic_id,
            submission_mode="worded",
            user_answer_text=user_answer_text,
            active_seconds=active_seconds,
            status="graded",
            agent2_completed_at=agent2_completed_at,
            agent1_started_at=agent1_started_at,
        )
        db.add(attempt)
        await db.flush()

        grade_out, agent1_trace = await grade_with_agent1(
            db,
            exercise=exercise,
            reference=ref,
            user_submission_markdown=user_answer_text,
            attempt_id=attempt.id,
            router=router,
        )
        pipeline_trace.append(agent1_trace)
        total_cost += float(grade_out["cost_usd"])

        attempt.verdict = grade_out["verdict"]
        attempt.score = grade_out["score"]
        attempt.is_correct = grade_out["is_correct"]
        attempt.rubric_breakdown_json = json.dumps(grade_out["rubric_breakdown"])
        attempt.error_location = grade_out["error_location"]
        attempt.feedback_markdown = grade_out["feedback_markdown"]
        attempt.socratic_hint = grade_out["socratic_hint"]
        attempt.weak_concepts_json = json.dumps(grade_out["weak_concepts"])
        attempt.grader_model = grade_out["grader_model"]
        attempt.agent1_completed_at = utcnow()
        attempt.pipeline_trace_json = json.dumps(pipeline_trace)
        attempt.total_cost_usd = round(total_cost, 8)

    await _post_grade_updates(db, exercise=exercise, reference=ref, attempt=attempt)
    await db.commit()
    await db.refresh(attempt)
    return attempt, ref


async def submit_photo_step_a(
    db: AsyncSession,
    *,
    exercise_id: int,
    image_rel_path: str,
    active_seconds: int = 0,
    router: LLMRouter = llm_router,
) -> tuple[Attempt, ReferenceSolution | None]:
    """
    Step A of Two-Step Handwritten Photo / Diagram Grading:
    - Transcribe uploaded photo with FAST_REASONER_MODEL (low) into an editable form.
    - Also trigger Agent 2 blind solve in strict isolation (never sees photo or transcription!)
      so Agent 2 is READY by the time the user clicks 'Confirm & Grade'.
    """
    exercise = (await db.execute(select(Exercise).where(Exercise.id == exercise_id))).scalar_one_or_none()
    if exercise is None:
        raise ValueError(f"Exercise {exercise_id} not found")

    course = (await db.execute(select(Course).where(Course.id == exercise.course_id))).scalar_one_or_none()
    image_abs = settings.resolved_uploads_dir / image_rel_path

    # Run Step A vision transcription
    trans_data, trans_trace = await transcribe_handwritten_image(
        db,
        course=course,
        exercise=exercise,
        image_path=image_abs,
        router=router,
    )

    # Run Agent 2 in strict isolation (receives ONLY BlindSolverInput — zero access to photo/transcription)
    ref, agent2_trace = await _ensure_agent2_ready(db, exercise, router=router)

    pipeline_trace = [trans_trace, *agent2_trace]
    total_cost = sum(float(step.get("cost_usd", 0.0)) for step in pipeline_trace)

    attempt = Attempt(
        exercise_id=exercise.id,
        course_id=exercise.course_id,
        topic_id=exercise.topic_id,
        submission_mode="photo_diagram",
        user_answer_text=str(trans_data.get("extracted_final_answer") or ""),
        uploaded_image_path=image_rel_path,
        transcription_markdown=str(trans_data.get("transcribed_markdown") or ""),
        transcription_confirmed=False,
        transcription_meta_json=json.dumps(
            {
                "diagram_type": trans_data.get("diagram_type", "mixed"),
                "confidence": trans_data.get("confidence", 0.9),
                "uncertain_spans": trans_data.get("uncertain_spans", []),
                "extracted_final_answer": trans_data.get("extracted_final_answer"),
            }
        ),
        active_seconds=active_seconds,
        status="pending_confirm",
        agent2_completed_at=ref.completed_at or utcnow(),
        pipeline_trace_json=json.dumps(pipeline_trace),
        total_cost_usd=round(total_cost, 8),
    )
    db.add(attempt)
    await db.commit()
    await db.refresh(attempt)
    return attempt, ref


async def confirm_photo_step_b(
    db: AsyncSession,
    *,
    attempt_id: int,
    confirmed_transcription_markdown: str,
    active_seconds: int | None = None,
    router: LLMRouter = llm_router,
) -> tuple[Attempt, ReferenceSolution]:
    """
    Step B of Two-Step Photo/Diagram Grading:
    Runs ONLY after BOTH Agent 2 is READY and the user confirms the edited transcription.
    """
    attempt = (await db.execute(select(Attempt).where(Attempt.id == attempt_id))).scalar_one_or_none()
    if attempt is None:
        raise ValueError(f"Attempt {attempt_id} not found")

    exercise = (await db.execute(select(Exercise).where(Exercise.id == attempt.exercise_id))).scalar_one()

    # Enforce Hard Dependency Gate: ensure Agent 2 is READY before Agent 1 runs
    ref, agent2_trace = await _ensure_agent2_ready(db, exercise, router=router)
    agent2_completed_at = _as_utc(ref.completed_at)

    agent1_started_at = utcnow()
    if agent1_started_at <= agent2_completed_at:
        await asyncio.sleep(0.002)
        agent1_started_at = utcnow()

    try:
        prior_trace = json.loads(attempt.pipeline_trace_json or "[]")
    except Exception:
        prior_trace = []

    image_abs = (
        settings.resolved_uploads_dir / attempt.uploaded_image_path
        if attempt.uploaded_image_path
        else None
    )

    attempt.transcription_markdown = confirmed_transcription_markdown
    attempt.transcription_confirmed = True
    if active_seconds is not None and active_seconds > attempt.active_seconds:
        attempt.active_seconds = active_seconds
    attempt.agent2_completed_at = agent2_completed_at
    attempt.agent1_started_at = agent1_started_at

    grade_out, agent1_trace = await grade_with_agent1(
        db,
        exercise=exercise,
        reference=ref,
        user_submission_markdown=confirmed_transcription_markdown,
        uploaded_image_path=image_abs,
        attempt_id=attempt.id,
        router=router,
    )

    full_trace = [*prior_trace, agent1_trace]
    attempt.status = "graded"
    attempt.verdict = grade_out["verdict"]
    attempt.score = grade_out["score"]
    attempt.is_correct = grade_out["is_correct"]
    attempt.rubric_breakdown_json = json.dumps(grade_out["rubric_breakdown"])
    attempt.error_location = grade_out["error_location"]
    attempt.feedback_markdown = grade_out["feedback_markdown"]
    attempt.socratic_hint = grade_out["socratic_hint"]
    attempt.weak_concepts_json = json.dumps(grade_out["weak_concepts"])
    attempt.grader_model = grade_out["grader_model"]
    attempt.agent1_completed_at = utcnow()
    attempt.pipeline_trace_json = json.dumps(full_trace)
    attempt.total_cost_usd = round(float(attempt.total_cost_usd) + float(grade_out["cost_usd"]), 8)

    await _post_grade_updates(db, exercise=exercise, reference=ref, attempt=attempt)
    await db.commit()
    await db.refresh(attempt)
    return attempt, ref
