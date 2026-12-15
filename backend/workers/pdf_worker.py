#!/usr/bin/env python3
"""Optional PyMuPDF / faster-whisper sidecar CLI invoked by the Go backend."""

from __future__ import annotations

import base64
import hashlib
import json
import re
import sys
from pathlib import Path

ANCHOR_RE = re.compile(
    r"^\s*(?:Exercise|Problem|Task|Question|Uppgift)\s+\d+(?:\.\d+)?\b"
    r"|(?:\(\s*\d+(?:\.\d+)?\s*(?:p|pts?|points?|poäng)\s*\)|\b\d+(?:\.\d+)?\s*(?:p|pts?|points?|poäng)\b\s*$)",
    re.IGNORECASE,
)


def _rect_intersects_visual(page, clip_rect) -> bool:
    import fitz

    try:
        for img in page.get_images(full=True):
            xref = img[0]
            for img_rect in page.get_image_rects(xref):
                inter = img_rect & clip_rect
                if not inter.is_empty and inter.get_area() > 400:
                    return True
    except Exception:
        pass

    try:
        meaningful = 0
        for drawing in page.get_drawings():
            d_rect = drawing.get("rect")
            if d_rect is None:
                continue
            r = fitz.Rect(d_rect)
            inter = r & clip_rect
            if inter.is_empty:
                continue
            if (r.height >= 4.0 and r.width >= 6.0 and r.get_area() >= 60.0) or len(drawing.get("items", [])) >= 3:
                meaningful += 1
            if meaningful >= 4:
                return True
    except Exception:
        pass
    return False


def cmd_extract_pdf(req: dict) -> dict:
    import fitz

    pdf_path = Path(req["pdf_path"])
    doc = fitz.open(str(pdf_path))
    try:
        total = len(doc)
        raw_toc = doc.get_toc(simple=True) or []
        toc = []
        for idx, item in enumerate(raw_toc):
            if len(item) < 3:
                continue
            level, title, page = int(item[0]), str(item[1]).strip(), max(1, int(item[2]))
            next_page = total
            if idx + 1 < len(raw_toc) and len(raw_toc[idx + 1]) >= 3:
                next_page = max(page, int(raw_toc[idx + 1][2]) - 1)
            toc.append({
                "level": level,
                "title": title,
                "start_page": page,
                "end_page": min(total, max(page, next_page)),
            })

        pages = []
        for idx in range(total):
            txt = doc[idx].get_text("text").strip()
            if txt:
                pages.append({"page": idx + 1, "text": txt})
        return {"ok": True, "page_count": total, "toc": toc, "pages": pages}
    finally:
        doc.close()


def cmd_render_page(req: dict) -> dict:
    import fitz

    doc = fitz.open(req["pdf_path"])
    try:
        pg = int(req["page_number"])
        dpi = int(req.get("dpi", 150))
        if pg < 1 or pg > len(doc):
            return {"ok": False, "error": f"Page {pg} out of range (1..{len(doc)})"}
        pix = doc[pg - 1].get_pixmap(dpi=dpi)
        return {"ok": True, "png_b64": base64.b64encode(pix.tobytes("png")).decode("ascii")}
    finally:
        doc.close()


def cmd_crop_auto(req: dict) -> dict:
    import fitz

    pdf_path = Path(req["pdf_path"])
    course_slug = req["course_slug"]
    rel_pdf_path = req["rel_pdf_path"]
    crops_dir = Path(req["crops_dir"])
    crops_dir.mkdir(parents=True, exist_ok=True)
    max_crops = int(req.get("max_crops", 15))
    dpi = int(req.get("dpi", 150))

    doc = fitz.open(str(pdf_path))
    crops = []
    try:
        margin_x, margin_y = 18.0, 10.0
        for page_idx in range(len(doc)):
            if len(crops) >= max_crops:
                break
            page = doc[page_idx]
            page_rect = page.rect
            text_dict = page.get_text("dict", flags=fitz.TEXTFLAGS_DICT & ~fitz.TEXT_PRESERVE_IMAGES)
            anchors = []
            for block in text_dict.get("blocks", []):
                if block.get("type") != 0:
                    continue
                lines = block.get("lines", [])
                if not lines:
                    continue
                first_line = "".join(s.get("text", "") for s in lines[0].get("spans", [])).strip()
                if first_line and ANCHOR_RE.search(first_line):
                    y0 = float(block["bbox"][1])
                    if not anchors or abs(y0 - anchors[-1][0]) > 14.0:
                        anchors.append((y0, first_line[:100]))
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
                crop_abs = crops_dir / crop_filename
                if not crop_abs.exists():
                    page.get_pixmap(clip=clip, dpi=dpi).save(str(crop_abs))
                clean_title = re.sub(r"\s+", " ", heading).strip()
                if len(clean_title) > 90:
                    clean_title = clean_title[:87] + "..."
                crops.append({
                    "title": f"{clean_title} ({pdf_path.name} p.{page_idx + 1})",
                    "page_number": page_idx + 1,
                    "crop_rel_path": f"crops/{crop_filename}",
                    "has_figure": has_figure,
                    "raw_text": raw_text,
                    "source_hash": source_hash,
                })
        return {"ok": True, "crops": crops}
    finally:
        doc.close()


