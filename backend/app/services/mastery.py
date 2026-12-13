from __future__ import annotations

import math
from datetime import datetime, timedelta, timezone
from typing import Any, Literal

import aiosqlite

from app.db import parse_iso, utcnow_iso

FSRS6_DECAY = 0.2
FSRS6_FACTOR = math.pow(0.9, -1.0 / FSRS6_DECAY) - 1.0

DIFFICULTY_WEIGHTS: dict[str, float] = {
    "easy": 1.0,
    "medium": 2.0,
    "hard": 4.0,
}

TIER_STABILITY_MULT: dict[str, float] = {
    "easy": 1.0,
    "medium": 1.45,
    "hard": 2.1,
}


def compute_retrievability(
    stability_days: float,
    last_reviewed_at: str | datetime | None,
    now: datetime | None = None,
    simulate_days: float = 0.0,
    decay: float = FSRS6_DECAY,
) -> float:
    """
    FSRS-6 power-law forgetting curve:
      R(t, S) = (1 + factor * t / S)^(-d),  factor = 0.9^(-1/d) - 1
    """
    if not last_reviewed_at:
        return 0.0
    dt = parse_iso(last_reviewed_at) if isinstance(last_reviewed_at, str) else last_reviewed_at
    if dt is None:
        return 0.0
    if dt.tzinfo is None:
        dt = dt.replace(tzinfo=timezone.utc)
    cur = now or datetime.now(timezone.utc)
    if cur.tzinfo is None:
        cur = cur.replace(tzinfo=timezone.utc)

    elapsed_days = max(0.0, (cur - dt).total_seconds() / 86400.0) + max(0.0, simulate_days)
    s = max(0.1, float(stability_days))
    factor = math.pow(0.9, -1.0 / decay) - 1.0
    r = math.pow(1.0 + factor * (elapsed_days / s), -decay)
    return round(max(0.0, min(1.0, r)), 4)


def mastery_color(pct_or_ratio: float) -> Literal["emerald", "amber", "crimson"]:
    pct = pct_or_ratio * 100.0 if pct_or_ratio <= 1.0 else pct_or_ratio
    if pct >= 85.0:
        return "emerald"
    if pct >= 65.0:
        return "amber"
    return "crimson"


def earned_credit_from_attempts(attempts_to_solve: int, solution_revealed: bool = False) -> float:
    """
    Per-Problem Earned Credit (E_p) tied to the 3-attempt rule:
      - 1–2 attempts (0 hints): E_p = 1.00
      - 3–5 attempts (1 hint/step): E_p = 0.75
      - 6–8 attempts (2 hints/steps): E_p = 0.50
      - 9+ attempts or solution revealed: E_p = 0.25
    """
    if solution_revealed or attempts_to_solve >= 9:
        return 0.25
    if attempts_to_solve >= 6:
        return 0.50
    if attempts_to_solve >= 3:
        return 0.75
    return 1.00


def credit_to_fsrs_rating(earned_credit: float, is_correct: bool) -> int:
    if not is_correct or earned_credit <= 0.25:
        return 1  # Again
    if earned_credit <= 0.75:
        return 2  # Hard
    return 3 if earned_credit < 1.0 else 4  # Good / Easy


