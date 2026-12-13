from __future__ import annotations

import time
import fitz
import pytest

from app.db import utcnow_iso
from app.services.course_sync import search_course_passages_fts5, sync_courses_from_dir
from app.services.pdf_slicer import slice_pdf_pages


def test_dynamic_pdf_slicer_ch1_pg50_to_60(tmp_path):
    pdf_path = tmp_path / "textbook.pdf"
    doc = fitz.open()
    for i in range(1, 70):
        page = doc.new_page()
        page.insert_text((72, 72), f"Chapter 1 Textbook Page {i}")
    doc.save(str(pdf_path))
    doc.close()

    t0 = time.perf_counter()
    sliced_bytes = slice_pdf_pages(pdf_path, 50, 60)
    elapsed_ms = (time.perf_counter() - t0) * 1000
    assert elapsed_ms < 250.0

    sliced_doc = fitz.open(stream=sliced_bytes, filetype="pdf")
    try:
        assert len(sliced_doc) == 11  # pages 50..60 inclusive
        assert "Page 50" in sliced_doc[0].get_text()
        assert "Page 60" in sliced_doc[-1].get_text()
    finally:
        sliced_doc.close()


@pytest.mark.asyncio
async def test_idempotent_sync_preinjects_four_courses_including_id1200_and_isa(db_conn, tmp_path):
    el_dir = tmp_path / "reinforcement-learning-el2805"
    sf_dir = tmp_path / "systems-engineering-sf2863"
    os_dir = tmp_path / "0.archived-courses" / "operating-systems-id1200"
    el_dir.mkdir(parents=True)
    sf_dir.mkdir(parents=True)
    os_dir.mkdir(parents=True)

    (el_dir / "notes.md").write_text("Bellman contraction mapping proof.", encoding="utf-8")
    (sf_dir / "queues.md").write_text("Little's law L = lambda * W.", encoding="utf-8")
    (os_dir / "paging.md").write_text("TLB effective access time and page tables.", encoding="utf-8")

    stats1 = await sync_courses_from_dir(db_conn, course_dir_override=tmp_path, auto_crop_pdfs=False)
    assert stats1["courses_synced"] == 4
    assert stats1["files_added"] == 3
    assert stats1["drills_seeded"] > 0

    slugs = [r["slug"] for r in await (await db_conn.execute("SELECT slug FROM courses ORDER BY slug")).fetchall()]
    assert slugs == ["computer-hardware", "el2805", "id1200", "sf2863"]

    # FTS5 retrieval works on ID1200 operating systems archived folder
    id1200_row = await (await db_conn.execute("SELECT id FROM courses WHERE slug = 'id1200'")).fetchone()
    hits = await search_course_passages_fts5(db_conn, course_id=id1200_row["id"], query_text="TLB page tables")
    assert len(hits) >= 1
    assert "paging.md" in hits[0]["source_file"]

    # Mark one problem conquered & check idempotency
    await db_conn.execute(
        "UPDATE problems SET conquered = 1, fsrs_stability = 12.5, fsrs_last_reviewed_at = ? WHERE course_id = ?",
        (utcnow_iso(), id1200_row["id"]),
    )
    await db_conn.commit()
    count_before = int((await (await db_conn.execute("SELECT COUNT(*) FROM problems")).fetchone())[0])

    stats2 = await sync_courses_from_dir(db_conn, course_dir_override=tmp_path, auto_crop_pdfs=False)
    assert stats2["files_added"] == 0
    assert stats2["files_skipped"] == 3
    assert stats2["drills_seeded"] == 0
    assert int((await (await db_conn.execute("SELECT COUNT(*) FROM problems")).fetchone())[0]) == count_before

    # FSRS progress preserved
    st = await (await db_conn.execute("SELECT fsrs_stability FROM problems WHERE course_id = ? LIMIT 1", (id1200_row["id"],))).fetchone()
    assert float(st["fsrs_stability"]) == 12.5
