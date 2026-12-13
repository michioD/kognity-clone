from __future__ import annotations

import json
from pathlib import Path
from typing import Any

from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from app.config import settings
from app.models import Course, Exercise, ReferenceSolution, utcnow
from app.schemas import BlindSolverInput
from app.services.course_sync import search_course_passages_fts5
from app.services.llm_router import LLMRouter, build_cached_prefix, llm_router
from app.services.sympy_verifier import run_sympy_verification


def _load_skill_text(filename: str) -> str:
    path = settings.resolved_skills_dir / filename
    if path.exists():
        return path.read_text(encoding="utf-8")
    return "Solve the STEM problem accurately and return valid JSON."


async def build_blind_solver_input(db: AsyncSession, exercise: Exercise) -> BlindSolverInput:
    """Build strictly isolated Agent 2 input. Structurally excludes any user work, photos, or attempts."""
    passages = await search_course_passages_fts5(
        db,
        course_id=exercise.course_id,
        query_text=f"{exercise.title} {exercise.problem_markdown or exercise.raw_extracted_text}",
        limit=4,
    )
    passage_strings = [
        f"[{p['source_file']} p.{p['page_number']}]\n{p['content']}" for p in passages
    ]
    crop_image = exercise.crop_image_path if exercise.has_figure and exercise.crop_image_path else None
    problem_md = (exercise.problem_markdown or exercise.raw_extracted_text or exercise.title).strip()

    return BlindSolverInput(
        exercise_id=exercise.id,
        problem_markdown=problem_md,
        problem_crop_image_if_has_figure=crop_image,
        difficulty_tier=exercise.difficulty_tier if exercise.difficulty_tier in ("5m", "10m", "20+m") else "10m",
        chapter_notation=exercise.chapter_notation or "",
        fts5_course_passages=passage_strings,
    )