def update_fsrs_state(
    *,
    difficulty: float,
    stability: float,
    reps: int,
    lapses: int,
    last_reviewed_at: str | datetime | None,
    rating: int,
    difficulty_tier: str = "medium",
    credit_fraction: float = 1.0,
    now: datetime | None = None,
) -> dict[str, Any]:
    cur = now or datetime.now(timezone.utc)
    tier_mult = TIER_STABILITY_MULT.get(difficulty_tier, 1.0)
    frac = max(0.05, min(1.0, credit_fraction))

    d = max(1.0, min(10.0, float(difficulty)))
    s = max(0.2, float(stability))
    r = compute_retrievability(s, last_reviewed_at, now=cur) if last_reviewed_at else 0.5

    if rating == 1:
        new_d = min(10.0, d + 0.85 * frac)
        new_s = max(0.4, s * (0.35 + 0.65 * (1.0 - frac)))
        new_lapses = lapses + (1 if frac >= 0.99 else 0)
        new_reps = reps + (1 if frac >= 0.99 else 0)
    else:
        d_delta = {2: 0.30, 3: -0.15, 4: -0.50}.get(rating, 0.0)
        new_d = max(1.0, min(10.0, 0.92 * (d + d_delta * frac) + 0.08 * 5.0))
        if reps == 0 and not last_reviewed_at:
            base_s = {2: 1.5, 3: 4.0, 4: 7.0}.get(rating, 3.5)
            new_s = max(s, base_s * tier_mult * frac)
        else:
            rating_mult = {2: 0.85, 3: 1.05, 4: 1.35}.get(rating, 1.0)
            diff_factor = max(0.15, (11.0 - new_d) / 6.0)
            r_bonus = math.exp(1.1 * (1.0 - r))
            gain = 1.0 + 0.55 * diff_factor * math.pow(s, -0.18) * r_bonus * rating_mult * tier_mult
            new_s = min(365.0, s * (1.0 + (gain - 1.0) * frac))
        new_lapses = lapses
        new_reps = reps + (1 if frac >= 0.99 else 0)

    return {
        "fsrs_difficulty": round(new_d, 4),
        "fsrs_stability": round(new_s, 4),
        "fsrs_reps": new_reps,
        "fsrs_lapses": new_lapses,
        "fsrs_last_reviewed_at": cur.isoformat(),
    }


def compute_subtopic_mastery(
    problem_rows: list[dict[str, Any]],
    simulate_days: float = 0.0,
    now: datetime | None = None,
) -> dict[str, Any]:
    """
    Subtopic mastery with weights (Easy=1, Medium=2, Hard=4) and strict tier ceilings:
      - Only Easy solved -> capped at 40%
      - Easy + Medium solved (no Hard) -> capped at 75%
      - Hard solved -> unlocks 76%–100%
    """
    if not problem_rows:
        return {
            "mastery_pct": 0.0,
            "easy_conquered": 0,
            "easy_total": 0,
            "medium_conquered": 0,
            "medium_total": 0,
            "hard_conquered": 0,
            "hard_total": 0,
            "total_weight": 0.0,
        }

    total_w = 0.0
    weighted_sum = 0.0
    counts = {
        "easy": [0, 0],
        "medium": [0, 0],
        "hard": [0, 0],
    }

    for row in problem_rows:
        tier = row["difficulty_tier"] if row["difficulty_tier"] in DIFFICULTY_WEIGHTS else "medium"
        w = DIFFICULTY_WEIGHTS[tier]
        total_w += w
        counts[tier][1] += 1

        conquered = bool(row["conquered"])
        if conquered:
            counts[tier][0] += 1
            r_p = compute_retrievability(
                row["fsrs_stability"],
                row["fsrs_last_reviewed_at"],
                now=now,
                simulate_days=simulate_days,
            )
            m_p = float(row["earned_credit"]) * r_p
            weighted_sum += w * m_p

    raw_pct = (weighted_sum / total_w) * 100.0 if total_w > 0 else 0.0

    # Strict tier ceilings
    if counts["hard"][0] > 0:
        ceiling = 100.0
    elif counts["medium"][0] > 0:
        ceiling = 75.0
    elif counts["easy"][0] > 0:
        ceiling = 40.0
    else:
        ceiling = 0.0

    capped_pct = round(min(ceiling, raw_pct), 2)
    return {
        "mastery_pct": capped_pct,
        "easy_conquered": counts["easy"][0],
        "easy_total": counts["easy"][1],
        "medium_conquered": counts["medium"][0],
        "medium_total": counts["medium"][1],
        "hard_conquered": counts["hard"][0],
        "hard_total": counts["hard"][1],
        "total_weight": total_w,
    }


