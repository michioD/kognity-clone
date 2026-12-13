from __future__ import annotations

import pytest
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from app.models import Course, CourseFile, Exercise, Topic, utcnow
from app.services.course_sync import search_course_passages_fts5, sync_courses_from_dir


@pytest.mark.asyncio
async def test_idempotent_course_sync_preserves_fsrs_and_preinjects_isa(db_session: AsyncSession, tmp_path):
    # Create a mock course-dir with el2805 and sf2863 folders, intentionally OMITTING computer-hardware
    el_dir = tmp_path / "reinforcement-learning-el2805"
    sf_dir = tmp_path / "systems-engineering-sf2863"
    el_dir.mkdir()
    sf_dir.mkdir()

    (el_dir / "lecture1.md").write_text(
        "# EL2805 Bellman Equations\nThe Bellman optimality operator T* is a gamma contraction.",
        encoding="utf-8",
    )
    (sf_dir / "queueing.md").write_text(
        "# SF2863 Queueing\nLittle's Law states L = lambda * W for stable birth-death queues.",
        encoding="utf-8",
    )

    stats1 = await sync_courses_from_dir(db_session, course_dir_override=tmp_path, auto_crop_pdfs=False)
    assert stats1["courses_synced"] == 3
    assert stats1["files_added"] == 2
    assert stats1["drills_seeded"] > 0

    courses = (await db_session.execute(select(Course).order_by(Course.slug))).scalars().all()
    slugs = [c.slug for c in courses]
    assert slugs == ["computer-hardware", "el2805", "sf2863"]

    # Computer Hardware starter DAG must start with ISA even when folder is empty
    hw = next(c for c in courses if c.slug == "computer-hardware")
    hw_topics = (
        await db_session.execute(select(Topic).where(Topic.course_id == hw.id).order_by(Topic.order_index))
    ).scalars().all()
    assert hw_topics[0].slug == "isa"
    assert [t.slug for t in hw_topics] == [
        "isa",
        "datapath-control",
        "pipelining-hazards",
        "memory-hierarchy-caches",
    ]

    # Verify FTS5 search retrieves indexed course passages
    el = next(c for c in courses if c.slug == "el2805")
    hits = await search_course_passages_fts5(db_session, course_id=el.id, query_text="Bellman contraction")
    assert len(hits) >= 1
    assert "lecture1.md" in hits[0]["source_file"]

    # Simulate FSRS progress on a topic before re-syncing
    isa_topic = hw_topics[0]
    isa_topic.fsrs_stability = 14.5
    isa_topic.fsrs_reps = 7
    isa_topic.fsrs_last_reviewed_at = utcnow()
    await db_session.commit()

    ex_count_before = len((await db_session.execute(select(Exercise))).scalars().all())
    file_count_before = len((await db_session.execute(select(CourseFile))).scalars().all())

    # Second sync must be idempotent: zero duplicates, zero FSRS wipes
    stats2 = await sync_courses_from_dir(db_session, course_dir_override=tmp_path, auto_crop_pdfs=False)
    assert stats2["files_added"] == 0
    assert stats2["files_skipped"] == 2
    assert stats2["drills_seeded"] == 0

    ex_count_after = len((await db_session.execute(select(Exercise))).scalars().all())
    file_count_after = len((await db_session.execute(select(CourseFile))).scalars().all())
    assert ex_count_after == ex_count_before
    assert file_count_after == file_count_before

    await db_session.refresh(isa_topic)
    assert isa_topic.fsrs_stability == 14.5
    assert isa_topic.fsrs_reps == 7

    # Later adding a hardware folder should auto-ingest seamlessly
    hw_dir = tmp_path / "computer-hardware"
    hw_dir.mkdir()
    (hw_dir / "isa-notes.md").write_text("RV32I R-type instructions place opcode in bits [6:0].", encoding="utf-8")
    stats3 = await sync_courses_from_dir(db_session, course_dir_override=tmp_path, auto_crop_pdfs=False)
    assert stats3["files_added"] == 1