async def solve_exercise_blind(
    db: AsyncSession,
    exercise: Exercise,
    *,
    force: bool = False,
    router: LLMRouter = llm_router,
) -> tuple[ReferenceSolution, list[dict[str, Any]]]:
    """
    Agent 2 — Blind Reference Solver with strict information firewall, permanent caching,
    and Hydrogen -> SymPy fail -> Neon escalation cascade.
    """
    existing = (
        await db.execute(select(ReferenceSolution).where(ReferenceSolution.exercise_id == exercise.id))
    ).scalar_one_or_none()
    if existing and existing.status == "READY" and not force:
        return existing, [
            {
                "step": "agent2_blind_solve",
                "status": "cached",
                "model": existing.model_used,
                "thinking_level": existing.thinking_level,
                "sympy_verified": existing.sympy_verified,
                "escalated": existing.escalated,
                "cost_usd": 0.0,
            }
        ]

    # Enforce structural firewall: ONLY BlindSolverInput enters Agent 2
    blind_input = await build_blind_solver_input(db, exercise)
    course = (await db.execute(select(Course).where(Course.id == exercise.course_id))).scalar_one_or_none()
    skill_md = _load_skill_text("agent2-blind-solver.md")
    course_notation = ((course.notation_sheet if course else "") + "\n" + blind_input.chapter_notation).strip()

    static_prefix, prefix_hash = build_cached_prefix(
        skill_markdown=skill_md,
        course_notation=course_notation,
        retrieved_passages=blind_input.fts5_course_passages,
    )

    variable_prompt = (
        f"Exercise ID: {blind_input.exercise_id}\n"
        f"Difficulty Tier: {blind_input.difficulty_tier}\n\n"
        f"Problem Statement:\n{blind_input.problem_markdown}\n\n"
        "Solve from first principles and return ONLY the required JSON object."
    )

    image_paths: list[Path] = []
    if blind_input.problem_crop_image_if_has_figure:
        img_abs = settings.resolved_uploads_dir / blind_input.problem_crop_image_if_has_figure
        if img_abs.exists():
            image_paths.append(img_abs)

    trace: list[dict[str, Any]] = []
    total_cost = 0.0
    escalated = False
    escalation_reason: str | None = None

    # Accuracy-per-Dollar Routing Cascade
    if blind_input.difficulty_tier == "20+m":
        initial_slot = "frontier"
        initial_thinking = "high"
    else:
        initial_slot = "fast"
        initial_thinking = "medium"

    res = await router.generate(
        db,
        task_type="agent2_solve",
        slot=initial_slot,
        thinking_level=initial_thinking,
        static_prefix=static_prefix,
        prefix_hash=prefix_hash,
        variable_prompt=variable_prompt,
        image_paths=image_paths,
        response_mime_type="application/json",
        max_output_tokens=12288,
        course_id=exercise.course_id,
        exercise_id=exercise.id,
    )
    total_cost += res.cost_usd
    data = res.parsed_json or {}
    sympy_code = str(data.get("sympy_code", "") or "")
    sympy_res = run_sympy_verification(sympy_code, timeout_seconds=5.0)

    trace.append(
        {
            "step": "agent2_blind_solve",
            "status": "completed",
            "model": res.model,
            "thinking_level": res.thinking_level,
            "input_tokens": res.input_tokens,
            "cached_input_tokens": res.cached_input_tokens,
            "output_tokens": res.output_tokens,
            "cost_usd": res.cost_usd,
        }
    )
    trace.append(
        {
            "step": "sympy_verify",
            "status": "passed" if sympy_res.passed else "failed",
            "stdout": sympy_res.stdout[:300],
            "error": sympy_res.error[:300],
            "cost_usd": 0.0,
        }
    )

    used_model = res.model
    used_thinking = res.thinking_level

    # Automatic single escalation: Hydrogen -> SymPy fail -> Neon (high)
    if initial_slot == "fast" and not sympy_res.passed:
        escalated = True
        escalation_reason = f"SymPy verification failed on {res.model}: {sympy_res.error or sympy_res.stderr}"
        esc_prompt = (
            f"{variable_prompt}\n\n"
            "NOTE: Automated symbolic verification failed on a preliminary derivation. "
            "Solve rigorously from scratch and guarantee your SymPy verification assertions pass."
        )
        esc_res = await router.generate(
            db,
            task_type="agent2_escalate",
            slot="frontier",
            thinking_level="high",
            static_prefix=static_prefix,
            prefix_hash=prefix_hash,
            variable_prompt=esc_prompt,
            image_paths=image_paths,
            response_mime_type="application/json",
            max_output_tokens=16384,
            course_id=exercise.course_id,
            exercise_id=exercise.id,
        )
        total_cost += esc_res.cost_usd
        data = esc_res.parsed_json or data
        sympy_code = str(data.get("sympy_code", "") or "")
        sympy_res = run_sympy_verification(sympy_code, timeout_seconds=5.0)
        used_model = esc_res.model
        used_thinking = esc_res.thinking_level

        trace.append(
            {
                "step": "agent2_escalate_frontier",
                "status": "completed",
                "model": esc_res.model,
                "thinking_level": esc_res.thinking_level,
                "input_tokens": esc_res.input_tokens,
                "cached_input_tokens": esc_res.cached_input_tokens,
                "output_tokens": esc_res.output_tokens,
                "cost_usd": esc_res.cost_usd,
                "reason": escalation_reason[:240],
            }
        )
        trace.append(
            {
                "step": "sympy_reverify",
                "status": "passed" if sympy_res.passed else "failed",
                "stdout": sympy_res.stdout[:300],
                "error": sympy_res.error[:300],
                "cost_usd": 0.0,
            }
        )

    solution_md = str(data.get("solution_markdown") or res.text or "").strip()
    final_ans = str(data.get("final_answer") or "").strip()
    equivalents = data.get("acceptable_equivalents") or []
    rubric = data.get("rubric") or [
        {"id": "m1", "description": "Correct method and final answer", "weight": 1.0}
    ]
    concepts = data.get("concepts_tested") or []

    if existing is None:
        ref = ReferenceSolution(exercise_id=exercise.id)
        db.add(ref)
    else:
        ref = existing

    ref.status = "READY"
    ref.model_used = used_model
    ref.thinking_level = used_thinking
    ref.escalated = escalated
    ref.escalation_reason = escalation_reason
    ref.solution_markdown = solution_md
    ref.final_answer = final_ans
    ref.acceptable_equivalents_json = json.dumps(equivalents)
    ref.rubric_json = json.dumps(rubric)
    ref.sympy_code = sympy_code
    ref.sympy_verified = sympy_res.passed
    ref.sympy_stdout = sympy_res.stdout
    ref.sympy_error = sympy_res.error
    ref.concepts_tested_json = json.dumps(concepts)
    ref.prefix_hash = prefix_hash
    ref.total_cost_usd = round(total_cost, 8)
    ref.completed_at = utcnow()

    await db.commit()
    await db.refresh(ref)
    return ref, trace
