from __future__ import annotations

import math
import re
from dataclasses import dataclass
from typing import Literal

DifficultyTier = Literal["easy", "medium", "hard"]
ReviewMode = Literal["full", "setup_only"]

EXAM_POINTS_RE = re.compile(
    r"(?:\(|\[|\b)(\d+(?:\.\d+)?)\s*(?:p\b|pts?\b|points?\b|poäng\b)(?:\)|\])?",
    re.IGNORECASE,
)
SUBPART_RE = re.compile(r"(?:^|\s)(?:\([a-h]\)|[a-h]\)|\([ivx]{1,4}\))", re.IGNORECASE | re.MULTILINE)
LATEX_TOKEN_RE = re.compile(r"(\$\$|\$|\\[a-zA-Z]+|[_^]\{|[∑∫∏πλμγασδ≤≥≈≠])")

LOW_BLOOM_VERBS = (
    "define",
    "state",
    "list",
    "identify",
    "convert",
    "encode",
    "decode",
    "compute",
    "calculate",
    "evaluate",
    "what is",
    "name",
)
MID_BLOOM_VERBS = (
    "determine",
    "find",
    "explain",
    "compare",
    "sketch",
    "draw",
    "apply",
    "update",
    "classify",
    "estimate",
)
HIGH_BLOOM_VERBS = (
    "derive",
    "prove",
    "show that",
    "design",
    "construct",
    "optimize",
    "formulate",
    "analyze",
    "generalize",
    "verify that",
    "demonstrate that",
)


@dataclass
class ColdStartDifficulty:
    difficulty_tier: DifficultyTier
    estimated_minutes: int
    difficulty_score: float
    exam_points: float | None
    subpart_count: int
    review_mode: ReviewMode


def score_to_tier(score: float, kc_count: int = 2) -> DifficultyTier:
    # Single-KC mechanical calculation cannot be promoted to hard purely from length/time
    if score < 38.0:
        return "easy"
    if score < 68.0 or kc_count <= 1:
        return "medium" if score >= 38.0 else "easy"
    return "hard"


def tier_to_base_elo(tier: str) -> float:
    return {"easy": 1350.0, "medium": 1500.0, "hard": 1700.0}.get(tier, 1500.0)


def compute_review_mode(kc_count: int, estimated_minutes: int) -> ReviewMode:
    if kc_count <= 1 and estimated_minutes >= 15:
        return "setup_only"
    return "full"


