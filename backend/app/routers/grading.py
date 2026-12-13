from __future__ import annotations

import uuid
from pathlib import Path

from fastapi import APIRouter, Depends, File, Form, HTTPException, UploadFile
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from app.config import settings
from app.database import get_db
from app.models import Attempt, Exercise, ReferenceSolution, Topic
from app.routers.serializers import serialize_attempt, serialize_exercise, serialize_reference
from app.schemas import AttemptOut, ConfirmTranscriptionRequest, ConqueredDetailOut, SubmitAnswerRequest
from app.services.grading_orchestrator import (
    confirm_photo_step_b,
    submit_photo_step_a,
    submit_text_attempt,
)

router = APIRouter(prefix="/api/grading", tags=["grading"])

ALLOWED_IMAGE_EXTS = {".png", ".jpg", ".jpeg", ".webp"}


@router.post("/submit", response_model=AttemptOut)
async def submit_answer(payload: SubmitAnswerRequest, db: AsyncSession = Depends(get_db)):
    try:
        attempt, ref = await submit_text_attempt(
            db,
            exercise_id=payload.exercise_id,
            user_answer_text=payload.user_answer_text,
            active_seconds=payload.active_seconds,
        )
    except ValueError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc
    except Exception as exc:
        raise HTTPException(status_code=500, detail=str(exc)) from exc
    return serialize_attempt(attempt, ref)


@router.post("/photo/transcribe", response_model=AttemptOut)
async def upload_photo_step_a(
    exercise_id: int = Form(...),
    active_seconds: int = Form(0),
    file: UploadFile = File(...),
    db: AsyncSession = Depends(get_db),
):
    ext = Path(file.filename or "upload.png").suffix.lower()
    if ext not in ALLOWED_IMAGE_EXTS:
        raise HTTPException(status_code=400, detail="Only .png, .jpg, .jpeg, .webp files are supported")

    settings.ensure_dirs()
    fname = f"sub_{exercise_id}_{uuid.uuid4().hex[:12]}{ext}"
    rel_path = f"submissions/{fname}"
    abs_path = settings.resolved_uploads_dir / rel_path
    content = await file.read()
    if not content:
        raise HTTPException(status_code=400, detail="Uploaded image is empty")
    abs_path.write_bytes(content)

    try:
        attempt, ref = await submit_photo_step_a(
            db,
            exercise_id=exercise_id,
            image_rel_path=rel_path,
            active_seconds=active_seconds,
        )
    except ValueError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc
    except Exception as exc:
        raise HTTPException(status_code=500, detail=str(exc)) from exc
    return serialize_attempt(attempt, ref)


@router.post("/photo/{attempt_id}/confirm", response_model=AttemptOut)
async def confirm_photo_and_grade_step_b(
    attempt_id: int,
    payload: ConfirmTranscriptionRequest,
    db: AsyncSession = Depends(get_db),
):
    try:
        attempt, ref = await confirm_photo_step_b(
            db,
            attempt_id=attempt_id,
            confirmed_transcription_markdown=payload.transcription_markdown,
            active_seconds=payload.active_seconds,
        )
    except ValueError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc
    except Exception as exc:
        raise HTTPException(status_code=500, detail=str(exc)) from exc
    return serialize_attempt(attempt, ref)


@router.get("/attempts", response_model=list[AttemptOut])
async def list_attempts(
    exercise_id: int | None = None,
    course_id: int | None = None,
    conquered_only: bool = False,
    db: AsyncSession = Depends(get_db),
):
    q = select(Attempt).order_by(Attempt.id.desc())
    if exercise_id is not None:
        q = q.where(Attempt.exercise_id == exercise_id)
    if course_id is not None:
        q = q.where(Attempt.course_id == course_id)
    if conquered_only:
        q = q.where(Attempt.is_correct.is_(True), Attempt.status == "graded")

    attempts = (await db.execute(q.limit(100))).scalars().all()
    ex_ids = {a.exercise_id for a in attempts}
    refs = (
        {
            r.exercise_id: r
            for r in (
                await db.execute(select(ReferenceSolution).where(ReferenceSolution.exercise_id.in_(ex_ids)))
            ).scalars().all()
        }
        if ex_ids
        else {}
    )
    return [serialize_attempt(a, refs.get(a.exercise_id)) for a in attempts]


@router.get("/conquered/{exercise_id}", response_model=ConqueredDetailOut)
async def get_conquered_detail(exercise_id: int, db: AsyncSession = Depends(get_db)):
    ex = (await db.execute(select(Exercise).where(Exercise.id == exercise_id))).scalar_one_or_none()
    if ex is None:
        raise HTTPException(status_code=404, detail="Exercise not found")
    topic = (
        (await db.execute(select(Topic).where(Topic.id == ex.topic_id))).scalar_one_or_none()
        if ex.topic_id
        else None
    )
    ref = (
        await db.execute(select(ReferenceSolution).where(ReferenceSolution.exercise_id == ex.id))
    ).scalar_one_or_none()
    attempts = (
        await db.execute(
            select(Attempt)
            .where(Attempt.exercise_id == ex.id, Attempt.status == "graded")
            .order_by(Attempt.is_correct.desc(), Attempt.score.desc(), Attempt.id.desc())
        )
    ).scalars().all()
    if not attempts:
        raise HTTPException(status_code=404, detail="No graded attempts found for this exercise")

    best_attempt = attempts[0]
    return ConqueredDetailOut(
        exercise=serialize_exercise(ex, topic=topic, ref=ref, attempts=attempts),
        attempt=serialize_attempt(best_attempt, ref),
        reference_solution=serialize_reference(ref),
    )
