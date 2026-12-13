from __future__ import annotations

import hashlib
import json
import re
from pathlib import Path
from typing import Any

import aiosqlite
import fitz  # PyMuPDF
import yaml
from docx import Document as DocxDocument
from pptx import Presentation

from app.config import settings
from app.db import utcnow_iso
from app.services.difficulty_scorer import score_problem_cold_start, tier_to_base_elo
from app.services.drill_generators import generate_starter_drills_for_course
from app.services.mastery import recompute_course_rollups
from app.services.pdf_cropper import crop_exercises_from_pdf
from app.services.pdf_slicer import extract_pdf_toc

SUPPORTED_EXTENSIONS = {".pdf", ".docx", ".pptx", ".md", ".txt"}

PREINJECTED_COURSES: list[dict[str, Any]] = [
    {
        "slug": "el2805",
        "code": "EL2805",
        "title": "Reinforcement Learning",
        "description": "Markov processes, MDPs, dynamic programming, multi-armed bandits, TD/Q-learning/SARSA, function approximation, and policy gradients.",
        "folder_patterns": ["el2805", "reinforcement-learning"],
        "notation_sheet": (
            "EL2805 Reinforcement Learning: s in S, a in A, gamma in [0,1), P(s'|s,a), pi(a|s), "
            "G_t = sum gamma^k R_{t+k+1}, V^pi(s), Q^pi(s,a), T*V(s)=max_a[r+gamma sum P(s'|s,a)V(s')]."
        ),
        "kcs": [
            {"slug": "discounted-return", "name": "Discounted Return G_t", "prereqs": []},
            {"slug": "bellman-optimality", "name": "Bellman Optimality Backup", "prereqs": ["discounted-return"]},
            {"slug": "td-bootstrapping", "name": "TD / Q-Learning Bootstrapping", "prereqs": ["bellman-optimality"]},
        ],
        "topics": [
            {
                "slug": "mdps-and-dp",
                "title": "Topic 1: MDPs & Dynamic Programming",
                "description": "Returns, value functions, and Bellman expectation/optimality backups.",
                "subtopics": [
                    {"slug": "mdp-returns", "title": "1.1 Markov Processes & Returns", "formula_notes": "$G_t = \\sum_{k=0}^\\infty \\gamma^k R_{t+k+1}$"},
                    {"slug": "bellman-dp", "title": "1.2 Bellman Equations & Value Iteration", "formula_notes": "$V^*(s) = \\max_a [R(s,a) + \\gamma \\sum_{s'} P(s'|s,a)V^*(s')]$"},
                ],
            },
            {
                "slug": "model-free-rl",
                "title": "Topic 2: Model-Free TD & Policy Gradients",
                "description": "Bandits, Q-learning, SARSA, function approximation, and actor-critic.",
                "subtopics": [
                    {"slug": "td-control", "title": "2.1 Q-Learning & SARSA", "formula_notes": "$Q(s,a) \\leftarrow Q(s,a) + \\alpha[r + \\gamma \\max_{a'} Q(s',a') - Q(s,a)]$"},
                ],
            },
        ],
    },
    {
        "slug": "sf2863",
        "code": "SF2863",
        "title": "Systems Engineering",
        "description": "Discrete/continuous Markov chains, M/M/c queueing models, Jackson networks, inventory optimization, and METRIC spare parts.",
        "folder_patterns": ["sf2863", "systems-engineering"],
        "notation_sheet": (
            "SF2863 Systems Engineering: pi P = pi, pi Q = 0, sum pi_i = 1, rho = lambda/(c*mu), "
            "a = lambda/mu, L = lambda*W, EOQ Q* = sqrt(2KD/h), Delta EBO_i(s_i)/c_i."
        ),
        "kcs": [
            {"slug": "dtmc-balance", "name": "DTMC Balance Equations", "prereqs": []},
            {"slug": "mm1-metrics", "name": "M/M/1 Queueing Metrics", "prereqs": ["dtmc-balance"]},
            {"slug": "erlang-c", "name": "M/M/c Erlang-C Queueing", "prereqs": ["mm1-metrics"]},
            {"slug": "marginal-allocation", "name": "METRIC Marginal Allocation", "prereqs": ["mm1-metrics"]},
        ],
        "topics": [
            {
                "slug": "markov-and-queues",
                "title": "Topic 1: Markov Chains & Queueing Models",
                "description": "Balance equations, birth-death queues, M/M/1, and M/M/c Erlang-C.",
                "subtopics": [
                    {"slug": "dtmc-steady-state", "title": "1.1 Discrete & Continuous Markov Chains", "formula_notes": "$\\pi P = \\pi,\\; \\sum \\pi_i = 1$"},
                    {"slug": "mmc-queueing", "title": "1.2 M/M/1 & M/M/c Queueing", "formula_notes": "$L = \\frac{\\rho}{1-\\rho},\\; L_q = \\frac{P_0 a^c \\rho}{c!(1-\\rho)^2}$"},
                ],
            },
            {
                "slug": "inventory-and-spares",
                "title": "Topic 2: Inventory & METRIC Spare Parts",
                "description": "EOQ, newsvendor, Palm's theorem, and marginal allocation.",
                "subtopics": [
                    {"slug": "spare-parts-metric", "title": "2.1 Spare Parts & Marginal Allocation", "formula_notes": "$i^* = \\arg\\max_i \\frac{\\Delta \\text{EBO}_i(s_i)}{c_i}$"},
                ],
            },
        ],
    },
    {
        "slug": "id1200",
        "code": "ID1200",
        "title": "ID1200 Operating Systems",
        "description": "Processes, CPU scheduling, synchronization, deadlocks, virtual memory paging, TLBs, and file systems.",
        "folder_patterns": ["id1200", "operating-systems"],
        "notation_sheet": (
            "ID1200 Operating Systems: Turnaround = Completion - Arrival, Waiting = Turnaround - Burst, "
            "EAT = alpha*(t_TLB+t_mem) + (1-alpha)*(t_TLB+2*t_mem), Banker's Need = Max - Allocation."
        ),
        "kcs": [
            {"slug": "cpu-scheduling-sjf", "name": "CPU Scheduling (SJF / RR)", "prereqs": []},
            {"slug": "tlb-paging", "name": "Virtual Memory & TLB Paging", "prereqs": ["cpu-scheduling-sjf"]},
            {"slug": "banker-safety", "name": "Deadlock & Banker's Algorithm", "prereqs": ["tlb-paging"]},
        ],
        "topics": [
            {
                "slug": "processes-scheduling",
                "title": "Topic 1: Processes, Threads & Scheduling",
                "description": "CPU bursts, SJF, Round-Robin, synchronization, and deadlocks.",
                "subtopics": [
                    {"slug": "cpu-scheduling", "title": "1.1 CPU Scheduling Policies", "formula_notes": "$W_{\\text{avg}} = \\frac{1}{n}\\sum (T_{\\text{turnaround}} - T_{\\text{burst}})$"},
                    {"slug": "deadlocks-banker", "title": "1.2 Deadlocks & Banker's Safety", "formula_notes": "$\\text{Need}_i \\le \\text{Work}$"},
                ],
            },
            {
                "slug": "memory-and-io",
                "title": "Topic 2: Virtual Memory & Paging",
                "description": "Page tables, multi-level paging, TLB Effective Access Time, and page replacement.",
                "subtopics": [
                    {"slug": "virtual-memory-tlb", "title": "2.1 Paging & TLB Performance", "formula_notes": "$\\text{EAT} = \\alpha(t_{\\text{TLB}}+t_{\\text{mem}}) + (1-\\alpha)(t_{\\text{TLB}}+2t_{\\text{mem}})$"},
                ],
            },
        ],
    },
    {
        "slug": "computer-hardware",
        "code": "COMP-ARCH",
        "title": "Computer Hardware (ISA to Memory Hierarchy)",
        "description": "Beginning with Instruction Set Architecture (ISA), advancing through datapaths, pipelining, and cache memory hierarchy.",
        "folder_patterns": ["computer-hardware", "hardware", "isa", "comp-arch", "is1200"],
        "notation_sheet": (
            "Computer Hardware (ISA): RV32I 32-bit little-endian RISC-V, "
            "R-type funct7[31:25]|rs2[24:20]|rs1[19:15]|funct3[14:12]|rd[11:7]|opcode[6:0], "
            "B-type PC-relative signed byte offset, AMAT = HitTime + MissRate * MissPenalty."
        ),
        "kcs": [
            {"slug": "rv32i-bitfields", "name": "RV32I Instruction Bit-Fields", "prereqs": []},
            {"slug": "pc-relative-branch", "name": "PC-Relative Branch Addressing", "prereqs": ["rv32i-bitfields"]},
            {"slug": "cache-amat", "name": "Cache Hierarchy & AMAT", "prereqs": ["rv32i-bitfields"]},
        ],
        "topics": [
            {
                "slug": "instruction-set-architecture",
                "title": "Topic 1: Instruction Set Architecture (ISA)",
                "description": "R/I/S/B formats, registers, sign extension, and PC-relative branch offsets.",
                "subtopics": [
                    {"slug": "isa-encoding", "title": "1.1 RV32I R/I-Type Bit Encoding", "formula_notes": "`funct7|rs2|rs1|funct3|rd|opcode`"},
                    {"slug": "branch-addressing", "title": "1.2 Immediate Sign Extension & Branch Offsets", "formula_notes": "$\\text{Target} = \\text{PC} + \\text{SignExt}(\\text{imm})$"},
                ],
            },
            {
                "slug": "datapath-and-caches",
                "title": "Topic 2: Pipelining & Memory Hierarchy",
                "description": "Single-cycle datapath, pipeline hazards, and multi-level caches.",
                "subtopics": [
                    {"slug": "cache-hierarchy", "title": "2.1 Caches & AMAT", "formula_notes": "$\\text{AMAT} = t_{\\text{hit}} + \\text{MR} \\cdot t_{\\text{miss}}$"},
                ],
            },
        ],
    },
]


