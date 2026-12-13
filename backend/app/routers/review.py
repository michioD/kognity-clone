from __future__ import annotations

from fastapi import APIRouter, Depends, Query
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from app.database import get_db
from app.models import Attempt, Course, Exercise, ReferenceSolution, Topic
from app.routers.serializers import serialize_exercise, serialize_topic
from app.services.fsrs import rank_daily_practice_queue

router = APIRouter(prefix="/api/review", tags=["review"])


@router.get("/queue")
async def get_daily_practice_queue(
    course_id: int | None = None,
    simulate_days: float = Query(default=0.0, ge=0.0, le=30.0),
    limit: int = Query(default=15, ge=1, le=50),
    db: AsyncSession = Depends(get_db),
):
    q = select(Topic)
    if course_id is not None:
        q = q.where(Topic.course_id == course_id)
    topics = (await db.execute(q)).scalars().all()
    ranked = rank_daily_practice_queue(topics, simulate_days=simulate_days)[:limit]

    courses = {c.id: c for c in (await db.execute(select(Course))).scalars().all()}
    topic_ids = [t.id for t, _ in ranked]
    exercises = (
        (await db.execute(select(Exercise).where(Exercise.topic_id.in_(topic_ids)))).scalars().all()
        if topic_ids
        else []
    )
    ex_ids = [e.id for e in exercises]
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
    attempts_by_ex: dict[int, list[Attempt]] = {}
    conquered_ids: set[int] = set()
    if ex_ids:
        for a in (await db.execute(select(Attempt).where(Attempt.exercise_id.in_(ex_ids)))).scalars().all():
            attempts_by_ex.setdefault(a.exercise_id, []).append(a)
            if a.is_correct and a.status == "graded":
                conquered_ids.add(a.exercise_id)

    ex_by_topic: dict[int, list[Exercise]] = {}
    for ex in exercises:
        if ex.topic_id is not None:
            ex_by_topic.setdefault(ex.topic_id, []).append(ex)

    items = []
    for topic, _r in ranked:
        topic_exs = ex_by_topic.get(topic.id, [])
        # Prefer unconquered exercises first, then oldest reviewed
        topic_exs.sort(key=lambda e: (1 if e.id in conquered_ids else 0, e.difficulty_score))
        recommended = topic_exs[0] if topic_exs else None
        course = courses.get(topic.course_id)
        items.append(
            {
                "course_slug": course.slug if course else "",
                "course_code": course.code if course else "",
                "course_title": course.title if course else "",
                "topic": serialize_topic(
                    topic,
                    simulate_days=simulate_days,
                    exercises=topic_exs,
                    conquered_exercise_ids=conquered_ids,
                ),
                "recommended_exercise": (
                    serialize_exercise(
                        recommended,
                        topic=topic,
                        ref=refs.get(recommended.id),
                        attempts=attempts_by_ex.get(recommended.id, []),
                    )
                    if recommended
                    else None
                ),
            }
        )
    return {"simulate_days": simulate_days, "queue": items}
