from __future__ import annotations

import json
import math
import re
from dataclasses import dataclass
from pathlib import Path
from typing import Any

import sympy as sp
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from app.config import settings
from app.models import Course, Exercise, ReferenceSolution
from app.services.llm_router import LLMRouter, build_cached_prefix, llm_router


class ReferenceNotReadyError(RuntimeError):
    """Raised when Agent 1 is invoked before Agent 2's reference solution is READY."""


@dataclass
class DeterministicGradeOutcome:
    resolved: bool
    is_correct: bool = False
    score: float = 0.0
    verdict: str = "CONCEPTUAL_GAP"
    feedback_markdown: str = ""
    method: str = ""


def _normalize_text(s: str) -> str:
    t = (s or "").strip().lower()
    t = t.replace("$", "").replace("`", "")
    t = re.sub(r"\s+", " ", t)
    return t


def _parse_int_bit_or_hex(s: str) -> int | None:
    clean = re.sub(r"[\s_`,$]+", "", (s or "").strip()).lower()
    if not clean:
        return None
    if clean.startswith("0x"):
        try:
            return int(clean, 16)
        except ValueError:
            return None
    if clean.startswith("0b"):
        try:
            return int(clean, 2)
        except ValueError:
            return None
    if re.fullmatch(r"[01]{8,64}", clean):
        return int(clean, 2)
    if re.fullmatch(r"[0-9a-f]{2,16}", clean) and any(c in "abcdef" for c in clean):
        return int(clean, 16)
    return None


def _parse_float(s: str) -> float | None:
    clean = re.sub(r"[\s,$`]+", "", (s or "").strip())
    if not clean:
        return None
    # Handle simple fraction like 3/7
    if re.fullmatch(r"-?\d+(?:\.\d+)?/-?\d+(?:\.\d+)?", clean):
        num, den = clean.split("/", 1)
        d = float(den)
        return float(num) / d if d != 0 else None
    try:
        val = float(clean)
        return val if math.isfinite(val) else None
    except ValueError:
        return None


def _sympy_equivalent(user_str: str, ref_str: str) -> bool:
    try:
        u = sp.sympify(user_str.replace("^", "**").replace("$", "").strip())
        r = sp.sympify(ref_str.replace("^", "**").replace("$", "").strip())
        diff = sp.simplify(u - r)
        if diff == 0:
            return True
        # Numeric check fallback if both are constant expressions
        if not diff.free_symbols:
            val = complex(diff.evalf())
            return abs(val) < 1e-6
    except Exception:
        return False
    return False


