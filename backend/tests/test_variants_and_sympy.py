from __future__ import annotations

from datetime import datetime, timedelta, timezone
import pytest

from app.db import utcnow_iso
from app.services.sympy_worker import sympy_worker
from app.services.variants import MAX_VARIANTS_PER_PROBLEM, activate_or_generate_variant


def test_warm_sympy_worker_speed_security_and_timeout_recovery():
    sympy_worker.start()

    # Warm check should be very fast (<100ms, typically <10ms)
    res = sympy_worker.verify_script(
        "x = sp.Symbol('x')\nassert sp.simplify(sp.expand((x+1)**2) - (x**2+2*x+1)) == 0\nprint('VERIFIED: OK')"
    )
    assert res.passed is True
    assert res.latency_ms < 100.0
    assert sympy_worker.check_equivalence("(x+1)^2", "x**2 + 2*x + 1") is True

    # AST security check blocks unsafe imports
    sec = sympy_worker.verify_script("import os\nprint(os.listdir('.'))")
    assert sec.passed is False
    assert "Security violation" in sec.error

    # Hard timeout triggers worker restart & next valid script still passes!
    to = sympy_worker.verify_script("while True:\n    pass", timeout_seconds=0.4)
    assert to.passed is False
    assert to.timed_out is True

    after = sympy_worker.verify_script("assert 3 * 7 == 21\nprint('RECOVERED')")
    assert after.passed is True
    assert "RECOVERED" in after.stdout


@pytest.mark.asyncio
async def test_variant_triggers_lru_cap_and_setup_only_review(db_conn):
    now = datetime.now(timezone.utc)
    stale = (now - timedelta(days=20)).isoformat()
    await db_conn.execute("INSERT INTO courses (slug, code, title, created_at, updated_at) VALUES ('computer-hardware','COMP-ARCH','HW',?,?)", (stale, stale))
    await db_conn.execute("INSERT INTO topics (course_id, slug, title) VALUES (1,'t1','T1')")
    await db_conn.execute("INSERT INTO subtopics (course_id, topic_id, slug, title) VALUES (1,1,'isa-encoding','1.1')")
    await db_conn.execute("INSERT INTO knowledge_components (course_id, slug, name) VALUES (1,'rv32i','RV32I')")

    # Conquered 1-KC long problem (estimated_minutes=18) decayed below R < 0.75
    await db_conn.execute(
        """
        INSERT INTO problems (
            id, course_id, topic_id, subtopic_id, source_type, title, problem_markdown,
            difficulty_tier, estimated_minutes, review_mode, drill_family, conquered,
            earned_credit, fsrs_stability, fsrs_last_reviewed_at, source_hash, created_at, updated_at
        ) VALUES (
            1, 1, 1, 1, 'drill', 'Base ISA', 'Encode add x1, x2, x3',
            'easy', 18, 'setup_only', 'isa_rtype', 1,
            1.0, 2.0, ?, 'var_base_1', ?, ?
        )
        """,
        (stale, stale, stale),
    )
    await db_conn.execute("INSERT INTO problem_kcs (problem_id, kc_id) VALUES (1, 1)")
    await db_conn.commit()

    # Opening decayed problem auto-activates Variant #1 + setup_only review banner
    v1 = await activate_or_generate_variant(db_conn, problem_id=1)
    assert v1["variant_id"] == 1
    assert "Setup-Only Review" in (v1["banner"] or "")

    # Force Variants #2 and #3
    v2 = await activate_or_generate_variant(db_conn, problem_id=1, force_new=True)
    v3 = await activate_or_generate_variant(db_conn, problem_id=1, force_new=True)
    assert v2["variant_id"] == 2
    assert v3["variant_id"] == 3

    # Requesting another must cycle LRU instead of exceeding MAX_VARIANTS_PER_PROBLEM (3)
    v4 = await activate_or_generate_variant(db_conn, problem_id=1, force_new=True)
    assert v4["variant_id"] in (1, 2)
    cnt = int((await (await db_conn.execute("SELECT COUNT(*) FROM problem_variants WHERE problem_id = 1")).fetchone())[0])
    assert cnt == MAX_VARIANTS_PER_PROBLEM