async def recompute_course_rollups(
    db: aiosqlite.Connection,
    course_id: int,
    simulate_days: float = 0.0,
) -> None:
    """Recompute denormalized mastery_rollups for all subtopics, topics, and the course."""
    now_dt = datetime.now(timezone.utc)
    now_iso = now_dt.isoformat()

    cur = await db.execute("SELECT id, topic_id, active_seconds FROM subtopics WHERE course_id = ?", (course_id,))
    subtopics = await cur.fetchall()
    cur = await db.execute("SELECT id FROM topics WHERE course_id = ?", (course_id,))
    topics = await cur.fetchall()
    cur = await db.execute(
        """
        SELECT id, topic_id, subtopic_id, difficulty_tier, conquered, earned_credit,
               fsrs_stability, fsrs_last_reviewed_at, active_seconds
        FROM problems WHERE course_id = ?
        """,
        (course_id,),
    )
    problems = [dict(r) for r in await cur.fetchall()]

    probs_by_sub: dict[int, list[dict[str, Any]]] = {}
    for p in problems:
        sid = p["subtopic_id"]
        if sid is not None:
            probs_by_sub.setdefault(sid, []).append(p)

    sub_stats_map: dict[int, dict[str, Any]] = {}
    subs_by_topic: dict[int, list[dict[str, Any]]] = {}

    for st in subtopics:
        sid = st["id"]
        st_probs = probs_by_sub.get(sid, [])
        stats = compute_subtopic_mastery(st_probs, simulate_days=simulate_days, now=now_dt)
        st_active = max(int(st["active_seconds"]), sum(int(p["active_seconds"]) for p in st_probs))
        stats["active_seconds"] = st_active
        sub_stats_map[sid] = stats
        subs_by_topic.setdefault(st["topic_id"], []).append(stats)

        await db.execute(
            """
            INSERT INTO mastery_rollups (
                entity_type, entity_id, mastery_pct, easy_conquered, easy_total,
                medium_conquered, medium_total, hard_conquered, hard_total, active_seconds, updated_at
            ) VALUES ('subtopic', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
            ON CONFLICT(entity_type, entity_id) DO UPDATE SET
                mastery_pct = excluded.mastery_pct,
                easy_conquered = excluded.easy_conquered,
                easy_total = excluded.easy_total,
                medium_conquered = excluded.medium_conquered,
                medium_total = excluded.medium_total,
                hard_conquered = excluded.hard_conquered,
                hard_total = excluded.hard_total,
                active_seconds = excluded.active_seconds,
                updated_at = excluded.updated_at
            """,
            (
                sid,
                stats["mastery_pct"],
                stats["easy_conquered"],
                stats["easy_total"],
                stats["medium_conquered"],
                stats["medium_total"],
                stats["hard_conquered"],
                stats["hard_total"],
                st_active,
                now_iso,
            ),
        )

    course_w = 0.0
    course_w_sum = 0.0
    c_counts = [0, 0, 0, 0, 0, 0, 0]  # ec, et, mc, mt, hc, ht, active_sec

    for t in topics:
        tid = t["id"]
        child_stats = subs_by_topic.get(tid, [])
        t_w = sum(s["total_weight"] for s in child_stats)
        t_pct = (
            round(sum(s["mastery_pct"] * s["total_weight"] for s in child_stats) / t_w, 2)
            if t_w > 0
            else 0.0
        )
        ec = sum(s["easy_conquered"] for s in child_stats)
        et = sum(s["easy_total"] for s in child_stats)
        mc = sum(s["medium_conquered"] for s in child_stats)
        mt = sum(s["medium_total"] for s in child_stats)
        hc = sum(s["hard_conquered"] for s in child_stats)
        ht = sum(s["hard_total"] for s in child_stats)
        act = sum(s["active_seconds"] for s in child_stats)

        course_w += t_w
        course_w_sum += t_pct * t_w
        c_counts[0] += ec
        c_counts[1] += et
        c_counts[2] += mc
        c_counts[3] += mt
        c_counts[4] += hc
        c_counts[5] += ht
        c_counts[6] += act

        await db.execute(
            """
            INSERT INTO mastery_rollups (
                entity_type, entity_id, mastery_pct, easy_conquered, easy_total,
                medium_conquered, medium_total, hard_conquered, hard_total, active_seconds, updated_at
            ) VALUES ('topic', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
            ON CONFLICT(entity_type, entity_id) DO UPDATE SET
                mastery_pct = excluded.mastery_pct,
                easy_conquered = excluded.easy_conquered,
                easy_total = excluded.easy_total,
                medium_conquered = excluded.medium_conquered,
                medium_total = excluded.medium_total,
                hard_conquered = excluded.hard_conquered,
                hard_total = excluded.hard_total,
                active_seconds = excluded.active_seconds,
                updated_at = excluded.updated_at
            """,
            (tid, t_pct, ec, et, mc, mt, hc, ht, act, now_iso),
        )

    course_pct = round(course_w_sum / course_w, 2) if course_w > 0 else 0.0
    await db.execute(
        """
        INSERT INTO mastery_rollups (
            entity_type, entity_id, mastery_pct, easy_conquered, easy_total,
            medium_conquered, medium_total, hard_conquered, hard_total, active_seconds, updated_at
        ) VALUES ('course', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
        ON CONFLICT(entity_type, entity_id) DO UPDATE SET
            mastery_pct = excluded.mastery_pct,
            easy_conquered = excluded.easy_conquered,
            easy_total = excluded.easy_total,
            medium_conquered = excluded.medium_conquered,
            medium_total = excluded.medium_total,
            hard_conquered = excluded.hard_conquered,
            hard_total = excluded.hard_total,
            active_seconds = excluded.active_seconds,
            updated_at = excluded.updated_at
        """,
        (course_id, course_pct, *c_counts, now_iso),
    )


