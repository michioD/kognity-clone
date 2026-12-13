from __future__ import annotations

import json
from collections.abc import AsyncGenerator
from typing import Any

import aiosqlite

from app.config import settings
from app.db import utcnow_iso
from app.services.course_sync import search_course_passages_fts5
from app.services.llm_router import LLMRouter, build_cached_prefix, llm_router


class HintGateLockedError(RuntimeError):
    """Raised when a Socratic hint or step reveal is requested before 3 failed attempts."""


def compute_hint_gate(failed_attempts: int, hints_used: int, steps_revealed: int) -> tuple[bool, int]:
    """Unlock 1 hint/step tier every 3 failed attempts (attempts 3, 6, 9)."""
    tiers_unlocked = failed_attempts // 3
    used_total = hints_used + steps_revealed
    can_request = tiers_unlocked > used_total or (tiers_unlocked >= 1 and failed_attempts >= 3)
    return (failed_attempts >= 3 and tiers_unlocked > 0 and used_total < tiers_unlocked), tiers_unlocked


def _load_skill(filename: str) -> str:
    p = settings.resolved_skills_dir / filename
    return p.read_text(encoding="utf-8") if p.exists() else ""


async def reveal_next_discrete_step(
    db: aiosqlite.Connection,
    *,
    problem_id: int,
) -> dict[str, Any]:
    """Reveal the next single discrete step from Agent 2's pre-generated solution."""
    cur = await db.execute("SELECT * FROM problems WHERE id = ?", (problem_id,))
    prob = await cur.fetchone()
    if prob is None:
        raise ValueError(f"Problem {problem_id} not found")

    unlocked, tiers = compute_hint_gate(
        int(prob["failed_attempts_current"]),
        int(prob["hints_used_current"]),
        int(prob["steps_revealed_current"]),
    )
    if not unlocked:
        raise HintGateLockedError(
            f"3-attempt gate locked: {prob['failed_attempts_current']} failed attempts (tiers unlocked: {tiers})."
        )

    v_id = int(prob["active_variant_index"])
    ref_cur = await db.execute(
        "SELECT * FROM reference_solutions WHERE problem_id = ? AND variant_id = ? AND status = 'READY'",
        (problem_id, v_id),
    )
    ref = await ref_cur.fetchone()
    if ref is None:
        raise ValueError("Agent 2 reference solution not READY yet")

    steps = json.loads(ref["steps_json"] or "[]")
    if not steps:
        steps = [{"index": 1, "title": "First Step", "content_markdown": ref["solution_markdown"][:400]}]

    idx = int(prob["steps_revealed_current"])
    if idx >= len(steps):
        idx = len(steps) - 1

    next_step = steps[idx]
    new_steps_revealed = int(prob["steps_revealed_current"]) + 1
    await db.execute(
        "UPDATE problems SET steps_revealed_current = ? WHERE id = ?",
        (new_steps_revealed, problem_id),
    )
    await db.commit()
    return {
        "step": next_step,
        "steps_revealed_current": new_steps_revealed,
        "total_steps": len(steps),
    }


async def stream_socratic_hint(
    db: aiosqlite.Connection,
    *,
    problem_id: int,
    user_question: str = "",
    router: LLMRouter = llm_router,
) -> AsyncGenerator[dict[str, Any], None]:
    """
    Stream a tailored Socratic hint via SSE using SOCRATIC_HINT_MODEL (gemini-4-hydrogen, high),
    enforcing the 3-attempt gate and grounding in Agent 2's hidden step without leaking the answer.
    """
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

    unlocked, tiers = compute_hint_gate(
        int(prob["failed_attempts_current"]),
        int(prob["hints_used_current"]),
        int(prob["steps_revealed_current"]),
    )
    if not unlocked:
        raise HintGateLockedError(
            f"Socratic hints unlock every 3 failed attempts (currently {prob['failed_attempts_current']} failures)."
        )

    v_id = int(prob["active_variant_index"])
    ref_cur = await db.execute(
        "SELECT * FROM reference_solutions WHERE problem_id = ? AND variant_id = ? AND status = 'READY'",
        (problem_id, v_id),
    )
    ref = await ref_cur.fetchone()

    att_cur = await db.execute(
        """
        SELECT attempt_number, user_answer_text, verdict, error_location, feedback_markdown
        FROM attempts
        WHERE problem_id = ? AND variant_id = ? AND status = 'graded'
        ORDER BY id DESC LIMIT 3
        """,
        (problem_id, v_id),
    )
    recent_attempts = [dict(r) for r in await att_cur.fetchall()]

    steps = json.loads(ref["steps_json"] or "[]") if ref else []
    target_step_idx = min(int(prob["steps_revealed_current"]), max(0, len(steps) - 1))
    hidden_step = steps[target_step_idx] if steps else {}

    skill_md = (
        "You are a Socratic STEM Hint Coach. Give ONE concise, targeted Socratic hint (plus 1 guiding question) "
        "grounded in the student's failed attempts and the next logical step. "
        "STRICT RULE: NEVER reveal or state the final numerical/symbolic answer or full solution."
    )
    prefix, prefix_hash = build_cached_prefix(
        skill_markdown=skill_md,
        course_notation=(prob["notation_sheet"] or "") + "\n" + (prob["chapter_notation"] or ""),
        retrieved_passages=[],
    )
    var_prompt = (
        f"Problem:\n{prob['problem_markdown'] or prob['raw_extracted_text']}\n\n"
        f"Target Next Step (DO NOT reveal verbatim or leak final answer '{ref['final_answer'] if ref else ''}'):\n"
        f"{json.dumps(hidden_step)}\n\n"
        f"Student's Recent Failed Attempts:\n{json.dumps(recent_attempts)}\n\n"
        f"Student Question: {user_question or 'I am stuck after 3 attempts — guide my next step.'}"
    )

    await db.execute(
        "UPDATE problems SET hints_used_current = hints_used_current + 1 WHERE id = ?",
        (problem_id,),
    )
    await db.commit()

    async for evt in router.stream_generate(
        db,
        task_type="socratic_hint",
        slot="socratic_hint",
        thinking_level="high",
        static_prefix=prefix,
        prefix_hash=prefix_hash,
        variable_prompt=var_prompt,
        max_output_tokens=2048,
        course_id=prob["course_id"],
        problem_id=problem_id,
    ):
        yield evt