def try_deterministic_grade(
    user_answer: str,
    exercise: Exercise,
    reference: ReferenceSolution,
) -> DeterministicGradeOutcome:
    """
    Zero-cost deterministic grader:
    1. Normalized string match
    2. Bit-string / hex integer equality
    3. Numeric tolerance (±1%)
    4. SymPy symbolic equivalence: sympy.simplify(user_expr - ref_expr) == 0
    """
    user_raw = (user_answer or "").strip()
    if not user_raw:
        return DeterministicGradeOutcome(resolved=False)

    det_meta: dict[str, Any] = {}
    if exercise.deterministic_answer_json:
        try:
            det_meta = json.loads(exercise.deterministic_answer_json)
        except Exception:
            det_meta = {}

    canonical = (det_meta.get("canonical") or reference.final_answer or "").strip()
    equivalents: list[str] = list(det_meta.get("equivalents") or [])
    try:
        equivalents.extend(json.loads(reference.acceptable_equivalents_json or "[]"))
    except Exception:
        pass
    all_targets = [t for t in [canonical, *equivalents] if t]

    # Only short single-answer submissions should be auto-resolved as incorrect by deterministic drill grader;
    # long multi-line derivations should still be checked for exact match, and if non-matching, handed to Agent 1
    # unless the exercise is a pure deterministic drill.
    is_short = len(user_raw) <= 120 and "\n" not in user_raw
    is_pure_drill = bool(det_meta) and exercise.source_type == "drill"

    # 1. Exact normalized string match
    u_norm = _normalize_text(user_raw)
    for target in all_targets:
        if u_norm == _normalize_text(target):
            return DeterministicGradeOutcome(
                resolved=True,
                is_correct=True,
                score=1.0,
                verdict="CORRECT",
                feedback_markdown=f"Exact match with verified answer **`{canonical}`** ($0.00 deterministic check).",
                method="exact_string",
            )

    # 2. Bit-string / hex equality
    if det_meta.get("grader_type") == "bit_hex" or (canonical.lower().startswith(("0x", "0b")) and is_short):
        target_int = det_meta.get("int_value")
        if target_int is None:
            target_int = _parse_int_bit_or_hex(canonical)
        user_int = _parse_int_bit_or_hex(user_raw)
        if target_int is not None and user_int is not None:
            if user_int == target_int:
                return DeterministicGradeOutcome(
                    resolved=True,
                    is_correct=True,
                    score=1.0,
                    verdict="CORRECT",
                    feedback_markdown=f"Bit/hex value matches **`{canonical}`** exactly ($0.00 deterministic check).",
                    method="bit_hex",
                )
            if is_pure_drill:
                return DeterministicGradeOutcome(
                    resolved=True,
                    is_correct=False,
                    score=0.0,
                    verdict="EXECUTION_SLIP",
                    feedback_markdown=(
                        f"Submitted value `{user_raw}` (`0x{user_int:X}`) does not match expected **`{canonical}`** "
                        f"(`0x{target_int:X}`). Inspect bit-field boundaries and sign extension."
                    ),
                    method="bit_hex",
                )

    # 3. Numeric tolerance (±1%)
    target_num = det_meta.get("numeric_value")
    if target_num is None and canonical:
        target_num = _parse_float(canonical)
    user_num = _parse_float(user_raw) if is_short else None
    if target_num is not None and user_num is not None:
        tol = float(det_meta.get("tolerance", 0.01))
        rel_ok = abs(user_num - float(target_num)) <= max(1e-4, abs(float(target_num)) * tol)
        if rel_ok:
            return DeterministicGradeOutcome(
                resolved=True,
                is_correct=True,
                score=1.0,
                verdict="CORRECT",
                feedback_markdown=(
                    f"Numeric answer `{user_raw}` is within ±{int(tol * 100)}% tolerance of verified value "
                    f"**`{canonical}`** ($0.00 deterministic check)."
                ),
                method="numeric_tolerance",
            )
        if is_pure_drill:
            return DeterministicGradeOutcome(
                resolved=True,
                is_correct=False,
                score=0.0,
                verdict="EXECUTION_SLIP",
                feedback_markdown=(
                    f"Numeric answer `{user_raw}` differs from verified value **`{canonical}`** "
                    f"(outside ±{int(tol * 100)}% tolerance). Review the step-by-step reference solution."
                ),
                method="numeric_tolerance",
            )

    # 4. SymPy symbolic equivalence
    sympy_target = det_meta.get("sympy_expr") or canonical
    if is_short and sympy_target and _sympy_equivalent(user_raw, sympy_target):
        return DeterministicGradeOutcome(
            resolved=True,
            is_correct=True,
            score=1.0,
            verdict="CORRECT",
            feedback_markdown=(
                f"Symbolically equivalent to **`{canonical}`** via `sympy.simplify(user - ref) == 0` "
                "($0.00 deterministic check)."
            ),
            method="sympy_equivalence",
        )

    # Pure deterministic exact-string drill mismatch (e.g., marginal allocation item choice)
    if is_pure_drill and det_meta.get("grader_type") == "exact_string":
        return DeterministicGradeOutcome(
            resolved=True,
            is_correct=False,
            score=0.0,
            verdict="CONCEPTUAL_GAP",
            feedback_markdown=f"Submitted `{user_raw}`, expected **`{canonical}`**. Check the marginal ratio calculation.",
            method="exact_string",
        )

    return DeterministicGradeOutcome(resolved=False)


def _load_skill_text(filename: str) -> str:
    path = settings.resolved_skills_dir / filename
    if path.exists():
        return path.read_text(encoding="utf-8")
    return ""


async def transcribe_handwritten_image(
    db: AsyncSession,
    *,
    course: Course | None,
    exercise: Exercise,
    image_path: Path,
    router: LLMRouter = llm_router,
) -> tuple[dict[str, Any], dict[str, Any]]:
    """Step A of Photo/Diagram Grading: transcribe uploaded image with FAST_REASONER_MODEL (thinking_level='low')."""
    skill_md = _load_skill_text("diagram-transcriber.md")
    notation = ((course.notation_sheet if course else "") + "\n" + (exercise.chapter_notation or "")).strip()
    prefix, prefix_hash = build_cached_prefix(
        skill_markdown=skill_md,
        course_notation=notation,
        retrieved_passages=[],
    )
    variable_prompt = (
        f"Exercise Context (for notation alignment only, DO NOT solve or correct student mistakes):\n"
        f"{(exercise.problem_markdown or exercise.raw_extracted_text or exercise.title)[:1500]}\n\n"
        "Transcribe the attached handwritten derivation or diagram faithfully into JSON."
    )
    res = await router.generate(
        db,
        task_type="diagram_transcribe",
        slot="fast",
        thinking_level="low",
        static_prefix=prefix,
        prefix_hash=prefix_hash,
        variable_prompt=variable_prompt,
        image_paths=[image_path],
        response_mime_type="application/json",
        max_output_tokens=4096,
        course_id=exercise.course_id,
        exercise_id=exercise.id,
    )
    parsed = res.parsed_json or {}
    if not parsed.get("transcribed_markdown"):
        parsed["transcribed_markdown"] = res.text or ""
    trace_entry = {
        "step": "step_a_diagram_transcribe",
        "status": "completed",
        "model": res.model,
        "thinking_level": res.thinking_level,
        "input_tokens": res.input_tokens,
        "cached_input_tokens": res.cached_input_tokens,
        "output_tokens": res.output_tokens,
        "cost_usd": res.cost_usd,
    }
    return parsed, trace_entry


