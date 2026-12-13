from __future__ import annotations

import asyncio
from contextlib import asynccontextmanager

from fastapi import FastAPI
from fastapi.middleware.cors import CORSMiddleware
from fastapi.responses import ORJSONResponse
from fastapi.staticfiles import StaticFiles

from app.config import settings
from app.db import db_manager, init_db, open_db
from app.routers import (
    courses,
    grading,
    hints,
    materials,
    problems,
    remediation,
    skills,
    sync,
    topics,
    uploads,
    usage,
)
from app.services.course_sync import sync_courses_from_dir
from app.services.sympy_worker import sympy_worker


async def _startup_course_sync() -> None:
    try:
        conn = await open_db(settings.resolved_db_path)
        try:
            await sync_courses_from_dir(conn, auto_crop_pdfs=True)
        finally:
            await conn.close()
    except Exception as exc:
        print(f"[startup] Course sync warning: {exc}", flush=True)


@asynccontextmanager
async def lifespan(_app: FastAPI):
    settings.ensure_dirs()
    await init_db(settings.resolved_db_path)
    # Start persistent warm SymPy worker so symbolic verification & equivalence execute in <10ms
    sympy_worker.start()
    if settings.auto_sync_on_startup:
        asyncio.create_task(_startup_course_sync())
    try:
        yield
    finally:
        sympy_worker.stop()
        await db_manager.close()


app = FastAPI(
    title="Cognity High-Performance STEM Learning Platform",
    version="2.0.0",
    default_response_class=ORJSONResponse,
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
app.include_router(uploads.router)
app.include_router(sync.router)
app.include_router(topics.router)
app.include_router(problems.router)
app.include_router(materials.router)
app.include_router(grading.router)
app.include_router(hints.router)
app.include_router(remediation.router)
app.include_router(skills.router)
app.include_router(usage.router)


@app.get("/api/health")
async def health():
    return {
        "status": "ok",
        "version": "2.0.0",
        "course_dir": str(settings.resolved_course_dir),
        "data_dir": str(settings.resolved_data_dir),
    }
