from __future__ import annotations

import aiosqlite
from fastapi import APIRouter, Depends

from app.db import get_db
from app.services.course_sync import sync_courses_from_dir
from app.services.local_ocr import check_local_ocr_health

router = APIRouter(prefix="/api/sync", tags=["sync"])


@router.post("/resync")
async def trigger_resync(db: aiosqlite.Connection = Depends(get_db)):
    return await sync_courses_from_dir(db, auto_crop_pdfs=True)


@router.get("/ocr-health")
async def get_ocr_health(db: aiosqlite.Connection = Depends(get_db)):
    return await check_local_ocr_health(db)