async def apply_problem_review_and_fire(
    db: aiosqlite.Connection,
    *,
    problem_id: int,
    is_correct: bool,
    score: float,
    active_seconds: int = 0,
    now: datetime | None = None,
) -> dict[str, Any]:
    """
    Update problem FSRS-6 state, earned credit E_p from 3-attempt rule,
    propagate FIRe credit from conquered Hard problems down to Easy/Medium problems
    sharing Knowledge Components, update KC mastery scores, and refresh mastery_rollups.
    """
    cur_dt = now or datetime.now(timezone.utc)
    cur = await db.execute("SELECT * FROM problems WHERE id = ?", (problem_id,))
    prob = await cur.fetchone()
    if prob is None:
        return {}

    tier = prob["difficulty_tier"]
    failed_current = int(prob["failed_attempts_current"])
    solution_rev = bool(prob["solution_revealed"])

    if is_correct:
        # Total attempts in this solve session = prior failures + 1 successful solve
        attempts_to_solve = failed_current + 1
        earned_credit = earned_credit_from_attempts(attempts_to_solve, solution_revealed=solution_rev)
        if prob["conquered"] and float(prob["earned_credit"]) > 0 and not solution_rev and failed_current == 0:
            # Clean spaced-repetition review keeps at least 0.75 or improves to 1.0
            earned_credit = max(float(prob["earned_credit"]), earned_credit)
        rating = credit_to_fsrs_rating(earned_credit, True)
        retest_due = None
        if earned_credit <= 0.50:
            days = 1.0 if earned_credit <= 0.25 else 1.5
            retest_due = (cur_dt + timedelta(days=days)).isoformat()
    else:
        earned_credit = float(prob["earned_credit"])
        rating = 1
        retest_due = (cur_dt + timedelta(days=1.0)).isoformat()

    fsrs_next = update_fsrs_state(
        difficulty=float(prob["fsrs_difficulty"]),
        stability=float(prob["fsrs_stability"]),
        reps=int(prob["fsrs_reps"]),
        lapses=int(prob["fsrs_lapses"]),
        last_reviewed_at=prob["fsrs_last_reviewed_at"],
        rating=rating,
        difficulty_tier=tier,
        credit_fraction=1.0,
        now=cur_dt,
    )

    new_conquered = 1 if (is_correct or prob["conquered"]) else 0
    conquered_at = prob["conquered_at"] or (cur_dt.isoformat() if is_correct else None)
    new_failed_current = 0 if is_correct else (failed_current + 1)
    new_clean_solves = (int(prob["variant_clean_solves"]) + 1) if (is_correct and failed_current == 0 and not solution_rev) else int(prob["variant_clean_solves"])
    if not is_correct:
        new_clean_solves = 0

    await db.execute(
        """
        UPDATE problems SET
            earned_credit = ?,
            fsrs_difficulty = ?,
            fsrs_stability = ?,
            fsrs_reps = ?,
            fsrs_lapses = ?,
            fsrs_last_reviewed_at = ?,
            failed_attempts_current = ?,
            conquered = ?,
            conquered_at = ?,
            retest_due_at = ?,
            variant_clean_solves = ?,
            active_seconds = active_seconds + ?,
            updated_at = ?
        WHERE id = ?
        """,
        (
            earned_credit,
            fsrs_next["fsrs_difficulty"],
            fsrs_next["fsrs_stability"],
            fsrs_next["fsrs_reps"],
            fsrs_next["fsrs_lapses"],
            fsrs_next["fsrs_last_reviewed_at"],
            new_failed_current,
            new_conquered,
            conquered_at,
            retest_due,
            new_clean_solves,
            max(0, int(active_seconds)),
            cur_dt.isoformat(),
            problem_id,
        ),
    )

    if prob["subtopic_id"] is not None and active_seconds > 0:
        await db.execute(
            "UPDATE subtopics SET active_seconds = active_seconds + ? WHERE id = ?",
            (int(active_seconds), prob["subtopic_id"]),
        )

    # Update KC mastery scores for KCs attached to this problem
    kc_cur = await db.execute("SELECT kc_id FROM problem_kcs WHERE problem_id = ?", (problem_id,))
    kc_ids = [r["kc_id"] for r in await kc_cur.fetchall()]

    fire_updated: list[int] = []
    # FIRe propagation: conquering a Hard problem cleanly propagates fractional review credit down to Easy/Medium sharing KCs
    if is_correct and tier == "hard" and earned_credit >= 0.75 and kc_ids:
        placeholders = ",".join("?" for _ in kc_ids)
        sib_cur = await db.execute(
            f"""
            SELECT DISTINCT p.*
            FROM problems p
            JOIN problem_kcs pk ON pk.problem_id = p.id
            WHERE pk.kc_id IN ({placeholders})
              AND p.course_id = ?
              AND p.id != ?
              AND p.difficulty_tier IN ('easy', 'medium')
            """,
            (*kc_ids, prob["course_id"], problem_id),
        )
        siblings = await sib_cur.fetchall()
        for sib in siblings:
            sib_state = update_fsrs_state(
                difficulty=float(sib["fsrs_difficulty"]),
                stability=float(sib["fsrs_stability"]),
                reps=int(sib["fsrs_reps"]),
                lapses=int(sib["fsrs_lapses"]),
                last_reviewed_at=sib["fsrs_last_reviewed_at"],
                rating=max(3, rating),
                difficulty_tier=sib["difficulty_tier"],
                credit_fraction=0.45,
                now=cur_dt,
            )
            sib_credit = max(float(sib["earned_credit"]), 0.75 if sib["conquered"] else 0.75)
            await db.execute(
                """
                UPDATE problems SET
                    fsrs_difficulty = ?,
                    fsrs_stability = ?,
                    fsrs_last_reviewed_at = ?,
                    earned_credit = ?,
                    conquered = 1,
                    conquered_at = COALESCE(conquered_at, ?)
                WHERE id = ?
                """,
                (
                    sib_state["fsrs_difficulty"],
                    sib_state["fsrs_stability"],
                    sib_state["fsrs_last_reviewed_at"],
                    sib_credit,
                    cur_dt.isoformat(),
                    sib["id"],
                ),
            )
            fire_updated.append(sib["id"])

    # Refresh KC mastery scores
    for kid in kc_ids:
        p_cur = await db.execute(
            """
            SELECT p.conquered, p.earned_credit, p.fsrs_stability, p.fsrs_last_reviewed_at
            FROM problems p
            JOIN problem_kcs pk ON pk.problem_id = p.id
            WHERE pk.kc_id = ?
            """,
            (kid,),
        )
        kc_probs = await p_cur.fetchall()
        if kc_probs:
            vals = [
                float(r["earned_credit"])
                * compute_retrievability(r["fsrs_stability"], r["fsrs_last_reviewed_at"], now=cur_dt)
                if r["conquered"]
                else 0.0
                for r in kc_probs
            ]
            avg_kc = round(sum(vals) / len(vals), 4)
            await db.execute("UPDATE knowledge_components SET mastery_score = ? WHERE id = ?", (avg_kc, kid))

    await recompute_course_rollups(db, prob["course_id"])
    return {
        "problem_id": problem_id,
        "earned_credit": earned_credit,
        "new_stability": fsrs_next["fsrs_stability"],
        "fire_propagated_ids": fire_updated,
    }


