from __future__ import annotations

import json
import math
import re
from dataclasses import dataclass
from pathlib import Path
from typing import Any

import aiosqlite

from app.config import settings
from app.services.llm_router import LLMRouter, build_cached_prefix, llm_router
from app.services.sympy_worker import sympy_worker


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
    return re.sub(r"\s+", " ", t)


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
    if re.fullmatch(r"-?\d+(?:\.\d+)?/-?\d+(?:\.\d+)?", clean):
        num, den = clean.split("/", 1)
        d = float(den)
        return float(num) / d if d != 0 else None
    try:
        val = float(clean)
        return val if math.isfinite(val) else None
    except ValueError:
        return None


def try_deterministic_grade(
    user_answer: str,
    *,
    problem: dict[str, Any],
    reference: dict[str, Any],
    deterministic_answer_json: str | None = None,
    review_mode: str = "full",
) -> DeterministicGradeOutcome:
    """
    Zero-cost (<10ms) deterministic grader using warm SymPy worker + numeric/bit/string checks.
    Note: In `setup_only` review mode, multi-line equation setups are routed to Agent 1 unless exact match.
    """
    user_raw = (user_answer or "").strip()
    if not user_raw or review_mode == "setup_only":
        return DeterministicGradeOutcome(resolved=False)

    det_meta: dict[str, Any] = {}
    raw_det = deterministic_answer_json or problem.get("deterministic_answer_json")
    if raw_det:
        try:
            det_meta = json.loads(raw_det)
        except Exception:
            det_meta = {}

    canonical = str(det_meta.get("canonical") or reference.get("final_answer") or "").strip()
    equivalents: list[str] = list(det_meta.get("equivalents") or [])
    try:
        equivalents.extend(json.loads(reference.get("acceptable_equivalents_json") or "[]"))
    except Exception:
        pass
    all_targets = [t for t in [canonical, *equivalents] if t]

    is_short = len(user_raw) <= 120 and "\n" not in user_raw
    is_pure_drill = bool(det_meta) and problem.get("source_type") == "drill"

    # 1. Normalized string match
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

    # 2. Bit / hex equality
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
                    feedback_markdown=f"Bit/hex value matches **`{canonical}`** ($0.00 deterministic check).",
                    method="bit_hex",
                )
            if is_pure_drill:
                return DeterministicGradeOutcome(
                    resolved=True,
                    is_correct=False,
                    score=0.0,
                    verdict="EXECUTION_SLIP",
                    feedback_markdown=f"Submitted `{user_raw}` (`0x{user_int:X}`) != expected **`{canonical}`**.",
                    method="bit_hex",
                )

    # 3. Numeric tolerance (±1%)
    target_num = det_meta.get("numeric_value")
    if target_num is None and canonical:
        target_num = _parse_float(canonical)
    user_num = _parse_float(user_raw) if is_short else None
    if target_num is not None and user_num is not None:
        tol = float(det_meta.get("tolerance", 0.01))
        if abs(user_num - float(target_num)) <= max(1e-4, abs(float(target_num)) * tol):
            return DeterministicGradeOutcome(
                resolved=True,
                is_correct=True,
                score=1.0,
                verdict="CORRECT",
                feedback_markdown=f"Numeric answer `{user_raw}` is within ±{int(tol * 100)}% of **`{canonical}`** ($0.00 check).",
                method="numeric_tolerance",
            )
        if is_pure_drill:
            return DeterministicGradeOutcome(
                resolved=True,
                is_correct=False,
                score=0.0,
                verdict="EXECUTION_SLIP",
                feedback_markdown=f"Numeric answer `{user_raw}` differs from expected **`{canonical}`**.",
                method="numeric_tolerance",
            )

    # 4. Warm SymPy symbolic equivalence (<10ms)
    sympy_target = det_meta.get("sympy_expr") or canonical
    if is_short and sympy_target and sympy_worker.check_equivalence(user_raw, sympy_target):
        return DeterministicGradeOutcome(
            resolved=True,
            is_correct=True,
            score=1.0,
            verdict="CORRECT",
            feedback_markdown=f"Symbolically equivalent to **`{canonical}`** via warm SymPy check ($0.00).",
            method="sympy_equivalence",
        )

    if is_pure_drill and det_meta.get("grader_type") == "exact_string":
        return DeterministicGradeOutcome(
            resolved=True,
            is_correct=False,
            score=0.0,
            verdict="CONCEPTUAL_GAP",
            feedback_markdown=f"Submitted `{user_raw}`, expected **`{canonical}`**.",
            method="exact_string",
        )

    return DeterministicGradeOutcome(resolved=False)


def _load_skill(filename: str) -> str:
    p = settings.resolved_skills_dir / filename
    return p.read_text(encoding="utf-8") if p.exists() else ""


