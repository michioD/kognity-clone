from __future__ import annotations

import json
import pytest

from app.db import utcnow_iso
from app.services.grading_orchestrator import submit_text_attempt
from app.services.mastery import (
    apply_problem_review_and_fire,
    compute_subtopic_mastery,
    earned_credit_from_attempts,
)


def test_earned_credit_3_attempt_decay_and_tier_ceilings():
    assert earned_credit_from_attempts(1) == 1.00
    assert earned_credit_from_attempts(2) == 1.00
    assert earned_credit_from_attempts(3) == 0.75
    assert earned_credit_from_attempts(5) == 0.75
    assert earned_credit_from_attempts(6) == 0.50
    assert earned_credit_from_attempts(8) == 0.50
    assert earned_credit_from_attempts(9) == 0.25
    assert earned_credit_from_attempts(1, solution_revealed=True) == 0.25

    now_iso = utcnow_iso()
    # Subtopic has 1 easy, 1 medium, 1 hard (weights 1, 2, 4 -> sum 7)
    base_probs = [
        {"difficulty_tier": "easy", "conquered": 1, "earned_credit": 1.0, "fsrs_stability": 10.0, "fsrs_last_reviewed_at": now_iso},
        {"difficulty_tier": "medium", "conquered": 0, "earned_credit": 0.0, "fsrs_stability": 1.0, "fsrs_last_reviewed_at": None},
        {"difficulty_tier": "hard", "conquered": 0, "earned_credit": 0.0, "fsrs_stability": 1.0, "fsrs_last_reviewed_at": None},
    ]
    # Even if we had many easy problems, Easy-only solved caps at 40%
    many_easy = [
        {"difficulty_tier": "easy", "conquered": 1, "earned_credit": 1.0, "fsrs_stability": 10.0, "fsrs_last_reviewed_at": now_iso}
        for _ in range(10)
    ] + [base_probs[1]]
    assert compute_subtopic_mastery(many_easy)["mastery_pct"] <= 40.0

    # Easy + Medium solved (no Hard) caps at 75%
    easy_med = [
        {"difficulty_tier": "easy", "conquered": 1, "earned_credit": 1.0, "fsrs_stability": 10.0, "fsrs_last_reviewed_at": now_iso},
        {"difficulty_tier": "medium", "conquered": 1, "earned_credit": 1.0, "fsrs_stability": 10.0, "fsrs_last_reviewed_at": now_iso},
        {"difficulty_tier": "medium", "conquered": 1, "earned_credit": 1.0, "fsrs_stability": 10.0, "fsrs_last_reviewed_at": now_iso},
        {"difficulty_tier": "hard", "conquered": 0, "earned_credit": 0.0, "fsrs_stability": 1.0, "fsrs_last_reviewed_at": None},
    ]
    # raw = (1+2+2)/(1+2+2+4) = 55.56% (<=75%); with small hard weight ratio, check ceiling:
    easy_med_heavy = [
        {"difficulty_tier": "medium", "conquered": 1, "earned_credit": 1.0, "fsrs_stability": 10.0, "fsrs_last_reviewed_at": now_iso}
        for _ in range(10)
    ] + [{"difficulty_tier": "hard", "conquered": 0, "earned_credit": 0.0, "fsrs_stability": 1.0, "fsrs_last_reviewed_at": None}]
    assert compute_subtopic_mastery(easy_med_heavy)["mastery_pct"] == 75.0

    # Hard conquered unlocks 76%–100%
    all_solved = [
        {"difficulty_tier": "easy", "conquered": 1, "earned_credit": 1.0, "fsrs_stability": 10.0, "fsrs_last_reviewed_at": now_iso},
        {"difficulty_tier": "medium", "conquered": 1, "earned_credit": 1.0, "fsrs_stability": 10.0, "fsrs_last_reviewed_at": now_iso},
        {"difficulty_tier": "hard", "conquered": 1, "earned_credit": 1.0, "fsrs_stability": 10.0, "fsrs_last_reviewed_at": now_iso},
    ]
    assert compute_subtopic_mastery(all_solved)["mastery_pct"] == 100.0


@pytest.mark.asyncio
async def test_fire_propagation_from_hard_to_easy_sharing_kc(db_conn):
    now = utcnow_iso()
    await db_conn.execute("INSERT INTO courses (slug, code, title, created_at, updated_at) VALUES ('sf2863','SF2863','SE',?,?)", (now, now))
    await db_conn.execute("INSERT INTO topics (course_id, slug, title) VALUES (1,'t1','T1')")
    await db_conn.execute("INSERT INTO subtopics (course_id, topic_id, slug, title) VALUES (1,1,'s1','1.1')")
    await db_conn.execute("INSERT INTO knowledge_components (course_id, slug, name) VALUES (1,'mm1','MM1')")

    for pid, tier in ((1, "easy"), (2, "hard")):
        await db_conn.execute(
            """
            INSERT INTO problems (id, course_id, topic_id, subtopic_id, title, problem_markdown, difficulty_tier, source_hash, created_at, updated_at)
            VALUES (?, 1, 1, 1, ?, 'Solve', ?, ?, ?, ?)
            """,
            (pid, f"Prob {pid}", tier, f"h_{pid}", now, now),
        )
        await db_conn.execute("INSERT INTO problem_kcs (problem_id, kc_id, role) VALUES (?, 1, 'primary')", (pid,))
    await db_conn.commit()

    res = await apply_problem_review_and_fire(db_conn, problem_id=2, is_correct=True, score=1.0, active_seconds=600)
    await db_conn.commit()
    assert 1 in res["fire_propagated_ids"]
    p1 = await (await db_conn.execute("SELECT conquered, fsrs_stability FROM problems WHERE id = 1")).fetchone()
    assert bool(p1["conquered"]) is True
    assert float(p1["fsrs_stability"]) > 1.0


