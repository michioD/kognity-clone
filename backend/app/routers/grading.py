from __future__ import annotations

import json
import uuid
from pathlib import Path
from typing import Any

import aiosqlite
from fastapi import APIRouter, Depends, File, Form, HTTPException, UploadFile

from app.config import settings
from app.db import get_db
from app.schemas import AttemptOut, ConfirmTranscriptionRequest, ReferenceSolutionOut, SubmitAnswerRequest
from app.services.grading_orchestrator import (
    confirm_photo_step_b,
    submit_photo_step_a,
    submit_text_attempt,
)

router = APIRouter(prefix="/api/grading", tags=["grading"])
ALLOWED_IMAGE_EXTS = {".png", ".jpg", ".jpeg", ".webp"}


def _serialize_ref(ref: dict[str, Any] | None) -> ReferenceSolutionOut | None:
    if ref is None:
        return None
    return ReferenceSolutionOut(
        id=ref["id"],
        problem_id=ref["problem_id"],
        variant_id=ref["variant_id"],
        status=ref["status"],
        model_used=ref["model_used"],
        thinking_level=ref["thinking_level"],
        escalated=bool(ref["escalated"]),
        escalation_reason=ref.get("escalation_reason"),
        solution_markdown=ref["solution_markdown"],
        steps=json.loads(ref.get("steps_json") or "[]"),
        final_answer=ref["final_answer"],
        acceptable_equivalents=json.loads(ref.get("acceptable_equivalents_json") or "[]"),
        rubric=json.loads(ref.get("rubric_json") or "[]"),
        sympy_code=ref["sympy_code"],
        sympy_verified=bool(ref["sympy_verified"]),
        sympy_stdout=ref["sympy_stdout"],
        sympy_error=ref["sympy_error"],
        total_cost_usd=float(ref["total_cost_usd"]),
        latency_ms=int(ref.get("latency_ms") or 0),
        completed_at=ref.get("completed_at"),
    )


def _serialize_attempt(att: dict[str, Any], ref: dict[str, Any] | None = None) -> AttemptOut:
    return AttemptOut(
        id=att["id"],
        problem_id=att["problem_id"],
        variant_id=att["variant_id"],
        course_id=att["course_id"],
        subtopic_id=att.get("subtopic_id"),
        attempt_number=int(att["attempt_number"]),
        review_mode=att["review_mode"],
        submission_mode=att["submission_mode"],
        user_answer_text=att["user_answer_text"],
        uploaded_image_url=f"/api/uploads/{att['uploaded_image_path']}" if att.get("uploaded_image_path") else None,
        transcription_markdown=att.get("transcription_markdown"),
        transcription_confirmed=bool(att["transcription_confirmed"]),
        active_seconds=int(att["active_seconds"]),
        status=att["status"],
        verdict=att.get("verdict"),
        score=float(att["score"]),
        is_correct=bool(att["is_correct"]),
        rubric_breakdown=json.loads(att.get("rubric_breakdown_json") or "[]"),
        error_location=att.get("error_location"),
        feedback_markdown=att["feedback_markdown"],
        socratic_hint=att.get("socratic_hint"),
        failed_kc_ids=json.loads(att.get("failed_kc_ids_json") or "[]"),
        grader_model=att["grader_model"],
        agent2_completed_at=att.get("agent2_completed_at"),
        agent1_started_at=att.get("agent1_started_at"),
        agent1_completed_at=att.get("agent1_completed_at"),
        pipeline_trace=json.loads(att.get("pipeline_trace_json") or "[]"),
        total_cost_usd=float(att["total_cost_usd"]),
        latency_ms=int(att.get("latency_ms") or 0),
        created_at=att["created_at"],
        hint_gate_unlocked=bool(att.get("hint_gate_unlocked", False)),
        hint_tiers_unlocked=int(att.get("hint_tiers_unlocked", 0)),
        reference_solution=_serialize_ref(ref),
    )


@router.post("/submit", response_model=AttemptOut)
async def submit_answer(payload: SubmitAnswerRequest, db: aiosqlite.Connection = Depends(get_db)):
    try:
        att, ref = await submit_text_attempt(
            db,
            problem_id=payload.problem_id,
            user_answer_text=payload.user_answer_text,
            active_seconds=payload.active_seconds,
        )
    except ValueError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc
    except Exception as exc:
        raise HTTPException(status_code=500, detail=str(exc)) from exc
    return _serialize_attempt(att, ref)


@router.post("/photo/transcribe", response_model=AttemptOut)
async def upload_photo_step_a(
    problem_id: int = Form(...),
    active_seconds: int = Form(0),
    file: UploadFile = File(...),
    db: aiosqlite.Connection = Depends(get_db),
):
    ext = Path(file.filename or "upload.png").suffix.lower()
    if ext not in ALLOWED_IMAGE_EXTS:
        raise HTTPException(status_code=400, detail="Only .png, .jpg, .jpeg, .webp files supported")
    settings.ensure_dirs()
    fname = f"sub_{problem_id}_{uuid.uuid4().hex[:12]}{ext}"
    rel_path = f"submissions/{fname}"
    content = await file.read()
    if not content:
        raise HTTPException(status_code=400, detail="Uploaded image is empty")
    (settings.resolved_uploads_dir / rel_path).write_bytes(content)

    try:
        att, ref = await submit_photo_step_a(db, problem_id=problem_id, image_rel_path=rel_path, active_seconds=active_seconds)
    except ValueError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc
    except Exception as exc:
        raise HTTPException(status_code=500, detail=str(exc)) from exc
    return _serialize_attempt(att, ref)


@router.post("/photo/{attempt_id}/confirm", response_model=AttemptOut)
async def confirm_photo_step_b_endpoint(
    attempt_id: int,
    payload: ConfirmTranscriptionRequest,
    db: aiosqlite.Connection = Depends(get_db),
):
    try:
        att, ref = await confirm_photo_step_b(
            db,
            attempt_id=attempt_id,
            confirmed_transcription_markdown=payload.transcription_markdown,
            active_seconds=payload.active_seconds,
        )
    except ValueError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc
    except Exception as exc:
        raise HTTPException(status_code=500, detail=str(exc)) from exc
    return _serialize_attempt(att, ref)


@router.get("/attempts", response_model=list[AttemptOut])
async def list_attempts(
    problem_id: int | None = None,
    course_id: int | None = None,
    db: aiosqlite.Connection = Depends(get_db),
):
    if problem_id is not None:
        rows = await (await db.execute("SELECT * FROM attempts WHERE problem_id = ? ORDER BY id DESC LIMIT 50", (problem_id,))).fetchall()
    elif course_id is not None:
        rows = await (await db.execute("SELECT * FROM attempts WHERE course_id = ? ORDER BY id DESC LIMIT 50", (course_id,))).fetchall()
    else:
        rows = await (await db.execute("SELECT * FROM attempts ORDER BY id DESC LIMIT 50")).fetchall()

    out = []
    for r in rows:
        att = dict(r)
        ref_row = await (
            await db.execute(
                "SELECT * FROM reference_solutions WHERE problem_id = ? AND variant_id = ?",
                (att["problem_id"], att["variant_id"]),
            )
        ).fetchone()
        out.append(_serialize_attempt(att, dict(ref_row) if ref_row else None))
    return out
