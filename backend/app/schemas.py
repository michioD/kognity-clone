from __future__ import annotations

from typing import Any, Literal
from pydantic import BaseModel, ConfigDict, Field


# =============================================================================
# Strict Information Firewall Input for Agent 2 (Blind Reference Solver)
# =============================================================================
class BlindSolverInput(BaseModel):
    """Structurally forbids ANY user submission, photo, transcription, or attempt history."""

    model_config = ConfigDict(extra="forbid")

    problem_id: int
    variant_id: int = 0
    problem_markdown: str
    figure_image_if_present: str | None = None
    difficulty_tier: Literal["easy", "medium", "hard"] = "medium"
    kc_tags: list[str] = Field(default_factory=list)
    chapter_notation: str = ""
    fts5_course_passages: list[str] = Field(default_factory=list)


# =============================================================================
# Courses, Topics, Subtopics, Rollups
# =============================================================================
class CourseCreateRequest(BaseModel):
    code: str
    title: str
    description: str = ""
    notation_sheet: str = ""


class ProblemListItem(BaseModel):
    id: int
    course_id: int
    topic_id: int | None
    subtopic_id: int | None
    title: str
    source_type: str
    difficulty_tier: Literal["easy", "medium", "hard"]
    estimated_minutes: int
    review_mode: Literal["full", "setup_only"]
    conquered: bool
    earned_credit: float
    retrievability: float
    live_mastery: float
    due_for_variant_reset: bool
    status_label: Literal["Unseen", "Conquered", "Due for Variant Reset", "In Progress"]
    failed_attempts_current: int
    active_seconds: int
    has_figure: bool
    reference_status: str


class SubtopicSummary(BaseModel):
    id: int
    course_id: int
    topic_id: int
    slug: str
    title: str
    description: str
    order_index: int
    formula_notes: str
    mastery_pct: float
    strength_color: Literal["emerald", "amber", "crimson"]
    hours_spent: float
    active_seconds: int
    easy_conquered: int
    easy_total: int
    medium_conquered: int
    medium_total: int
    hard_conquered: int
    hard_total: int
    problems: list[ProblemListItem] = Field(default_factory=list)


class TopicAccordionItem(BaseModel):
    id: int
    course_id: int
    slug: str
    title: str
    description: str
    order_index: int
    mastery_pct: float
    strength_color: Literal["emerald", "amber", "crimson"]
    hours_spent: float
    easy_conquered: int
    easy_total: int
    medium_conquered: int
    medium_total: int
    hard_conquered: int
    hard_total: int
    subtopics: list[SubtopicSummary]


class CourseSummary(BaseModel):
    id: int
    slug: str
    code: str
    title: str
    description: str
    source_folder: str
    mastery_pct: float
    strength_color: Literal["emerald", "amber", "crimson"]
    hours_spent: float
    file_count: int
    problem_count: int
    easy_conquered: int
    easy_total: int
    medium_conquered: int
    medium_total: int
    hard_conquered: int
    hard_total: int


class CourseDocumentOut(BaseModel):
    id: int
    course_id: int
    relative_path: str
    file_type: str
    page_count: int
    size_bytes: int
    toc: list[dict[str, Any]] = Field(default_factory=list)
    ingested_at: str


class CourseAccordionDetail(CourseSummary):
    notation_sheet: str
    topics: list[TopicAccordionItem]
    documents: list[CourseDocumentOut]


# =============================================================================
# Problem Arena, KCs, Readings, Variants
# =============================================================================
class KeyWordKC(BaseModel):
    kc_id: int
    slug: str
    name: str
    description: str
    notation: str
    role: str
    mastery_score: float


class AssignedReadingOut(BaseModel):
    id: int
    doc_id: int
    label: str
    reading_type: str
    start_page: int | None
    end_page: int | None
    start_sec: float | None
    end_sec: float | None
    source_file: str
    url: str


class ProblemDetailOut(BaseModel):
    id: int
    course_id: int
    course_code: str
    course_title: str
    topic_id: int | None
    topic_title: str | None
    subtopic_id: int | None
    subtopic_title: str | None
    source_type: str
    title: str
    crop_image_url: str | None
    has_figure: bool
    problem_markdown: str
    ocr_status: str
    chapter_notation: str
    difficulty_tier: Literal["easy", "medium", "hard"]
    estimated_minutes: int
    review_mode: Literal["full", "setup_only"]
    difficulty_elo: float
    exam_points: float | None
    has_deterministic_grader: bool
    earned_credit: float
    retrievability: float
    live_mastery: float
    conquered: bool
    failed_attempts_current: int
    hints_used_current: int
    steps_revealed_current: int
    solution_revealed: bool
    hint_gate_unlocked: bool
    hint_tiers_unlocked: int
    active_variant_index: int
    variant_banner: str | None
    active_seconds: int
    reference_status: str
    reference_sympy_verified: bool
    key_words: list[KeyWordKC]
    assigned_readings: list[AssignedReadingOut]
    prev_problem_id: int | None
    next_problem_id: int | None
    revealed_steps: list[dict[str, Any]] = Field(default_factory=list)