@pytest.mark.asyncio
async def test_patch_override_25min_stopwatch_on_1kc_easy_keeps_easy_and_sets_setup_only(db_conn):
    """
    Patch Override Verification:
    Logging a 25-minute (1500s) stopwatch solve on a 1-KC `easy` problem must:
    - Update `estimated_minutes` upward via EMA (`0.6*25 + 0.4*5 = 17`)
    - Keep `difficulty_tier == "easy"` (NEVER promoted by clock time!)
    - Preserve the 40% subtopic mastery ceiling (easy-only solved)
    - Flag `review_mode == "setup_only"` (|KC| <= 1 and estimated_minutes >= 15)
    """
    now = utcnow_iso()
    await db_conn.execute("INSERT INTO courses (slug, code, title, created_at, updated_at) VALUES ('sf2863','SF2863','SE',?,?)", (now, now))
    await db_conn.execute("INSERT INTO topics (course_id, slug, title) VALUES (1,'t1','T1')")
    await db_conn.execute("INSERT INTO subtopics (course_id, topic_id, slug, title) VALUES (1,1,'s1','1.1')")
    await db_conn.execute("INSERT INTO knowledge_components (course_id, slug, name) VALUES (1,'dtmc','DTMC')")

    # 1 easy drill (5m initially) and 1 unsolved medium problem in the same subtopic
    await db_conn.execute(
        """
        INSERT INTO problems (
            id, course_id, topic_id, subtopic_id, source_type, title, problem_markdown,
            ocr_status, difficulty_tier, estimated_minutes, review_mode, difficulty_score,
            deterministic_answer_json, source_hash, created_at, updated_at
        ) VALUES (
            1, 1, 1, 1, 'drill', 'Long Arithmetic 1-KC Easy', 'Compute pi_0.',
            'not_needed', 'easy', 5, 'full', 24.0,
            ?, 'patch_easy_1', ?, ?
        )
        """,
        (json.dumps({"grader_type": "numeric", "canonical": "0.5000", "numeric_value": 0.5, "tolerance": 0.01}), now, now),
    )
    await db_conn.execute("INSERT INTO problem_kcs (problem_id, kc_id, role) VALUES (1, 1, 'primary')")
    await db_conn.execute(
        """
        INSERT INTO reference_solutions (
            problem_id, variant_id, status, model_used, thinking_level, solution_markdown,
            steps_json, final_answer, rubric_json, sympy_verified, completed_at, created_at
        ) VALUES (1, 0, 'READY', 'deterministic-generator', 'none', 'pi0 = 0.5', '[]', '0.5000', '[{"id":"m1","weight":1.0,"is_setup":true}]', 1, ?, ?)
        """,
        (now, now),
    )
    await db_conn.execute(
        """
        INSERT INTO problems (
            id, course_id, topic_id, subtopic_id, source_type, title, problem_markdown,
            ocr_status, difficulty_tier, estimated_minutes, source_hash, created_at, updated_at
        ) VALUES (2, 1, 1, 1, 'drill', 'Medium Unsolved', 'Harder.', 'not_needed', 'medium', 10, 'patch_med_2', ?, ?)
        """,
        (now, now),
    )
    await db_conn.commit()

    # Submit exact answer with 25-minute (1500s) active stopwatch
    att, _ = await submit_text_attempt(
        db_conn,
        problem_id=1,
        user_answer_text="0.5000",
        active_seconds=1500,
    )
    assert bool(att["is_correct"]) is True

    prob = await (await db_conn.execute("SELECT * FROM problems WHERE id = 1")).fetchone()
    # EMA: round(0.6 * 25 + 0.4 * 5) = 17 >= 15
    assert int(prob["estimated_minutes"]) == 17
    assert prob["difficulty_tier"] == "easy"
    assert prob["review_mode"] == "setup_only"

    # Subtopic mastery must still respect the 40% easy-only ceiling
    rollup = await (
        await db_conn.execute("SELECT mastery_pct FROM mastery_rollups WHERE entity_type='subtopic' AND entity_id=1")
    ).fetchone()
    assert float(rollup["mastery_pct"]) <= 40.0
