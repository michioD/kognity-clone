from __future__ import annotations

import json
import math
from datetime import datetime, timedelta, timezone
from typing import Any, Literal

from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from app.models import Topic, utcnow

# FSRS-6 decay parameter (w20 default in FSRS-6 is ~0.1542; d > 0)
FSRS6_DECAY = 0.2
FSRS6_FACTOR = math.pow(0.9, -1.0 / FSRS6_DECAY) - 1.0

# Stability gain multiplier by difficulty tier: 5m < 10m < 20+m
TIER_STABILITY_WEIGHT = {
    "5m": 1.0,
    "10m": 1.45,
    "20+m": 2.1,
}


def compute_retrievability(
    stability_days: float,
    last_reviewed_at: datetime | None,
    now: datetime | None = None,
    simulate_days: float = 0.0,
    decay: float = FSRS6_DECAY,
) -> float:
    """
    FSRS-6 power-law forgetting curve:
      R(t, S) = (1 + factor * t / S)^(-d),  factor = 0.9^(-1/d) - 1
    """
    if last_reviewed_at is None:
        return 0.0

    current = now or utcnow()
    if last_reviewed_at.tzinfo is None:
        last_reviewed_at = last_reviewed_at.replace(tzinfo=timezone.utc)
    if current.tzinfo is None:
        current = current.replace(tzinfo=timezone.utc)

    elapsed_days = max(0.0, (current - last_reviewed_at).total_seconds() / 86400.0) + max(0.0, simulate_days)
    s = max(0.1, float(stability_days))
    factor = math.pow(0.9, -1.0 / decay) - 1.0
    r = math.pow(1.0 + factor * (elapsed_days / s), -decay)
    return round(max(0.0, min(1.0, r)), 4)


def retrievability_color(r: float) -> Literal["emerald", "amber", "crimson"]:
    if r >= 0.85:
        return "emerald"
    if r >= 0.65:
        return "amber"
    return "crimson"


def score_to_fsrs_rating(score: float, is_correct: bool) -> int:
    """Map graded score [0..1] to FSRS rating: 1=Again, 2=Hard, 3=Good, 4=Easy."""
    if not is_correct and score < 0.5:
        return 1
    if score < 0.8:
        return 2
    if score < 0.98:
        return 3
    return 4


def update_fsrs_state(
    *,
    difficulty: float,
    stability: float,
    reps: int,
    lapses: int,
    last_reviewed_at: datetime | None,
    rating: int,
    difficulty_tier: str = "10m",
    credit_fraction: float = 1.0,
    now: datetime | None = None,
) -> dict[str, Any]:
    """Update FSRS-6 state (D in [1,10], S in days) weighted by exercise tier and FIRe credit fraction."""
    current = now or utcnow()
    tier_weight = TIER_STABILITY_WEIGHT.get(difficulty_tier, 1.0)
    frac = max(0.05, min(1.0, credit_fraction))

    d = max(1.0, min(10.0, float(difficulty)))
    s = max(0.2, float(stability))
    r = compute_retrievability(s, last_reviewed_at, now=current) if last_reviewed_at else 0.5

    if rating == 1:  # Again (lapse)
        new_d = min(10.0, d + 0.85 * frac)
        new_s = max(0.4, s * (0.35 + 0.65 * (1.0 - frac)))
        new_lapses = lapses + (1 if frac >= 0.99 else 0)
        new_reps = reps + (1 if frac >= 0.99 else 0)
    else:
        # Difficulty mean-reversion + rating delta
        d_delta = {2: 0.35, 3: -0.15, 4: -0.55}.get(rating, 0.0)
        new_d = max(1.0, min(10.0, 0.92 * (d + d_delta * frac) + 0.08 * 5.0))

        # First review vs subsequent recall stability growth
        if reps == 0 and last_reviewed_at is None:
            base_s = {2: 1.5, 3: 3.5, 4: 6.5}.get(rating, 3.0)
            new_s = max(s, base_s * tier_weight * frac)
        else:
            # FSRS-6 inspired retrievability-boosted stability increase
            rating_mult = {2: 0.85, 3: 1.0, 4: 1.35}.get(rating, 1.0)
            difficulty_factor = max(0.15, (11.0 - new_d) / 6.0)
            retrievability_bonus = math.exp(1.2 * (1.0 - r))
            gain = 1.0 + 0.55 * difficulty_factor * math.pow(s, -0.18) * retrievability_bonus * rating_mult * tier_weight
            # Blend full growth with FIRe credit fraction
            effective_mult = 1.0 + (gain - 1.0) * frac
            new_s = min(365.0, s * effective_mult)

        new_lapses = lapses
        new_reps = reps + (1 if frac >= 0.99 else 0)

    return {
        "fsrs_difficulty": round(new_d, 4),
        "fsrs_stability": round(new_s, 4),
        "fsrs_reps": new_reps,
        "fsrs_lapses": new_lapses,
        "fsrs_last_reviewed_at": current,
    }


