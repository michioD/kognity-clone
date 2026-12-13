from __future__ import annotations

import hashlib
import re
from dataclasses import dataclass
from pathlib import Path

import fitz  # PyMuPDF

from app.config import settings


ANCHOR_RE = re.compile(
    r"^\s*(?:Exercise|Problem|Task|Question|Uppgift)\s+\d+(?:\.\d+)?\b"
    r"|(?:\(\s*\d+(?:\.\d+)?\s*(?:p|pts?|points?|poäng)\s*\)|\b\d+(?:\.\d+)?\s*(?:p|pts?|points?|poäng)\b\s*$)",
    re.IGNORECASE,
)


@dataclass
class ExtractedCrop:
    title: str
    page_number: int  # 1-indexed
    crop_rel_path: str  # relative under uploads/, e.g. crops/xxx.png
    has_figure: bool
    raw_text: str
    source_hash: str


def _rect_intersects_visual(page: fitz.Page, clip_rect: fitz.Rect) -> bool:
    """Deterministically detect embedded raster images or non-trivial vector drawings inside clip_rect."""
    # 1. Embedded raster images
    try:
        for img in page.get_images(full=True):
            xref = img[0]
            for img_rect in page.get_image_rects(xref):
                inter = img_rect & clip_rect
                if not inter.is_empty and inter.get_area() > 400:  # > 20x20 pt
                    return True
    except Exception:
        pass

    # 2. Vector drawings (diagrams, circuits, Markov chains, plots, tables)
    try:
        meaningful_drawings = 0
        for drawing in page.get_drawings():
            d_rect = drawing.get("rect")
            if d_rect is None:
                continue
            r = fitz.Rect(d_rect)
            inter = r & clip_rect
            if inter.is_empty:
                continue
            # Ignore thin horizontal rules/underlines (height < 3pt) or tiny punctuation boxes
            if r.height >= 4.0 and r.width >= 6.0 and r.get_area() >= 60.0:
                meaningful_drawings += 1
            elif len(drawing.get("items", [])) >= 3:
                meaningful_drawings += 1
            if meaningful_drawings >= 4:
                return True
    except Exception:
        pass

    return False


def crop_exercises_from_pdf(
    pdf_path: Path,
    course_slug: str,
    rel_pdf_path: str,
    max_crops: int = 30,
    dpi: int = 150,
) -> list[ExtractedCrop]:
    """Deterministically detect exercise anchors via page.get_text('dict'), crop tight PNGs at 150 DPI."""
    settings.ensure_dirs()
    crops: list[ExtractedCrop] = []

    if not pdf_path.exists():
        return crops

    doc = fitz.open(str(pdf_path))
    try:
        margin_x = 18.0
        margin_y = 10.0

        for page_idx in range(len(doc)):
            if len(crops) >= max_crops:
                break
            page = doc[page_idx]
            page_rect = page.rect
            text_dict = page.get_text("dict")

            anchors: list[tuple[float, str]] = []
            for block in text_dict.get("blocks", []):
                if block.get("type") != 0:
                    continue
                lines = block.get("lines", [])
                if not lines:
                    continue
                first_line_text = "".join(span.get("text", "") for span in lines[0].get("spans", [])).strip()
                if not first_line_text:
                    continue
                if ANCHOR_RE.search(first_line_text):
                    y0 = float(block["bbox"][1])
                    # Deduplicate anchors within 14pt vertically
                    if not anchors or abs(y0 - anchors[-1][0]) > 14.0:
                        anchors.append((y0, first_line_text[:100]))

            if not anchors:
                continue

            anchors.sort(key=lambda item: item[0])

            for idx, (y_start, heading) in enumerate(anchors):
                if len(crops) >= max_crops:
                    break
                y_end = anchors[idx + 1][0] - 6.0 if idx + 1 < len(anchors) else page_rect.y1 - 24.0
                clip_y0 = max(page_rect.y0 + 4.0, y_start - margin_y)
                clip_y1 = min(page_rect.y1 - 4.0, max(clip_y0 + 48.0, y_end))
                clip = fitz.Rect(
                    max(page_rect.x0, margin_x),
                    clip_y0,
                    min(page_rect.x1, page_rect.x1 - margin_x),
                    clip_y1,
                )
                if clip.height < 36.0 or clip.width < 80.0:
                    continue

                raw_text = page.get_text("text", clip=clip).strip()
                if len(raw_text) < 20:
                    continue

                has_figure = _rect_intersects_visual(page, clip)
                source_hash = hashlib.sha256(
                    f"pdf_crop:{course_slug}:{rel_pdf_path}:p{page_idx + 1}:{int(clip.y0)}:{int(clip.y1)}".encode("utf-8")
                ).hexdigest()[:32]

                crop_filename = f"{course_slug}_{source_hash}.png"
                crop_abs = settings.resolved_crops_dir / crop_filename
                if not crop_abs.exists():
                    pix = page.get_pixmap(clip=clip, dpi=dpi)
                    pix.save(str(crop_abs))

                clean_title = re.sub(r"\s+", " ", heading).strip()
                if len(clean_title) > 90:
                    clean_title = clean_title[:87] + "..."

                crops.append(
                    ExtractedCrop(
                        title=f"{clean_title} ({pdf_path.name} p.{page_idx + 1})",
                        page_number=page_idx + 1,
                        crop_rel_path=f"crops/{crop_filename}",
                        has_figure=has_figure,
                        raw_text=raw_text,
                        source_hash=source_hash,
                    )
                )
    finally:
        doc.close()

    return crops


