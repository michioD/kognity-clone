from __future__ import annotations

from pathlib import Path

import aiosqlite
from fastapi import APIRouter, Depends, HTTPException, Query, Response
from fastapi.responses import FileResponse

from app.db import get_db
from app.services.pdf_cropper import render_pdf_page_png
from app.services.pdf_slicer import slice_pdf_pages

router = APIRouter(prefix="/api/materials", tags=["materials"])


@router.get("/{doc_id}/slice")
async def get_pdf_slice(
    doc_id: int,
    start: int = Query(default=1, ge=1),
    end: int = Query(default=10, ge=1),
    db: aiosqlite.Connection = Depends(get_db),
):
    """Dynamically slice pages [start..end] from course PDF in <20ms using PyMuPDF insert_pdf + LRU cache."""
    doc = await (await db.execute("SELECT * FROM course_documents WHERE id = ?", (doc_id,))).fetchone()
    if doc is None:
        raise HTTPException(status_code=404, detail="Document not found")
    if doc["file_type"] != "pdf":
        raise HTTPException(status_code=400, detail="Only PDF documents support page slicing")
    pdf_path = Path(doc["abs_path"])
    if not pdf_path.exists():
        raise HTTPException(status_code=404, detail="PDF file missing on disk")

    try:
        pdf_bytes = slice_pdf_pages(pdf_path, start, end)
    except Exception as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc

    fname = f"{Path(doc['relative_path']).stem}_p{start}-{end}.pdf"
    return Response(
        content=pdf_bytes,
        media_type="application/pdf",
        headers={
            "Content-Disposition": f'inline; filename="{fname}"',
            "Cache-Control": "public, max-age=3600",
        },
    )


@router.get("/{doc_id}/page/{page_number}")
async def get_pdf_page_png(
    doc_id: int,
    page_number: int,
    dpi: int = Query(default=150, ge=72, le=220),
    db: aiosqlite.Connection = Depends(get_db),
):
    doc = await (await db.execute("SELECT * FROM course_documents WHERE id = ?", (doc_id,))).fetchone()
    if doc is None or doc["file_type"] != "pdf":
        raise HTTPException(status_code=404, detail="PDF document not found")
    pdf_path = Path(doc["abs_path"])
    if not pdf_path.exists():
        raise HTTPException(status_code=404, detail="PDF file missing on disk")
    try:
        png = render_pdf_page_png(pdf_path, page_number, dpi=dpi)
    except ValueError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc
    return Response(content=png, media_type="image/png", headers={"Cache-Control": "public, max-age=3600"})


@router.get("/{doc_id}/media")
async def stream_media_file(doc_id: int, db: aiosqlite.Connection = Depends(get_db)):
    doc = await (await db.execute("SELECT * FROM course_documents WHERE id = ?", (doc_id,))).fetchone()
    if doc is None:
        raise HTTPException(status_code=404, detail="Media document not found")
    media_path = Path(doc["abs_path"])
    if not media_path.exists():
        raise HTTPException(status_code=404, detail="Media file missing on disk")
    return FileResponse(path=str(media_path), filename=media_path.name)
