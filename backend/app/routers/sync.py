from __future__ import annotations

from fastapi import APIRouter, Depends
from sqlalchemy.ext.asyncio import AsyncSession

from app.database import get_db
from app.schemas import SyncResponse
from app.services.course_sync import sync_courses_from_dir
from app.services.local_ocr import check_local_ocr_health

router = APIRouter(prefix="/api/sync", tags=["sync"])


@router.post("/resync", response_model=SyncResponse)
async def trigger_resync(db: AsyncSession = Depends(get_db)):
    stats = await sync_courses_from_dir(db, auto_crop_pdfs=True)
    return SyncResponse(**stats)


@router.get("/ocr-health")
async def get_ocr_health(db: AsyncSession = Depends(get_db)):
    return await check_local_ocr_health(db)
