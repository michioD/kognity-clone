from __future__ import annotations

import json
import pytest

from app.db import utcnow_iso
from app.services.socratic_hints import (
    HintGateLockedError,
    reveal_next_discrete_step,
    stream_socratic_hint,
)


class MockHintRouter:
    def __init__(self):
        self.calls: list[dict] = []

    async def stream_generate(self, db, **kwargs):
        self.calls.append(kwargs)
        yield {"event": "delta", "text": "Think about how "}
        yield {"event": "delta", "text": "gamma scales future rewards."}
        yield {
            "event": "done",
            "full_text": "Think about how gamma scales future rewards.",
            "model": "gemini-4-hydrogen",
            "thinking_level": "high",
            "cost_usd": 0.0002,
            "latency_ms": 25,
        }


@pytest.mark.asyncio
async def test_3_attempt_socratic_hint_gate_and_step_reveal(db_conn):
    now = utcnow_iso()
    await db_conn.execute(
        "INSERT INTO courses (slug, code, title, notation_sheet, created_at, updated_at) VALUES ('el2805','EL2805','RL','gamma',?,?)",
        (now, now),
    )
    await db_conn.execute(
        """
        INSERT INTO problems (course_id, title, problem_markdown, ocr_status, difficulty_tier, failed_attempts_current, source_hash, created_at, updated_at)
        VALUES (1, 'Return G_0', 'Compute G_0.', 'not_needed', 'easy', 2, 'sh1', ?, ?)
        """,
        (now, now),
    )
    steps = [
        {"index": 1, "title": "Expand G_0", "content_markdown": "Write $G_0 = R_1 + \\gamma R_2$."},
        {"index": 2, "title": "Evaluate", "content_markdown": "Substitute numbers to finish."},
    ]
    await db_conn.execute(
        """
        INSERT INTO reference_solutions (problem_id, variant_id, status, model_used, thinking_level, solution_markdown, steps_json, final_answer, created_at)
        VALUES (1, 0, 'READY', 'gemini-4-neon', 'medium', 'Full solution = 42', ?, '42', ?)
        """,
        (json.dumps(steps), now),
    )
    await db_conn.commit()

    router = MockHintRouter()

    # Attempts 0..2: Hint gate must be LOCKED
    with pytest.raises(HintGateLockedError):
        async for _ in stream_socratic_hint(db_conn, problem_id=1, router=router):  # type: ignore[arg-type]
            pass
    with pytest.raises(HintGateLockedError):
        await reveal_next_discrete_step(db_conn, problem_id=1)

    # Attempt #3 failure unlocks Tier 1
    await db_conn.execute("UPDATE problems SET failed_attempts_current = 3 WHERE id = 1")
    await db_conn.commit()

    events = []
    async for evt in stream_socratic_hint(db_conn, problem_id=1, router=router):  # type: ignore[arg-type]
        events.append(evt)

    assert len(router.calls) == 1
    assert router.calls[0]["slot"] == "socratic_hint"
    assert router.calls[0]["thinking_level"] == "high"
    assert any(e["event"] == "done" for e in events)
    done_evt = next(e for e in events if e["event"] == "done")
    assert "42" not in done_evt["full_text"]  # Never leaks canonical final answer

    # Tier 1 was consumed by hint; Tier 2 unlocks at attempt #6 for single-step reveal
    with pytest.raises(HintGateLockedError):
        await reveal_next_discrete_step(db_conn, problem_id=1)

    await db_conn.execute("UPDATE problems SET failed_attempts_current = 6 WHERE id = 1")
    await db_conn.commit()

    step_res = await reveal_next_discrete_step(db_conn, problem_id=1)
    assert step_res["steps_revealed_current"] == 1
    assert step_res["step"]["title"] == "Expand G_0"
    assert "42" not in step_res["step"]["content_markdown"]
