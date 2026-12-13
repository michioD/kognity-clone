from __future__ import annotations

import json

import aiosqlite
from fastapi import APIRouter, Depends, HTTPException
from fastapi.responses import StreamingResponse

from app.db import get_db
from app.schemas import HintRequest, SocraticChatRequest
from app.services.socratic_hints import (
    HintGateLockedError,
    reveal_next_discrete_step,
    stream_lecture_tutor,
    stream_socratic_hint,
)

router = APIRouter(prefix="/api/hints", tags=["hints"])


@router.post("/{problem_id}/socratic")
async def stream_problem_socratic_hint(
    problem_id: int,
    payload: HintRequest,
    db: aiosqlite.Connection = Depends(get_db),
):
    """SSE stream for the 3-attempt Socratic Hint gate powered by gemini-4-hydrogen (high)."""
    # Validate gate before entering StreamingResponse so locked attempts return clean HTTP 403
    row = await (
        await db.execute(
            "SELECT failed_attempts_current, hints_used_current, steps_revealed_current FROM problems WHERE id = ?",
            (problem_id,),
        )
    ).fetchone()
    if row is None:
        raise HTTPException(status_code=404, detail="Problem not found")

    from app.services.socratic_hints import compute_hint_gate

    unlocked, tiers = compute_hint_gate(
        int(row["failed_attempts_current"]),
        int(row["hints_used_current"]),
        int(row["steps_revealed_current"]),
    )
    if not unlocked:
        raise HTTPException(
            status_code=403,
            detail=f"Socratic hints unlock every 3 failed attempts (currently {row['failed_attempts_current']} failures, {tiers} tier(s) unlocked).",
        )

    async def event_stream():
        try:
            async for evt in stream_socratic_hint(db, problem_id=problem_id, user_question=payload.user_question):
                yield f"data: {json.dumps(evt)}\n\n"
        except HintGateLockedError as exc:
            yield f"data: {json.dumps({'event': 'error', 'error': str(exc)})}\n\n"
        except Exception as exc:
            yield f"data: {json.dumps({'event': 'error', 'error': str(exc)})}\n\n"

    return StreamingResponse(event_stream(), media_type="text/event-stream")


@router.post("/{problem_id}/reveal-step")
async def reveal_single_step_endpoint(problem_id: int, db: aiosqlite.Connection = Depends(get_db)):
    try:
        return await reveal_next_discrete_step(db, problem_id=problem_id)
    except HintGateLockedError as exc:
        raise HTTPException(status_code=403, detail=str(exc)) from exc
    except ValueError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc


@router.post("/lecture/stream")
async def stream_lecture_socratic_chat(
    payload: SocraticChatRequest,
    db: aiosqlite.Connection = Depends(get_db),
):
    async def event_stream():
        try:
            async for evt in stream_lecture_tutor(
                db,
                course_id=payload.course_id,
                subtopic_id=payload.subtopic_id,
                problem_id=payload.problem_id,
                message=payload.message,
                active_page=payload.active_page,
            ):
                yield f"data: {json.dumps(evt)}\n\n"
        except Exception as exc:
            yield f"data: {json.dumps({'event': 'error', 'error': str(exc)})}\n\n"

    return StreamingResponse(event_stream(), media_type="text/event-stream")