def crop_manual_region(
    pdf_path: Path,
    course_slug: str,
    rel_pdf_path: str,
    page_number: int,
    x0_norm: float,
    y0_norm: float,
    x1_norm: float,
    y1_norm: float,
    title: str | None = None,
    dpi: int = 150,
) -> ExtractedCrop:
    """Crop a user-selected normalized rectangle [0..1] from a PDF page at 150 DPI."""
    settings.ensure_dirs()
    doc = fitz.open(str(pdf_path))
    try:
        if page_number < 1 or page_number > len(doc):
            raise ValueError(f"Page {page_number} out of range (1..{len(doc)})")
        page = doc[page_number - 1]
        r = page.rect

        nx0, nx1 = sorted((max(0.0, min(1.0, x0_norm)), max(0.0, min(1.0, x1_norm))))
        ny0, ny1 = sorted((max(0.0, min(1.0, y0_norm)), max(0.0, min(1.0, y1_norm))))
        if (nx1 - nx0) < 0.02 or (ny1 - ny0) < 0.02:
            raise ValueError("Crop box is too small")

        clip = fitz.Rect(
            r.x0 + nx0 * r.width,
            r.y0 + ny0 * r.height,
            r.x0 + nx1 * r.width,
            r.y0 + ny1 * r.height,
        )
        raw_text = page.get_text("text", clip=clip).strip()
        has_figure = _rect_intersects_visual(page, clip)

        source_hash = hashlib.sha256(
            f"manual_snip:{course_slug}:{rel_pdf_path}:p{page_number}:{nx0:.4f}:{ny0:.4f}:{nx1:.4f}:{ny1:.4f}".encode(
                "utf-8"
            )
        ).hexdigest()[:32]
        crop_filename = f"snip_{course_slug}_{source_hash}.png"
        crop_abs = settings.resolved_crops_dir / crop_filename
        pix = page.get_pixmap(clip=clip, dpi=dpi)
        pix.save(str(crop_abs))

        first_line = raw_text.splitlines()[0].strip()[:72] if raw_text else f"Snipped Problem p.{page_number}"
        final_title = (title or "").strip() or f"{first_line} ({pdf_path.name} p.{page_number})"

        return ExtractedCrop(
            title=final_title,
            page_number=page_number,
            crop_rel_path=f"crops/{crop_filename}",
            has_figure=has_figure,
            raw_text=raw_text,
            source_hash=source_hash,
        )
    finally:
        doc.close()


def render_pdf_page_png(pdf_path: Path, page_number: int, dpi: int = 150) -> bytes:
    """Render a PDF page to PNG bytes for the interactive PDF viewer + snipping canvas."""
    doc = fitz.open(str(pdf_path))
    try:
        if page_number < 1 or page_number > len(doc):
            raise ValueError(f"Page {page_number} out of range (1..{len(doc)})")
        page = doc[page_number - 1]
        pix = page.get_pixmap(dpi=dpi)
        return pix.tobytes("png")
    finally:
        doc.close()
