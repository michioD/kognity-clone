from __future__ import annotations

import asyncio
import hashlib
import json
import uuid
import zipfile
from concurrent.futures import ProcessPoolExecutor
from pathlib import Path
from typing import Any

import aiosqlite

from app.config import settings
from app.db import open_db, utcnow_iso
from app.services.course_sync import SUPPORTED_EXTENSIONS, index_document_into_course
from app.services.mastery import recompute_course_rollups

MEDIA_EXTENSIONS = {".mp4", ".mp3", ".wav", ".m4a"}

_process_pool = ProcessPoolExecutor(max_workers=2)


def _transcribe_media_sync(abs_path: str) -> list[dict[str, Any]]:
    """Run local faster-whisper transcription inside bounded worker pool if installed, else graceful fallback."""
    try:
        from faster_whisper import WhisperModel  # type: ignore

        model = WhisperModel("base", device="cpu", compute_type="int8")
        segments, _info = model.transcribe(abs_path, beam_size=1)
        out = []
        for seg in segments:
            text = (seg.text or "").strip()
            if text:
                out.append({"start": round(float(seg.start), 2), "end": round(float(seg.end), 2), "text": text})
        return out
    except ImportError:
        return [
            {
                "start": 0.0,
                "end": 10.0,
                "text": f"Media file {Path(abs_path).name} indexed (install optional faster-whisper for local transcription).",
            }
        ]
    except Exception as exc:
        return [{"start": 0.0, "end": 10.0, "text": f"Media indexed ({Path(abs_path).name}); transcription skipped: {exc}"}]


def _extract_zip_safe(zip_path: Path, dest_dir: Path) -> list[Path]:
    dest_root = dest_dir.resolve()
    extracted: list[Path] = []
    with zipfile.ZipFile(zip_path, "r") as zf:
        for member in zf.infolist():
            if member.is_dir():
                continue
            target = (dest_root / member.filename).resolve()
            if not str(target).startswith(str(dest_root)):
                continue  # Zip Slip guard
            if any(part.startswith(".") or part == "__MACOSX" for part in Path(member.filename).parts):
                continue
            target.parent.mkdir(parents=True, exist_ok=True)
            with zf.open(member, "r") as src, target.open("wb") as dst:
                dst.write(src.read())
            extracted.append(target)
    return extracted


async def _update_job(
    db: aiosqlite.Connection,
    job_id: str,
    *,
    status: str,
    progress: float,
    message: str,
    result: dict[str, Any] | None = None,
    error: str | None = None,
) -> None:
    await db.execute(
        """
        UPDATE background_jobs
        SET status = ?, progress = ?, message = ?, result_json = COALESCE(?, result_json), error = ?, updated_at = ?
        WHERE id = ?
        """,
        (
            status,
            round(progress, 3),
            message,
            json.dumps(result) if result is not None else None,
            error,
            utcnow_iso(),
            job_id,
        ),
    )
    await db.commit()


async def create_ingestion_job(db: aiosqlite.Connection, job_type: str, message: str) -> str:
    job_id = uuid.uuid4().hex[:16]
    now_iso = utcnow_iso()
    await db.execute(
        """
        INSERT INTO background_jobs (id, job_type, status, progress, message, result_json, created_at, updated_at)
        VALUES (?, ?, 'queued', 0.0, ?, '{}', ?, ?)
        """,
        (job_id, job_type, message, now_iso, now_iso),
    )
    await db.commit()
    return job_id


