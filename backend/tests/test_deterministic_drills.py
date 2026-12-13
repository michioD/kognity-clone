from __future__ import annotations

import json
import pytest

from app.models import Exercise, ReferenceSolution
from app.services.agent1_grader import try_deterministic_grade
from app.services.drill_generators import generate_drills
from app.services.sympy_verifier import run_sympy_verification


@pytest.mark.parametrize("course_slug", ["computer-hardware", "sf2863", "el2805"])
def test_deterministic_drills_and_exact_graders(course_slug: str):
    drills_5m = generate_drills(course_slug=course_slug, difficulty_tier="5m", count=4, seed=101)
    drills_10m = generate_drills(course_slug=course_slug, difficulty_tier="10m", count=2, seed=202)
    all_drills = drills_5m + drills_10m
    assert len(all_drills) >= 4

    for d in all_drills:
        # Every drill's SymPy verification script must pass
        ver = run_sympy_verification(d.sympy_code, timeout_seconds=5.0)
        assert ver.passed, f"Drill verification failed for {d.title}: {ver.error}"

        ex = Exercise(
            id=1,
            course_id=1,
            source_type="drill",
            title=d.title,
            problem_markdown=d.problem_markdown,
            difficulty_tier=d.difficulty_tier,
            deterministic_answer_json=json.dumps(d.deterministic_answer),
            source_hash=d.source_hash,
        )
        ref = ReferenceSolution(
            exercise_id=1,
            status="READY",
            final_answer=d.final_answer,
            acceptable_equivalents_json=json.dumps(d.acceptable_equivalents),
        )

        # Canonical answer must resolve deterministically at $0 cost as CORRECT
        ok = try_deterministic_grade(d.final_answer, ex, ref)
        assert ok.resolved is True
        assert ok.is_correct is True
        assert ok.score == 1.0

        # Clearly wrong answer must resolve deterministically as incorrect
        wrong_input = "0x00000000" if d.deterministic_answer.get("grader_type") == "bit_hex" else "-999999.123"
        if wrong_input == d.final_answer:
            wrong_input = "0xFFFFFFFF"
        bad = try_deterministic_grade(wrong_input, ex, ref)
        assert bad.resolved is True
        assert bad.is_correct is False
        assert bad.score == 0.0


def test_symbolic_equivalence_grader():
    ex = Exercise(
        id=2,
        course_id=1,
        source_type="manual_text",
        title="Symbolic check",
        problem_markdown="Simplify (x+1)^2",
        difficulty_tier="5m",
        deterministic_answer_json=json.dumps({"canonical": "x**2 + 2*x + 1", "sympy_expr": "x**2 + 2*x + 1"}),
        source_hash="sym_test",
    )
    ref = ReferenceSolution(exercise_id=2, status="READY", final_answer="x**2 + 2*x + 1")

    res = try_deterministic_grade("(x + 1)^2", ex, ref)
    assert res.resolved is True
    assert res.is_correct is True
    assert res.method == "sympy_equivalence"
