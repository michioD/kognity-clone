from __future__ import annotations

import hashlib
import json

from fastapi import APIRouter, Depends, HTTPException, Query
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from app.database import get_db
from app.models import Attempt, Course, Exercise, ReferenceSolution, Topic, utcnow
from app.routers.serializers import serialize_exercise, serialize_reference
from app.schemas import DrillGenerateRequest, ExerciseOut, ManualExerciseCreate
from app.services.agent2_solver import solve_exercise_blind
from app.services.difficulty_batch_scorer import calibrate_unscored_bank_batch
from app.services.difficulty_scorer import score_exercise_deterministic, tier_to_base_elo
from app.services.drill_generators import generate_drills
from app.services.local_ocr import convert_exercise_crop_local_ocr

router = APIRouter(prefix="/api/exercises", tags=["exercises"])


@router.get("", response_model=list[ExerciseOut])
async def list_exercises(
    course_id: int | None = None,
    topic_id: int | None = None,
    difficulty_tier: str | None = None,
    conquered_only: bool = False,
    db: AsyncSession = Depends(get_db),
):
    q = select(Exercise).order_by(Exercise.id.desc())
    if course_id is not None:
        q = q.where(Exercise.course_id == course_id)
    if topic_id is not None:
        q = q.where(Exercise.topic_id == topic_id)
    if difficulty_tier in ("5m", "10m", "20+m"):
        q = q.where(Exercise.difficulty_tier == difficulty_tier)

    exercises = (await db.execute(q)).scalars().all()
    if not exercises:
        return []

    ex_ids = [e.id for e in exercises]
    topic_ids = {e.topic_id for e in exercises if e.topic_id is not None}

    topics_map = (
        {
            t.id: t
            for t in (await db.execute(select(Topic).where(Topic.id.in_(topic_ids)))).scalars().all()
        }
        if topic_ids
        else {}
    )
    refs_map = {
        r.exercise_id: r
        for r in (await db.execute(select(ReferenceSolution).where(ReferenceSolution.exercise_id.in_(ex_ids)))).scalars().all()
    }
    attempts_by_ex: dict[int, list[Attempt]] = {}
    for a in (await db.execute(select(Attempt).where(Attempt.exercise_id.in_(ex_ids)))).scalars().all():
        attempts_by_ex.setdefault(a.exercise_id, []).append(a)

    out = [
        serialize_exercise(
            ex,
            topic=topics_map.get(ex.topic_id) if ex.topic_id else None,
            ref=refs_map.get(ex.id),
            attempts=attempts_by_ex.get(ex.id, []),
        )
        for ex in exercises
    ]
    if conquered_only:
        out = [e for e in out if e.conquered]
    return out


@router.get("/{exercise_id}", response_model=ExerciseOut)
async def get_exercise(
    exercise_id: int,
    lazy_ocr: bool = Query(default=True),
    db: AsyncSession = Depends(get_db),
):
    ex = (await db.execute(select(Exercise).where(Exercise.id == exercise_id))).scalar_one_or_none()
    if ex is None:
        raise HTTPException(status_code=404, detail="Exercise not found")

    # Lazy local GLM-OCR on first practice open ($0 API cost)
    if lazy_ocr and ex.ocr_status == "pending":
        ex = await convert_exercise_crop_local_ocr(db, ex)

    topic = (
        (await db.execute(select(Topic).where(Topic.id == ex.topic_id))).scalar_one_or_none()
        if ex.topic_id
        else None
    )
    ref = (
        await db.execute(select(ReferenceSolution).where(ReferenceSolution.exercise_id == ex.id))
    ).scalar_one_or_none()
    attempts = (await db.execute(select(Attempt).where(Attempt.exercise_id == ex.id))).scalars().all()
    return serialize_exercise(ex, topic=topic, ref=ref, attempts=attempts)


@router.post("/manual", response_model=ExerciseOut)
async def create_manual_exercise(payload: ManualExerciseCreate, db: AsyncSession = Depends(get_db)):
    course = (await db.execute(select(Course).where(Course.id == payload.course_id))).scalar_one_or_none()
    if course is None:
        raise HTTPException(status_code=404, detail="Course not found")

    diff = score_exercise_deterministic(payload.problem_markdown, has_figure=False)
    tier = payload.difficulty_tier or diff.difficulty_tier
    source_hash = hashlib.sha256(
        f"manual:{course.id}:{payload.title}:{payload.problem_markdown}".encode("utf-8")
    ).hexdigest()[:32]

    det_json = None
    if payload.canonical_answer and payload.canonical_answer.strip():
        det_json = json.dumps({"canonical": payload.canonical_answer.strip(), "grader_type": "exact_string"})

    ex = Exercise(
        course_id=course.id,
        topic_id=payload.topic_id,
        source_type="manual_text",
        title=payload.title.strip(),
        has_figure=False,
        raw_extracted_text=payload.problem_markdown,
        problem_markdown=payload.problem_markdown,
        ocr_status="not_needed",
        chapter_notation=payload.chapter_notation,
        difficulty_tier=tier,
        difficulty_score=diff.difficulty_score,
        difficulty_elo=tier_to_base_elo(tier),
        difficulty_calibrated=payload.difficulty_tier is not None,
        exam_points=diff.exam_points,
        subpart_count=diff.subpart_count,
        deterministic_answer_json=det_json,
        source_hash=source_hash,
    )
    db.add(ex)
    await db.commit()
    await db.refresh(ex)
    return serialize_exercise(ex)


