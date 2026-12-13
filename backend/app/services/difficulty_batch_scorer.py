from __future__ import annotations

import json
from typing import Any

import aiosqlite

from app.services.difficulty_scorer import compute_review_mode, tier_to_base_elo
from app.services.llm_router import LLMRouter, build_cached_prefix, llm_router

COURSE_ANCHORS: dict[str, list[dict[str, str]]] = {
    "el2805": [
        {"tier": "easy", "problem": "Compute discounted return G_0 for (1, 0, 2, 4) with gamma = 0.5."},
        {"tier": "medium", "problem": "Run two sweeps of Value Iteration on a 3-state stochastic MDP."},
        {"tier": "hard", "problem": "Prove Bellman optimality T* is a gamma-contraction and derive Policy Gradient Theorem."},
    ],
    "sf2863": [
        {"tier": "easy", "problem": "Compute rho, L, and W_q for an M/M/1 queue with lambda=3, mu=5."},
        {"tier": "medium", "problem": "Solve traffic equations for a 3-node open Jackson network."},
        {"tier": "hard", "problem": "Formulate two-echelon METRIC spare parts optimization and prove EBO convexity."},
    ],
    "id1200": [
        {"tier": "easy", "problem": "Compute SJF average waiting time for 3 processes."},
        {"tier": "medium", "problem": "Compute TLB Effective Access Time with page fault handling."},
        {"tier": "hard", "problem": "Prove Banker's algorithm safety invariant and trace multi-resource allocation."},
    ],
    "computer-hardware": [
        {"tier": "easy", "problem": "Encode RV32I R-type 'add x5, x6, x7' into 32-bit hex."},
        {"tier": "medium", "problem": "Trace forwarding and load-use stall cycles in a 5-stage pipeline."},
        {"tier": "hard", "problem": "Design 4-way set-associative L1 cache + TLB lookup datapath and derive AMAT."},
    ],
}

SCORER_SYSTEM = (
    "You are a calibrated university STEM difficulty ranker. Score conceptual difficulty ('easy'|'medium'|'hard') "
    "independently of expected procedural clock time ('estimated_minutes'). Return ONLY valid JSON:\n"
    '{"scores": [{"problem_id": 123, "difficulty_tier": "easy|medium|hard", "estimated_minutes": 10, "difficulty_score": 0-100}]}'
)


async def calibrate_unscored_bank_batch(
    db: aiosqlite.Connection,
    course_id: int | None = None,
    chunk_size: int = 25,
    router: LLMRouter = llm_router,
) -> dict[str, Any]:
    """Group unscored problems into 25-question chunks per course + 3 fixed anchors on 50%-off Flex/Batch tier."""
    if course_id is not None:
        c_cur = await db.execute("SELECT * FROM courses WHERE id = ?", (course_id,))
    else:
        c_cur = await db.execute("SELECT * FROM courses ORDER BY id ASC")
    courses = await c_cur.fetchall()

    calibrated = 0
    chunks = 0
    total_cost = 0.0
    errors: list[str] = []

    for course in courses:
        p_cur = await db.execute(
            """
            SELECT p.*, (SELECT COUNT(*) FROM problem_kcs pk WHERE pk.problem_id = p.id) AS kc_count
            FROM problems p
            WHERE p.course_id = ? AND p.difficulty_calibrated = 0
            ORDER BY p.id ASC
            """,
            (course["id"],),
        )
        rows = [dict(r) for r in await p_cur.fetchall()]
        eligible = [r for r in rows if (r["problem_markdown"] or r["raw_extracted_text"]).strip()]
        if not eligible:
            continue

        anchors = COURSE_ANCHORS.get(course["slug"], COURSE_ANCHORS["el2805"])
        anchor_text = "\n".join(f"- [{a['tier']}] {a['problem']}" for a in anchors)
        prefix, prefix_hash = build_cached_prefix(
            skill_markdown=SCORER_SYSTEM,
            course_notation=f"{course['notation_sheet']}\n\nFIXED ANCHOR PROBLEMS:\n{anchor_text}",
            retrieved_passages=[],
        )

        for start in range(0, len(eligible), chunk_size):
            batch = eligible[start : start + chunk_size]
            payload = [
                {
                    "problem_id": p["id"],
                    "title": p["title"],
                    "kc_count": p["kc_count"],
                    "has_figure": bool(p["has_figure"]),
                    "exam_points": p["exam_points"],
                    "subpart_count": p["subpart_count"],
                    "text": (p["problem_markdown"] or p["raw_extracted_text"])[:1200],
                }
                for p in batch
            ]
            var_prompt = f"Calibrate these {len(batch)} problems for {course['code']}:\n{json.dumps(payload)}"
            try:
                res = await router.generate(
                    db,
                    task_type="scorer_batch",
                    slot="scorer",
                    thinking_level="medium",
                    static_prefix=prefix,
                    prefix_hash=prefix_hash,
                    variable_prompt=var_prompt,
                    max_output_tokens=4096,
                    course_id=course["id"],
                )
                chunks += 1
                total_cost += res.cost_usd
                by_id = {p["id"]: p for p in batch}
                for item in (res.parsed_json or {}).get("scores", []):
                    pid = int(item.get("problem_id", -1))
                    orig = by_id.get(pid)
                    if not orig:
                        continue
                    tier = item.get("difficulty_tier")
                    if tier not in ("easy", "medium", "hard"):
                        tier = orig["difficulty_tier"]
                    if int(orig["kc_count"]) <= 1 and tier == "hard":
                        tier = "medium"
                    est_min = max(2, min(60, int(item.get("estimated_minutes") or orig["estimated_minutes"])))
                    score = max(5.0, min(100.0, float(item.get("difficulty_score") or orig["difficulty_score"])))
                    rmode = compute_review_mode(max(1, int(orig["kc_count"])), est_min)
                    await db.execute(
                        """
                        UPDATE problems SET
                            difficulty_tier = ?, estimated_minutes = ?, review_mode = ?,
                            difficulty_score = ?, difficulty_elo = ?, difficulty_calibrated = 1
                        WHERE id = ?
                        """,
                        (tier, est_min, rmode, round(score, 2), tier_to_base_elo(tier), pid),
                    )
                    calibrated += 1
            except Exception as exc:
                errors.append(f"{course['code']} chunk {start}: {exc}")

    await db.commit()
    return {
        "calibrated_count": calibrated,
        "chunks_processed": chunks,
        "total_cost_usd": round(total_cost, 6),
        "errors": errors,
    }
