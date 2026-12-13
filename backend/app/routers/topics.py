from __future__ import annotations

import aiosqlite
from fastapi import APIRouter, Depends

from app.db import get_db

router = APIRouter(prefix="/api/topics", tags=["topics"])


@router.get("")
async def list_topics(course_id: int | None = None, db: aiosqlite.Connection = Depends(get_db)):
    if course_id is not None:
        cur = await db.execute(
            """
            SELECT t.*, COALESCE(mr.mastery_pct, 0.0) AS mastery_pct, COALESCE(mr.active_seconds, 0) AS active_seconds
            FROM topics t
            LEFT JOIN mastery_rollups mr ON mr.entity_type='topic' AND mr.entity_id=t.id
            WHERE t.course_id = ?
            ORDER BY t.order_index ASC
            """,
            (course_id,),
        )
    else:
        cur = await db.execute(
            """
            SELECT t.*, COALESCE(mr.mastery_pct, 0.0) AS mastery_pct, COALESCE(mr.active_seconds, 0) AS active_seconds
            FROM topics t
            LEFT JOIN mastery_rollups mr ON mr.entity_type='topic' AND mr.entity_id=t.id
            ORDER BY t.course_id ASC, t.order_index ASC
            """
        )
    return [dict(r) for r in await cur.fetchall()]


@router.get("/{subtopic_id}/kcs")
async def list_subtopic_kcs(subtopic_id: int, db: aiosqlite.Connection = Depends(get_db)):
    cur = await db.execute(
        """
        SELECT DISTINCT kc.*
        FROM knowledge_components kc
        JOIN problem_kcs pk ON pk.kc_id = kc.id
        JOIN problems p ON p.id = pk.problem_id
        WHERE p.subtopic_id = ?
        """,
        (subtopic_id,),
    )
    return [dict(r) for r in await cur.fetchall()]
