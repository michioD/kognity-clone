from __future__ import annotations

import json
from typing import Any

from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from app.models import Course, Exercise
from app.services.difficulty_scorer import score_to_tier, tier_to_base_elo
from app.services.llm_router import LLMRouter, build_cached_prefix, llm_router

COURSE_ANCHOR_PROBLEMS: dict[str, list[dict[str, str]]] = {
    "el2805": [
        {
            "tier": "5m",
            "problem": "Compute the discounted return G_0 for reward sequence (1, 0, 2, 4) with gamma = 0.5.",
        },
        {
            "tier": "10m",
            "problem": "Run two full sweeps of Value Iteration on a 3-state stochastic MDP and extract the greedy policy.",
        },
        {
            "tier": "20+m",
            "problem": "Prove that the Bellman optimality operator T* is a gamma-contraction in L_infinity norm and derive the Policy Gradient Theorem with baseline variance reduction.",
        },
    ],
    "sf2863": [
        {
            "tier": "5m",
            "problem": "Compute rho, L, and W_q for an M/M/1 queue with lambda = 3/h and mu = 5/h.",
        },
        {
            "tier": "10m",
            "problem": "Solve the traffic equations and steady-state joint distribution for a 3-node open Jackson queueing network.",
        },
        {
            "tier": "20+m",
            "problem": "Formulate a two-echelon METRIC spare parts optimization model with depot repair turnaround and prove convexity of the EBO curve for marginal allocation.",
        },
    ],
    "computer-hardware": [
        {
            "tier": "5m",
            "problem": "Encode the RV32I R-type instruction 'add x5, x6, x7' into its 32-bit hex word.",
        },
        {
            "tier": "10m",
            "problem": "Trace forwarding paths and stall cycles for a 6-instruction RISC-V sequence in a 5-stage pipeline.",
        },
        {
            "tier": "20+m",
            "problem": "Design a 4-way set-associative L1 cache + TLB lookup datapath with write-back dirty bits and derive exact AMAT across a 2-level memory hierarchy.",
        },
    ],
}

SCORER_SYSTEM_INSTRUCTIONS = (
    "You are a calibrated university exam difficulty ranker. Score each exercise relative to the 3 fixed course "
    "anchor problems (5m Easy, 10m Medium, 20+m Hard). Return ONLY valid JSON matching:\n"
    '{"scores": [{"exercise_id": 123, "difficulty_tier": "5m|10m|20+m", "difficulty_score": 0-100, "reason": "short"}]}'
)


async def calibrate_unscored_bank_batch(
    db: AsyncSession,
    course_id: int | None = None,
    chunk_size: int = 25,
    router: LLMRouter = llm_router,
) -> dict[str, Any]:
    """Group unscored OCR'd exercises into chunks of 25 per course + 3 fixed anchors on the 50%-off Flex/Batch tier."""
    course_query = select(Course)
    if course_id is not None:
        course_query = course_query.where(Course.id == course_id)
    courses = (await db.execute(course_query)).scalars().all()

    total_calibrated = 0
    total_chunks = 0
    total_cost_usd = 0.0
    errors: list[str] = []

    for course in courses:
        unscored = (
            await db.execute(
                select(Exercise)
                .where(
                    Exercise.course_id == course.id,
                    Exercise.difficulty_calibrated.is_(False),
                )
                .order_by(Exercise.id.asc())
            )
        ).scalars().all()

        eligible = [ex for ex in unscored if (ex.problem_markdown or ex.raw_extracted_text).strip()]
        if not eligible:
            continue

        anchors = COURSE_ANCHOR_PROBLEMS.get(course.slug, COURSE_ANCHOR_PROBLEMS["el2805"])
        anchor_text = "\n".join(f"- [{a['tier']}] {a['problem']}" for a in anchors)
        prefix, prefix_hash = build_cached_prefix(
            skill_markdown=SCORER_SYSTEM_INSTRUCTIONS,
            course_notation=f"{course.notation_sheet}\n\nFIXED ANCHOR PROBLEMS:\n{anchor_text}",
            retrieved_passages=[],
        )

        for start in range(0, len(eligible), chunk_size):
            batch = eligible[start : start + chunk_size]
            items_payload = [
                {
                    "exercise_id": ex.id,
                    "title": ex.title,
                    "has_figure": ex.has_figure,
                    "exam_points": ex.exam_points,
                    "subpart_count": ex.subpart_count,
                    "text": (ex.problem_markdown or ex.raw_extracted_text)[:1200],
                }
                for ex in batch
            ]
            variable_prompt = (
                f"Calibrate the following {len(batch)} exercises for {course.code} against the 3 fixed anchors:\n"
                f"{json.dumps(items_payload, ensure_ascii=False)}"
            )

            try:
                res = await router.generate(
                    db,
                    task_type="scorer_batch",
                    slot="scorer",
                    thinking_level="medium",
                    static_prefix=prefix,
                    prefix_hash=prefix_hash,
                    variable_prompt=variable_prompt,
                    max_output_tokens=4096,
                    course_id=course.id,
                )
                total_chunks += 1
                total_cost_usd += res.cost_usd
                scores_list = res.parsed_json.get("scores", [])
                by_id = {ex.id: ex for ex in batch}
                for item in scores_list:
                    eid = int(item.get("exercise_id", -1))
                    ex = by_id.get(eid)
                    if not ex:
                        continue
                    score_val = float(item.get("difficulty_score", ex.difficulty_score))
                    score_val = max(5.0, min(100.0, score_val))
                    tier_val = item.get("difficulty_tier")
                    if tier_val not in ("5m", "10m", "20+m"):
                        tier_val = score_to_tier(score_val)
                    ex.difficulty_score = round(score_val, 2)
                    ex.difficulty_tier = tier_val
                    ex.difficulty_elo = tier_to_base_elo(tier_val)
                    ex.difficulty_calibrated = True
                    total_calibrated += 1
            except Exception as exc:
                errors.append(f"{course.code} chunk {start}: {exc}")

    await db.commit()
    return {
        "calibrated_count": total_calibrated,
        "chunks_processed": total_chunks,
        "total_cost_usd": round(total_cost_usd, 6),
        "errors": errors,
    }