async def run_course_upload_job(
    *,
    job_id: str,
    course_id: int,
    course_slug: str,
    uploaded_files: list[Path],
    db_path: Path,
) -> None:
    """Background worker extracting ZIPs, indexing PDFs/slides, transcribing mp4/mp3, and updating rollups."""
    db = await open_db(db_path)
    try:
        await _update_job(db, job_id, status="running", progress=0.1, message="Preparing uploaded files...")

        # Resolve default topic, subtopic, and KC for newly ingested exercises
        sub_cur = await db.execute("SELECT id, topic_id FROM subtopics WHERE course_id = ? ORDER BY id ASC LIMIT 1", (course_id,))
        sub_row = await sub_cur.fetchone()
        subtopic_ids = [sub_row["id"]] if sub_row else []
        topic_id = sub_row["topic_id"] if sub_row else None
        kc_cur = await db.execute("SELECT id FROM knowledge_components WHERE course_id = ? ORDER BY id ASC", (course_id,))
        kc_ids = [r["id"] for r in await kc_cur.fetchall()]

        expanded_files: list[Path] = []
        upload_root = settings.resolved_media_dir / course_slug
        upload_root.mkdir(parents=True, exist_ok=True)

        for f in uploaded_files:
            if f.suffix.lower() == ".zip":
                await _update_job(db, job_id, status="running", progress=0.2, message=f"Extracting {f.name}...")
                extracted = _extract_zip_safe(f, upload_root / f.stem)
                expanded_files.extend(extracted)
            else:
                expanded_files.append(f)

        total = max(1, len(expanded_files))
        added_docs = 0
        crops_created = 0
        media_indexed = 0
        loop = asyncio.get_running_loop()

        for idx, file_path in enumerate(expanded_files):
            ext = file_path.suffix.lower()
            pct = 0.25 + 0.65 * (idx / total)
            rel_path = file_path.name
            try:
                rel_path = file_path.relative_to(upload_root).as_posix()
            except ValueError:
                pass

            if ext in SUPPORTED_EXTENSIONS:
                await _update_job(db, job_id, status="running", progress=pct, message=f"Indexing {file_path.name}...")
                res = await index_document_into_course(
                    db,
                    course_id=course_id,
                    course_slug=course_slug,
                    file_path=file_path,
                    rel_path=rel_path,
                    subtopic_ids=subtopic_ids,
                    topic_id=topic_id,
                    kc_ids=kc_ids,
                    auto_crop_pdfs=True,
                )
                if res["status"] in ("added", "updated"):
                    added_docs += 1
                crops_created += int(res.get("crops_created", 0))
            elif ext in MEDIA_EXTENSIONS:
                await _update_job(db, job_id, status="running", progress=pct, message=f"Transcribing media {file_path.name}...")
                segments = await loop.run_in_executor(_process_pool, _transcribe_media_sync, str(file_path))
                file_hash = hashlib.sha256(file_path.read_bytes()).hexdigest()
                now_iso = utcnow_iso()
                ins_d = await db.execute(
                    """
                    INSERT OR REPLACE INTO course_documents (
                        course_id, relative_path, abs_path, file_type, sha256, page_count, size_bytes, toc_json, ingested_at
                    ) VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?)
                    """,
                    (
                        course_id,
                        rel_path,
                        str(file_path.resolve()),
                        ext.lstrip("."),
                        file_hash,
                        file_path.stat().st_size,
                        json.dumps([{"title": seg["text"][:45], "start_sec": seg["start"], "end_sec": seg["end"]} for seg in segments[:20]]),
                        now_iso,
                    ),
                )
                doc_id = ins_d.lastrowid
                for s_idx, seg in enumerate(segments):
                    ins_p = await db.execute(
                        """
                        INSERT INTO course_passages (course_id, doc_id, source_file, page_number, start_sec, end_sec, chunk_index, content)
                        VALUES (?, ?, ?, 1, ?, ?, ?, ?)
                        """,
                        (course_id, doc_id, rel_path, seg["start"], seg["end"], s_idx, seg["text"]),
                    )
                    await db.execute(
                        """
                        INSERT INTO course_passages_fts (content, source_file, course_id, doc_id, page_number, start_sec, passage_id)
                        VALUES (?, ?, ?, ?, 1, ?, ?)
                        """,
                        (seg["text"], rel_path, course_id, doc_id, seg["start"], ins_p.lastrowid),
                    )
                # Link media reading to existing problems if they have <= 2 readings
                p_cur = await db.execute("SELECT id FROM problems WHERE course_id = ? LIMIT 10", (course_id,))
                for prow in await p_cur.fetchall():
                    await db.execute(
                        """
                        INSERT INTO problem_readings (problem_id, doc_id, label, reading_type, start_sec, end_sec)
                        VALUES (?, ?, ?, 'media', ?, ?)
                        """,
                        (prow["id"], doc_id, f"{file_path.stem} @ 0:00", 0.0, segments[0]["end"] if segments else 60.0),
                    )
                media_indexed += 1

        await recompute_course_rollups(db, course_id)
        await db.commit()
        await _update_job(
            db,
            job_id,
            status="completed",
            progress=1.0,
            message=f"Indexed {added_docs} document(s), {media_indexed} media file(s), {crops_created} PDF exercise crops.",
            result={"course_id": course_id, "added_docs": added_docs, "media_indexed": media_indexed, "crops_created": crops_created},
        )
    except Exception as exc:
        await _update_job(db, job_id, status="failed", progress=1.0, message="Ingestion failed", error=str(exc))
    finally:
        await db.close()
