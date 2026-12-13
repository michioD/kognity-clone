from __future__ import annotations

from datetime import datetime
from typing import Any, Literal
from pydantic import BaseModel, ConfigDict, Field


# =============================================================================
# Strict Information Firewall Input for Agent 2 (Blind Reference Solver)
# =============================================================================
class BlindSolverInput(BaseModel):
    """Structurally forbids ANY user submission, photo, transcription, or attempt history."""

    model_config = ConfigDict(extra="forbid")

    exercise_id: int
    problem_markdown: str
    problem_crop_image_if_has_figure: str | None = None
    difficulty_tier: Literal["5m", "10m", "20+m"] = "10m"
    chapter_notation: str = ""
    fts5_course_passages: list[str] = Field(default_factory=list)


# =============================================================================
# Course, Topic, Sync Schemas
# =============================================================================
class TopicSummary(BaseModel):
    id: int
    course_id: int
    slug: str
    title: str
    description: str
    order_index: int
    prereq_slugs: list[str]
    formula_notes: str
    fsrs_difficulty: float
    fsrs_stability: float
    fsrs_last_reviewed_at: datetime | None
    fsrs_reps: int
    fsrs_lapses: int
    flagged_weak: bool
    retrievability: float
    strength_color: Literal["emerald", "amber", "crimson"]
    mastery_counts: dict[str, dict[str, int]]  # {"5m": {"conquered": x, "total": y}, ...}


class CourseSummary(BaseModel):
    id: int
    slug: str
    code: str
    title: str
    description: str
    source_folder: str
    notation_sheet: str
    file_count: int
    exercise_count: int
    topic_count: int
    avg_retrievability: float


class CourseDetail(CourseSummary):
    topics: list[TopicSummary]
    files: list["CourseFileOut"]


class CourseFileOut(BaseModel):
    id: int
    course_id: int
    relative_path: str
    file_type: str
    sha256: str
    page_count: int
    size_bytes: int
    ingested_at: datetime


class SyncResponse(BaseModel):
    courses_synced: int
    files_added: int
    files_updated: int
    files_skipped: int
    crops_created: int
    drills_seeded: int
    details: list[str]


# =============================================================================
# Exercises, Crops, Drills
# =============================================================================
class ExerciseOut(BaseModel):
    id: int
    course_id: int
    topic_id: int | None
    topic_slug: str | None = None
    topic_title: str | None = None
    source_type: str
    source_file_id: int | None
    source_page: int | None
    title: str
    crop_image_url: str | None
    has_figure: bool
    problem_markdown: str
    ocr_status: str
    chapter_notation: str
    difficulty_tier: Literal["5m", "10m", "20+m"]
    difficulty_score: float
    difficulty_elo: float
    difficulty_calibrated: bool
    exam_points: float | None
    subpart_count: int
    has_deterministic_grader: bool
    reference_status: str  # NONE | PENDING | READY | FAILED
    reference_sympy_verified: bool = False
    conquered: bool = False
    best_score: float = 0.0
    attempt_count: int = 0
    created_at: datetime


class ManualExerciseCreate(BaseModel):
    course_id: int
    topic_id: int | None = None
    title: str
    problem_markdown: str
    chapter_notation: str = ""
    difficulty_tier: Literal["5m", "10m", "20+m"] | None = None
    canonical_answer: str | None = None


class ManualCropCreate(BaseModel):
    file_id: int
    page_number: int = Field(ge=1)
    x0: float = Field(ge=0.0, le=1.0)
    y0: float = Field(ge=0.0, le=1.0)
    x1: float = Field(ge=0.0, le=1.0)
    y1: float = Field(ge=0.0, le=1.0)
    topic_id: int | None = None
    title: str | None = None
    run_ocr_now: bool = True


class DrillGenerateRequest(BaseModel):
    course_slug: str
    topic_slug: str | None = None
    difficulty_tier: Literal["5m", "10m"] = "5m"
    count: int = Field(default=1, ge=1, le=10)
    seed: int | None = None


