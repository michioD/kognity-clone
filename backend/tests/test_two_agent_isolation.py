from __future__ import annotations

import json
import pytest
from pydantic import ValidationError

from app.db import utcnow_iso
from app.schemas import BlindSolverInput
from app.services.agent1_grader import ReferenceNotReadyError, grade_with_agent1
from app.services.grading_orchestrator import submit_text_attempt
from app.services.llm_router import LLMCallResult


class SpyIsolationRouter:
    """Spy LLMRouter verifying Agent 2 isolation, neon/medium default, and high retry on SymPy fail."""

    def __init__(self, fail_first_sympy: bool = False):
        self.calls: list[dict] = []
        self.fail_first_sympy = fail_first_sympy
        self.solution_call_count = 0

    async def get_runtime_settings(self, _db):
        return {
            "solution_model": "gemini-4-neon",
            "solution_thinking_level": "medium",
            "escalate_on_sympy_fail": True,
            "socratic_hint_model": "gemini-4-hydrogen",
            "socratic_hint_thinking_level": "high",
            "grader_standard_model": "gemini-4-hydrogen",
            "grader_hard_model": "gemini-4-neon",
            "max_output_tokens": 16384,
        }

    async def generate(self, db, **kwargs) -> LLMCallResult:
        self.calls.append(kwargs)
        task = kwargs["task_type"]
        if task in ("agent2_solve", "agent2_retry_high"):
            self.solution_call_count += 1
            bad = self.fail_first_sympy and self.solution_call_count == 1
            payload = {
                "solution_markdown": "By Bellman expectation, $V(s)=4$.",
                "steps": [
                    {"index": 1, "title": "Write Bellman backup", "content_markdown": "$V(s) = r + \\gamma V(s')$"},
                    {"index": 2, "title": "Solve", "content_markdown": "$V(s) = 4$"},
                ],
                "final_answer": "4",
                "acceptable_equivalents": ["4.0"],
                "rubric": [{"id": "m1", "description": "Bellman setup", "weight": 1.0, "is_setup": True}],
                "sympy_code": "assert 2 + 2 == 5" if bad else "assert 2 + 2 == 4\nprint('VERIFIED: OK')",
            }
            return LLMCallResult(
                text=json.dumps(payload),
                parsed_json=payload,
                model="gemini-4-neon",
                tier="standard",
                thinking_level=kwargs.get("thinking_level") or "medium",
                input_tokens=500,
                cached_input_tokens=300,
                output_tokens=150,
                thinking_tokens=100,
                cost_usd=0.002,
                prefix_hash=kwargs["prefix_hash"],
                latency_ms=40,
            )
        if task == "agent1_grade":
            payload = {
                "verdict": "CONCEPTUAL_GAP",
                "score": 0.2,
                "is_correct": False,
                "rubric_breakdown": [{"milestone_id": "m1", "awarded": 0.2, "max_weight": 1.0, "note": "Dropped gamma"}],
                "error_location": "Line 1",
                "feedback_markdown": "Missing discount factor.",
                "socratic_hint": "How does gamma weight future rewards?",
                "failed_kc_ids": ["bellman-optimality"],
            }
            return LLMCallResult(
                text=json.dumps(payload),
                parsed_json=payload,
                model="gemini-4-hydrogen",
                tier="standard",
                thinking_level=kwargs.get("thinking_level") or "medium",
                input_tokens=600,
                cached_input_tokens=300,
                output_tokens=120,
                thinking_tokens=80,
                cost_usd=0.0004,
                prefix_hash=kwargs["prefix_hash"],
                latency_ms=30,
            )
        raise AssertionError(f"Unexpected task_type: {task}")


def test_blind_solver_input_forbids_user_fields():
    with pytest.raises(ValidationError):
        BlindSolverInput(
            problem_id=1,
            problem_markdown="Solve x.",
            user_answer="SECRET",  # type: ignore[call-arg]
        )


