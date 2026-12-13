from __future__ import annotations

import math
import re
from dataclasses import dataclass
from typing import Literal

DifficultyTier = Literal["5m", "10m", "20+m"]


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
class DeterministicDifficultyResult:
    difficulty_score: float
    difficulty_tier: DifficultyTier
    exam_points: float | None
    subpart_count: int
    concept_span: int
    bloom_level: str


def score_exercise_deterministic(
    text: str,
    has_figure: bool = False,
    course_topic_keywords: list[str] | None = None,
) -> DeterministicDifficultyResult:
    """Zero-token cold-start difficulty scorer mapping an exercise to 5m / 10m / 20+m."""
    clean = (text or "").strip()
    lower = clean.lower()

    # 1. Exam point marker signal
    points_matches = [float(m.group(1)) for m in EXAM_POINTS_RE.finditer(clean) if float(m.group(1)) <= 50]
    exam_points = max(points_matches) if points_matches else None

    # 2. Sub-part count signal: (a), (b), (c)
    subpart_matches = set(m.group(0).strip().lower() for m in SUBPART_RE.finditer(clean))
    subpart_count = max(1, len(subpart_matches))

    # 3. Bloom command verb level
    has_high = any(v in lower for v in HIGH_BLOOM_VERBS)
    has_mid = any(v in lower for v in MID_BLOOM_VERBS)
    has_low = any(v in lower for v in LOW_BLOOM_VERBS)

    if has_high:
        bloom_score = 32.0
        bloom_level = "high"
    elif has_mid:
        bloom_score = 18.0
        bloom_level = "medium"
    elif has_low:
        bloom_score = 8.0
        bloom_level = "low"
    else:
        bloom_score = 15.0
        bloom_level = "medium"

    # 4. Concept span across course DAG topics
    concept_span = 1
    if course_topic_keywords:
        hits = sum(1 for kw in course_topic_keywords if kw and kw.lower() in lower)
        concept_span = max(1, hits)

    # 5. LaTeX / figure / length density
    latex_hits = len(LATEX_TOKEN_RE.findall(clean))
    word_count = len(clean.split())

    score = bloom_score
    if exam_points is not None:
        if exam_points >= 8:
            score += 36.0
        elif exam_points >= 4:
            score += 20.0
        else:
            score += 6.0
    else:
        score += min(22.0, word_count / 10.0)

    score += min(24.0, (subpart_count - 1) * 9.0)
    score += min(15.0, (concept_span - 1) * 6.0)
    score += min(12.0, latex_hits * 0.9)
    if has_figure:
        score += 8.0

    score = max(5.0, min(100.0, round(score, 2)))
    tier = score_to_tier(score)

    return DeterministicDifficultyResult(
        difficulty_score=score,
        difficulty_tier=tier,
        exam_points=exam_points,
        subpart_count=subpart_count,
        concept_span=concept_span,
        bloom_level=bloom_level,
    )


def score_to_tier(score: float) -> DifficultyTier:
    if score < 38.0:
        return "5m"
    if score < 68.0:
        return "10m"
    return "20+m"


def tier_to_base_elo(tier: str) -> float:
    return {"5m": 1350.0, "10m": 1500.0, "20+m": 1700.0}.get(tier, 1500.0)


def recalibrate_exercise_difficulty(
    current_elo: float,
    current_score: float,
    attempt_score: float,
    active_seconds: int,
    rubric_milestone_count: int,
    learner_elo: float = 1500.0,
) -> tuple[float, float, DifficultyTier]:
    """Zero-cost post-solve recalibration using 1PL IRT / Elo + active stopwatch + rubric milestones."""
    # Expected correctness probability under 1PL Rasch / Elo logistic curve
    expected_pass = 1.0 / (1.0 + math.pow(10.0, (current_elo - learner_elo) / 400.0))
    actual = max(0.0, min(1.0, attempt_score))
    k_factor = 36.0
    # If student failed, exercise elo moves up; if student passed easily, elo moves down
    new_elo = current_elo + k_factor * (expected_pass - actual)

    # Stopwatch time signal (ignore <= 5s trivial clicks or > 3600s stale values)
    time_score = current_score
    if 10 <= active_seconds <= 3600:
        minutes = active_seconds / 60.0
        if minutes <= 5.5:
            time_score = 26.0
        elif minutes <= 13.0:
            time_score = 52.0
        else:
            time_score = 80.0

    # Rubric milestone count signal
    milestone_score = current_score
    if rubric_milestone_count > 0:
        if rubric_milestone_count <= 2:
            milestone_score = 30.0
        elif rubric_milestone_count <= 4:
            milestone_score = 55.0
        else:
            milestone_score = 82.0

    # Elo mapped into 0..100
    elo_score = max(5.0, min(98.0, 50.0 + (new_elo - 1500.0) / 8.0))
    blended_score = round(0.45 * current_score + 0.25 * elo_score + 0.15 * time_score + 0.15 * milestone_score, 2)
    blended_score = max(5.0, min(100.0, blended_score))
    new_tier = score_to_tier(blended_score)
    return round(new_elo, 2), blended_score, new_tier
