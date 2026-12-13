from __future__ import annotations

import json
import pytest
from sqlalchemy.ext.asyncio import AsyncSession

from app.models import Course, Exercise
from app.services.agent2_solver import solve_exercise_blind
from app.services.llm_router import LLMCallResult


class EscalationMockRouter:
    """First call (Hydrogen) returns failing SymPy code; escalated call (Neon) returns passing SymPy code."""

    def __init__(self):
        self.calls: list[dict] = []

    async def generate(self, db, **kwargs) -> LLMCallResult:
        self.calls.append(kwargs)
        if kwargs["slot"] == "fast":
            payload = {
                "solution_markdown": "Preliminary wrong derivation.",
                "final_answer": "99",
                "rubric": [{"id": "m1", "description": "Solve equation", "weight": 1.0}],
                "sympy_code": "import sympy as sp\nassert 2 + 2 == 5\nprint('VERIFIED: OK')",
                "concepts_tested": ["markov-chains"],
            }
            return LLMCallResult(
                text=json.dumps(payload),
                parsed_json=payload,
                model="gemini-4-hydrogen",
                tier="standard",
                thinking_level=kwargs["thinking_level"],
                input_tokens=400,
                cached_input_tokens=200,
                output_tokens=100,
                thinking_tokens=80,
                cost_usd=0.0003,
                prefix_hash=kwargs["prefix_hash"],
                latency_ms=25,
            )
        if kwargs["slot"] == "frontier":
            payload = {
                "solution_markdown": "Verified exact solution: $\\pi_0 = 2/3$.",
                "final_answer": "2/3",
                "rubric": [{"id": "m1", "description": "Solve balance equation", "weight": 1.0}],
                "sympy_code": "import sympy as sp\nassert sp.Rational(2, 3) + sp.Rational(1, 3) == 1\nprint('VERIFIED: OK')",
                "concepts_tested": ["markov-chains"],
            }
            return LLMCallResult(
                text=json.dumps(payload),
                parsed_json=payload,
                model="gemini-4-neon",
                tier="standard",
                thinking_level=kwargs["thinking_level"],
                input_tokens=450,
                cached_input_tokens=300,
                output_tokens=160,
                thinking_tokens=300,
                cost_usd=0.0045,
                prefix_hash=kwargs["prefix_hash"],
                latency_ms=80,
            )
        raise AssertionError(f"Unexpected slot: {kwargs['slot']}")


@pytest.mark.asyncio
async def test_hydrogen_sympy_fail_escalates_to_neon_and_caches_permanently(db_session: AsyncSession):
    course = Course(slug="sf2863", code="SF2863", title="Systems Engineering", notation_sheet="pi P = pi")
    db_session.add(course)
    await db_session.flush()
    ex = Exercise(
        course_id=course.id,
        title="2-State Balance Equation",
        problem_markdown="Find steady-state pi_0.",
        ocr_status="not_needed",
        difficulty_tier="10m",
        source_hash="esc_ex_1",
    )
    db_session.add(ex)
    await db_session.commit()

    mock = EscalationMockRouter()
    ref, trace = await solve_exercise_blind(db_session, ex, router=mock)  # type: ignore[arg-type]

    # Must have called Hydrogen (medium) -> SymPy fail -> Neon (high)
    assert len(mock.calls) == 2
    assert mock.calls[0]["slot"] == "fast"
    assert mock.calls[0]["thinking_level"] == "medium"
    assert mock.calls[1]["slot"] == "frontier"
    assert mock.calls[1]["thinking_level"] == "high"
    # Byte-identical static prefix hash across both calls for implicit caching
    assert mock.calls[0]["prefix_hash"] == mock.calls[1]["prefix_hash"]

    assert ref.status == "READY"
    assert ref.escalated is True
    assert ref.model_used == "gemini-4-neon"
    assert ref.thinking_level == "high"
    assert ref.sympy_verified is True
    assert ref.final_answer == "2/3"
    assert any(step["step"] == "agent2_escalate_frontier" for step in trace)

    # Permanent caching: second invocation must make ZERO LLM calls
    ref2, trace2 = await solve_exercise_blind(db_session, ex, router=mock)  # type: ignore[arg-type]
    assert len(mock.calls) == 2  # No additional LLM calls!
    assert ref2.id == ref.id
    assert trace2[0]["status"] == "cached"
    assert trace2[0]["cost_usd"] == 0.0
