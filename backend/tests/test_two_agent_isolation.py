from __future__ import annotations

import json
import pytest
from pydantic import ValidationError
from sqlalchemy.ext.asyncio import AsyncSession

from app.models import Course, Exercise, ReferenceSolution, Topic
from app.schemas import BlindSolverInput
from app.services.agent1_grader import ReferenceNotReadyError, grade_with_agent1
from app.services.grading_orchestrator import submit_text_attempt
from app.services.llm_router import LLMCallResult


class SpyRouter:
    """Records every prompt sent to Agent 2 and Agent 1 to verify strict firewall isolation."""

    def __init__(self):
        self.calls: list[dict] = []

    async def generate(self, db, **kwargs) -> LLMCallResult:
        self.calls.append(kwargs)
        task = kwargs["task_type"]
        if task == "agent2_solve":
            payload = {
                "solution_markdown": "By Bellman expectation, $V(s)=4$.",
                "final_answer": "4",
                "acceptable_equivalents": ["4.0"],
                "rubric": [{"id": "m1", "description": "Correct Bellman equation", "weight": 1.0}],
                "sympy_code": "assert 2 + 2 == 4\nprint('VERIFIED: OK')",
                "concepts_tested": ["mdps"],
            }
            return LLMCallResult(
                text=json.dumps(payload),
                parsed_json=payload,
                model="gemini-4-hydrogen",
                tier="standard",
                thinking_level=kwargs["thinking_level"],
                input_tokens=500,
                cached_input_tokens=300,
                output_tokens=150,
                thinking_tokens=100,
                cost_usd=0.0004,
                prefix_hash=kwargs["prefix_hash"],
                latency_ms=42,
            )
        if task == "agent1_grade":
            payload = {
                "verdict": "CONCEPTUAL_GAP",
                "score": 0.2,
                "is_correct": False,
                "rubric_breakdown": [{"milestone_id": "m1", "awarded": 0.2, "max_weight": 1.0, "note": "Wrong discount"}],
                "error_location": "Line 2",
                "feedback_markdown": "You dropped the discount factor.",
                "socratic_hint": "How does gamma scale future rewards?",
                "weak_concepts": ["mdps"],
            }
            return LLMCallResult(
                text=json.dumps(payload),
                parsed_json=payload,
                model="gemini-4-hydrogen",
                tier="standard",
                thinking_level=kwargs["thinking_level"],
                input_tokens=700,
                cached_input_tokens=300,
                output_tokens=120,
                thinking_tokens=80,
                cost_usd=0.0005,
                prefix_hash=kwargs["prefix_hash"],
                latency_ms=35,
            )
        raise AssertionError(f"Unexpected task_type: {task}")


def test_blind_solver_input_forbids_user_fields():
    """Pydantic BlindSolverInput must structurally reject any extra user-related fields."""
    with pytest.raises(ValidationError):
        BlindSolverInput(
            exercise_id=1,
            problem_markdown="Compute V(s).",
            user_answer="SECRET_STUDENT_GUESS",  # type: ignore[call-arg]
        )

    with pytest.raises(ValidationError):
        BlindSolverInput(
            exercise_id=1,
            problem_markdown="Compute V(s).",
            uploaded_photo="/tmp/photo.png",  # type: ignore[call-arg]
        )


@pytest.mark.asyncio
async def test_agent1_blocked_until_agent2_ready(db_session: AsyncSession):
    course = Course(slug="el2805", code="EL2805", title="RL")
    db_session.add(course)
    await db_session.flush()
    ex = Exercise(
        course_id=course.id,
        title="Bellman derivation",
        problem_markdown="Derive V(s).",
        ocr_status="not_needed",
        difficulty_tier="10m",
        source_hash="iso_ex_1",
    )
    db_session.add(ex)
    await db_session.commit()

    # None reference -> blocked
    with pytest.raises(ReferenceNotReadyError):
        await grade_with_agent1(db_session, exercise=ex, reference=None, user_submission_markdown="My answer")

    # PENDING reference -> blocked
    pending_ref = ReferenceSolution(exercise_id=ex.id, status="PENDING")
    db_session.add(pending_ref)
    await db_session.commit()
    with pytest.raises(ReferenceNotReadyError):
        await grade_with_agent1(db_session, exercise=ex, reference=pending_ref, user_submission_markdown="My answer")


@pytest.mark.asyncio
async def test_agent2_excludes_user_work_and_completes_before_agent1(db_session: AsyncSession):
    course = Course(slug="el2805", code="EL2805", title="RL", notation_sheet="Standard MDP notation.")
    db_session.add(course)
    await db_session.flush()
    topic = Topic(course_id=course.id, slug="mdps", title="MDPs")
    db_session.add(topic)
    await db_session.flush()
    ex = Exercise(
        course_id=course.id,
        topic_id=topic.id,
        title="Explain Bellman Backup",
        problem_markdown="Explain why the Bellman operator is a contraction and compute V(s).",
        ocr_status="not_needed",
        difficulty_tier="10m",
        source_hash="iso_ex_2",
    )
    db_session.add(ex)
    await db_session.commit()

    spy = SpyRouter()
    secret_canary = "CANARY_STUDENT_SUBMISSION_XYZ_999"
    attempt, ref = await submit_text_attempt(
        db_session,
        exercise_id=ex.id,
        user_answer_text=f"Here is my multi-line derivation:\n{secret_canary}\nSo V(s) = 999.",
        active_seconds=120,
        router=spy,  # type: ignore[arg-type]
    )

    assert ref.status == "READY"
    assert len(spy.calls) == 2
    assert spy.calls[0]["task_type"] == "agent2_solve"
    assert spy.calls[1]["task_type"] == "agent1_grade"

    # Hard information firewall: Agent 2 must NEVER see the student's canary string
    agent2_full = spy.calls[0]["static_prefix"] + "\n" + spy.calls[0]["variable_prompt"]
    assert secret_canary not in agent2_full

    # Agent 1 receives BOTH Agent 2's reference solution AND the student's work
    agent1_prompt = spy.calls[1]["variable_prompt"]
    assert secret_canary in agent1_prompt
    assert "By Bellman expectation" in agent1_prompt

    # Hard dependency timestamp order
    assert attempt.agent2_completed_at is not None
    assert attempt.agent1_started_at is not None
    assert attempt.agent2_completed_at < attempt.agent1_started_at
