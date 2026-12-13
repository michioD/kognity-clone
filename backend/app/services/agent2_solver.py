from __future__ import annotations

import json
import time
from pathlib import Path
from typing import Any

import aiosqlite

from app.config import settings
from app.db import utcnow_iso
from app.schemas import BlindSolverInput
from app.services.course_sync import search_course_passages_fts5
from app.services.llm_router import LLMRouter, build_cached_prefix, llm_router
from app.services.sympy_worker import sympy_worker


def _load_skill_text(filename: str) -> str:
    path = settings.resolved_skills_dir / filename
    if path.exists():
        return path.read_text(encoding="utf-8")
    return "Solve the STEM problem accurately and return valid JSON."


async def build_blind_solver_input(
    db: aiosqlite.Connection,
    *,
    problem_id: int,
    variant_id: int = 0,
) -> tuple[BlindSolverInput, int, str]:
    """Build strictly isolated Agent 2 input. Structurally excludes any user work, photos, or attempts."""
    cur = await db.execute(
        """
        SELECT p.*, c.notation_sheet
        FROM problems p
        JOIN courses c ON c.id = p.course_id
        WHERE p.id = ?
        """,
        (problem_id,),
    )
    prob = await cur.fetchone()
    if prob is None:
        raise ValueError(f"Problem {problem_id} not found")

    title = prob["title"]
    problem_md = (prob["problem_markdown"] or prob["raw_extracted_text"] or title).strip()
    chap_not = prob["chapter_notation"] or ""

    if variant_id > 0:
        v_cur = await db.execute(
            "SELECT * FROM problem_variants WHERE problem_id = ? AND variant_index = ?",
            (problem_id, variant_id),
        )
        vrow = await v_cur.fetchone()
        if vrow:
            title = vrow["title"]
            problem_md = vrow["problem_markdown"]
            chap_not = vrow["chapter_notation"] or chap_not

    kc_cur = await db.execute(
        """
        SELECT kc.slug
        FROM problem_kcs pk
        JOIN knowledge_components kc ON kc.id = pk.kc_id
        WHERE pk.problem_id = ?
        """,
        (problem_id,),
    )
    kc_tags = [r["slug"] for r in await kc_cur.fetchall()]

    passages = await search_course_passages_fts5(
        db,
        course_id=prob["course_id"],
        query_text=f"{title} {problem_md}",
        limit=4,
    )
    passage_strings = [f"[{p['source_file']} p.{p['page_number']}]\n{p['content']}" for p in passages]

    figure = prob["crop_image_path"] if (prob["has_figure"] and prob["crop_image_path"] and variant_id == 0) else None
    tier = prob["difficulty_tier"] if prob["difficulty_tier"] in ("easy", "medium", "hard") else "medium"

    blind_input = BlindSolverInput(
        problem_id=problem_id,
        variant_id=variant_id,
        problem_markdown=problem_md,
        figure_image_if_present=figure,
        difficulty_tier=tier,
        kc_tags=kc_tags,
        chapter_notation=chap_not,
        fts5_course_passages=passage_strings,
    )
    return blind_input, int(prob["course_id"]), str(prob["notation_sheet"] or "")


