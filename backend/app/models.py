from __future__ import annotations

from datetime import datetime, timezone
from sqlalchemy import (
    Boolean,
    DateTime,
    Float,
    ForeignKey,
    Integer,
    String,
    Text,
    UniqueConstraint,
)
from sqlalchemy.orm import Mapped, mapped_column, relationship

from app.database import Base


def utcnow() -> datetime:
    return datetime.now(timezone.utc)


class Course(Base):
    __tablename__ = "courses"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    slug: Mapped[str] = mapped_column(String(120), unique=True, index=True)
    code: Mapped[str] = mapped_column(String(64), default="")
    title: Mapped[str] = mapped_column(String(255))
    description: Mapped[str] = mapped_column(Text, default="")
    source_folder: Mapped[str] = mapped_column(String(512), default="")
    notation_sheet: Mapped[str] = mapped_column(Text, default="")
    created_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), default=utcnow)
    updated_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), default=utcnow, onupdate=utcnow)

    topics: Mapped[list["Topic"]] = relationship("Topic", back_populates="course", cascade="all, delete-orphan")
    files: Mapped[list["CourseFile"]] = relationship("CourseFile", back_populates="course", cascade="all, delete-orphan")
    exercises: Mapped[list["Exercise"]] = relationship("Exercise", back_populates="course", cascade="all, delete-orphan")


class Topic(Base):
    __tablename__ = "topics"
    __table_args__ = (UniqueConstraint("course_id", "slug", name="uq_topic_course_slug"),)

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    course_id: Mapped[int] = mapped_column(ForeignKey("courses.id", ondelete="CASCADE"), index=True)
    slug: Mapped[str] = mapped_column(String(128), index=True)
    title: Mapped[str] = mapped_column(String(255))
    description: Mapped[str] = mapped_column(Text, default="")
    order_index: Mapped[int] = mapped_column(Integer, default=0)
    prereq_slugs_json: Mapped[str] = mapped_column(Text, default="[]")
    formula_notes: Mapped[str] = mapped_column(Text, default="")

    # FSRS-6 state (preserved across resyncs)
    fsrs_difficulty: Mapped[float] = mapped_column(Float, default=5.0)
    fsrs_stability: Mapped[float] = mapped_column(Float, default=1.0)
    fsrs_last_reviewed_at: Mapped[datetime | None] = mapped_column(DateTime(timezone=True), nullable=True)
    fsrs_reps: Mapped[int] = mapped_column(Integer, default=0)
    fsrs_lapses: Mapped[int] = mapped_column(Integer, default=0)
    flagged_weak: Mapped[bool] = mapped_column(Boolean, default=False)
    created_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), default=utcnow)

    course: Mapped["Course"] = relationship("Course", back_populates="topics")
    exercises: Mapped[list["Exercise"]] = relationship("Exercise", back_populates="topic")


class CourseFile(Base):
    __tablename__ = "course_files"
    __table_args__ = (UniqueConstraint("course_id", "relative_path", name="uq_course_file_relpath"),)

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    course_id: Mapped[int] = mapped_column(ForeignKey("courses.id", ondelete="CASCADE"), index=True)
    relative_path: Mapped[str] = mapped_column(String(1024))
    abs_path: Mapped[str] = mapped_column(String(1024))
    file_type: Mapped[str] = mapped_column(String(32))
    sha256: Mapped[str] = mapped_column(String(64), index=True)
    page_count: Mapped[int] = mapped_column(Integer, default=0)
    size_bytes: Mapped[int] = mapped_column(Integer, default=0)
    ingested_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), default=utcnow)

    course: Mapped["Course"] = relationship("Course", back_populates="files")


class CoursePassage(Base):
    __tablename__ = "course_passages"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    course_id: Mapped[int] = mapped_column(ForeignKey("courses.id", ondelete="CASCADE"), index=True)
    file_id: Mapped[int] = mapped_column(ForeignKey("course_files.id", ondelete="CASCADE"), index=True)
    source_file: Mapped[str] = mapped_column(String(512))
    page_number: Mapped[int] = mapped_column(Integer, default=1)
    chunk_index: Mapped[int] = mapped_column(Integer, default=0)
    content: Mapped[str] = mapped_column(Text)


