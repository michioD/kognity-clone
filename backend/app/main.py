from __future__ import annotations

import asyncio
from contextlib import asynccontextmanager

from fastapi import FastAPI
from fastapi.middleware.cors import CORSMiddleware
from fastapi.staticfiles import StaticFiles

from app.config import settings
from app.database import async_session_factory, init_db
from app.routers import courses, crops, exercises, grading, review, skills, sync, topics, usage
from app.services.course_sync import sync_courses_from_dir


async def _startup_course_sync() -> None:
    try:
        async with async_session_factory() as db:
            await sync_courses_from_dir(db, auto_crop_pdfs=True)
    except Exception as exc:
        print(f"[startup] Course sync warning: {exc}", flush=True)


@asynccontextmanager
async def lifespan(_app: FastAPI):
    settings.ensure_dirs()
    await init_db()
    if settings.auto_sync_on_startup:
        # Run sync in background task so FastAPI becomes ready immediately even with large course PDFs
        asyncio.create_task(_startup_course_sync())
    yield


app = FastAPI(
    title="Kognity-Clone AI Learning Platform",
    version="1.0.0",
    lifespan=lifespan,
)

app.add_middleware(
    CORSMiddleware,
    allow_origins=["*"],
    allow_credentials=True,
    allow_methods=["*"],
    allow_headers=["*"],
)

settings.ensure_dirs()
app.mount("/api/uploads", StaticFiles(directory=str(settings.resolved_uploads_dir)), name="uploads")

app.include_router(courses.router)
app.include_router(sync.router)
app.include_router(topics.router)
app.include_router(skills.router)
app.include_router(exercises.router)
app.include_router(crops.router)
app.include_router(grading.router)
app.include_router(review.router)
app.include_router(usage.router)


@app.get("/api/health")
async def health():
    return {
        "status": "ok",
        "course_dir": str(settings.resolved_course_dir),
        "data_dir": str(settings.resolved_data_dir),
    }