@pytest.mark.asyncio
async def test_agent1_blocked_until_agent2_ready(db_conn):
    now = utcnow_iso()
    await db_conn.execute(
        "INSERT INTO courses (slug, code, title, created_at, updated_at) VALUES ('el2805','EL2805','RL',?,?)",
        (now, now),
    )
    await db_conn.execute(
        """
        INSERT INTO problems (course_id, title, problem_markdown, ocr_status, difficulty_tier, source_hash, created_at, updated_at)
        VALUES (1, 'Bellman', 'Derive V(s).', 'not_needed', 'medium', 'h1', ?, ?)
        """,
        (now, now),
    )
    await db_conn.commit()
    prob = dict(await (await db_conn.execute("SELECT * FROM problems WHERE id = 1")).fetchone())

    with pytest.raises(ReferenceNotReadyError):
        await grade_with_agent1(db_conn, problem=prob, reference=None, user_submission_markdown="ans")

    await db_conn.execute(
        "INSERT INTO reference_solutions (problem_id, variant_id, status, created_at) VALUES (1, 0, 'PENDING', ?)",
        (now,),
    )
    await db_conn.commit()
    ref_pending = dict(await (await db_conn.execute("SELECT * FROM reference_solutions WHERE problem_id = 1")).fetchone())
    with pytest.raises(ReferenceNotReadyError):
        await grade_with_agent1(db_conn, problem=prob, reference=ref_pending, user_submission_markdown="ans")


@pytest.mark.asyncio
async def test_agent2_isolated_neon_medium_and_sympy_retry(db_conn):
    now = utcnow_iso()
    await db_conn.execute(
        "INSERT INTO courses (slug, code, title, notation_sheet, created_at, updated_at) VALUES ('el2805','EL2805','RL','gamma in (0,1)',?,?)",
        (now, now),
    )
    await db_conn.execute("INSERT INTO topics (course_id, slug, title) VALUES (1,'t1','T1')")
    await db_conn.execute("INSERT INTO subtopics (course_id, topic_id, slug, title) VALUES (1,1,'s1','1.1')")
    await db_conn.execute("INSERT INTO knowledge_components (course_id, slug, name) VALUES (1,'bellman-optimality','Bellman')")
    await db_conn.execute(
        """
        INSERT INTO problems (course_id, topic_id, subtopic_id, title, problem_markdown, ocr_status, difficulty_tier, source_hash, created_at, updated_at)
        VALUES (1, 1, 1, 'Bellman Proof', 'Derive Bellman contraction.', 'not_needed', 'medium', 'h2', ?, ?)
        """,
        (now, now),
    )
    await db_conn.execute("INSERT INTO problem_kcs (problem_id, kc_id, role) VALUES (1, 1, 'primary')")
    await db_conn.commit()

    spy = SpyIsolationRouter(fail_first_sympy=True)
    canary = "CANARY_STUDENT_WORK_777"
    att, ref = await submit_text_attempt(
        db_conn,
        problem_id=1,
        user_answer_text=f"My proof:\n{canary}\nV(s)=99",
        active_seconds=90,
        router=spy,  # type: ignore[arg-type]
    )

    # Call 0: Agent 2 medium (SymPy fails) -> Call 1: Agent 2 high (SymPy passes) -> Call 2: Agent 1
    assert len(spy.calls) == 3
    assert spy.calls[0]["slot"] == "solution"
    assert spy.calls[1]["slot"] == "solution"
    assert spy.calls[1]["thinking_level"] == "high"
    assert spy.calls[2]["task_type"] == "agent1_grade"

    # Zero leakage of canary into Agent 2
    for idx in (0, 1):
        assert canary not in (spy.calls[idx]["static_prefix"] + spy.calls[idx]["variable_prompt"])
    # Agent 1 sees both Agent 2 solution and canary
    assert canary in spy.calls[2]["variable_prompt"]
    assert "By Bellman expectation" in spy.calls[2]["variable_prompt"]

    assert ref["status"] == "READY"
    assert ref["model_used"] == "gemini-4-neon"
    assert ref["thinking_level"] == "high"
    assert bool(ref["escalated"]) is True
    assert bool(ref["sympy_verified"]) is True
    assert att["agent2_completed_at"] < att["agent1_started_at"]