async def apply_review_with_fire(
    db: AsyncSession,
    *,
    topic_id: int,
    score: float,
    is_correct: bool,
    difficulty_tier: str,
    now: datetime | None = None,
) -> list[dict[str, Any]]:
    """
    Apply FSRS-6 review update to the target topic and propagate fractional FIRe review credit
    down prerequisite DAG edges when the advanced topic is conquered (is_correct == True).
    """
    current = now or utcnow()
    target = (await db.execute(select(Topic).where(Topic.id == topic_id))).scalar_one_or_none()
    if target is None:
        return []

    rating = score_to_fsrs_rating(score, is_correct)
    updates: list[dict[str, Any]] = []

    # 1. Direct update on target topic
    primary = update_fsrs_state(
        difficulty=target.fsrs_difficulty,
        stability=target.fsrs_stability,
        reps=target.fsrs_reps,
        lapses=target.fsrs_lapses,
        last_reviewed_at=target.fsrs_last_reviewed_at,
        rating=rating,
        difficulty_tier=difficulty_tier,
        credit_fraction=1.0,
        now=current,
    )
    target.fsrs_difficulty = primary["fsrs_difficulty"]
    target.fsrs_stability = primary["fsrs_stability"]
    target.fsrs_reps = primary["fsrs_reps"]
    target.fsrs_lapses = primary["fsrs_lapses"]
    target.fsrs_last_reviewed_at = primary["fsrs_last_reviewed_at"]
    if is_correct:
        target.flagged_weak = False
    updates.append({"topic_slug": target.slug, "credit": 1.0, "new_stability": target.fsrs_stability})

    # 2. FIRe fractional credit propagation down prerequisite DAG edges on conquest
    if is_correct:
        all_course_topics = (
            await db.execute(select(Topic).where(Topic.course_id == target.course_id))
        ).scalars().all()
        by_slug = {t.slug: t for t in all_course_topics}

        visited = {target.slug}
        frontier: list[tuple[Topic, float]] = [(target, 1.0)]

        while frontier:
            node, parent_credit = frontier.pop(0)
            try:
                prereqs = json.loads(node.prereq_slugs_json or "[]")
            except Exception:
                prereqs = []
            for pslug in prereqs:
                if pslug in visited or pslug not in by_slug:
                    continue
                visited.add(pslug)
                child_credit = round(parent_credit * 0.45, 3)
                if child_credit < 0.1:
                    continue
                ptopic = by_slug[pslug]
                propagated = update_fsrs_state(
                    difficulty=ptopic.fsrs_difficulty,
                    stability=ptopic.fsrs_stability,
                    reps=ptopic.fsrs_reps,
                    lapses=ptopic.fsrs_lapses,
                    last_reviewed_at=ptopic.fsrs_last_reviewed_at,
                    rating=max(3, rating),
                    difficulty_tier=difficulty_tier,
                    credit_fraction=child_credit,
                    now=current,
                )
                ptopic.fsrs_difficulty = propagated["fsrs_difficulty"]
                ptopic.fsrs_stability = propagated["fsrs_stability"]
                ptopic.fsrs_last_reviewed_at = propagated["fsrs_last_reviewed_at"]
                updates.append(
                    {
                        "topic_slug": ptopic.slug,
                        "credit": child_credit,
                        "new_stability": ptopic.fsrs_stability,
                    }
                )
                frontier.append((ptopic, child_credit))

    await db.flush()
    return updates


def rank_daily_practice_queue(
    topics: list[Topic],
    simulate_days: float = 0.0,
    now: datetime | None = None,
) -> list[tuple[Topic, float]]:
    """Rank topics by lowest live Retrievability R (flagged weak topics break ties first)."""
    scored = [
        (
            t,
            compute_retrievability(
                t.fsrs_stability,
                t.fsrs_last_reviewed_at,
                now=now,
                simulate_days=simulate_days,
            ),
        )
        for t in topics
    ]
    scored.sort(key=lambda pair: (pair[1], 0 if pair[0].flagged_weak else 1, pair[0].order_index))
    return scored