class ManualProblemCreate(BaseModel):
    course_id: int
    subtopic_id: int | None = None
    title: str
    problem_markdown: str
    chapter_notation: str = ""
    difficulty_tier: Literal["easy", "medium", "hard"] | None = None
    estimated_minutes: int | None = None
    kc_slugs: list[str] = Field(default_factory=list)
    canonical_answer: str | None = None


class ManualCropCreate(BaseModel):
    doc_id: int
    page_number: int = Field(ge=1)
    x0: float = Field(ge=0.0, le=1.0)
    y0: float = Field(ge=0.0, le=1.0)
    x1: float = Field(ge=0.0, le=1.0)
    y1: float = Field(ge=0.0, le=1.0)
    subtopic_id: int | None = None
    title: str | None = None
    run_ocr_now: bool = True


class DrillGenerateRequest(BaseModel):
    course_slug: str
    subtopic_slug: str | None = None
    difficulty_tier: Literal["easy", "medium", "hard"] = "easy"
    count: int = Field(default=1, ge=1, le=10)
    seed: int | None = None


# =============================================================================
# Grading, Hints, Remediation, Skills, Settings
# =============================================================================
class ReferenceSolutionOut(BaseModel):
    id: int
    problem_id: int
    variant_id: int
    status: str
    model_used: str
    thinking_level: str
    escalated: bool
    escalation_reason: str | None
    solution_markdown: str
    steps: list[dict[str, Any]]
    final_answer: str
    acceptable_equivalents: list[str]
    rubric: list[dict[str, Any]]
    sympy_code: str
    sympy_verified: bool
    sympy_stdout: str
    sympy_error: str
    total_cost_usd: float
    latency_ms: int
    completed_at: str | None


class SubmitAnswerRequest(BaseModel):
    problem_id: int
    user_answer_text: str
    active_seconds: int = Field(default=0, ge=0)


class ConfirmTranscriptionRequest(BaseModel):
    transcription_markdown: str
    active_seconds: int = Field(default=0, ge=0)


class AttemptOut(BaseModel):
    id: int
    problem_id: int
    variant_id: int
    course_id: int
    subtopic_id: int | None
    attempt_number: int
    review_mode: str
    submission_mode: str
    user_answer_text: str
    uploaded_image_url: str | None
    transcription_markdown: str | None
    transcription_confirmed: bool
    active_seconds: int
    status: str
    verdict: str | None
    score: float
    is_correct: bool
    rubric_breakdown: list[dict[str, Any]]
    error_location: str | None
    feedback_markdown: str
    socratic_hint: str | None
    failed_kc_ids: list[str]
    grader_model: str
    agent2_completed_at: str | None
    agent1_started_at: str | None
    agent1_completed_at: str | None
    pipeline_trace: list[dict[str, Any]]
    total_cost_usd: float
    latency_ms: int
    created_at: str
    hint_gate_unlocked: bool = False
    hint_tiers_unlocked: int = 0
    reference_solution: ReferenceSolutionOut | None = None


class HintRequest(BaseModel):
    user_question: str = ""


class SocraticChatRequest(BaseModel):
    course_id: int
    subtopic_id: int | None = None
    problem_id: int | None = None
    message: str
    active_page: int | None = None


class SkillOut(BaseModel):
    name: str
    filename: str
    content: str
    builtin: bool


class SkillUpsert(BaseModel):
    content: str


class ModelSettingsOut(BaseModel):
    ocr_provider: str
    ollama_base_url: str
    ocr_model: str
    openai_compat_base_url: str
    solution_model: str
    solution_thinking_level: str
    escalate_on_sympy_fail: bool
    socratic_hint_model: str
    socratic_hint_thinking_level: str
    grader_standard_model: str
    grader_hard_model: str
    transcriber_model: str
    scorer_model: str
    scorer_fallback_model: str
    scorer_tier: str
    max_output_tokens: int
    gemini_api_key_set: bool
    course_dir: str


class ModelSettingsUpdate(BaseModel):
    ocr_provider: str | None = None
    ollama_base_url: str | None = None
    ocr_model: str | None = None
    openai_compat_base_url: str | None = None
    openai_compat_api_key: str | None = None
    solution_model: str | None = None
    solution_thinking_level: str | None = None
    escalate_on_sympy_fail: bool | None = None
    socratic_hint_model: str | None = None
    socratic_hint_thinking_level: str | None = None
    grader_standard_model: str | None = None
    grader_hard_model: str | None = None
    transcriber_model: str | None = None
    scorer_model: str | None = None
    scorer_fallback_model: str | None = None
    scorer_tier: str | None = None
    max_output_tokens: int | None = Field(default=None, ge=256, le=16384)
    gemini_api_key: str | None = None
