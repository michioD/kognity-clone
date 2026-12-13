from __future__ import annotations

import hashlib
import json
import time
from typing import Any

import aiosqlite

from app.db import utcnow_iso
from app.services.difficulty_scorer import score_problem_cold_start, tier_to_base_elo
from app.services.drill_generators import generate_drills
from app.services.llm_router import LLMRouter, build_cached_prefix, llm_router


async def get_related_easy_problems(
    db: aiosqlite.Connection,
    *,
    problem_id: int,
    failed_kc_slugs: list[str] | None = None,
    limit: int = 8,
) -> dict[str, Any]:
    """
    Stage 1 & Stage 2 Q-Matrix Remediation Engine ($0, <5ms raw SQL):
    Finds Easy (and Medium) problems across the course sharing KCs or 1-hop prerequisite KCs,
    ranked by:
      Priority(e) = (|KC(e) ∩ KC(h)| / |KC(e)|) * (1 - avg_shared_kc_mastery) * TierBonus(e)
    If `failed_kc_slugs` is provided (Stage 2 from Agent 1), filters strictly to missed KCs.
    """
    t0 = time.perf_counter()
    cur = await db.execute("SELECT id, course_id, title FROM problems WHERE id = ?", (problem_id,))
    prob = await cur.fetchone()
    if prob is None:
        return {"problem_id": problem_id, "items": [], "latency_ms": 0.0, "empty_for_failed_kc": False}

    # Fetch problem's KCs
    kc_cur = await db.execute(
        """
        SELECT kc.id, kc.slug, kc.name, kc.mastery_score
        FROM problem_kcs pk
        JOIN knowledge_components kc ON kc.id = pk.kc_id
        WHERE pk.problem_id = ?
        """,
        (problem_id,),
    )
    prob_kcs = await kc_cur.fetchall()
    if not prob_kcs:
        return {"problem_id": problem_id, "items": [], "latency_ms": round((time.perf_counter() - t0) * 1000, 2), "empty_for_failed_kc": False}

    target_kcs = list(prob_kcs)
    if failed_kc_slugs:
        slug_set = {s.lower() for s in failed_kc_slugs}
        filtered = [k for k in prob_kcs if k["slug"].lower() in slug_set or k["name"].lower() in slug_set]
        if filtered:
            target_kcs = filtered

    target_kc_ids = {k["id"] for k in target_kcs}

    # Include 1-hop prerequisite KCs unless Stage 2 strictly filtered to failed KCs
    expanded_kc_ids = set(target_kc_ids)
    if not failed_kc_slugs and target_kc_ids:
        placeholders = ",".join("?" for _ in target_kc_ids)
        pr_cur = await db.execute(
            f"SELECT prereq_kc_id FROM kc_prereqs WHERE kc_id IN ({placeholders})",
            tuple(target_kc_ids),
        )
        for r in await pr_cur.fetchall():
            expanded_kc_ids.add(r["prereq_kc_id"])

    if not expanded_kc_ids:
        return {"problem_id": problem_id, "items": [], "latency_ms": round((time.perf_counter() - t0) * 1000, 2), "empty_for_failed_kc": True}

    placeholders = ",".join("?" for _ in expanded_kc_ids)
    cand_cur = await db.execute(
        f"""
        SELECT DISTINCT p.id, p.course_id, p.subtopic_id, p.title, p.difficulty_tier,
               p.estimated_minutes, p.conquered, p.earned_credit,
               st.title AS subtopic_title
        FROM problems p
        JOIN problem_kcs pk ON pk.problem_id = p.id
        LEFT JOIN subtopics st ON st.id = p.subtopic_id
        WHERE p.course_id = ?
          AND p.id != ?
          AND p.difficulty_tier IN ('easy', 'medium')
          AND pk.kc_id IN ({placeholders})
        """,
        (prob["course_id"], problem_id, *expanded_kc_ids),
    )
    candidates = await cand_cur.fetchall()
    if not candidates:
        return {
            "problem_id": problem_id,
            "items": [],
            "target_kcs": [dict(k) for k in target_kcs],
            "latency_ms": round((time.perf_counter() - t0) * 1000, 2),
            "empty_for_failed_kc": True,
        }

    cand_ids = [c["id"] for c in candidates]
    c_ph = ",".join("?" for _ in cand_ids)
    ck_cur = await db.execute(
        f"""
        SELECT pk.problem_id, kc.id AS kc_id, kc.slug, kc.name, kc.mastery_score
        FROM problem_kcs pk
        JOIN knowledge_components kc ON kc.id = pk.kc_id
        WHERE pk.problem_id IN ({c_ph})
        """,
        tuple(cand_ids),
    )
    kcs_by_cand: dict[int, list[dict[str, Any]]] = {}
    for r in await ck_cur.fetchall():
        kcs_by_cand.setdefault(r["problem_id"], []).append(dict(r))

    # Load assigned readings for candidate problems
    rd_cur = await db.execute(
        f"""
        SELECT pr.problem_id, pr.doc_id, pr.label, pr.reading_type, pr.start_page, pr.end_page, pr.start_sec
        FROM problem_readings pr
        WHERE pr.problem_id IN ({c_ph})
        """,
        tuple(cand_ids),
    )
    readings_by_cand: dict[int, list[dict[str, Any]]] = {}
    for r in await rd_cur.fetchall():
        readings_by_cand.setdefault(r["problem_id"], []).append(dict(r))

    ranked = []
    for c in candidates:
        c_kcs = kcs_by_cand.get(c["id"], [])
        if not c_kcs:
            continue
        shared = [k for k in c_kcs if k["kc_id"] in expanded_kc_ids]
        if failed_kc_slugs:
            # Strict Stage 2 filter: candidate must cover at least one failed KC
            shared_failed = [k for k in c_kcs if k["kc_id"] in target_kc_ids]
            if not shared_failed:
                continue
            shared = shared_failed
        if not shared:
            continue

        purity_ratio = len(shared) / max(1, len(c_kcs))
        avg_shared_mastery = sum(float(k["mastery_score"]) for k in shared) / len(shared)
        tier_bonus = 2.0 if c["difficulty_tier"] == "easy" else 0.9
        # Slightly boost pure single-KC Easy problems
        single_kc_bonus = 1.25 if len(c_kcs) == 1 and c["difficulty_tier"] == "easy" else 1.0
        priority = purity_ratio * max(0.05, 1.0 - avg_shared_mastery) * tier_bonus * single_kc_bonus

        ranked.append(
            {
                "problem_id": c["id"],
                "title": c["title"],
                "difficulty_tier": c["difficulty_tier"],
                "estimated_minutes": c["estimated_minutes"],
                "subtopic_id": c["subtopic_id"],
                "subtopic_title": c["subtopic_title"],
                "conquered": bool(c["conquered"]),
                "priority_score": round(priority, 4),
                "shared_kcs": [k["name"] for k in shared],
                "shared_kc_slugs": [k["slug"] for k in shared],
                "readings": readings_by_cand.get(c["id"], []),
            }
        )

    ranked.sort(key=lambda x: (-x["priority_score"], 0 if x["difficulty_tier"] == "easy" else 1, x["problem_id"]))
    has_easy = any(item["difficulty_tier"] == "easy" for item in ranked)
    return {
        "problem_id": problem_id,
        "items": ranked[:limit],
        "target_kcs": [dict(k) for k in target_kcs],
        "latency_ms": round((time.perf_counter() - t0) * 1000, 2),
        "empty_for_failed_kc": not has_easy,
    }


