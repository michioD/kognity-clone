from __future__ import annotations

import json
import random
from datetime import datetime, timezone
from typing import Any

import aiosqlite

from app.config import settings
from app.db import parse_iso, utcnow_iso
from app.services.drill_generators import generate_drill_variant
from app.services.llm_router import LLMRouter, build_cached_prefix, llm_router
from app.services.mastery import compute_retrievability

MAX_VARIANTS_PER_PROBLEM = 3


def _load_variant_skill() -> str:
    path = settings.resolved_skills_dir / "variant-mutator.md"
    if path.exists():
        return path.read_text(encoding="utf-8")
    return "Mutate numeric parameters while preserving KCs and difficulty tier. Return JSON."


def should_trigger_variant_reset(
    prob: dict[str, Any],
    *,
    simulate_days: float = 0.0,
    now: datetime | None = None,
) -> tuple[bool, str | None]:
    """
    Variant triggers:
      (a) R_p < 0.75 after solving
      (b) previous solve required >= 6 attempts / E_p <= 0.50 and retest window arrived
      (c) same variant solved cleanly >= 2 times
    """
    if not prob["conquered"]:
        return False, None

    cur = now or datetime.now(timezone.utc)
    r_p = compute_retrievability(prob["fsrs_stability"], prob["fsrs_last_reviewed_at"], now=cur, simulate_days=simulate_days)
    if r_p < 0.75:
        return True, f"Decayed below 75% retention (R={int(r_p * 100)}%)"

    if float(prob["earned_credit"]) <= 0.50 and prob["retest_due_at"]:
        due_dt = parse_iso(prob["retest_due_at"])
        sim_now = cur if simulate_days <= 0 else datetime.fromtimestamp(cur.timestamp() + simulate_days * 86400, tz=timezone.utc)
        if due_dt and sim_now >= due_dt:
            return True, "Low-credit retest window arrived (E_p <= 0.50)"

    if int(prob["variant_clean_solves"]) >= 2:
        return True, "Solved cleanly ≥2 times — fresh parameter variant unlocked"

    return False, None


