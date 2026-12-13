from __future__ import annotations

from pathlib import Path

from fastapi import APIRouter, Depends, HTTPException
from sqlalchemy import select
from sqlalchemy.ext.asyncio import AsyncSession

from app.database import get_db
from app.models import Course, CourseFile, Exercise, Topic
from app.routers.serializers import serialize_exercise
from app.schemas import ExerciseOut, ManualCropCreate
from app.services.difficulty_scorer import score_exercise_deterministic, tier_to_base_elo
from app.services.local_ocr import convert_exercise_crop_local_ocr
from app.services.pdf_cropper import crop_exercises_from_pdf, crop_manual_region

router = APIRouter(prefix="/api/crops", tags=["crops"])


@router.post("/manual", response_model=ExerciseOut)
async def create_manual_snip(payload: ManualCropCreate, db: AsyncSession = Depends(get_db)):
    cf = (await db.execute(select(CourseFile).where(CourseFile.id == payload.file_id))).scalar_one_or_none()
    if cf is None:
        raise HTTPException(status_code=404, detail="Source file not found")
    if cf.file_type != "pdf":
        raise HTTPException(status_code=400, detail="Manual snipping requires a PDF file")

    course = (await db.execute(select(Course).where(Course.id == cf.course_id))).scalar_one()
    pdf_path = Path(cf.abs_path)
    if not pdf_path.exists():
        raise HTTPException(status_code=404, detail="PDF file missing on disk")

    try:
        crop = crop_manual_region(
            pdf_path=pdf_path,
            course_slug=course.slug,
            rel_pdf_path=cf.relative_path,
            page_number=payload.page_number,
            x0_norm=payload.x0,
            y0_norm=payload.y0,
            x1_norm=payload.x1,
            y1_norm=payload.y1,
            title=payload.title,
        )
    except ValueError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc

    existing = (
        await db.execute(
            select(Exercise).where(Exercise.course_id == course.id, Exercise.source_hash == crop.source_hash)
        )
    ).scalar_one_or_none()
    if existing:
        return serialize_exercise(existing)

    topic = (
        (await db.execute(select(Topic).where(Topic.id == payload.topic_id))).scalar_one_or_none()
        if payload.topic_id
        else None
    )
    diff = score_exercise_deterministic(crop.raw_text, has_figure=crop.has_figure)

    ex = Exercise(
        course_id=course.id,
        topic_id=topic.id if topic else None,
        source_type="manual_snip",
        source_file_id=cf.id,
        source_page=crop.page_number,
        title=crop.title,
        crop_image_path=crop.crop_rel_path,
        has_figure=crop.has_figure,
        raw_extracted_text=crop.raw_text,
        problem_markdown="",
        ocr_status="pending",
        chapter_notation=topic.formula_notes if topic else "",
        difficulty_tier=diff.difficulty_tier,
        difficulty_score=diff.difficulty_score,
        difficulty_elo=tier_to_base_elo(diff.difficulty_tier),
        difficulty_calibrated=False,
        exam_points=diff.exam_points,
        subpart_count=diff.subpart_count,
        source_hash=crop.source_hash,
    )
    db.add(ex)
    await db.commit()
    await db.refresh(ex)

    if payload.run_ocr_now:
        ex = await convert_exercise_crop_local_ocr(db, ex)

    return serialize_exercise(ex, topic=topic)


@router.post("/auto-scan/{file_id}")
async def auto_scan_pdf(file_id: int, topic_id: int | None = None, db: AsyncSession = Depends(get_db)):
    cf = (await db.execute(select(CourseFile).where(CourseFile.id == file_id))).scalar_one_or_none()
    if cf is None or cf.file_type != "pdf":
        raise HTTPException(status_code=404, detail="PDF file not found")
    course = (await db.execute(select(Course).where(Course.id == cf.course_id))).scalar_one()
    pdf_path = Path(cf.abs_path)
    if not pdf_path.exists():
        raise HTTPException(status_code=404, detail="PDF missing on disk")

    extracted = crop_exercises_from_pdf(pdf_path, course.slug, cf.relative_path, max_crops=30)
    existing_hashes = set(
        (await db.execute(select(Exercise.source_hash).where(Exercise.course_id == course.id))).scalars().all()
    )
    created = 0
    for crop in extracted:
        if crop.source_hash in existing_hashes:
            continue
        diff = score_exercise_deterministic(crop.raw_text, has_figure=crop.has_figure)
        db.add(
            Exercise(
                course_id=course.id,
                topic_id=topic_id,
                source_type="pdf_crop",
                source_file_id=cf.id,
                source_page=crop.page_number,
                title=crop.title,
                crop_image_path=crop.crop_rel_path,
                has_figure=crop.has_figure,
                raw_extracted_text=crop.raw_text,
                problem_markdown="",
                ocr_status="pending",
                difficulty_tier=diff.difficulty_tier,
                difficulty_score=diff.difficulty_score,
                difficulty_elo=tier_to_base_elo(diff.difficulty_tier),
                exam_points=diff.exam_points,
                subpart_count=diff.subpart_count,
                source_hash=crop.source_hash,
            )
        )
        existing_hashes.add(crop.source_hash)
        created += 1

    await db.commit()
    return {"file_id": file_id, "crops_detected": len(extracted), "crops_created": created}