async def stream_lecture_tutor(
    db: aiosqlite.Connection,
    *,
    course_id: int,
    subtopic_id: int | None,
    problem_id: int | None,
    message: str,
    active_page: int | None = None,
    router: LLMRouter = llm_router,
) -> AsyncGenerator[dict[str, Any], None]:
    """SSE stream for the Socratic Lecture Room using gemini-4-hydrogen (thinking_level='high')."""
    c_cur = await db.execute("SELECT * FROM courses WHERE id = ?", (course_id,))
    course = await c_cur.fetchone()
    if course is None:
        raise ValueError("Course not found")

    now_iso = utcnow_iso()
    await db.execute(
        """
        INSERT INTO socratic_messages (course_id, subtopic_id, problem_id, role, content_markdown, created_at)
        VALUES (?, ?, ?, 'user', ?, ?)
        """,
        (course_id, subtopic_id, problem_id, message, now_iso),
    )
    await db.commit()

    passages = await search_course_passages_fts5(db, course_id=course_id, query_text=message, limit=5)
    passage_strings = [f"[{p['source_file']}, p. {p['page_number']}]\n{p['content']}" for p in passages]

    kc_cur = await db.execute("SELECT slug, name FROM knowledge_components WHERE course_id = ?", (course_id,))
    kc_catalog = "\n".join(f"- {r['slug']}: {r['name']}" for r in await kc_cur.fetchall())

    prefix, prefix_hash = build_cached_prefix(
        skill_markdown=_load_skill("socratic-tutor.md") + "\n\nRespond directly in clean Markdown + KaTeX math with [filename, p. N] citations.",
        course_notation=f"{course['notation_sheet']}\n\nKNOWLEDGE COMPONENTS:\n{kc_catalog}",
        retrieved_passages=passage_strings,
    )

    hist_cur = await db.execute(
        "SELECT role, content_markdown FROM socratic_messages WHERE course_id = ? ORDER BY id DESC LIMIT 8",
        (course_id,),
    )
    hist_rows = list(reversed(await hist_cur.fetchall()))
    history_text = "\n".join(f"{r['role'].upper()}: {r['content_markdown']}" for r in hist_rows)

    var_prompt = (
        f"Active Page: {active_page or 'N/A'}\n"
        f"Recent Dialogue:\n{history_text}\n\n"
        f"Student Message:\n{message}"
    )

    citations = [
        {"source_file": p["source_file"], "page": p["page_number"], "excerpt": p["content"][:160]}
        for p in passages[:3]
    ]

    async for evt in router.stream_generate(
        db,
        task_type="socratic_lecture",
        slot="socratic_hint",
        thinking_level="high",
        static_prefix=prefix,
        prefix_hash=prefix_hash,
        variable_prompt=var_prompt,
        max_output_tokens=2048,
        course_id=course_id,
        problem_id=problem_id,
    ):
        if evt["event"] == "done":
            await db.execute(
                """
                INSERT INTO socratic_messages (
                    course_id, subtopic_id, problem_id, role, content_markdown,
                    citations_json, cost_usd, created_at
                ) VALUES (?, ?, ?, 'assistant', ?, ?, ?, ?)
                """,
                (
                    course_id,
                    subtopic_id,
                    problem_id,
                    evt["full_text"],
                    json.dumps(citations),
                    evt["cost_usd"],
                    utcnow_iso(),
                ),
            )
            await db.commit()
            evt["citations"] = citations
        yield evt