async def activate_or_generate_variant(
    db: aiosqlite.Connection,
    *,
    problem_id: int,
    force_new: bool = False,
    simulate_days: float = 0.0,
    router: LLMRouter = llm_router,
) -> dict[str, Any]:
    """
    Evaluate lazy variant reset or generate a new variant (capped at 3 cached variants per base problem,
    cycling LRU afterward). Enforces setup_only short-circuit when |KC| <= 1 and estimated_minutes >= 15.
    """
    cur = await db.execute(
        """
        SELECT p.*, c.slug AS course_slug, c.notation_sheet
        FROM problems p
        JOIN courses c ON c.id = p.course_id
        WHERE p.id = ?
        """,
        (problem_id,),
    )
    row = await cur.fetchone()
    if row is None:
        raise ValueError(f"Problem {problem_id} not found")
    prob = dict(row)

    kc_cur = await db.execute("SELECT COUNT(*) FROM problem_kcs WHERE problem_id = ?", (problem_id,))
    kc_count = int((await kc_cur.fetchone())[0])

    triggered, reason = should_trigger_variant_reset(prob, simulate_days=simulate_days)
    is_setup_only = prob["review_mode"] == "setup_only" or (kc_count <= 1 and int(prob["estimated_minutes"]) >= 15)

    # Ensure review_mode reflects strict patch override rule
    if is_setup_only and prob["review_mode"] != "setup_only":
        await db.execute("UPDATE problems SET review_mode = 'setup_only' WHERE id = ?", (problem_id,))
        prob["review_mode"] = "setup_only"

    if not force_new and not triggered:
        # Return currently active variant if >0
        v_idx = int(prob["active_variant_index"])
        if v_idx > 0:
            v_cur = await db.execute(
                "SELECT * FROM problem_variants WHERE problem_id = ? AND variant_index = ?",
                (problem_id, v_idx),
            )
            vrow = await v_cur.fetchone()
            if vrow:
                return {
                    "variant_id": vrow["variant_index"],
                    "title": vrow["title"],
                    "problem_markdown": vrow["problem_markdown"],
                    "chapter_notation": vrow["chapter_notation"],
                    "deterministic_answer_json": vrow["deterministic_answer_json"],
                    "banner": (
                        f"Variant #{vrow['variant_index']} active"
                        + (" · Setup-Only Review Mode (submit governing equations only)" if is_setup_only else "")
                    ),
                }
        return {
            "variant_id": 0,
            "title": prob["title"],
            "problem_markdown": prob["problem_markdown"] or prob["raw_extracted_text"],
            "chapter_notation": prob["chapter_notation"],
            "deterministic_answer_json": prob["deterministic_answer_json"],
            "banner": None,
        }

    # Check existing cached variants
    v_cur = await db.execute(
        "SELECT * FROM problem_variants WHERE problem_id = ? ORDER BY variant_index ASC",
        (problem_id,),
    )
    existing_variants = [dict(v) for v in await v_cur.fetchall()]
    now_iso = utcnow_iso()

    # If at cap (3 cached variants), cycle LRU variant instead of paying for a 4th
    if len(existing_variants) >= MAX_VARIANTS_PER_PROBLEM:
        current_idx = int(prob["active_variant_index"])
        candidates = [v for v in existing_variants if v["variant_index"] != current_idx] or existing_variants
        candidates.sort(key=lambda v: v["last_used_at"])
        picked = candidates[0]
        await db.execute(
            "UPDATE problem_variants SET last_used_at = ? WHERE id = ?",
            (now_iso, picked["id"]),
        )
        await db.execute(
            "UPDATE problems SET active_variant_index = ?, failed_attempts_current = 0, hints_used_current = 0, steps_revealed_current = 0, variant_clean_solves = 0 WHERE id = ?",
            (picked["variant_index"], problem_id),
        )
        await db.commit()
        banner = f"{reason or 'Variant reset'} — Variant #{picked['variant_index']} active (LRU)"
        if is_setup_only:
            banner += " · Setup-Only Review: submit governing equations only"
        return {
            "variant_id": picked["variant_index"],
            "title": picked["title"],
            "problem_markdown": picked["problem_markdown"],
            "chapter_notation": picked["chapter_notation"],
            "deterministic_answer_json": picked["deterministic_answer_json"],
            "banner": banner,
        }

    next_index = len(existing_variants) + 1
    seed = problem_id * 1009 + next_index * 97 + random.randint(1, 50)

    # Path A: Parameterized drill deterministic mutation ($0, <5ms)
    if prob["drill_family"]:
        mutated = generate_drill_variant(prob["drill_family"], seed=seed)
        if mutated is not None:
            det_json = json.dumps(mutated.deterministic_answer)
            await db.execute(
                """
                INSERT INTO problem_variants (
                    problem_id, variant_index, title, problem_markdown, chapter_notation,
                    deterministic_answer_json, generation_source, last_used_at, created_at
                ) VALUES (?, ?, ?, ?, ?, ?, 'deterministic', ?, ?)
                """,
                (
                    problem_id,
                    next_index,
                    mutated.title,
                    mutated.problem_markdown,
                    mutated.chapter_notation,
                    det_json,
                    now_iso,
                    now_iso,
                ),
            )
            # Pre-populate deterministic reference solution at $0
            await db.execute(
                """
                INSERT OR REPLACE INTO reference_solutions (
                    problem_id, variant_id, status, model_used, thinking_level, solution_markdown,
                    steps_json, final_answer, acceptable_equivalents_json, rubric_json,
                    sympy_code, sympy_verified, sympy_stdout, completed_at, created_at
                ) VALUES (?, ?, 'READY', 'deterministic-generator', 'none', ?, ?, ?, ?, ?, ?, 1, 'VERIFIED: OK', ?, ?)
                """,
                (
                    problem_id,
                    next_index,
                    mutated.solution_markdown,
                    json.dumps(mutated.steps),
                    mutated.final_answer,
                    json.dumps(mutated.acceptable_equivalents),
                    json.dumps(mutated.rubric),
                    mutated.sympy_code,
                    now_iso,
                    now_iso,
                ),
            )
            await db.execute(
                "UPDATE problems SET active_variant_index = ?, failed_attempts_current = 0, hints_used_current = 0, steps_revealed_current = 0, variant_clean_solves = 0 WHERE id = ?",
                (next_index, problem_id),
            )
            await db.commit()
            banner = f"{reason or 'New Variant'} — Variant #{next_index} active ($0 deterministic)"
            if is_setup_only:
                banner += " · Setup-Only Review: submit governing equations only"
            return {
                "variant_id": next_index,
                "title": mutated.title,
                "problem_markdown": mutated.problem_markdown,
                "chapter_notation": mutated.chapter_notation,
                "deterministic_answer_json": det_json,
                "banner": banner,
            }

    # Path B: Conceptual/exam problem mutated via gemini-4-hydrogen (medium)
    prefix, prefix_hash = build_cached_prefix(
        skill_markdown=_load_variant_skill(),
        course_notation=prob["notation_sheet"] or "",
        retrieved_passages=[],
    )
    var_prompt = (
        f"Base Problem Title: {prob['title']}\n"
        f"Difficulty Tier: {prob['difficulty_tier']}\n"
        f"Original Problem:\n{prob['problem_markdown'] or prob['raw_extracted_text']}\n\n"
        f"Generate Variant #{next_index}."
    )
    res = await router.generate(
        db,
        task_type="variant_mutate",
        slot="grader_standard",
        thinking_level="medium",
        static_prefix=prefix,
        prefix_hash=prefix_hash,
        variable_prompt=var_prompt,
        max_output_tokens=2048,
        course_id=prob["course_id"],
        problem_id=problem_id,
    )
    data = res.parsed_json or {}
    v_title = str(data.get("title") or f"{prob['title']} (Variant #{next_index})")
    v_md = str(data.get("problem_markdown") or prob["problem_markdown"] or prob["raw_extracted_text"])
    v_not = str(data.get("chapter_notation") or prob["chapter_notation"])

    await db.execute(
        """
        INSERT INTO problem_variants (
            problem_id, variant_index, title, problem_markdown, chapter_notation,
            deterministic_answer_json, generation_source, last_used_at, created_at
        ) VALUES (?, ?, ?, ?, ?, NULL, ?, ?, ?)
        """,
        (problem_id, next_index, v_title, v_md, v_not, res.model, now_iso, now_iso),
    )
    await db.execute(
        "UPDATE problems SET active_variant_index = ?, failed_attempts_current = 0, hints_used_current = 0, steps_revealed_current = 0, variant_clean_solves = 0 WHERE id = ?",
        (next_index, problem_id),
    )
    await db.commit()

    banner = f"{reason or 'New Variant'} — Variant #{next_index} active"
    if is_setup_only:
        banner += " · Setup-Only Review: submit governing equations only"
    return {
        "variant_id": next_index,
        "title": v_title,
        "problem_markdown": v_md,
        "chapter_notation": v_not,
        "deterministic_answer_json": None,
        "banner": banner,
    }