# =============================================================================
# Grading & Two-Agent Pipeline
# =============================================================================
class ReferenceSolutionOut(BaseModel):
    id: int
    exercise_id: int
    status: str
    model_used: str
    thinking_level: str
    escalated: bool
    escalation_reason: str | None
    solution_markdown: str
    final_answer: str
    acceptable_equivalents: list[str]
    rubric: list[dict[str, Any]]
    sympy_code: str
    sympy_verified: bool
    sympy_stdout: str
    sympy_error: str
    concepts_tested: list[str]
    total_cost_usd: float
    completed_at: datetime | None


class SubmitAnswerRequest(BaseModel):
    exercise_id: int
    user_answer_text: str
    active_seconds: int = Field(default=0, ge=0)


class ConfirmTranscriptionRequest(BaseModel):
    transcription_markdown: str
    active_seconds: int = Field(default=0, ge=0)


class AttemptOut(BaseModel):
    id: int
    exercise_id: int
    course_id: int
    topic_id: int | None
    submission_mode: str
    user_answer_text: str
    uploaded_image_url: str | None
    transcription_markdown: str | None
    transcription_confirmed: bool
    transcription_meta: dict[str, Any]
    active_seconds: int
    status: str
    verdict: str | None
    score: float
    is_correct: bool
    rubric_breakdown: list[dict[str, Any]]
    error_location: str | None
    feedback_markdown: str
    socratic_hint: str | None
    weak_concepts: list[str]
    grader_model: str
    agent2_completed_at: datetime | None
    agent1_started_at: datetime | None
    agent1_completed_at: datetime | None
    pipeline_trace: list[dict[str, Any]]
    total_cost_usd: float
    created_at: datetime
    reference_solution: ReferenceSolutionOut | None = None


class ConqueredDetailOut(BaseModel):
    exercise: ExerciseOut
    attempt: AttemptOut
    reference_solution: ReferenceSolutionOut | None


# =============================================================================
# Skills, Socratic Tutor, Usage, Settings
# =============================================================================
class SkillOut(BaseModel):
    name: str
    filename: str
    content: str
    builtin: bool


class SkillUpsert(BaseModel):
    content: str


class SocraticChatRequest(BaseModel):
    course_id: int
    topic_id: int | None = None
    message: str
    active_file_id: int | None = None
    active_page: int | None = None


class SocraticMessageOut(BaseModel):
    id: int
    course_id: int
    topic_id: int | None
    role: str
    content_markdown: str
    citations: list[dict[str, Any]]
    flagged_weak: list[str]
    cost_usd: float
    created_at: datetime


class UsageSummaryOut(BaseModel):
    total_cost_usd: float
    total_calls: int
    total_input_tokens: int
    total_cached_input_tokens: int
    total_output_tokens: int
    total_thinking_tokens: int
    cache_hit_rate: float
    estimated_savings_usd: float
    by_model: list[dict[str, Any]]
    by_task: list[dict[str, Any]]
    recent_calls: list[dict[str, Any]]


class ModelSettingsOut(BaseModel):
    ocr_provider: str
    ollama_base_url: str
    ocr_model: str
    openai_compat_base_url: str
    scorer_model: str
    scorer_fallback_model: str
    scorer_tier: str
    fast_reasoner_model: str
    frontier_reasoner_model: str
    max_output_tokens: int
    gemini_api_key_set: bool
    course_dir: str


class ModelSettingsUpdate(BaseModel):
    ocr_provider: str | None = None
    ollama_base_url: str | None = None
    ocr_model: str | None = None
    openai_compat_base_url: str | None = None
    openai_compat_api_key: str | None = None
    scorer_model: str | None = None
    scorer_fallback_model: str | None = None
    scorer_tier: str | None = None
    fast_reasoner_model: str | None = None
    frontier_reasoner_model: str | None = None
    max_output_tokens: int | None = Field(default=None, ge=256, le=16384)
    gemini_api_key: str | None = None
