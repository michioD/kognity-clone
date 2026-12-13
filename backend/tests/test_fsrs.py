from __future__ import annotations

from datetime import timedelta
import pytest
from sqlalchemy.ext.asyncio import AsyncSession

from app.models import Course, Topic, utcnow
from app.services.fsrs import (
    apply_review_with_fire,
    compute_retrievability,
    rank_daily_practice_queue,
    retrievability_color,
    update_fsrs_state,
)


def test_fsrs6_retrievability_curve_and_colors():
    now = utcnow()
    # At t = 0, R = 1.0 (emerald)
    r0 = compute_retrievability(stability_days=10.0, last_reviewed_at=now, now=now)
    assert r0 == 1.0
    assert retrievability_color(r0) == "emerald"

    # By definition of FSRS-6 stability S, at t = S days, R(S, S) == 0.90!
    r_at_s = compute_retrievability(stability_days=10.0, last_reviewed_at=now - timedelta(days=10), now=now)
    assert abs(r_at_s - 0.90) < 0.002

    # Simulated +30 days must strictly decay R into amber (S=5) and crimson (S=2)
    r_amber = compute_retrievability(stability_days=5.0, last_reviewed_at=now, now=now, simulate_days=30.0)
    assert 0.65 <= r_amber < 0.85
    assert retrievability_color(r_amber) == "amber"

    r_crimson = compute_retrievability(stability_days=2.0, last_reviewed_at=now, now=now, simulate_days=30.0)
    assert r_crimson < 0.65
    assert retrievability_color(r_crimson) == "crimson"


def test_stability_gain_weighted_by_difficulty_tier():
    now = utcnow()
    common = dict(difficulty=5.0, stability=3.0, reps=2, lapses=0, last_reviewed_at=now - timedelta(days=3), rating=3, now=now)
    s_5m = update_fsrs_state(**common, difficulty_tier="5m")["fsrs_stability"]
    s_10m = update_fsrs_state(**common, difficulty_tier="10m")["fsrs_stability"]
    s_20m = update_fsrs_state(**common, difficulty_tier="20+m")["fsrs_stability"]
    assert s_5m < s_10m < s_20m


@pytest.mark.asyncio
async def test_fire_propagates_credit_down_prereq_dag_and_ranks_queue(db_session: AsyncSession):
    course = Course(slug="el2805", code="EL2805", title="RL")
    db_session.add(course)
    await db_session.flush()

    t_root = Topic(course_id=course.id, slug="markov-chains", title="Markov Chains", order_index=0, prereq_slugs_json="[]")
    t_mid = Topic(course_id=course.id, slug="mdps", title="MDPs", order_index=1, prereq_slugs_json='["markov-chains"]')
    t_adv = Topic(course_id=course.id, slug="dp", title="DP", order_index=2, prereq_slugs_json='["mdps"]')
    db_session.add_all([t_root, t_mid, t_adv])
    await db_session.commit()

    updates = await apply_review_with_fire(
        db_session,
        topic_id=t_adv.id,
        score=1.0,
        is_correct=True,
        difficulty_tier="20+m",
    )
    await db_session.commit()

    # Credit should hit dp (1.0), mdps (0.45), markov-chains (0.203)
    slugs_updated = [u["topic_slug"] for u in updates]
    assert slugs_updated == ["dp", "mdps", "markov-chains"]
    await db_session.refresh(t_root)
    await db_session.refresh(t_mid)
    await db_session.refresh(t_adv)
    assert t_adv.fsrs_stability > t_mid.fsrs_stability > 0
    assert t_root.fsrs_last_reviewed_at is not None

    # Queue ranks lowest R first under +20 days simulation
    ranked = rank_daily_practice_queue([t_adv, t_mid, t_root], simulate_days=20.0)
    assert ranked[0][1] <= ranked[1][1] <= ranked[2][1]
