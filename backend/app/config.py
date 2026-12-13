from __future__ import annotations

from pathlib import Path
from pydantic_settings import BaseSettings, SettingsConfigDict

ROOT_DIR = Path(__file__).resolve().parents[2]


class Settings(BaseSettings):
    model_config = SettingsConfigDict(
        env_file=str(ROOT_DIR / ".env"),
        env_file_encoding="utf-8",
        extra="ignore",
    )

    course_dir: str = str(ROOT_DIR / "course-dir")
    data_dir: str = str(ROOT_DIR / "data")
    skills_dir: str = str(ROOT_DIR / "skills")
    database_url: str = ""

    gemini_api_key: str = ""

    # Local zero-cost OCR endpoint
    ollama_base_url: str = "http://localhost:11434"
    ocr_provider: str = "ollama"  # ollama | openai_compat
    ocr_model: str = "glm-ocr"
    openai_compat_base_url: str = ""
    openai_compat_api_key: str = ""

    # Model slots (Gemini 4 always uses thinking_level, never thinking_budget)
    solution_model: str = "gemini-4-neon"
    solution_thinking_level: str = "medium"
    escalate_on_sympy_fail: bool = True

    socratic_hint_model: str = "gemini-4-hydrogen"
    socratic_hint_thinking_level: str = "high"

    grader_standard_model: str = "gemini-4-hydrogen"
    grader_hard_model: str = "gemini-4-neon"
    transcriber_model: str = "gemini-4-hydrogen"

    scorer_model: str = "gemini-3.8-flash"
    scorer_fallback_model: str = "gemini-4-hydrogen"
    scorer_tier: str = "flex"  # flex | batch | standard

    max_output_tokens: int = 16384
    auto_sync_on_startup: bool = True

    @property
    def resolved_data_dir(self) -> Path:
        p = Path(self.data_dir)
        if not p.is_absolute():
            p = (ROOT_DIR / p).resolve()
        return p

    @property
    def resolved_db_path(self) -> Path:
        if self.database_url:
            raw = self.database_url
            for prefix in ("sqlite+aiosqlite:///", "sqlite:///"):
                if raw.startswith(prefix):
                    rel = raw.removeprefix(prefix)
                    if rel.startswith("./"):
                        return (ROOT_DIR / rel[2:]).resolve()
                    return Path(rel)
        return self.resolved_data_dir / "app.db"

    @property
    def resolved_uploads_dir(self) -> Path:
        return self.resolved_data_dir / "uploads"

    @property
    def resolved_crops_dir(self) -> Path:
        return self.resolved_uploads_dir / "crops"

    @property
    def resolved_submissions_dir(self) -> Path:
        return self.resolved_uploads_dir / "submissions"

    @property
    def resolved_slices_dir(self) -> Path:
        return self.resolved_uploads_dir / "slices"

    @property
    def resolved_media_dir(self) -> Path:
        return self.resolved_uploads_dir / "media"

    @property
    def resolved_course_dir(self) -> Path:
        p = Path(self.course_dir)
        if not p.is_absolute():
            p = (ROOT_DIR / p).resolve()
        return p

    @property
    def resolved_skills_dir(self) -> Path:
        p = Path(self.skills_dir)
        if not p.is_absolute():
            p = (ROOT_DIR / p).resolve()
        return p

    def ensure_dirs(self) -> None:
        for d in (
            self.resolved_data_dir,
            self.resolved_uploads_dir,
            self.resolved_crops_dir,
            self.resolved_submissions_dir,
            self.resolved_slices_dir,
            self.resolved_media_dir,
            self.resolved_skills_dir,
        ):
            d.mkdir(parents=True, exist_ok=True)


settings = Settings()