async def grade_with_agent1(
    db: AsyncSession,
    *,
    exercise: Exercise,
    reference: ReferenceSolution | None,
    user_submission_markdown: str,
    uploaded_image_path: Path | None = None,
    attempt_id: int | None = None,
    router: LLMRouter = llm_router,
) -> tuple[dict[str, Any], dict[str, Any]]:
    """
    Agent 1 — Anti-Sycophancy Rubric Grader.
    HARD DEPENDENCY GATE: Strictly blocked unless reference.status == 'READY'.
    """
    if reference is None or reference.status != "READY":
        raise ReferenceNotReadyError(
            f"Agent 1 is strictly blocked: ReferenceSolution for exercise {exercise.id} is not READY."
        )

    course = (await db.execute(select(Course).where(Course.id == exercise.course_id))).scalar_one_or_none()
    skill_md = _load_skill_text("agent1-grader.md")
    notation = ((course.notation_sheet if course else "") + "\n" + (exercise.chapter_notation or "")).strip()

    static_prefix, prefix_hash = build_cached_prefix(
        skill_markdown=skill_md,
        course_notation=notation,
        retrieved_passages=[],
    )

    variable_prompt = (
        f"=== PROBLEM STATEMENT ===\n"
        f"{exercise.problem_markdown or exercise.raw_extracted_text}\n\n"
        f"=== AGENT 2 VERIFIED REFERENCE SOLUTION (SymPy Verified: {reference.sympy_verified}) ===\n"
        f"{reference.solution_markdown}\n\n"
        f"Canonical Final Answer: {reference.final_answer}\n"
        f"Rubric JSON: {reference.rubric_json}\n\n"
        f"=== STUDENT SUBMISSION ===\n"
        f"{user_submission_markdown}\n\n"
        "Grade strictly against Agent 2's reference solution and rubric. Return ONLY valid JSON."
    )

    # Route 5m/10m -> FAST_REASONER_MODEL (medium); 20+m -> FRONTIER_REASONER_MODEL (medium)
    slot = "frontier" if exercise.difficulty_tier == "20+m" else "fast"
    image_paths = [uploaded_image_path] if uploaded_image_path and uploaded_image_path.exists() else []

    res = await router.generate(
        db,
        task_type="agent1_grade",
        slot=slot,
        thinking_level="medium",
        static_prefix=static_prefix,
        prefix_hash=prefix_hash,
        variable_prompt=variable_prompt,
        image_paths=image_paths,
        response_mime_type="application/json",
        max_output_tokens=6144,
        course_id=exercise.course_id,
        exercise_id=exercise.id,
        attempt_id=attempt_id,
    )

    data = res.parsed_json or {}
    verdict = str(data.get("verdict") or "CONCEPTUAL_GAP").upper()
    if verdict not in ("CORRECT", "VALID_ALTERNATIVE", "EXECUTION_SLIP", "CONCEPTUAL_GAP"):
        verdict = "CORRECT" if float(data.get("score", 0.0)) >= 0.85 else "CONCEPTUAL_GAP"

    score = max(0.0, min(1.0, float(data.get("score", 1.0 if verdict in ("CORRECT", "VALID_ALTERNATIVE") else 0.0))))
    is_correct = bool(data.get("is_correct", verdict in ("CORRECT", "VALID_ALTERNATIVE") or score >= 0.85))
    if verdict == "VALID_ALTERNATIVE":
        score = 1.0
        is_correct = True

    normalized = {
        "verdict": verdict,
        "score": round(score, 4),
        "is_correct": is_correct,
        "rubric_breakdown": data.get("rubric_breakdown") or [],
        "error_location": data.get("error_location"),
        "feedback_markdown": str(data.get("feedback_markdown") or res.text or ""),
        "socratic_hint": data.get("socratic_hint"),
        "weak_concepts": data.get("weak_concepts") or [],
        "grader_model": res.model,
        "cost_usd": res.cost_usd,
    }
    trace_entry = {
        "step": "agent1_grade",
        "status": "completed",
        "model": res.model,
        "thinking_level": res.thinking_level,
        "verdict": verdict,
        "score": normalized["score"],
        "input_tokens": res.input_tokens,
        "cached_input_tokens": res.cached_input_tokens,
        "output_tokens": res.output_tokens,
        "cost_usd": res.cost_usd,
    }
    return normalized, trace_entry