def score_problem_cold_start(
    text: str,
    has_figure: bool = False,
    kc_count: int = 1,
    course_topic_keywords: list[str] | None = None,
) -> ColdStartDifficulty:
    """
    Cold-start scoring decoupling conceptual complexity (`difficulty_tier`)
    from expected procedural clock time (`estimated_minutes`).
    """
    clean = (text or "").strip()
    lower = clean.lower()

    points_matches = [float(m.group(1)) for m in EXAM_POINTS_RE.finditer(clean) if float(m.group(1)) <= 50]
    exam_points = max(points_matches) if points_matches else None

    subpart_matches = set(m.group(0).strip().lower() for m in SUBPART_RE.finditer(clean))
    subpart_count = max(1, len(subpart_matches))

    has_high = any(v in lower for v in HIGH_BLOOM_VERBS)
    has_mid = any(v in lower for v in MID_BLOOM_VERBS)
    has_low = any(v in lower for v in LOW_BLOOM_VERBS)

    if has_high:
        bloom_score = 34.0
    elif has_mid:
        bloom_score = 19.0
    elif has_low:
        bloom_score = 8.0
    else:
        bloom_score = 16.0

    concept_hits = 0
    if course_topic_keywords:
        concept_hits = sum(1 for kw in course_topic_keywords if kw and kw.lower() in lower)
    effective_kc_span = max(kc_count, min(4, concept_hits))

    # Conceptual complexity score (independent of clock time)
    c_score = bloom_score
    if exam_points is not None:
        if exam_points >= 8:
            c_score += 36.0
        elif exam_points >= 4:
            c_score += 20.0
        else:
            c_score += 6.0
    c_score += min(24.0, max(0, effective_kc_span - 1) * 12.0)
    if has_figure and effective_kc_span >= 2:
        c_score += 6.0

    c_score = max(5.0, min(100.0, round(c_score, 2)))
    tier = score_to_tier(c_score, kc_count=max(1, effective_kc_span))

    # Procedural clock time estimate (separate axis!)
    word_count = len(clean.split())
    latex_hits = len(LATEX_TOKEN_RE.findall(clean))
    est_min = 4 + (subpart_count - 1) * 4 + min(12, word_count // 35) + min(6, latex_hits // 4)
    if has_figure:
        est_min += 3
    if exam_points is not None and exam_points >= 8:
        est_min = max(est_min, 15)
    est_min = max(3, min(45, int(est_min)))

    return ColdStartDifficulty(
        difficulty_tier=tier,
        estimated_minutes=est_min,
        difficulty_score=c_score,
        exam_points=exam_points,
        subpart_count=subpart_count,
        review_mode=compute_review_mode(max(1, kc_count), est_min),
    )


def update_estimated_minutes_ema(prev_minutes: int, active_seconds: int) -> int:
    """Update procedural clock time via EMA: 0.6 * actual_min + 0.4 * prev_min."""
    if active_seconds < 15 or active_seconds > 7200:
        return prev_minutes
    actual_min = max(1.0, active_seconds / 60.0)
    updated = round(0.6 * actual_min + 0.4 * max(1, prev_minutes))
    return max(2, min(90, int(updated)))


def recalibrate_conceptual_difficulty(
    *,
    current_tier: DifficultyTier,
    current_elo: float,
    current_score: float,
    kc_count: int,
    rubric_milestone_count: int,
    verdict: str | None,
    attempt_score: float,
    hints_used: int,
    learner_elo: float = 1500.0,
) -> tuple[float, float, DifficultyTier]:
    """
    Strict Isolation Rule:
    Active stopwatch duration MUST NEVER promote or demote `difficulty_tier`.
    Only conceptual signals (|KC|, rubric milestone depth, and 1PL IRT updates
    from CONCEPTUAL_GAP failures/hints, explicitly ignoring EXECUTION_SLIP) may update tier.
    """
    # If error is an arithmetic/execution slip, do not adjust conceptual difficulty!
    if verdict == "EXECUTION_SLIP":
        return round(current_elo, 2), round(current_score, 2), current_tier

    # 1PL IRT Elo update driven by conceptual outcome & hints
    expected_pass = 1.0 / (1.0 + math.pow(10.0, (current_elo - learner_elo) / 400.0))
    if verdict == "CONCEPTUAL_GAP":
        actual = 0.0
    else:
        actual = max(0.0, min(1.0, attempt_score - 0.15 * hints_used))

    new_elo = current_elo + 32.0 * (expected_pass - actual)

    milestone_score = current_score
    if rubric_milestone_count > 0:
        if rubric_milestone_count <= 2:
            milestone_score = 32.0
        elif rubric_milestone_count <= 4:
            milestone_score = 55.0
        else:
            milestone_score = 80.0

    kc_score = 28.0 if kc_count <= 1 else (55.0 if kc_count == 2 else 82.0)
    elo_score = max(5.0, min(98.0, 50.0 + (new_elo - 1500.0) / 8.0))
    blended = round(0.45 * current_score + 0.25 * elo_score + 0.15 * milestone_score + 0.15 * kc_score, 2)
    blended = max(5.0, min(100.0, blended))

    new_tier = score_to_tier(blended, kc_count=kc_count)
    # Hard guard: single-KC mechanical calculation cannot be promoted to hard
    if kc_count <= 1 and new_tier == "hard":
        new_tier = "medium" if current_tier != "easy" else "easy"

    return round(new_elo, 2), blended, new_tier