def cmd_crop_manual(req: dict) -> dict:
    import fitz

    pdf_path = Path(req["pdf_path"])
    course_slug = req["course_slug"]
    rel_pdf_path = req["rel_pdf_path"]
    crops_dir = Path(req["crops_dir"])
    crops_dir.mkdir(parents=True, exist_ok=True)
    page_number = int(req["page_number"])
    dpi = int(req.get("dpi", 150))

    doc = fitz.open(str(pdf_path))
    try:
        if page_number < 1 or page_number > len(doc):
            return {"ok": False, "error": f"Page {page_number} out of range (1..{len(doc)})"}
        page = doc[page_number - 1]
        r = page.rect
        nx0, nx1 = sorted((max(0.0, min(1.0, float(req["x0"]))), max(0.0, min(1.0, float(req["x1"])))))
        ny0, ny1 = sorted((max(0.0, min(1.0, float(req["y0"]))), max(0.0, min(1.0, float(req["y1"])))))
        if (nx1 - nx0) < 0.02 or (ny1 - ny0) < 0.02:
            return {"ok": False, "error": "Crop box is too small"}

        clip = fitz.Rect(
            r.x0 + nx0 * r.width,
            r.y0 + ny0 * r.height,
            r.x0 + nx1 * r.width,
            r.y0 + ny1 * r.height,
        )
        raw_text = page.get_text("text", clip=clip).strip()
        has_figure = _rect_intersects_visual(page, clip)
        source_hash = hashlib.sha256(
            f"manual_snip:{course_slug}:{rel_pdf_path}:p{page_number}:{nx0:.4f}:{ny0:.4f}:{nx1:.4f}:{ny1:.4f}".encode("utf-8")
        ).hexdigest()[:32]
        crop_filename = f"snip_{course_slug}_{source_hash}.png"
        crop_abs = crops_dir / crop_filename
        page.get_pixmap(clip=clip, dpi=dpi).save(str(crop_abs))

        first_line = raw_text.splitlines()[0].strip()[:72] if raw_text else f"Snipped Problem p.{page_number}"
        final_title = (req.get("title") or "").strip() or f"{first_line} ({pdf_path.name} p.{page_number})"
        return {
            "ok": True,
            "crop": {
                "title": final_title,
                "page_number": page_number,
                "crop_rel_path": f"crops/{crop_filename}",
                "has_figure": has_figure,
                "raw_text": raw_text,
                "source_hash": source_hash,
            },
        }
    finally:
        doc.close()


def cmd_transcribe_media(req: dict) -> dict:
    abs_path = req["abs_path"]
    try:
        from faster_whisper import WhisperModel  # type: ignore

        model = WhisperModel("base", device="cpu", compute_type="int8")
        segments, _info = model.transcribe(abs_path, beam_size=1)
        out = []
        for seg in segments:
            text = (seg.text or "").strip()
            if text:
                out.append({"start": round(float(seg.start), 2), "end": round(float(seg.end), 2), "text": text})
        return {"ok": True, "segments": out}
    except ImportError:
        return {
            "ok": True,
            "segments": [{
                "start": 0.0,
                "end": 10.0,
                "text": f"Media file {Path(abs_path).name} indexed (install optional faster-whisper for local transcription).",
            }],
        }
    except Exception as exc:
        return {
            "ok": True,
            "segments": [{"start": 0.0, "end": 10.0, "text": f"Media indexed ({Path(abs_path).name}); transcription skipped: {exc}"}],
        }


def dispatch(req):
    op = req.get("op")
    try:
        if op == "extract_pdf":
            res = cmd_extract_pdf(req)
        elif op == "render_page":
            res = cmd_render_page(req)
        elif op == "crop_auto":
            res = cmd_crop_auto(req)
        elif op == "crop_manual":
            res = cmd_crop_manual(req)
        elif op == "transcribe_media":
            res = cmd_transcribe_media(req)
        else:
            res = {"ok": False, "error": f"Unknown op: {op}"}
    except Exception as exc:
        res = {"ok": False, "error": str(exc)}
    return res


def main():
    if "--stream" in sys.argv:
        # One JSON object per line. Keep PyMuPDF loaded for this upload only.
        for line in sys.stdin:
            print(json.dumps(dispatch(json.loads(line))), flush=True)
    else:
        sys.stdout.write(json.dumps(dispatch(json.load(sys.stdin))))


if __name__ == "__main__":
    main()
