from __future__ import annotations

import pytest

from app.db import utcnow_iso
from app.services.remediation import get_related_easy_problems


@pytest.mark.asyncio
async def test_qmatrix_remediation_ranking_and_failed_kc_filtering(db_conn):
    now = utcnow_iso()
    await db_conn.execute("INSERT INTO courses (slug, code, title, created_at, updated_at) VALUES ('el2805','EL2805','RL',?,?)", (now, now))
    await db_conn.execute("INSERT INTO topics (course_id, slug, title) VALUES (1,'t1','T1')")
    await db_conn.execute("INSERT INTO subtopics (course_id, topic_id, slug, title) VALUES (1,1,'s1','1.1')")

    # KCs: bellman (weak=0.1), td (strong=0.9)
    await db_conn.execute("INSERT INTO knowledge_components (id, course_id, slug, name, mastery_score) VALUES (1, 1, 'bellman', 'Bellman Backup', 0.1)")
    await db_conn.execute("INSERT INTO knowledge_components (id, course_id, slug, name, mastery_score) VALUES (2, 1, 'td', 'TD Update', 0.9)")

    # Hard problem 10 uses both bellman + td
    await db_conn.execute(
        "INSERT INTO problems (id, course_id, topic_id, subtopic_id, title, problem_markdown, difficulty_tier, source_hash, created_at, updated_at) VALUES (10,1,1,1,'Hard Bellman+TD','Solve','hard','h10',?,?)",
        (now, now),
    )
    await db_conn.execute("INSERT INTO problem_kcs (problem_id, kc_id) VALUES (10, 1), (10, 2)")

    # Easy problem 11: pure single-KC on weakest KC (bellman) -> must rank #1!
    await db_conn.execute(
        "INSERT INTO problems (id, course_id, topic_id, subtopic_id, title, problem_markdown, difficulty_tier, source_hash, created_at, updated_at) VALUES (11,1,1,1,'Pure Easy Bellman','Solve','easy','h11',?,?)",
        (now, now),
    )
    await db_conn.execute("INSERT INTO problem_kcs (problem_id, kc_id) VALUES (11, 1)")

    # Easy problem 12: pure single-KC on strong KC (td) -> lower priority than 11
    await db_conn.execute(
        "INSERT INTO problems (id, course_id, topic_id, subtopic_id, title, problem_markdown, difficulty_tier, source_hash, created_at, updated_at) VALUES (12,1,1,1,'Pure Easy TD','Solve','easy','h12',?,?)",
        (now, now),
    )
    await db_conn.execute("INSERT INTO problem_kcs (problem_id, kc_id) VALUES (12, 2)")
    await db_conn.commit()

    # Stage 1 lookup (<5ms)
    res1 = await get_related_easy_problems(db_conn, problem_id=10)
    assert res1["latency_ms"] < 50.0
    assert [i["problem_id"] for i in res1["items"]] == [11, 12]

    # Stage 2 Agent 1 error-pinpointed filtering (failed_kc_ids = ['td'])
    res2 = await get_related_easy_problems(db_conn, problem_id=10, failed_kc_slugs=["td"])
    assert [i["problem_id"] for i in res2["items"]] == [12]
