from __future__ import annotations

from pathlib import Path

from fastapi import APIRouter, Depends, HTTPException, Query, Response
from sqlalchemy import func, select
from sqlalchemy.ext.asyncio import AsyncSession

from app.database import get_db
from app.models import Attempt, Course, CourseFile, Exercise, Topic
from app.routers.serializers import serialize_topic
from app.schemas import CourseDetail, CourseFileOut, CourseSummary
from app.services.course_sync import search_course_passages_fts5
from app.services.fsrs import compute_retrievability
from app.services.pdf_cropper import render_pdf_page_png

router = APIRouter(prefix="/api/courses", tags=["courses"])


@router.get("", response_model=list[CourseSummary])
async def list_courses(
    simulate_days: float = Query(default=0.0, ge=0.0, le=30.0),
    db: AsyncSession = Depends(get_db),
):
    courses = (await db.execute(select(Course).order_by(Course.id.asc()))).scalars().all()
    out: list[CourseSummary] = []
    for c in courses:
        file_count = int(
            (await db.execute(select(func.count(CourseFile.id)).where(CourseFile.course_id == c.id))).scalar() or 0
        )
        ex_count = int(
            (await db.execute(select(func.count(Exercise.id)).where(Exercise.course_id == c.id))).scalar() or 0
        )
        topics = (await db.execute(select(Topic).where(Topic.course_id == c.id))).scalars().all()
        avg_r = (
            round(
                sum(
                    compute_retrievability(t.fsrs_stability, t.fsrs_last_reviewed_at, simulate_days=simulate_days)
                    for t in topics
                )
                / len(topics),
                4,
            )
            if topics
            else 0.0
        )
        out.append(
            CourseSummary(
                id=c.id,
                slug=c.slug,
                code=c.code,
                title=c.title,
                description=c.description,
                source_folder=c.source_folder,
                notation_sheet=c.notation_sheet,
                file_count=file_count,
                exercise_count=ex_count,
                topic_count=len(topics),
                avg_retrievability=avg_r,
            )
        )
    return out


@router.get("/{course_slug}", response_model=CourseDetail)
async def get_course(
    course_slug: str,
    simulate_days: float = Query(default=0.0, ge=0.0, le=30.0),
    db: AsyncSession = Depends(get_db),
):
    course = (await db.execute(select(Course).where(Course.slug == course_slug))).scalar_one_or_none()
    if course is None:
        raise HTTPException(status_code=404, detail=f"Course '{course_slug}' not found")

    topics = (
        await db.execute(select(Topic).where(Topic.course_id == course.id).order_by(Topic.order_index.asc()))
    ).scalars().all()
    files = (
        await db.execute(select(CourseFile).where(CourseFile.course_id == course.id).order_by(CourseFile.relative_path.asc()))
    ).scalars().all()
    exercises = (
        await db.execute(select(Exercise).where(Exercise.course_id == course.id))
    ).scalars().all()
    conquered_ids = set(
        (
            await db.execute(
                select(Attempt.exercise_id).where(
                    Attempt.course_id == course.id,
                    Attempt.is_correct.is_(True),
                    Attempt.status == "graded",
                )
            )
        ).scalars().all()
    )

    ex_by_topic: dict[int | None, list[Exercise]] = {}
    for ex in exercises:
        ex_by_topic.setdefault(ex.topic_id, []).append(ex)

    topic_summaries = [
        serialize_topic(
            t,
            simulate_days=simulate_days,
            exercises=ex_by_topic.get(t.id, []),
            conquered_exercise_ids=conquered_ids,
        )
        for t in topics
    ]
    avg_r = round(sum(t.retrievability for t in topic_summaries) / len(topic_summaries), 4) if topic_summaries else 0.0

    return CourseDetail(
        id=course.id,
        slug=course.slug,
        code=course.code,
        title=course.title,
        description=course.description,
        source_folder=course.source_folder,
        notation_sheet=course.notation_sheet,
        file_count=len(files),
        exercise_count=len(exercises),
        topic_count=len(topics),
        avg_retrievability=avg_r,
        topics=topic_summaries,
        files=[
            CourseFileOut(
                id=f.id,
                course_id=f.course_id,
                relative_path=f.relative_path,
                file_type=f.file_type,
                sha256=f.sha256,
                page_count=f.page_count,
                size_bytes=f.size_bytes,
                ingested_at=f.ingested_at,
            )
            for f in files
        ],
    )


@router.get("/files/{file_id}/page/{page_number}")
async def get_pdf_page_image(
    file_id: int,
    page_number: int,
    dpi: int = Query(default=150, ge=72, le=220),
    db: AsyncSession = Depends(get_db),
):
    cf = (await db.execute(select(CourseFile).where(CourseFile.id == file_id))).scalar_one_or_none()
    if cf is None:
        raise HTTPException(status_code=404, detail="Course file not found")
    if cf.file_type != "pdf":
        raise HTTPException(status_code=400, detail="File is not a PDF")
    path = Path(cf.abs_path)
    if not path.exists():
        raise HTTPException(status_code=404, detail="Source PDF file not found on disk")
    try:
        png_bytes = render_pdf_page_png(path, page_number, dpi=dpi)
    except ValueError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc
    return Response(content=png_bytes, media_type="image/png", headers={"Cache-Control": "public, max-age=3600"})


@router.get("/{course_id}/search")
async def search_course_material(
    course_id: int,
    q: str = Query(min_length=1),
    limit: int = Query(default=6, ge=1, le=20),
    db: AsyncSession = Depends(get_db),
):
    passages = await search_course_passages_fts5(db, course_id=course_id, query_text=q, limit=limit)
    return {"query": q, "results": passages}