async def generate_micro_drills_stage3(
    db: aiosqlite.Connection,
    *,
    problem_id: int,
    kc_slug: str | None = None,
    router: LLMRouter = llm_router,
) -> list[dict[str, Any]]:
    """
    Stage 3 Empty-Bank Micro-Drill Fallback:
    1. Try deterministic Python drill generator ($0) matching the course/subtopic/KC.
    2. Otherwise run a single one-time gemini-4-hydrogen (medium) call grounded in the
       problem's assigned reading slice to create 2 isolated Easy problems and save permanently.
    """
    cur = await db.execute(
        """
        SELECT p.*, c.slug AS course_slug, c.notation_sheet, st.slug AS subtopic_slug
        FROM problems p
        JOIN courses c ON c.id = p.course_id
        LEFT JOIN subtopics st ON st.id = p.subtopic_id
        WHERE p.id = ?
        """,
        (problem_id,),
    )
    prob = await cur.fetchone()
    if prob is None:
        return []

    now_iso = utcnow_iso()
    created_items: list[dict[str, Any]] = []

    # Step 1: Try deterministic $0 drill generator first
    try:
        drills = generate_drills(
            course_slug=prob["course_slug"],
            subtopic_slug=prob["subtopic_slug"],
            difficulty_tier="easy",
            count=2,
            seed=problem_id * 17 + 5,
        )
    except ValueError:
        drills = []

    if drills:
        kc_cur = await db.execute(
            "SELECT id, slug FROM knowledge_components WHERE course_id = ?",
            (prob["course_id"],),
        )
        kc_map = {r["slug"]: r["id"] for r in await kc_cur.fetchall()}
        for d in drills:
            h = hashlib.sha256(f"micro:{prob['course_id']}:{d.source_hash}".encode()).hexdigest()[:32]
            ex_cur = await db.execute("SELECT id FROM problems WHERE course_id = ? AND source_hash = ?", (prob["course_id"], h))
            if await ex_cur.fetchone():
                continue
            ins = await db.execute(
                """
                INSERT INTO problems (
                    course_id, topic_id, subtopic_id, source_type, title, problem_markdown,
                    ocr_status, chapter_notation, difficulty_tier, estimated_minutes, review_mode,
                    difficulty_score, difficulty_elo, difficulty_calibrated, deterministic_answer_json,
                    drill_family, source_hash, created_at, updated_at
                ) VALUES (?, ?, ?, 'drill', ?, ?, 'not_needed', ?, 'easy', ?, 'full', ?, ?, 1, ?, ?, ?, ?, ?)
                """,
                (
                    prob["course_id"],
                    prob["topic_id"],
                    prob["subtopic_id"],
                    d.title,
                    d.problem_markdown,
                    d.chapter_notation,
                    d.estimated_minutes,
                    d.difficulty_score,
                    tier_to_base_elo("easy"),
                    json.dumps(d.deterministic_answer),
                    d.drill_family,
                    h,
                    now_iso,
                    now_iso,
                ),
            )
            new_pid = ins.lastrowid
            for ks in d.kc_slugs:
                if ks in kc_map:
                    await db.execute(
                        "INSERT OR IGNORE INTO problem_kcs (problem_id, kc_id, role) VALUES (?, ?, 'primary')",
                        (new_pid, kc_map[ks]),
                    )
            await db.execute(
                """
                INSERT INTO reference_solutions (
                    problem_id, variant_id, status, model_used, thinking_level, solution_markdown,
                    steps_json, final_answer, acceptable_equivalents_json, rubric_json,
                    sympy_code, sympy_verified, sympy_stdout, completed_at, created_at
                ) VALUES (?, 0, 'READY', 'deterministic-generator', 'none', ?, ?, ?, ?, ?, ?, 1, 'VERIFIED: OK', ?, ?)
                """,
                (
                    new_pid,
                    d.solution_markdown,
                    json.dumps(d.steps),
                    d.final_answer,
                    json.dumps(d.acceptable_equivalents),
                    json.dumps(d.rubric),
                    d.sympy_code,
                    now_iso,
                    now_iso,
                ),
            )
            created_items.append({"problem_id": new_pid, "title": d.title, "difficulty_tier": "easy"})
        await db.commit()
        if created_items:
            return created_items

    # Step 2: Single one-time LLM micro-drill generation via gemini-4-hydrogen (medium)
    kc_cur = await db.execute(
        """
        SELECT kc.id, kc.slug, kc.name
        FROM problem_kcs pk
        JOIN knowledge_components kc ON kc.id = pk.kc_id
        WHERE pk.problem_id = ?
        """,
        (problem_id,),
    )
    prob_kcs = await kc_cur.fetchall()
    target_kc = next((k for k in prob_kcs if kc_slug and k["slug"] == kc_slug), prob_kcs[0] if prob_kcs else None)
    if target_kc is None:
        return []

    passage_cur = await db.execute(
        "SELECT source_file, page_number, content FROM course_passages WHERE course_id = ? LIMIT 3",
        (prob["course_id"],),
    )
    passages = [f"[{r['source_file']} p.{r['page_number']}]\n{r['content']}" for r in await passage_cur.fetchall()]

    prefix, prefix_hash = build_cached_prefix(
        skill_markdown=(
            "Create 2 isolated Easy (single-KC) foundational micro-drill problems targeting the specified Knowledge Component. "
            'Return JSON: {"drills": [{"title": "...", "problem_markdown": "...", "estimated_minutes": 5}]}'
        ),
        course_notation=prob["notation_sheet"] or "",
        retrieved_passages=passages,
    )
    var_prompt = (
        f"Target Knowledge Component: {target_kc['name']} ({target_kc['slug']})\n"
        f"Original Hard Problem: {prob['title']}\n\nGenerate 2 focused Easy warm-up drills."
    )
    res = await router.generate(
        db,
        task_type="micro_drill_fallback",
        slot="grader_standard",
        thinking_level="medium",
        static_prefix=prefix,
        prefix_hash=prefix_hash,
        variable_prompt=var_prompt,
        max_output_tokens=2048,
        course_id=prob["course_id"],
        problem_id=problem_id,
    )
    for idx, item in enumerate((res.parsed_json or {}).get("drills", [])[:2]):
        title = str(item.get("title") or f"{target_kc['name']} Warm-up #{idx + 1}")
        md = str(item.get("problem_markdown") or "").strip()
        if not md:
            continue
        cold = score_problem_cold_start(md, kc_count=1)
        h = hashlib.sha256(f"llm-micro:{problem_id}:{target_kc['slug']}:{md}".encode()).hexdigest()[:32]
        ins = await db.execute(
            """
            INSERT OR IGNORE INTO problems (
                course_id, topic_id, subtopic_id, source_type, title, problem_markdown,
                ocr_status, chapter_notation, difficulty_tier, estimated_minutes, review_mode,
                difficulty_score, difficulty_elo, source_hash, created_at, updated_at
            ) VALUES (?, ?, ?, 'micro_drill', ?, ?, 'not_needed', ?, 'easy', ?, 'full', ?, ?, ?, ?, ?)
            """,
            (
                prob["course_id"],
                prob["topic_id"],
                prob["subtopic_id"],
                title,
                md,
                prob["chapter_notation"],
                int(item.get("estimated_minutes") or cold.estimated_minutes),
                cold.difficulty_score,
                tier_to_base_elo("easy"),
                h,
                now_iso,
                now_iso,
            ),
        )
        if ins.lastrowid:
            await db.execute(
                "INSERT OR IGNORE INTO problem_kcs (problem_id, kc_id, role) VALUES (?, ?, 'primary')",
                (ins.lastrowid, target_kc["id"]),
            )
            created_items.append({"problem_id": ins.lastrowid, "title": title, "difficulty_tier": "easy"})

    await db.commit()
    return created_items