class Exercise(Base):
    __tablename__ = "exercises"
    __table_args__ = (UniqueConstraint("course_id", "source_hash", name="uq_exercise_course_hash"),)

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    course_id: Mapped[int] = mapped_column(ForeignKey("courses.id", ondelete="CASCADE"), index=True)
    topic_id: Mapped[int | None] = mapped_column(ForeignKey("topics.id", ondelete="SET NULL"), nullable=True, index=True)
    source_type: Mapped[str] = mapped_column(String(32), default="pdf_crop")  # pdf_crop | manual_snip | drill | manual_text
    source_file_id: Mapped[int | None] = mapped_column(ForeignKey("course_files.id", ondelete="SET NULL"), nullable=True)
    source_page: Mapped[int | None] = mapped_column(Integer, nullable=True)
    title: Mapped[str] = mapped_column(String(255))

    crop_image_path: Mapped[str | None] = mapped_column(String(512), nullable=True)  # relative under uploads/
    has_figure: Mapped[bool] = mapped_column(Boolean, default=False)
    raw_extracted_text: Mapped[str] = mapped_column(Text, default="")
    problem_markdown: Mapped[str] = mapped_column(Text, default="")
    ocr_status: Mapped[str] = mapped_column(String(32), default="pending")  # pending | done | fallback_text | not_needed
    chapter_notation: Mapped[str] = mapped_column(Text, default="")

    difficulty_tier: Mapped[str] = mapped_column(String(16), default="10m")  # 5m | 10m | 20+m
    difficulty_score: Mapped[float] = mapped_column(Float, default=50.0)
    difficulty_elo: Mapped[float] = mapped_column(Float, default=1500.0)
    difficulty_calibrated: Mapped[bool] = mapped_column(Boolean, default=False)
    exam_points: Mapped[float | None] = mapped_column(Float, nullable=True)
    subpart_count: Mapped[int] = mapped_column(Integer, default=1)

    deterministic_answer_json: Mapped[str | None] = mapped_column(Text, nullable=True)
    source_hash: Mapped[str] = mapped_column(String(128), index=True)
    created_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), default=utcnow)
    updated_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), default=utcnow, onupdate=utcnow)

    course: Mapped["Course"] = relationship("Course", back_populates="exercises")
    topic: Mapped["Topic | None"] = relationship("Topic", back_populates="exercises")
    reference_solution: Mapped["ReferenceSolution | None"] = relationship(
        "ReferenceSolution", back_populates="exercise", uselist=False, cascade="all, delete-orphan"
    )
    attempts: Mapped[list["Attempt"]] = relationship("Attempt", back_populates="exercise", cascade="all, delete-orphan")


class ReferenceSolution(Base):
    __tablename__ = "reference_solutions"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    exercise_id: Mapped[int] = mapped_column(ForeignKey("exercises.id", ondelete="CASCADE"), unique=True, index=True)
    status: Mapped[str] = mapped_column(String(32), default="PENDING")  # PENDING | READY | FAILED
    model_used: Mapped[str] = mapped_column(String(128), default="")
    thinking_level: Mapped[str] = mapped_column(String(32), default="medium")
    escalated: Mapped[bool] = mapped_column(Boolean, default=False)
    escalation_reason: Mapped[str | None] = mapped_column(Text, nullable=True)

    solution_markdown: Mapped[str] = mapped_column(Text, default="")
    final_answer: Mapped[str] = mapped_column(Text, default="")
    acceptable_equivalents_json: Mapped[str] = mapped_column(Text, default="[]")
    rubric_json: Mapped[str] = mapped_column(Text, default="[]")
    sympy_code: Mapped[str] = mapped_column(Text, default="")
    sympy_verified: Mapped[bool] = mapped_column(Boolean, default=False)
    sympy_stdout: Mapped[str] = mapped_column(Text, default="")
    sympy_error: Mapped[str] = mapped_column(Text, default="")
    concepts_tested_json: Mapped[str] = mapped_column(Text, default="[]")
    prefix_hash: Mapped[str] = mapped_column(String(64), default="")
    total_cost_usd: Mapped[float] = mapped_column(Float, default=0.0)

    completed_at: Mapped[datetime | None] = mapped_column(DateTime(timezone=True), nullable=True)
    created_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), default=utcnow)

    exercise: Mapped["Exercise"] = relationship("Exercise", back_populates="reference_solution")


