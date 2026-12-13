from __future__ import annotations

import json
from typing import Any

from app.models import Attempt, Exercise, ReferenceSolution, Topic
from app.schemas import AttemptOut, ExerciseOut, ReferenceSolutionOut, TopicSummary
from app.services.fsrs import compute_retrievability, retrievability_color


def serialize_reference(ref: ReferenceSolution | None) -> ReferenceSolutionOut | None:
    if ref is None:
        return None
    return ReferenceSolutionOut(
        id=ref.id,
        exercise_id=ref.exercise_id,
        status=ref.status,
        model_used=ref.model_used,
        thinking_level=ref.thinking_level,
        escalated=ref.escalated,
        escalation_reason=ref.escalation_reason,
        solution_markdown=ref.solution_markdown,
        final_answer=ref.final_answer,
        acceptable_equivalents=json.loads(ref.acceptable_equivalents_json or "[]"),
        rubric=json.loads(ref.rubric_json or "[]"),
        sympy_code=ref.sympy_code,
        sympy_verified=ref.sympy_verified,
        sympy_stdout=ref.sympy_stdout,
        sympy_error=ref.sympy_error,
        concepts_tested=json.loads(ref.concepts_tested_json or "[]"),
        total_cost_usd=ref.total_cost_usd,
        completed_at=ref.completed_at,
    )


def serialize_attempt(attempt: Attempt, ref: ReferenceSolution | None = None) -> AttemptOut:
    return AttemptOut(
        id=attempt.id,
        exercise_id=attempt.exercise_id,
        course_id=attempt.course_id,
        topic_id=attempt.topic_id,
        submission_mode=attempt.submission_mode,
        user_answer_text=attempt.user_answer_text,
        uploaded_image_url=f"/api/uploads/{attempt.uploaded_image_path}" if attempt.uploaded_image_path else None,
        transcription_markdown=attempt.transcription_markdown,
        transcription_confirmed=attempt.transcription_confirmed,
        transcription_meta=json.loads(attempt.transcription_meta_json or "{}"),
        active_seconds=attempt.active_seconds,
        status=attempt.status,
        verdict=attempt.verdict,
        score=attempt.score,
        is_correct=attempt.is_correct,
        rubric_breakdown=json.loads(attempt.rubric_breakdown_json or "[]"),
        error_location=attempt.error_location,
        feedback_markdown=attempt.feedback_markdown,
        socratic_hint=attempt.socratic_hint,
        weak_concepts=json.loads(attempt.weak_concepts_json or "[]"),
        grader_model=attempt.grader_model,
        agent2_completed_at=attempt.agent2_completed_at,
        agent1_started_at=attempt.agent1_started_at,
        agent1_completed_at=attempt.agent1_completed_at,
        pipeline_trace=json.loads(attempt.pipeline_trace_json or "[]"),
        total_cost_usd=attempt.total_cost_usd,
        created_at=attempt.created_at,
        reference_solution=serialize_reference(ref),
    )


def serialize_exercise(
    ex: Exercise,
    *,
    topic: Topic | None = None,
    ref: ReferenceSolution | None = None,
    attempts: list[Attempt] | None = None,
) -> ExerciseOut:
    att_list = attempts or []
    graded = [a for a in att_list if a.status == "graded"]
    conquered = any(a.is_correct for a in graded)
    best_score = max((a.score for a in graded), default=0.0)
    return ExerciseOut(
        id=ex.id,
        course_id=ex.course_id,
        topic_id=ex.topic_id,
        topic_slug=topic.slug if topic else None,
        topic_title=topic.title if topic else None,
        source_type=ex.source_type,
        source_file_id=ex.source_file_id,
        source_page=ex.source_page,
        title=ex.title,
        crop_image_url=f"/api/uploads/{ex.crop_image_path}" if ex.crop_image_path else None,
        has_figure=ex.has_figure,
        problem_markdown=ex.problem_markdown or ex.raw_extracted_text,
        ocr_status=ex.ocr_status,
        chapter_notation=ex.chapter_notation,
        difficulty_tier=ex.difficulty_tier if ex.difficulty_tier in ("5m", "10m", "20+m") else "10m",
        difficulty_score=ex.difficulty_score,
        difficulty_elo=ex.difficulty_elo,
        difficulty_calibrated=ex.difficulty_calibrated,
        exam_points=ex.exam_points,
        subpart_count=ex.subpart_count,
        has_deterministic_grader=bool(ex.deterministic_answer_json),
        reference_status=ref.status if ref else "NONE",
        reference_sympy_verified=bool(ref.sympy_verified) if ref else False,
        conquered=conquered,
        best_score=round(best_score, 4),
        attempt_count=len(graded),
        created_at=ex.created_at,
    )


def serialize_topic(
    topic: Topic,
    *,
    simulate_days: float = 0.0,
    exercises: list[Exercise] | None = None,
    conquered_exercise_ids: set[int] | None = None,
) -> TopicSummary:
    r = compute_retrievability(topic.fsrs_stability, topic.fsrs_last_reviewed_at, simulate_days=simulate_days)
    conquered_set = conquered_exercise_ids or set()
    ex_list = exercises or []
    mastery: dict[str, dict[str, int]] = {
        "5m": {"conquered": 0, "total": 0},
        "10m": {"conquered": 0, "total": 0},
        "20+m": {"conquered": 0, "total": 0},
    }
    for ex in ex_list:
        tier = ex.difficulty_tier if ex.difficulty_tier in mastery else "10m"
        mastery[tier]["total"] += 1
        if ex.id in conquered_set:
            mastery[tier]["conquered"] += 1

    return TopicSummary(
        id=topic.id,
        course_id=topic.course_id,
        slug=topic.slug,
        title=topic.title,
        description=topic.description,
        order_index=topic.order_index,
        prereq_slugs=json.loads(topic.prereq_slugs_json or "[]"),
        formula_notes=topic.formula_notes,
        fsrs_difficulty=topic.fsrs_difficulty,
        fsrs_stability=topic.fsrs_stability,
        fsrs_last_reviewed_at=topic.fsrs_last_reviewed_at,
        fsrs_reps=topic.fsrs_reps,
        fsrs_lapses=topic.fsrs_lapses,
        flagged_weak=topic.flagged_weak,
        retrievability=r,
        strength_color=retrievability_color(r),
        mastery_counts=mastery,
    )
