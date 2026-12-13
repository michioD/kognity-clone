from __future__ import annotations

from functools import lru_cache
from pathlib import Path
from typing import Any

import fitz  # PyMuPDF


@lru_cache(maxsize=64)
def _slice_pdf_cached(abs_path: str, mtime_ns: int, start_page: int, end_page: int) -> bytes:
    """Slice [start_page..end_page] (1-indexed inclusive) into a standalone PDF byte stream in memory."""
    src = fitz.open(abs_path)
    out = fitz.open()
    try:
        total = len(src)
        if total == 0:
            raise ValueError("PDF has 0 pages")
        s = max(1, min(total, start_page))
        e = max(s, min(total, end_page))
        out.insert_pdf(src, from_page=s - 1, to_page=e - 1)
        return out.tobytes(garbage=3, deflate=True)
    finally:
        out.close()
        src.close()


def slice_pdf_pages(pdf_path: Path, start_page: int, end_page: int) -> bytes:
    if not pdf_path.exists():
        raise FileNotFoundError(f"PDF not found: {pdf_path}")
    stat = pdf_path.stat()
    return _slice_pdf_cached(str(pdf_path.resolve()), stat.st_mtime_ns, int(start_page), int(end_page))


def extract_pdf_toc(pdf_path: Path) -> list[dict[str, Any]]:
    """Extract PDF Table of Contents entries (title, page, level) using PyMuPDF doc.get_toc()."""
    if not pdf_path.exists():
        return []
    doc = fitz.open(str(pdf_path))
    try:
        total = len(doc)
        raw_toc = doc.get_toc(simple=True) or []
        entries: list[dict[str, Any]] = []
        for idx, item in enumerate(raw_toc):
            if len(item) < 3:
                continue
            level, title, page = int(item[0]), str(item[1]).strip(), max(1, int(item[2]))
            next_page = total
            if idx + 1 < len(raw_toc) and len(raw_toc[idx + 1]) >= 3:
                next_page = max(page, int(raw_toc[idx + 1][2]) - 1)
            entries.append(
                {
                    "level": level,
                    "title": title,
                    "start_page": page,
                    "end_page": min(total, max(page, next_page)),
                }
            )
        return entries
    finally:
        doc.close()
