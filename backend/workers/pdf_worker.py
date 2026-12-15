#!/usr/bin/env python3
"""Optional PyMuPDF / faster-whisper sidecar CLI invoked by the Go backend."""

from __future__ import annotations

import base64
import hashlib
import json
import re
import sys
from pathlib import Path

LABELLED_EXERCISE = re.compile(r"^\s*(?:Exercise|(?:Practice )?Problem|Task|Question|Uppgift)\s+\d+(?:\.\d+)?\b", re.I)
TEXTBOOK_PRACTICE = re.compile(r"^\s*Practice Problem\s+\d+\.\d+\s*\(solution page\s+\d+\)", re.I)
TEXTBOOK_HOMEWORK = re.compile(r"^\s*\d+\.\d+\s*[◆♦]+(?:\s|$)")
NUMBERED_SECTION = re.compile(r"^\s*\d+(?:\.\d+){2,}\s*$")
NUMBERED_EXAM_QUESTION = re.compile(r"^\s*[1-9]\d?\.\s+\S")
SCORED_QUESTION = re.compile(r"^\s*[1-9]\d?\.\s*\(\s*\d+(?:\.\d+)?\s*(?:p|pts?|points?|poäng)\s*\)", re.I)
EXAM_HEADING = re.compile(r"\b(?:quiz|exam|tentamen)\s*(?:\d+)?\s*$", re.I)
SOLUTION_RE = re.compile(r"^\s*(?:solutions?|answers?|rubri[ck]s?|facit|lösning(?:ar)?)(?:\s|[:.]|$)", re.I)


def _norm_match(s: str) -> str:
    return re.sub(r"[^a-z0-9]+", " ", s.lower()).strip()


def _extract_page_lines(page):
    import fitz

    text_dict = page.get_text("dict", flags=fitz.TEXTFLAGS_DICT & ~fitz.TEXT_PRESERVE_IMAGES)
    lines_out = []
    for block in text_dict.get("blocks", []):
        if block.get("type") != 0:
            continue
        for line in block.get("lines", []):
            txt = "".join(sp.get("text", "") for sp in line.get("spans", [])).strip()
            if not txt:
                continue
            bbox = line.get("bbox")
            if bbox:
                lines_out.append((fitz.Rect(bbox), txt, _norm_match(txt)))
    lines_out.sort(key=lambda item: (item[0].y0, item[0].x0))
    return lines_out


