from __future__ import annotations

from fastapi import APIRouter, Depends, HTTPException, Query
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from app.database import get_db
from app.models import Attempt, Exercise, Topic
from app.routers.serializers import serialize_topic
from app.schemas import TopicSummary

router = APIRouter(prefix="/api/topics", tags=["topics"])


@router.get("", response_model=list[TopicSummary])
async def list_topics(
    course_id: int | None = None,
    simulate_days: float = Query(default=0.0, ge=0.0, le=30.0),
    db: AsyncSession = Depends(get_db),
):
    q = select(Topic).order_by(Topic.course_id.asc(), Topic.order_index.asc())
    if course_id is not None:
        q = q.where(Topic.course_id == course_id)
    topics = (await db.execute(q)).scalars().all()

    ex_q = select(Exercise)
    att_q = select(Attempt.exercise_id).where(Attempt.is_correct.is_(True), Attempt.status == "graded")
    if course_id is not None:
        ex_q = ex_q.where(Exercise.course_id == course_id)
        att_q = att_q.where(Attempt.course_id == course_id)

    exercises = (await db.execute(ex_q)).scalars().all()
    conquered_ids = set((await db.execute(att_q)).scalars().all())
    ex_by_topic: dict[int | None, list[Exercise]] = {}
    for ex in exercises:
        ex_by_topic.setdefault(ex.topic_id, []).append(ex)

    return [
        serialize_topic(
            t,
            simulate_days=simulate_days,
            exercises=ex_by_topic.get(t.id, []),
            conquered_exercise_ids=conquered_ids,
        )
        for t in topics
    ]


@router.patch("/{topic_id}/flag")
async def toggle_topic_weak_flag(
    topic_id: int,
    flagged: bool,
    db: AsyncSession = Depends(get_db),
):
    topic = (await db.execute(select(Topic).where(Topic.id == topic_id))).scalar_one_or_none()
    if topic is None:
        raise HTTPException(status_code=404, detail="Topic not found")
    topic.flagged_weak = flagged
    await db.commit()
    return {"id": topic.id, "flagged_weak": topic.flagged_weak}