@router.post("/drills/generate", response_model=list[ExerciseOut])
async def generate_deterministic_drills(payload: DrillGenerateRequest, db: AsyncSession = Depends(get_db)):
    course = (await db.execute(select(Course).where(Course.slug == payload.course_slug))).scalar_one_or_none()
    if course is None:
        raise HTTPException(status_code=404, detail=f"Course '{payload.course_slug}' not found")

    topics_by_slug = {
        t.slug: t for t in (await db.execute(select(Topic).where(Topic.course_id == course.id))).scalars().all()
    }
    try:
        generated = generate_drills(
            course_slug=payload.course_slug,
            topic_slug=payload.topic_slug,
            difficulty_tier=payload.difficulty_tier,
            count=payload.count,
            seed=payload.seed,
        )
    except ValueError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc

    created: list[ExerciseOut] = []
    for drill in generated:
        existing = (
            await db.execute(
                select(Exercise).where(Exercise.course_id == course.id, Exercise.source_hash == drill.source_hash)
            )
        ).scalar_one_or_none()
        topic = topics_by_slug.get(drill.topic_slug)
        if existing:
            ref = (
                await db.execute(select(ReferenceSolution).where(ReferenceSolution.exercise_id == existing.id))
            ).scalar_one_or_none()
            created.append(serialize_exercise(existing, topic=topic, ref=ref))
            continue

        ex = Exercise(
            course_id=course.id,
            topic_id=topic.id if topic else None,
            source_type="drill",
            title=drill.title,
            has_figure=False,
            raw_extracted_text=drill.problem_markdown,
            problem_markdown=drill.problem_markdown,
            ocr_status="not_needed",
            chapter_notation=drill.chapter_notation,
            difficulty_tier=drill.difficulty_tier,
            difficulty_score=drill.difficulty_score,
            difficulty_elo=tier_to_base_elo(drill.difficulty_tier),
            difficulty_calibrated=True,
            subpart_count=1,
            deterministic_answer_json=json.dumps(drill.deterministic_answer),
            source_hash=drill.source_hash,
        )
        db.add(ex)
        await db.flush()
        ref = ReferenceSolution(
            exercise_id=ex.id,
            status="READY",
            model_used="deterministic-generator",
            thinking_level="none",
            escalated=False,
            solution_markdown=drill.solution_markdown,
            final_answer=drill.final_answer,
            acceptable_equivalents_json=json.dumps(drill.acceptable_equivalents),
            rubric_json=json.dumps(drill.rubric),
            sympy_code=drill.sympy_code,
            sympy_verified=True,
            sympy_stdout="VERIFIED: OK",
            concepts_tested_json=json.dumps([drill.topic_slug]),
            total_cost_usd=0.0,
            completed_at=utcnow(),
        )
        db.add(ref)
        await db.flush()
        created.append(serialize_exercise(ex, topic=topic, ref=ref))

    await db.commit()
    return created


@router.post("/{exercise_id}/ocr", response_model=ExerciseOut)
async def run_ocr_for_exercise(exercise_id: int, force: bool = True, db: AsyncSession = Depends(get_db)):
    ex = (await db.execute(select(Exercise).where(Exercise.id == exercise_id))).scalar_one_or_none()
    if ex is None:
        raise HTTPException(status_code=404, detail="Exercise not found")
    ex = await convert_exercise_crop_local_ocr(db, ex, force=force)
    return serialize_exercise(ex)


@router.post("/ocr/convert-bank")
async def convert_bank_locally(
    course_id: int | None = None,
    limit: int = Query(default=25, ge=1, le=100),
    db: AsyncSession = Depends(get_db),
):
    q = select(Exercise).where(Exercise.ocr_status.in_(["pending", "fallback_text"])).limit(limit)
    if course_id is not None:
        q = q.where(Exercise.course_id == course_id)
    pending = (await db.execute(q)).scalars().all()
    done = 0
    fallback = 0
    for ex in pending:
        updated = await convert_exercise_crop_local_ocr(db, ex, force=True)
        if updated.ocr_status == "done":
            done += 1
        else:
            fallback += 1
    return {"processed": len(pending), "ocr_done": done, "fallback_text": fallback}


@router.post("/calibrate-batch")
async def calibrate_difficulty_batch(course_id: int | None = None, db: AsyncSession = Depends(get_db)):
    return await calibrate_unscored_bank_batch(db, course_id=course_id, chunk_size=25)


@router.post("/{exercise_id}/presolve")
async def presolve_exercise_agent2(
    exercise_id: int,
    force: bool = False,
    db: AsyncSession = Depends(get_db),
):
    ex = (await db.execute(select(Exercise).where(Exercise.id == exercise_id))).scalar_one_or_none()
    if ex is None:
        raise HTTPException(status_code=404, detail="Exercise not found")
    if ex.ocr_status == "pending":
        ex = await convert_exercise_crop_local_ocr(db, ex)
    try:
        ref, trace = await solve_exercise_blind(db, ex, force=force)
    except Exception as exc:
        raise HTTPException(status_code=500, detail=str(exc)) from exc
    return {"reference_solution": serialize_reference(ref), "pipeline_trace": trace}