async def get_course_rollups_fast(
    db: aiosqlite.Connection,
    simulate_days: float = 0.0,
) -> list[dict[str, Any]]:
    """
    <5ms single-query indexed read over courses + mastery_rollups + counts when simulate_days == 0.
    Recomputes live decay cleanly when simulate_days > 0.
    """
    if simulate_days == 0.0:
        cur = await db.execute(
            """
            SELECT c.id, c.slug, c.code, c.title, c.description, c.source_folder,
                   COALESCE(mr.mastery_pct, 0.0) AS mastery_pct,
                   COALESCE(mr.easy_conquered, 0) AS easy_conquered,
                   COALESCE(mr.easy_total, 0) AS easy_total,
                   COALESCE(mr.medium_conquered, 0) AS medium_conquered,
                   COALESCE(mr.medium_total, 0) AS medium_total,
                   COALESCE(mr.hard_conquered, 0) AS hard_conquered,
                   COALESCE(mr.hard_total, 0) AS hard_total,
                   COALESCE(mr.active_seconds, 0) AS active_seconds,
                   (SELECT COUNT(*) FROM course_documents cd WHERE cd.course_id = c.id) AS file_count,
                   (SELECT COUNT(*) FROM problems p WHERE p.course_id = c.id) AS problem_count
            FROM courses c
            LEFT JOIN mastery_rollups mr
              ON mr.entity_type = 'course' AND mr.entity_id = c.id
            ORDER BY c.id ASC
            """
        )
        rows = await cur.fetchall()
        return [
            {
                "id": r["id"],
                "slug": r["slug"],
                "code": r["code"],
                "title": r["title"],
                "description": r["description"],
                "source_folder": r["source_folder"],
                "mastery_pct": round(float(r["mastery_pct"]), 2),
                "strength_color": mastery_color(float(r["mastery_pct"])),
                "hours_spent": round(int(r["active_seconds"]) / 3600.0, 2),
                "file_count": int(r["file_count"]),
                "problem_count": int(r["problem_count"]),
                "easy_conquered": int(r["easy_conquered"]),
                "easy_total": int(r["easy_total"]),
                "medium_conquered": int(r["medium_conquered"]),
                "medium_total": int(r["medium_total"]),
                "hard_conquered": int(r["hard_conquered"]),
                "hard_total": int(r["hard_total"]),
            }
            for r in rows
        ]

    # When simulate_days > 0, compute live decayed rollups in memory without mutating persisted table
    now_dt = datetime.now(timezone.utc)
    cur = await db.execute("SELECT id, slug, code, title, description, source_folder FROM courses ORDER BY id ASC")
    courses = await cur.fetchall()
    out = []
    for c in courses:
        cid = c["id"]
        sub_cur = await db.execute("SELECT id, topic_id, active_seconds FROM subtopics WHERE course_id = ?", (cid,))
        subs = await sub_cur.fetchall()
        prob_cur = await db.execute(
            """
            SELECT subtopic_id, difficulty_tier, conquered, earned_credit, fsrs_stability, fsrs_last_reviewed_at, active_seconds
            FROM problems WHERE course_id = ?
            """,
            (cid,),
        )
        probs = [dict(r) for r in await prob_cur.fetchall()]
        doc_cur = await db.execute("SELECT COUNT(*) FROM course_documents WHERE course_id = ?", (cid,))
        file_count = int((await doc_cur.fetchone())[0])

        probs_by_sub: dict[int, list[dict[str, Any]]] = {}
        for p in probs:
            if p["subtopic_id"] is not None:
                probs_by_sub.setdefault(p["subtopic_id"], []).append(p)

        tot_w = 0.0
        w_sum = 0.0
        ec = et = mc = mt = hc = ht = act = 0
        for st in subs:
            st_probs = probs_by_sub.get(st["id"], [])
            s_stats = compute_subtopic_mastery(st_probs, simulate_days=simulate_days, now=now_dt)
            tot_w += s_stats["total_weight"]
            w_sum += s_stats["mastery_pct"] * s_stats["total_weight"]
            ec += s_stats["easy_conquered"]
            et += s_stats["easy_total"]
            mc += s_stats["medium_conquered"]
            mt += s_stats["medium_total"]
            hc += s_stats["hard_conquered"]
            ht += s_stats["hard_total"]
            act += max(int(st["active_seconds"]), sum(int(p["active_seconds"]) for p in st_probs))

        pct = round(w_sum / tot_w, 2) if tot_w > 0 else 0.0
        out.append(
            {
                "id": cid,
                "slug": c["slug"],
                "code": c["code"],
                "title": c["title"],
                "description": c["description"],
                "source_folder": c["source_folder"],
                "mastery_pct": pct,
                "strength_color": mastery_color(pct),
                "hours_spent": round(act / 3600.0, 2),
                "file_count": file_count,
                "problem_count": len(probs),
                "easy_conquered": ec,
                "easy_total": et,
                "medium_conquered": mc,
                "medium_total": mt,
                "hard_conquered": hc,
                "hard_total": ht,
            }
        )
    return out