async def solve_problem_blind(
    db: aiosqlite.Connection,
    *,
    problem_id: int,
    variant_id: int = 0,
    force: bool = False,
    router: LLMRouter = llm_router,
) -> tuple[dict[str, Any], list[dict[str, Any]]]:
    """
    Agent 2 — Blind Reference Solver:
    - Hard Information Firewall via BlindSolverInput(extra='forbid').
    - Uses SOLUTION_MODEL (gemini-4-neon) with SOLUTION_THINKING_LEVEL (medium).
    - Runs warm SymPy worker verification (<10ms).
    - If SymPy fails and ESCALATE_ON_SYMPY_FAIL=true, retries once at thinking_level='high'.
    """
    if not force:
        cur = await db.execute(
            "SELECT * FROM reference_solutions WHERE problem_id = ? AND variant_id = ? AND status = 'READY'",
            (problem_id, variant_id),
        )
        existing = await cur.fetchone()
        if existing:
            ref_dict = dict(existing)
            return ref_dict, [
                {
                    "step": "agent2_blind_solve",
                    "status": "cached",
                    "model": ref_dict["model_used"],
                    "thinking_level": ref_dict["thinking_level"],
                    "sympy_verified": bool(ref_dict["sympy_verified"]),
                    "escalated": bool(ref_dict["escalated"]),
                    "cost_usd": 0.0,
                    "latency_ms": 0,
                }
            ]

    t_start = time.perf_counter()
    blind_input, course_id, course_notation = await build_blind_solver_input(
        db, problem_id=problem_id, variant_id=variant_id
    )
    skill_md = _load_skill_text("agent2-blind-solver.md")
    full_notation = (course_notation + "\n" + blind_input.chapter_notation).strip()

    static_prefix, prefix_hash = build_cached_prefix(
        skill_markdown=skill_md,
        course_notation=full_notation,
        retrieved_passages=blind_input.fts5_course_passages,
    )
    var_prompt = (
        f"Problem ID: {blind_input.problem_id} (Variant {blind_input.variant_id})\n"
        f"Difficulty Tier: {blind_input.difficulty_tier}\n"
        f"Knowledge Components: {', '.join(blind_input.kc_tags) or 'general'}\n\n"
        f"Problem Statement:\n{blind_input.problem_markdown}\n\n"
        "Solve blindly from first principles and return ONLY the required JSON object."
    )

    image_paths: list[Path] = []
    if blind_input.figure_image_if_present:
        img_abs = settings.resolved_uploads_dir / blind_input.figure_image_if_present
        if img_abs.exists():
            image_paths.append(img_abs)

    cfg = await router.get_runtime_settings(db)
    trace: list[dict[str, Any]] = []
    total_cost = 0.0
    escalated = False
    escalation_reason: str | None = None

    res = await router.generate(
        db,
        task_type="agent2_solve",
        slot="solution",
        thinking_level=None,  # uses SOLUTION_THINKING_LEVEL ('medium')
        static_prefix=static_prefix,
        prefix_hash=prefix_hash,
        variable_prompt=var_prompt,
        image_paths=image_paths,
        response_mime_type="application/json",
        max_output_tokens=12288,
        course_id=course_id,
        problem_id=problem_id,
    )
    total_cost += res.cost_usd
    data = res.parsed_json or {}
    sympy_code = str(data.get("sympy_code", "") or "")
    sympy_res = sympy_worker.verify_script(sympy_code, timeout_seconds=5.0)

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
            "latency_ms": res.latency_ms,
        }
    )
    trace.append(
        {
            "step": "sympy_verify",
            "status": "passed" if sympy_res.passed else "failed",
            "stdout": sympy_res.stdout[:240],
            "error": sympy_res.error[:240],
            "latency_ms": sympy_res.latency_ms,
            "cost_usd": 0.0,
        }
    )

    used_model = res.model
    used_thinking = res.thinking_level

    # Optional single retry at thinking_level="high" if SymPy verification failed
    if not sympy_res.passed and cfg.get("escalate_on_sympy_fail", True):
        escalated = True
        escalation_reason = f"SymPy check failed on {res.model}/{res.thinking_level}: {sympy_res.error}"
        esc_prompt = (
            f"{var_prompt}\n\n"
            "NOTE: Warm SymPy verification failed on the initial derivation. "
            "Re-derive carefully from first principles and guarantee your SymPy verification assertions pass."
        )
        esc_res = await router.generate(
            db,
            task_type="agent2_retry_high",
            slot="solution",
            thinking_level="high",
            static_prefix=static_prefix,
            prefix_hash=prefix_hash,
            variable_prompt=esc_prompt,
            image_paths=image_paths,
            response_mime_type="application/json",
            max_output_tokens=16384,
            course_id=course_id,
            problem_id=problem_id,
        )
        total_cost += esc_res.cost_usd
        data = esc_res.parsed_json or data
        sympy_code = str(data.get("sympy_code", "") or "")
        sympy_res = sympy_worker.verify_script(sympy_code, timeout_seconds=5.0)
        used_model = esc_res.model
        used_thinking = esc_res.thinking_level
        trace.append(
            {
                "step": "agent2_retry_high",
                "status": "completed",
                "model": esc_res.model,
                "thinking_level": esc_res.thinking_level,
                "cost_usd": esc_res.cost_usd,
                "latency_ms": esc_res.latency_ms,
                "reason": escalation_reason[:200],
            }
        )
        trace.append(
            {
                "step": "sympy_reverify",
                "status": "passed" if sympy_res.passed else "failed",
                "stdout": sympy_res.stdout[:240],
                "error": sympy_res.error[:240],
                "latency_ms": sympy_res.latency_ms,
                "cost_usd": 0.0,
            }
        )

    solution_md = str(data.get("solution_markdown") or res.text or "").strip()
    steps = data.get("steps") or [{"index": 1, "title": "Solution", "content_markdown": solution_md}]
    final_ans = str(data.get("final_answer") or "").strip()
    equivalents = data.get("acceptable_equivalents") or []
    rubric = data.get("rubric") or [
        {"id": "m1", "description": "Problem formulation and governing equations", "weight": 0.5, "is_setup": True},
        {"id": "m2", "description": "Execution and final answer", "weight": 0.5, "is_setup": False},
    ]

    total_latency = int((time.perf_counter() - t_start) * 1000)
    now_iso = utcnow_iso()

    await db.execute(
        """
        INSERT INTO reference_solutions (
            problem_id, variant_id, status, model_used, thinking_level, escalated, escalation_reason,
            solution_markdown, steps_json, final_answer, acceptable_equivalents_json, rubric_json,
            sympy_code, sympy_verified, sympy_stdout, sympy_error, prefix_hash,
            total_cost_usd, latency_ms, completed_at, created_at
        ) VALUES (?, ?, 'READY', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
        ON CONFLICT(problem_id, variant_id) DO UPDATE SET
            status = 'READY',
            model_used = excluded.model_used,
            thinking_level = excluded.thinking_level,
            escalated = excluded.escalated,
            escalation_reason = excluded.escalation_reason,
            solution_markdown = excluded.solution_markdown,
            steps_json = excluded.steps_json,
            final_answer = excluded.final_answer,
            acceptable_equivalents_json = excluded.acceptable_equivalents_json,
            rubric_json = excluded.rubric_json,
            sympy_code = excluded.sympy_code,
            sympy_verified = excluded.sympy_verified,
            sympy_stdout = excluded.sympy_stdout,
            sympy_error = excluded.sympy_error,
            prefix_hash = excluded.prefix_hash,
            total_cost_usd = excluded.total_cost_usd,
            latency_ms = excluded.latency_ms,
            completed_at = excluded.completed_at
        """,
        (
            problem_id,
            variant_id,
            used_model,
            used_thinking,
            1 if escalated else 0,
            escalation_reason,
            solution_md,
            json.dumps(steps),
            final_ans,
            json.dumps(equivalents),
            json.dumps(rubric),
            sympy_code,
            1 if sympy_res.passed else 0,
            sympy_res.stdout,
            sympy_res.error,
            prefix_hash,
            round(total_cost, 8),
            total_latency,
            now_iso,
            now_iso,
        ),
    )
    await db.commit()

    cur = await db.execute(
        "SELECT * FROM reference_solutions WHERE problem_id = ? AND variant_id = ?",
        (problem_id, variant_id),
    )
    saved = dict(await cur.fetchone())
    return saved, trace