def _sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def _chunk_text(text_content: str, max_chars: int = 1200) -> list[str]:
    clean = re.sub(r"\n{3,}", "\n\n", text_content or "").strip()
    if not clean:
        return []
    chunks: list[str] = []
    start = 0
    while start < len(clean):
        end = min(len(clean), start + max_chars)
        if end < len(clean):
            split_at = clean.rfind("\n", start + max_chars // 2, end)
            if split_at != -1:
                end = split_at
        piece = clean[start:end].strip()
        if piece:
            chunks.append(piece)
        start = max(end, start + 1)
    return chunks


def extract_document_pages(path: Path) -> tuple[list[tuple[int, str]], int, list[dict[str, Any]]]:
    ext = path.suffix.lower()
    if ext == ".pdf":
        pages: list[tuple[int, str]] = []
        toc = extract_pdf_toc(path)
        doc = fitz.open(str(path))
        try:
            page_count = len(doc)
            for idx in range(page_count):
                txt = doc[idx].get_text("text").strip()
                if txt:
                    pages.append((idx + 1, txt))
            return pages, page_count, toc
        finally:
            doc.close()
    if ext == ".docx":
        doc = DocxDocument(str(path))
        txt = "\n".join(p.text for p in doc.paragraphs if p.text.strip())
        return ([(1, txt)] if txt else []), 1, []
    if ext == ".pptx":
        prs = Presentation(str(path))
        slides: list[tuple[int, str]] = []
        for idx, slide in enumerate(prs.slides, start=1):
            parts = [s.text_frame.text for s in slide.shapes if getattr(s, "has_text_frame", False) and s.text_frame]
            txt = "\n".join(p.strip() for p in parts if p.strip())
            if txt:
                slides.append((idx, txt))
        return slides, len(prs.slides), []
    if ext in (".md", ".txt"):
        txt = path.read_text(encoding="utf-8", errors="ignore").strip()
        return ([(1, txt)] if txt else []), 1, []
    return [], 0, []


def _load_courses_yaml(course_dir: Path) -> dict[str, str]:
    yaml_path = course_dir / "courses.yaml"
    if not yaml_path.exists():
        return {}
    try:
        data = yaml.safe_load(yaml_path.read_text(encoding="utf-8")) or {}
        out: dict[str, str] = {}
        courses_list = data.get("courses", data) if isinstance(data, dict) else {}
        if isinstance(courses_list, dict):
            for k, v in courses_list.items():
                if isinstance(v, str):
                    out[k.lower()] = v
                elif isinstance(v, dict) and v.get("folder"):
                    out[k.lower()] = str(v["folder"])
        return out
    except Exception:
        return {}


def _match_course_folder(course_dir: Path, spec: dict[str, Any], yaml_map: dict[str, str]) -> Path | None:
    slug = spec["slug"]
    if slug in yaml_map:
        cand = Path(yaml_map[slug])
        if not cand.is_absolute():
            cand = course_dir / cand
        if cand.exists() and cand.is_dir():
            return cand

    if not course_dir.exists():
        return None

    search_roots = [course_dir]
    archived = course_dir / "0.archived-courses"
    if archived.exists() and archived.is_dir():
        search_roots.append(archived)

    patterns = [p.lower() for p in spec.get("folder_patterns", [slug])]
    for root in search_roots:
        dirs = sorted([d for d in root.iterdir() if d.is_dir() and not d.name.startswith(".")])
        for d in dirs:
            low = d.name.lower()
            if any(low == p or low.startswith(p) for p in patterns):
                return d
        for d in dirs:
            low = d.name.lower()
            if any(p in low for p in patterns):
                return d
    return None


def _is_exercise_pdf(rel_path: str) -> bool:
    low = rel_path.lower()
    if not low.endswith(".pdf"):
        return False
    if "solution" in low and "exam-and-solution" not in low and "reexam-and-solution" not in low:
        return False
    return any(k in low for k in ("exercise", "exercises/", "problem", "homework", "hw", "exam", "uppgift", "quiz"))


async def index_document_into_course(
    db: aiosqlite.Connection,
    *,
    course_id: int,
    course_slug: str,
    file_path: Path,
    rel_path: str,
    subtopic_ids: list[int],
    topic_id: int | None,
    kc_ids: list[int],
    auto_crop_pdfs: bool = True,
) -> dict[str, Any]:
    """Ingest a single file into course_documents + course_passages_fts + optional PDF exercise crops."""
    file_hash = _sha256_file(file_path)
    file_size = file_path.stat().st_size
    now_iso = utcnow_iso()

    cur = await db.execute(
        "SELECT id, sha256 FROM course_documents WHERE course_id = ? AND relative_path = ?",
        (course_id, rel_path),
    )
    existing = await cur.fetchone()
    if existing and existing["sha256"] == file_hash:
        return {"status": "skipped", "doc_id": existing["id"], "crops_created": 0}

    pages, page_count, toc = extract_document_pages(file_path)
    ext = file_path.suffix.lower().lstrip(".")

    if existing is None:
        ins = await db.execute(
            """
            INSERT INTO course_documents (course_id, relative_path, abs_path, file_type, sha256, page_count, size_bytes, toc_json, ingested_at)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
            """,
            (course_id, rel_path, str(file_path.resolve()), ext, file_hash, page_count, file_size, json.dumps(toc), now_iso),
        )
        doc_id = ins.lastrowid
        status = "added"
    else:
        doc_id = existing["id"]
        await db.execute(
            """
            UPDATE course_documents SET sha256=?, abs_path=?, page_count=?, size_bytes=?, toc_json=?, ingested_at=?
            WHERE id=?
            """,
            (file_hash, str(file_path.resolve()), page_count, file_size, json.dumps(toc), now_iso, doc_id),
        )
        p_cur = await db.execute("SELECT id FROM course_passages WHERE doc_id = ?", (doc_id,))
        old_pids = [r["id"] for r in await p_cur.fetchall()]
        if old_pids:
            await db.execute("DELETE FROM course_passages WHERE doc_id = ?", (doc_id,))
            for pid in old_pids:
                await db.execute("DELETE FROM course_passages_fts WHERE passage_id = ?", (pid,))
        status = "updated"

    for page_num, page_text in pages:
        for chunk_idx, chunk in enumerate(_chunk_text(page_text)):
            p_ins = await db.execute(
                """
                INSERT INTO course_passages (course_id, doc_id, source_file, page_number, chunk_index, content)
                VALUES (?, ?, ?, ?, ?, ?)
                """,
                (course_id, doc_id, rel_path, page_num, chunk_idx, chunk),
            )
            await db.execute(
                """
                INSERT INTO course_passages_fts (content, source_file, course_id, doc_id, page_number, start_sec, passage_id)
                VALUES (?, ?, ?, ?, ?, NULL, ?)
                """,
                (chunk, rel_path, course_id, doc_id, page_num, p_ins.lastrowid),
            )

    crops_created = 0
    if auto_crop_pdfs and _is_exercise_pdf(rel_path):
        try:
            crops = crop_exercises_from_pdf(file_path, course_slug, rel_path, max_crops=15)
        except Exception:
            crops = []
        sub_id = subtopic_ids[0] if subtopic_ids else None
        for crop in crops:
            cold = score_problem_cold_start(crop.raw_text, has_figure=crop.has_figure, kc_count=max(1, min(2, len(kc_ids))))
            ins_p = await db.execute(
                """
                INSERT OR IGNORE INTO problems (
                    course_id, topic_id, subtopic_id, source_type, source_doc_id, source_page,
                    title, crop_image_path, has_figure, raw_extracted_text, problem_markdown,
                    ocr_status, difficulty_tier, estimated_minutes, review_mode,
                    difficulty_score, difficulty_elo, exam_points, subpart_count,
                    source_hash, created_at, updated_at
                ) VALUES (?, ?, ?, 'pdf_crop', ?, ?, ?, ?, ?, ?, '', 'pending', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
                """,
                (
                    course_id,
                    topic_id,
                    sub_id,
                    doc_id,
                    crop.page_number,
                    crop.title,
                    crop.crop_rel_path,
                    1 if crop.has_figure else 0,
                    crop.raw_text,
                    cold.difficulty_tier,
                    cold.estimated_minutes,
                    cold.review_mode,
                    cold.difficulty_score,
                    tier_to_base_elo(cold.difficulty_tier),
                    cold.exam_points,
                    cold.subpart_count,
                    crop.source_hash,
                    now_iso,
                    now_iso,
                ),
            )
            if ins_p.lastrowid:
                crops_created += 1
                if kc_ids:
                    await db.execute(
                        "INSERT OR IGNORE INTO problem_kcs (problem_id, kc_id, role) VALUES (?, ?, 'primary')",
                        (ins_p.lastrowid, kc_ids[0]),
                    )

    return {"status": status, "doc_id": doc_id, "crops_created": crops_created, "page_count": page_count, "toc": toc}


async def _attach_default_readings(db: aiosqlite.Connection, course_id: int) -> None:
    """Link textbooks (with TOC slice ranges) and lecture slides to problems lacking assigned readings."""
    d_cur = await db.execute(
        "SELECT id, relative_path, file_type, page_count, toc_json FROM course_documents WHERE course_id = ?",
        (course_id,),
    )
    docs = [dict(r) for r in await d_cur.fetchall()]
    if not docs:
        return

    # Prefer large PDFs/books for ch1 slice, slides/lectures for slide link
    textbook = next((d for d in docs if d["file_type"] == "pdf" and int(d["page_count"]) >= 15), docs[0])
    slides = next((d for d in docs if "slide" in d["relative_path"].lower() or "lecture" in d["relative_path"].lower() or d["file_type"] == "pptx"), None)

    toc = json.loads(textbook.get("toc_json") or "[]")
    if toc:
        s_pg = int(toc[0]["start_page"])
        e_pg = min(int(textbook["page_count"]), max(s_pg, min(s_pg + 10, int(toc[0]["end_page"]))))
        tb_label = f"{toc[0]['title'][:28]} (pg {s_pg}-{e_pg})"
    else:
        s_pg = 1
        e_pg = min(10, max(1, int(textbook["page_count"])))
        tb_label = f"{Path(textbook['relative_path']).stem[:24]} pg {s_pg}-{e_pg}"

    p_cur = await db.execute(
        """
        SELECT p.id FROM problems p
        LEFT JOIN problem_readings pr ON pr.problem_id = p.id
        WHERE p.course_id = ? AND pr.id IS NULL
        """,
        (course_id,),
    )
    for row in await p_cur.fetchall():
        pid = row["id"]
        await db.execute(
            """
            INSERT INTO problem_readings (problem_id, doc_id, label, reading_type, start_page, end_page)
            VALUES (?, ?, ?, 'pdf_slice', ?, ?)
            """,
            (pid, textbook["id"], tb_label, s_pg, e_pg),
        )
        if slides and slides["id"] != textbook["id"]:
            await db.execute(
                """
                INSERT INTO problem_readings (problem_id, doc_id, label, reading_type, start_page, end_page)
                VALUES (?, ?, ?, 'slides', 1, ?)
                """,
                (pid, slides["id"], f"Lecture slide: {Path(slides['relative_path']).name}", min(15, max(1, int(slides["page_count"])))),
            )


async def sync_courses_from_dir(
    db: aiosqlite.Connection,
    course_dir_override: Path | None = None,
    auto_crop_pdfs: bool = True,
) -> dict[str, Any]:
    """Idempotent SHA-256 sync pre-injecting EL2805, SF2863, ID1200, and Computer Hardware (ISA)."""
    settings.ensure_dirs()
    course_dir = course_dir_override or settings.resolved_course_dir
    yaml_map = _load_courses_yaml(course_dir)
    now_iso = utcnow_iso()

    stats = {
        "courses_synced": 0,
        "files_added": 0,
        "files_updated": 0,
        "files_skipped": 0,
        "crops_created": 0,
        "drills_seeded": 0,
        "details": [],
    }

    for spec in PREINJECTED_COURSES:
        matched_folder = _match_course_folder(course_dir, spec, yaml_map)
        folder_str = str(matched_folder) if matched_folder else ""

        c_cur = await db.execute("SELECT id, source_folder FROM courses WHERE slug = ?", (spec["slug"],))
        crow = await c_cur.fetchone()
        if crow is None:
            ins_c = await db.execute(
                """
                INSERT INTO courses (slug, code, title, description, source_folder, notation_sheet, created_at, updated_at)
                VALUES (?, ?, ?, ?, ?, ?, ?, ?)
                """,
                (spec["slug"], spec["code"], spec["title"], spec["description"], folder_str, spec["notation_sheet"], now_iso, now_iso),
            )
            course_id = ins_c.lastrowid
        else:
            course_id = crow["id"]
            if folder_str and folder_str != crow["source_folder"]:
                await db.execute("UPDATE courses SET source_folder = ?, updated_at = ? WHERE id = ?", (folder_str, now_iso, course_id))

        # Upsert KCs & prereqs
        kc_id_by_slug: dict[str, int] = {}
        for kspec in spec["kcs"]:
            k_cur = await db.execute("SELECT id FROM knowledge_components WHERE course_id = ? AND slug = ?", (course_id, kspec["slug"]))
            krow = await k_cur.fetchone()
            if krow is None:
                ins_k = await db.execute(
                    "INSERT INTO knowledge_components (course_id, slug, name) VALUES (?, ?, ?)",
                    (course_id, kspec["slug"], kspec["name"]),
                )
                kc_id_by_slug[kspec["slug"]] = ins_k.lastrowid
            else:
                kc_id_by_slug[kspec["slug"]] = krow["id"]

        for kspec in spec["kcs"]:
            kid = kc_id_by_slug[kspec["slug"]]
            for pr_slug in kspec.get("prereqs", []):
                if pr_slug in kc_id_by_slug:
                    await db.execute(
                        "INSERT OR IGNORE INTO kc_prereqs (kc_id, prereq_kc_id) VALUES (?, ?)",
                        (kid, kc_id_by_slug[pr_slug]),
                    )

        # Upsert Topics & Subtopics without wiping active_seconds or FSRS
        subtopic_id_by_slug: dict[str, int] = {}
        first_topic_id: int | None = None
        for t_idx, tspec in enumerate(spec["topics"]):
            t_cur = await db.execute("SELECT id FROM topics WHERE course_id = ? AND slug = ?", (course_id, tspec["slug"]))
            trow = await t_cur.fetchone()
            if trow is None:
                ins_t = await db.execute(
                    "INSERT INTO topics (course_id, slug, title, description, order_index) VALUES (?, ?, ?, ?, ?)",
                    (course_id, tspec["slug"], tspec["title"], tspec["description"], t_idx),
                )
                topic_id = ins_t.lastrowid
            else:
                topic_id = trow["id"]
            if first_topic_id is None:
                first_topic_id = topic_id

            for s_idx, sspec in enumerate(tspec["subtopics"]):
                s_cur = await db.execute("SELECT id FROM subtopics WHERE course_id = ? AND slug = ?", (course_id, sspec["slug"]))
                srow = await s_cur.fetchone()
                if srow is None:
                    ins_s = await db.execute(
                        "INSERT INTO subtopics (course_id, topic_id, slug, title, order_index, formula_notes) VALUES (?, ?, ?, ?, ?, ?)",
                        (course_id, topic_id, sspec["slug"], sspec["title"], s_idx, sspec.get("formula_notes", "")),
                    )
                    subtopic_id_by_slug[sspec["slug"]] = ins_s.lastrowid
                else:
                    subtopic_id_by_slug[sspec["slug"]] = srow["id"]

        # Seed deterministic starter Easy/Medium/Hard drills idempotently ($0)
        for drill in generate_starter_drills_for_course(spec["slug"]):
            sub_id = subtopic_id_by_slug.get(drill.subtopic_slug)
            t_id = first_topic_id
            if sub_id:
                t_lookup = await (await db.execute("SELECT topic_id FROM subtopics WHERE id = ?", (sub_id,))).fetchone()
                if t_lookup:
                    t_id = t_lookup["topic_id"]

            ex_cur = await db.execute("SELECT id FROM problems WHERE course_id = ? AND source_hash = ?", (course_id, drill.source_hash))
            if await ex_cur.fetchone():
                continue

            ins_p = await db.execute(
                """
                INSERT INTO problems (
                    course_id, topic_id, subtopic_id, source_type, title, problem_markdown,
                    ocr_status, chapter_notation, difficulty_tier, estimated_minutes, review_mode,
                    difficulty_score, difficulty_elo, difficulty_calibrated, deterministic_answer_json,
                    drill_family, source_hash, created_at, updated_at
                ) VALUES (?, ?, ?, 'drill', ?, ?, 'not_needed', ?, ?, ?, 'full', ?, ?, 1, ?, ?, ?, ?, ?)
                """,
                (
                    course_id,
                    t_id,
                    sub_id,
                    drill.title,
                    drill.problem_markdown,
                    drill.chapter_notation,
                    drill.difficulty_tier,
                    drill.estimated_minutes,
                    drill.difficulty_score,
                    tier_to_base_elo(drill.difficulty_tier),
                    json.dumps(drill.deterministic_answer),
                    drill.drill_family,
                    drill.source_hash,
                    now_iso,
                    now_iso,
                ),
            )
            pid = ins_p.lastrowid
            for idx_k, ks in enumerate(drill.kc_slugs):
                if ks in kc_id_by_slug:
                    role = "primary" if idx_k == len(drill.kc_slugs) - 1 else "prerequisite"
                    await db.execute(
                        "INSERT OR IGNORE INTO problem_kcs (problem_id, kc_id, role) VALUES (?, ?, ?)",
                        (pid, kc_id_by_slug[ks], role),
                    )
            await db.execute(
                """
                INSERT INTO reference_solutions (
                    problem_id, variant_id, status, model_used, thinking_level, solution_markdown,
                    steps_json, final_answer, acceptable_equivalents_json, rubric_json,
                    sympy_code, sympy_verified, sympy_stdout, completed_at, created_at
                ) VALUES (?, 0, 'READY', 'deterministic-generator', 'none', ?, ?, ?, ?, ?, ?, 1, 'VERIFIED: OK', ?, ?)
                """,
                (
                    pid,
                    drill.solution_markdown,
                    json.dumps(drill.steps),
                    drill.final_answer,
                    json.dumps(drill.acceptable_equivalents),
                    json.dumps(drill.rubric),
                    drill.sympy_code,
                    now_iso,
                    now_iso,
                ),
            )
            stats["drills_seeded"] += 1

        if matched_folder and matched_folder.exists():
            sub_ids_list = list(subtopic_id_by_slug.values())
            kc_ids_list = list(kc_id_by_slug.values())
            for file_path in sorted(matched_folder.rglob("*")):
                if not file_path.is_file():
                    continue
                if any(part.startswith(".") for part in file_path.relative_to(matched_folder).parts):
                    continue
                if file_path.suffix.lower() not in SUPPORTED_EXTENSIONS:
                    continue
                rel_path = file_path.relative_to(matched_folder).as_posix()
                try:
                    res = await index_document_into_course(
                        db,
                        course_id=course_id,
                        course_slug=spec["slug"],
                        file_path=file_path,
                        rel_path=rel_path,
                        subtopic_ids=sub_ids_list,
                        topic_id=first_topic_id,
                        kc_ids=kc_ids_list,
                        auto_crop_pdfs=auto_crop_pdfs,
                    )
                    if res["status"] == "added":
                        stats["files_added"] += 1
                    elif res["status"] == "updated":
                        stats["files_updated"] += 1
                    else:
                        stats["files_skipped"] += 1
                    stats["crops_created"] += res["crops_created"]
                except Exception:
                    continue
            await _attach_default_readings(db, course_id)
            stats["details"].append(f"{spec['code']}: synced from {matched_folder.name}")
        else:
            stats["details"].append(f"{spec['code']}: pre-injected starter hierarchy & drills")

        await recompute_course_rollups(db, course_id)
        stats["courses_synced"] += 1

    await db.commit()
    return stats


async def search_course_passages_fts5(
    db: aiosqlite.Connection,
    course_id: int,
    query_text: str,
    limit: int = 5,
) -> list[dict[str, Any]]:
    tokens = re.findall(r"[A-Za-z0-9_]{3,}", query_text or "")
    if not tokens:
        cur = await db.execute(
            "SELECT source_file, page_number, start_sec, content FROM course_passages WHERE course_id = ? LIMIT ?",
            (course_id, limit),
        )
        return [dict(r) for r in await cur.fetchall()]

    unique_tokens = list(dict.fromkeys(t.lower() for t in tokens[:14]))
    fts_query = " OR ".join(f'"{t}"' for t in unique_tokens)

    try:
        cur = await db.execute(
            """
            SELECT source_file, page_number, start_sec, content
            FROM course_passages_fts
            WHERE course_passages_fts MATCH ? AND course_id = ?
            ORDER BY bm25(course_passages_fts)
            LIMIT ?
            """,
            (fts_query, course_id, limit),
        )
        rows = await cur.fetchall()
        if rows:
            return [dict(r) for r in rows]
    except Exception:
        pass

    cur = await db.execute(
        "SELECT source_file, page_number, start_sec, content FROM course_passages WHERE course_id = ? LIMIT ?",
        (course_id, limit),
    )
    return [dict(r) for r in await cur.fetchall()]