async def transcribe_handwritten_image(
    db: aiosqlite.Connection,
    *,
    course_notation: str,
    problem: dict[str, Any],
    image_path: Path,
    router: LLMRouter = llm_router,
) -> tuple[dict[str, Any], dict[str, Any]]:
    """Step A of Two-Step Photo/Diagram Grading: TRANSCRIBER_MODEL (gemini-4-hydrogen, low)."""
    skill_md = _load_skill("diagram-transcriber.md")
    notation = (course_notation + "\n" + (problem.get("chapter_notation") or "")).strip()
    prefix, prefix_hash = build_cached_prefix(skill_markdown=skill_md, course_notation=notation, retrieved_passages=[])

    var_prompt = (
        f"Problem Context (notation alignment only, DO NOT solve or fix student errors):\n"
        f"{(problem.get('problem_markdown') or problem.get('raw_extracted_text') or problem['title'])[:1500]}\n\n"
        "Transcribe the attached handwritten derivation or diagram faithfully into JSON."
    )
    res = await router.generate(
        db,
        task_type="diagram_transcribe",
        slot="transcriber",
        thinking_level="low",
        static_prefix=prefix,
        prefix_hash=prefix_hash,
        variable_prompt=var_prompt,
        image_paths=[image_path],
        response_mime_type="application/json",
        max_output_tokens=4096,
        course_id=problem["course_id"],
        problem_id=problem["id"],
    )
    parsed = res.parsed_json or {}
    if not parsed.get("transcribed_markdown"):
        parsed["transcribed_markdown"] = res.text or ""
    trace_entry = {
        "step": "step_a_diagram_transcribe",
        "status": "completed",
        "model": res.model,
        "thinking_level": res.thinking_level,
        "cost_usd": res.cost_usd,
        "latency_ms": res.latency_ms,
    }
    return parsed, trace_entry


async def grade_with_agent1(
    db: aiosqlite.Connection,
    *,
    problem: dict[str, Any],
    reference: dict[str, Any] | None,
    user_submission_markdown: str,
    review_mode: str = "full",
    uploaded_image_path: Path | None = None,
    attempt_id: int | None = None,
    router: LLMRouter = llm_router,
) -> tuple[dict[str, Any], dict[str, Any]]:
    """
    Agent 1 — Anti-Sycophancy Rubric Grader.
    HARD DEPENDENCY GATE: Strictly blocked unless reference.status == 'READY'.
    """
    if reference is None or reference.get("status") != "READY":
        raise ReferenceNotReadyError(
            f"Agent 1 strictly blocked: ReferenceSolution for problem {problem['id']} is not READY."
        )

    c_cur = await db.execute("SELECT notation_sheet FROM courses WHERE id = ?", (problem["course_id"],))
    crow = await c_cur.fetchone()
    course_notation = crow["notation_sheet"] if crow else ""

    kc_cur = await db.execute(
        """
        SELECT kc.slug, kc.name
        FROM problem_kcs pk
        JOIN knowledge_components kc ON kc.id = pk.kc_id
        WHERE pk.problem_id = ?
        """,
        (problem["id"],),
    )
    qmatrix_kcs = [f"{r['slug']} ({r['name']})" for r in await kc_cur.fetchall()]
    valid_kc_slugs = {s.split(" ")[0] for s in qmatrix_kcs}

    skill_md = _load_skill("agent1-grader.md")
    notation = (course_notation + "\n" + (problem.get("chapter_notation") or "")).strip()
    static_prefix, prefix_hash = build_cached_prefix(skill_markdown=skill_md, course_notation=notation, retrieved_passages=[])

    var_prompt = (
        f"Review Mode: {review_mode}\n"
        f"Problem Q-Matrix Knowledge Components (ONLY emit failed_kc_ids from this exact list): "
        f"{', '.join(qmatrix_kcs) or 'none'}\n\n"
        f"=== PROBLEM STATEMENT ===\n"
        f"{problem.get('problem_markdown') or problem.get('raw_extracted_text')}\n\n"
        f"=== AGENT 2 VERIFIED REFERENCE SOLUTION (SymPy Verified: {bool(reference.get('sympy_verified'))}) ===\n"
        f"{reference.get('solution_markdown')}\n\n"
        f"Canonical Answer: {reference.get('final_answer')}\n"
        f"Rubric JSON: {reference.get('rubric_json')}\n\n"
        f"=== STUDENT SUBMISSION ===\n"
        f"{user_submission_markdown}\n\n"
        "Grade strictly against Agent 2's reference solution and rubric. Return ONLY valid JSON."
    )

    slot = "grader_hard" if problem.get("difficulty_tier") == "hard" else "grader_standard"
    image_paths = [uploaded_image_path] if uploaded_image_path and uploaded_image_path.exists() else []

    res = await router.generate(
        db,
        task_type="agent1_grade",
        slot=slot,
        thinking_level="medium",
        static_prefix=static_prefix,
        prefix_hash=prefix_hash,
        variable_prompt=var_prompt,
        image_paths=image_paths,
        response_mime_type="application/json",
        max_output_tokens=6144,
        course_id=problem["course_id"],
        problem_id=problem["id"],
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

    raw_failed = data.get("failed_kc_ids") or []
    filtered_failed = [s for s in raw_failed if s in valid_kc_slugs] if valid_kc_slugs else raw_failed

    normalized = {
        "verdict": verdict,
        "score": round(score, 4),
        "is_correct": is_correct,
        "rubric_breakdown": data.get("rubric_breakdown") or [],
        "error_location": data.get("error_location"),
        "feedback_markdown": str(data.get("feedback_markdown") or res.text or ""),
        "socratic_hint": data.get("socratic_hint"),
        "failed_kc_ids": filtered_failed,
        "grader_model": res.model,
        "cost_usd": res.cost_usd,
        "latency_ms": res.latency_ms,
    }
    trace_entry = {
        "step": "agent1_grade",
        "status": "completed",
        "model": res.model,
        "thinking_level": res.thinking_level,
        "verdict": verdict,
        "score": normalized["score"],
        "cost_usd": res.cost_usd,
        "latency_ms": res.latency_ms,
    }
    return normalized, trace_entry