class Attempt(Base):
    __tablename__ = "attempts"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    exercise_id: Mapped[int] = mapped_column(ForeignKey("exercises.id", ondelete="CASCADE"), index=True)
    course_id: Mapped[int] = mapped_column(ForeignKey("courses.id", ondelete="CASCADE"), index=True)
    topic_id: Mapped[int | None] = mapped_column(ForeignKey("topics.id", ondelete="SET NULL"), nullable=True, index=True)

    submission_mode: Mapped[str] = mapped_column(String(32), default="worded")  # deterministic | worded | photo_diagram
    user_answer_text: Mapped[str] = mapped_column(Text, default="")
    uploaded_image_path: Mapped[str | None] = mapped_column(String(512), nullable=True)
    transcription_markdown: Mapped[str | None] = mapped_column(Text, nullable=True)
    transcription_confirmed: Mapped[bool] = mapped_column(Boolean, default=False)
    transcription_meta_json: Mapped[str] = mapped_column(Text, default="{}")
    active_seconds: Mapped[int] = mapped_column(Integer, default=0)

    status: Mapped[str] = mapped_column(String(32), default="graded")  # pending_confirm | graded | failed
    verdict: Mapped[str | None] = mapped_column(String(32), nullable=True)  # CORRECT | VALID_ALTERNATIVE | EXECUTION_SLIP | CONCEPTUAL_GAP
    score: Mapped[float] = mapped_column(Float, default=0.0)
    is_correct: Mapped[bool] = mapped_column(Boolean, default=False)
    rubric_breakdown_json: Mapped[str] = mapped_column(Text, default="[]")
    error_location: Mapped[str | None] = mapped_column(Text, nullable=True)
    feedback_markdown: Mapped[str] = mapped_column(Text, default="")
    socratic_hint: Mapped[str | None] = mapped_column(Text, nullable=True)
    weak_concepts_json: Mapped[str] = mapped_column(Text, default="[]")
    grader_model: Mapped[str] = mapped_column(String(128), default="deterministic")

    agent2_completed_at: Mapped[datetime | None] = mapped_column(DateTime(timezone=True), nullable=True)
    agent1_started_at: Mapped[datetime | None] = mapped_column(DateTime(timezone=True), nullable=True)
    agent1_completed_at: Mapped[datetime | None] = mapped_column(DateTime(timezone=True), nullable=True)
    pipeline_trace_json: Mapped[str] = mapped_column(Text, default="[]")
    total_cost_usd: Mapped[float] = mapped_column(Float, default=0.0)
    created_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), default=utcnow)

    exercise: Mapped["Exercise"] = relationship("Exercise", back_populates="attempts")


class ApiUsageLedger(Base):
    __tablename__ = "api_usage_ledger"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    task_type: Mapped[str] = mapped_column(String(64), index=True)
    model: Mapped[str] = mapped_column(String(128), index=True)
    tier: Mapped[str] = mapped_column(String(32), default="standard")  # local | standard | flex | batch
    thinking_level: Mapped[str] = mapped_column(String(32), default="none")
    input_tokens: Mapped[int] = mapped_column(Integer, default=0)
    cached_input_tokens: Mapped[int] = mapped_column(Integer, default=0)
    output_tokens: Mapped[int] = mapped_column(Integer, default=0)
    thinking_tokens: Mapped[int] = mapped_column(Integer, default=0)
    cost_usd: Mapped[float] = mapped_column(Float, default=0.0)
    prefix_hash: Mapped[str] = mapped_column(String(64), default="")
    course_id: Mapped[int | None] = mapped_column(Integer, nullable=True)
    exercise_id: Mapped[int | None] = mapped_column(Integer, nullable=True)
    attempt_id: Mapped[int | None] = mapped_column(Integer, nullable=True)
    latency_ms: Mapped[int] = mapped_column(Integer, default=0)
    created_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), default=utcnow)


class AppSetting(Base):
    __tablename__ = "app_settings"

    key: Mapped[str] = mapped_column(String(128), primary_key=True)
    value: Mapped[str] = mapped_column(Text, default="")
    updated_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), default=utcnow, onupdate=utcnow)


class SocraticMessage(Base):
    __tablename__ = "socratic_messages"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    course_id: Mapped[int] = mapped_column(ForeignKey("courses.id", ondelete="CASCADE"), index=True)
    topic_id: Mapped[int | None] = mapped_column(ForeignKey("topics.id", ondelete="SET NULL"), nullable=True, index=True)
    role: Mapped[str] = mapped_column(String(32))  # user | assistant
    content_markdown: Mapped[str] = mapped_column(Text)
    citations_json: Mapped[str] = mapped_column(Text, default="[]")
    flagged_weak_json: Mapped[str] = mapped_column(Text, default="[]")
    cost_usd: Mapped[float] = mapped_column(Float, default=0.0)
    created_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), default=utcnow)