def _expand_exercise_clip(page, base_clip, title: str, exercise_text: str):
    """Expand an AI-estimated exercise crop using PyMuPDF text lines, images, and generous
    redundancy so screenshots are never clipped (err on the side of too big)."""
    import fitz

    pr = page.rect
    page_lines = _extract_page_lines(page)

    # 1. Start with generous redundancy around the base box
    pad_x = max(36.0, pr.width * 0.06)
    pad_y_top = max(28.0, pr.height * 0.04)
    pad_y_bot = max(56.0, pr.height * 0.075)

    clip = fitz.Rect(
        max(pr.x0, base_clip.x0 - pad_x),
        max(pr.y0, base_clip.y0 - pad_y_top),
        min(pr.x1, base_clip.x1 + pad_x),
        min(pr.y1, base_clip.y1 + pad_y_bot),
    )

    # For single-column pages (or wide boxes), prefer full page width so right margins never clip
    if (base_clip.width >= pr.width * 0.38) or not page_lines:
        clip.x0 = min(clip.x0, pr.x0 + pr.width * 0.02)
        clip.x1 = max(clip.x1, pr.x1 - pr.width * 0.02)

    # 2. Text-anchor expansion: locate exercise start/end lines on the page
    candidate_phrases = []
    if title:
        nt = _norm_match(title)
        if len(nt) >= 5:
            candidate_phrases.append(nt)
    if exercise_text:
        raw_lines = [ln.strip() for ln in exercise_text.splitlines() if ln.strip()]
        # Check first 2 lines, last 2 lines, and any sub-part lines like (a), (b), (c), (d)
        pick = raw_lines[:2] + raw_lines[-2:] + [ln for ln in raw_lines if re.match(r"^\([a-z0-9]+\)", ln, re.I)]
        seen_p = set()
        for ln in pick:
            nl = _norm_match(ln)
            if len(nl) >= 5 and nl not in seen_p:
                seen_p.add(nl)
                candidate_phrases.append(nl)

    matched_rects = []
    base_mid_y = (base_clip.y0 + base_clip.y1) * 0.5
    max_search_dist = max(pr.height * 0.45, base_clip.height * 1.8)

    for phrase in candidate_phrases:
        tokens = [t for t in phrase.split() if len(t) >= 2]
        if not tokens:
            continue
        best_line = None
        best_score = 0.0
        for lrect, _raw, lnorm in page_lines:
            if not lnorm:
                continue
            # Direct substring match or high token overlap
            if phrase in lnorm or (len(lnorm) >= 8 and lnorm in phrase):
                score = 1.0
            else:
                hits = sum(1 for t in tokens if t in lnorm)
                score = hits / len(tokens)
            if score < 0.65:
                continue
            dist = abs(((lrect.y0 + lrect.y1) * 0.5) - base_mid_y)
            if dist > max_search_dist:
                continue
            # Slightly prefer lines closer to the LLM box when multiple lines match
            weighted = score - 0.15 * (dist / max(pr.height, 1.0))
            if weighted > best_score:
                best_score = weighted
                best_line = lrect
        if best_line is not None:
            matched_rects.append(best_line)

    if matched_rects:
        anchor_rect = fitz.Rect(matched_rects[0])
        for mr in matched_rects[1:]:
            anchor_rect |= mr
        # If base_clip was a full-page fallback, frame directly around matched lines with generous redundancy
        if base_clip.height >= pr.height * 0.75:
            clip = fitz.Rect(
                min(pr.x0 + pr.width * 0.02, anchor_rect.x0 - 24.0),
                max(pr.y0, anchor_rect.y0 - 28.0),
                max(pr.x1 - pr.width * 0.02, anchor_rect.x1 + 24.0),
                min(pr.y1, anchor_rect.y1 + 44.0),
            )
        else:
            # Union with generous padding around matched text lines
            clip.x0 = min(clip.x0, anchor_rect.x0 - 24.0)
            clip.x1 = max(clip.x1, anchor_rect.x1 + 24.0)
            clip.y0 = min(clip.y0, anchor_rect.y0 - 22.0)
            clip.y1 = max(clip.y1, anchor_rect.y1 + 36.0)

    # 3. Snap to whole text lines so no top/bottom/left/right line is ever sliced in half
    for _ in range(2):
        expanded = False
        for lrect, _raw, _lnorm in page_lines:
            # Horizontal overlap check + vertical intersection
            if lrect.y1 > clip.y0 and lrect.y0 < clip.y1 and lrect.x1 > clip.x0 - 20.0 and lrect.x0 < clip.x1 + 20.0:
                new_x0 = min(clip.x0, lrect.x0 - 14.0)
                new_x1 = max(clip.x1, lrect.x1 + 14.0)
                new_y0 = min(clip.y0, lrect.y0 - 6.0)
                new_y1 = max(clip.y1, lrect.y1 + 8.0)
                if new_x0 < clip.x0 or new_x1 > clip.x1 or new_y0 < clip.y0 or new_y1 > clip.y1:
                    clip = fitz.Rect(new_x0, new_y0, new_x1, new_y1)
                    expanded = True
        if not expanded:
            break

    # 4. Include any intersecting images or substantial vector figures completely
    try:
        for img in page.get_images(full=True):
            for img_rect in page.get_image_rects(img[0]):
                if not (img_rect & clip).is_empty and img_rect.get_area() > 400:
                    clip |= img_rect
    except Exception:
        pass

    # Final breathing room clamped to page bounds
    clip = fitz.Rect(
        max(pr.x0 + 2.0, clip.x0 - 12.0),
        max(pr.y0 + 2.0, clip.y0 - 14.0),
        min(pr.x1 - 2.0, clip.x1 + 12.0),
        min(pr.y1 - 2.0, clip.y1 + 20.0),
    )
    return clip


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
    textbook = req.get("textbook", False)
    try:
        exam_seen = False
        for page_idx in range(len(doc)):
            if len(crops) >= max_crops:
                break
            page = doc[page_idx]
            page_rect = page.rect
            anchors = []
            lines = _extract_page_lines(page)
            exam_seen = exam_seen or any(EXAM_HEADING.search(line) for _, line, _ in lines[:6])
            # shortcut: numbered exams with inline worked solutions need semantic extraction.
            has_solutions = any(SOLUTION_RE.match(line) for _, line, _ in lines)
            for rect, line, _ in lines:
                numbered = SCORED_QUESTION.match(line) or (
                    exam_seen and rect.y0 < page_rect.height / 3 and NUMBERED_EXAM_QUESTION.match(line)
                )
                if SOLUTION_RE.match(line) or NUMBERED_SECTION.match(line):
                    anchors.append((rect.y0, None))
                else:
                    labelled = (TEXTBOOK_PRACTICE.match(line) if textbook else LABELLED_EXERCISE.match(line))
                    if labelled or TEXTBOOK_HOMEWORK.match(line) or (not textbook and numbered and not has_solutions):
                        if not anchors or abs(rect.y0 - anchors[-1][0]) > 8.0:
                            anchors.append((rect.y0, line[:100]))
            dividers = []
            if textbook and any(label and TEXTBOOK_PRACTICE.match(label) for _, label in anchors):
                dividers = sorted(d["rect"].y0 for d in page.get_drawings()
                                  if d["rect"].width >= page_rect.width * .6 and d["rect"].height < 2)
            for idx, (y_start, heading) in enumerate(anchors):
                if len(crops) >= max_crops:
                    break
                if heading is None:
                    continue
                y_end = anchors[idx + 1][0] if idx + 1 < len(anchors) else page_rect.y1 - 8.0
                if TEXTBOOK_PRACTICE.match(heading) and any(abs(y - y_start) < 10 for y in dividers):
                    y_end = min(y_end, next((y + 3 for y in dividers if y > y_start + 30), y_end))
                clip_y0 = max(page_rect.y0, y_start - 1.0)
                clip_y1 = y_end - 1.0
                clip = fitz.Rect(
                    max(page_rect.x0 + 4.0, page_rect.x0 + page_rect.width * 0.02),
                    clip_y0,
                    min(page_rect.x1 - 4.0, page_rect.x1 - page_rect.width * 0.02),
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
        if req.get("smart_expand"):
            clip = _expand_exercise_clip(page, clip, str(req.get("title") or ""), str(req.get("exercise_text") or ""))
        raw_text = page.get_text("text", clip=clip).strip()
        has_figure = _rect_intersects_visual(page, clip)
        ex0 = (clip.x0 - r.x0) / max(r.width, 1.0)
        ey0 = (clip.y0 - r.y0) / max(r.height, 1.0)
        ex1 = (clip.x1 - r.x0) / max(r.width, 1.0)
        ey1 = (clip.y1 - r.y0) / max(r.height, 1.0)
        source_hash = hashlib.sha256(
            f"manual_snip:{course_slug}:{rel_pdf_path}:p{page_number}:{ex0:.4f}:{ey0:.4f}:{ex1:.4f}:{ey1:.4f}".encode("utf-8")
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
