from __future__ import annotations

import asyncio
import json
import re
from pathlib import Path

import aiosqlite
from fastapi import APIRouter, Depends, File, Form, HTTPException, UploadFile
from fastapi.responses import StreamingResponse

from app.config import settings
from app.db import get_db, utcnow_iso
from app.services.mastery import recompute_course_rollups
from app.services.media_ingestion import create_ingestion_job, run_course_upload_job

router = APIRouter(prefix="/api/uploads", tags=["uploads"])


@router.post("/course")
async def upload_course_materials(
    course_id: int | None = Form(None),
    course_code: str = Form("CUSTOM"),
    course_title: str = Form(""),
    files: list[UploadFile] = File(...),
    db: aiosqlite.Connection = Depends(get_db),
):
    """Ingest a .zip archive or individual .pdf/.mp4/.mp3/.docx/.pptx/.md files in a background job."""
    settings.ensure_dirs()
    now_iso = utcnow_iso()

    if course_id is not None:
        crow = await (await db.execute("SELECT * FROM courses WHERE id = ?", (course_id,))).fetchone()
        if crow is None:
            raise HTTPException(status_code=404, detail="Course not found")
        course_slug = crow["slug"]
    else:
        title = course_title.strip() or f"{course_code.strip()} Course"
        slug = re.sub(r"[^a-z0-9-]+", "-", (course_code or title).lower()).strip("-") or "custom"
        existing = await (await db.execute("SELECT id FROM courses WHERE slug = ?", (slug,))).fetchone()
        if existing:
            slug = f"{slug}-{abs(hash(title)) % 10000}"
        ins = await db.execute(
            """
            INSERT INTO courses (slug, code, title, description, created_at, updated_at)
            VALUES (?, ?, ?, '', ?, ?)
            """,
            (slug, course_code.strip().upper(), title, now_iso, now_iso),
        )
        course_id = ins.lastrowid
        course_slug = slug
        t_ins = await db.execute(
            "INSERT INTO topics (course_id, slug, title, order_index) VALUES (?, 'topic-1', 'Topic 1: Core Materials', 0)",
            (course_id,),
        )
        await db.execute(
            "INSERT INTO subtopics (course_id, topic_id, slug, title, order_index) VALUES (?, ?, 'topic-1-1', '1.1 Uploaded Unit', 0)",
            (course_id, t_ins.lastrowid),
        )
        await db.execute(
            "INSERT INTO knowledge_components (course_id, slug, name) VALUES (?, 'core-unit', 'Core Unit')",
            (course_id,),
        )
        await recompute_course_rollups(db, course_id)
        await db.commit()

    upload_dir = settings.resolved_media_dir / course_slug
    upload_dir.mkdir(parents=True, exist_ok=True)
    saved_paths: list[Path] = []
    for f in files:
        fname = Path(f.filename or "upload.bin").name
        dest = upload_dir / fname
        dest.write_bytes(await f.read())
        saved_paths.append(dest)

    job_id = await create_ingestion_job(db, "course_upload", f"Queued {len(saved_paths)} file(s) for {course_slug}")
    asyncio.create_task(
        run_course_upload_job(
            job_id=job_id,
            course_id=course_id,
            course_slug=course_slug,
            uploaded_files=saved_paths,
            db_path=settings.resolved_db_path,
        )
    )
    return {"job_id": job_id, "course_id": course_id, "course_slug": course_slug, "file_count": len(saved_paths)}


@router.get("/jobs/{job_id}")
async def get_job_status(job_id: str, db: aiosqlite.Connection = Depends(get_db)):
    row = await (await db.execute("SELECT * FROM background_jobs WHERE id = ?", (job_id,))).fetchone()
    if row is None:
        raise HTTPException(status_code=404, detail="Job not found")
    d = dict(row)
    d["result"] = json.loads(d.pop("result_json", "{}") or "{}")
    return d


@router.get("/jobs/{job_id}/stream")
async def stream_job_progress(job_id: str, db: aiosqlite.Connection = Depends(get_db)):
    async def event_stream():
        for _ in range(180):
            row = await (await db.execute("SELECT * FROM background_jobs WHERE id = ?", (job_id,))).fetchone()
            if row is None:
                yield f"data: {json.dumps({'status': 'not_found'})}\n\n"
                return
            payload = {
                "id": row["id"],
                "status": row["status"],
                "progress": row["progress"],
                "message": row["message"],
                "result": json.loads(row["result_json"] or "{}"),
                "error": row["error"],
            }
            yield f"data: {json.dumps(payload)}\n\n"
            if row["status"] in ("completed", "failed"):
                return
            await asyncio.sleep(0.5)

    return StreamingResponse(event_stream(), media_type="text/event-stream")
