from __future__ import annotations

import os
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

    # Multi-tier model slots
    scorer_model: str = "gemini-3.8-flash"
    scorer_fallback_model: str = "gemini-4-hydrogen"
    scorer_tier: str = "flex"  # flex | batch | standard
    fast_reasoner_model: str = "gemini-4-hydrogen"
    frontier_reasoner_model: str = "gemini-4-neon"

    # Hard token cap (router clamps strictly <= 16384)
    max_output_tokens: int = 16384

    # Runtime flags
    auto_sync_on_startup: bool = True

    @property
    def resolved_data_dir(self) -> Path:
        p = Path(self.data_dir)
        if not p.is_absolute():
            p = (ROOT_DIR / p).resolve()
        return p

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

    @property
    def resolved_database_url(self) -> str:
        if self.database_url:
            if self.database_url.startswith("sqlite+aiosqlite:///./"):
                rel = self.database_url.removeprefix("sqlite+aiosqlite:///./")
                return f"sqlite+aiosqlite:///{(ROOT_DIR / rel).resolve()}"
            return self.database_url
        db_path = self.resolved_data_dir / "app.db"
        return f"sqlite+aiosqlite:///{db_path}"

    def ensure_dirs(self) -> None:
        for d in (
            self.resolved_data_dir,
            self.resolved_uploads_dir,
            self.resolved_crops_dir,
            self.resolved_submissions_dir,
            self.resolved_skills_dir,
        ):
            d.mkdir(parents=True, exist_ok=True)


settings = Settings()
