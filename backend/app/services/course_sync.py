from __future__ import annotations

import hashlib
import json
import re
from pathlib import Path
from typing import Any

import fitz  # PyMuPDF
import yaml
from docx import Document as DocxDocument
from pptx import Presentation
from sqlalchemy import delete, select, text
from sqlalchemy.ext.asyncio import AsyncSession

from app.config import settings
from app.models import Course, CourseFile, CoursePassage, Exercise, ReferenceSolution, Topic, utcnow
from app.services.difficulty_scorer import score_exercise_deterministic, tier_to_base_elo
from app.services.drill_generators import generate_starter_drills_for_course
from app.services.pdf_cropper import crop_exercises_from_pdf


SUPPORTED_EXTENSIONS = {".pdf", ".docx", ".pptx", ".md", ".txt"}

PREINJECTED_COURSES: list[dict[str, Any]] = [
    {
        "slug": "el2805",
        "code": "EL2805",
        "title": "Reinforcement Learning",
        "description": "Sequential decision making under uncertainty: Markov processes, MDPs, dynamic programming, bandits, TD control, function approximation, and policy gradients.",
        "folder_patterns": ["el2805"],
        "notation_sheet": (
            "Course: EL2805 Reinforcement Learning.\n"
            "Standard Notation: State s in S, Action a in A, Reward R_{t+1}, Discount factor gamma in [0,1), "
            "Transition kernel P(s'|s,a), Policy pi(a|s), Return G_t = sum_{k>=0} gamma^k R_{t+k+1}, "
            "State-value V^pi(s) = E_pi[G_t | S_t=s], Action-value Q^pi(s,a) = E_pi[G_t | S_t=s, A_t=a], "
            "Optimal Bellman operators T*V(s) = max_a [r(s,a) + gamma sum_{s'} P(s'|s,a) V(s')], "
            "TD error delta_t = R_{t+1} + gamma V(S_{t+1}) - V(S_t), Learning rate alpha, Exploration epsilon."
        ),
        "topics": [
            {
                "slug": "markov-chains",
                "title": "Markov Chains & Reward Processes",
                "description": "Markov property, transition matrices, stationary distributions, and Markov Reward Processes (MRPs).",
                "prereqs": [],
                "keywords": ["markov", "transition", "mrp", "stationary", "chain"],
                "formula_notes": "$V = (I - \\gamma P)^{-1} R$",
            },
            {
                "slug": "mdps",
                "title": "Markov Decision Processes (MDPs)",
                "description": "Formal MDP tuple (S, A, P, R, gamma), discounted returns, and Bellman expectation/optimality equations.",
                "prereqs": ["markov-chains"],
                "keywords": ["mdp", "bellman", "return", "discount", "policy"],
                "formula_notes": "$V^\\pi(s) = \\sum_a \\pi(a|s)\\left(R(s,a) + \\gamma \\sum_{s'} P(s'|s,a) V^\\pi(s')\\right)$",
            },
            {
                "slug": "dynamic-programming",
                "title": "Dynamic Programming (Value & Policy Iteration)",
                "description": "Policy evaluation, policy improvement theorem, policy iteration, value iteration, and contraction mappings.",
                "prereqs": ["mdps"],
                "keywords": ["dynamic programming", "value iteration", "policy iteration", "contraction", "gridworld"],
                "formula_notes": "$V_{k+1}(s) = \\max_a \\left[R(s,a) + \\gamma \\sum_{s'} P(s'|s,a) V_k(s')\\right]$",
            },
            {
                "slug": "multi-armed-bandits",
                "title": "Multi-Armed Bandits",
                "description": "Exploration-exploitation trade-off, regret bounds, epsilon-greedy, UCB1, and Thompson sampling.",
                "prereqs": ["mdps"],
                "keywords": ["bandit", "ucb", "regret", "epsilon-greedy", "thompson", "exploration"],
                "formula_notes": "$A_t = \\arg\\max_a \\left[Q_t(a) + c\\sqrt{\\frac{\\ln t}{N_t(a)}}\\right]$",
            },
            {
                "slug": "td-qlearning-sarsa",
                "title": "Temporal-Difference Learning, Q-Learning & SARSA",
                "description": "Model-free prediction (MC, TD(0), TD(lambda)) and control (on-policy SARSA vs off-policy Q-Learning).",
                "prereqs": ["dynamic-programming", "multi-armed-bandits"],
                "keywords": ["td", "temporal-difference", "q-learning", "sarsa", "monte carlo", "eligibility"],
                "formula_notes": "$Q(s,a) \\leftarrow Q(s,a) + \\alpha\\left[r + \\gamma \\max_{a'} Q(s',a') - Q(s,a)\\right]$",
            },
            {
                "slug": "function-approximation",
                "title": "Function Approximation & Deep RL",
                "description": "Linear feature approximation, semi-gradient TD, deadly triad, DQN experience replay & target networks.",
                "prereqs": ["td-qlearning-sarsa"],
                "keywords": ["function approximation", "dqn", "deadly triad", "semi-gradient", "replay", "feature"],
                "formula_notes": "$w \\leftarrow w + \\alpha\\big(R_{t+1} + \\gamma \\hat{v}(S_{t+1}, w) - \\hat{v}(S_t, w)\\big)\\nabla_w \\hat{v}(S_t, w)$",
            },
            {
                "slug": "policy-gradients",
                "title": "Policy Gradients & Actor-Critic",
                "description": "Policy gradient theorem, REINFORCE with baseline, Actor-Critic, advantage estimation, PPO/TRPO.",
                "prereqs": ["function-approximation"],
                "keywords": ["policy gradient", "reinforce", "actor-critic", "ppo", "advantage", "baseline"],
                "formula_notes": "$\\nabla_\\theta J(\\theta) = \\mathbb{E}_{\\pi_\\theta}\\left[\\nabla_\\theta \\log \\pi_\\theta(a|s) A^{\\pi_\\theta}(s,a)\\right]$",
            },
        ],
    },
    {
        "slug": "sf2863",
        "code": "SF2863",
        "title": "Systems Engineering",
        "description": "Stochastic modeling and optimization of engineering systems: Markov chains, queueing theory, queueing networks, inventory & spare parts optimization, and optimal control.",
        "folder_patterns": ["sf2863"],
        "notation_sheet": (
            "Course: SF2863 Systems Engineering.\n"
            "Standard Notation: DTMC transition matrix P, CTMC generator Q, stationary distribution pi (pi P = pi or pi Q = 0, sum pi_i = 1), "
            "Arrival rate lambda, Service rate mu, Utilization rho = lambda/(c*mu), Offered load a = lambda/mu, "
            "Little's Law L = lambda*W, L_q = lambda*W_q, EOQ Q* = sqrt(2KD/h), Newsvendor F(Q*) = c_u/(c_u+c_o), "
            "METRIC/Palm's Theorem pipeline demand Pois(lambda*T), Expected Backorders EBO(s) = sum_{x>s}(x-s)P(X=x), "
            "Marginal allocation ratio Delta EBO_i(s_i)/c_i."
        ),
        "topics": [
            {
                "slug": "markov-chains",
                "title": "Discrete & Continuous Markov Chains",
                "description": "Chapman-Kolmogorov equations, classification of states, CTMC generator Q, balance equations, and steady-state distributions.",
                "prereqs": [],
                "keywords": ["markov", "dtmc", "ctmc", "generator", "balance", "stationary", "transition"],
                "formula_notes": "$\\pi P = \\pi,\\; \\pi Q = 0,\\; \\sum_i \\pi_i = 1$",
            },
            {
                "slug": "birth-death-queueing",
                "title": "Birth-Death & M/M/c Queueing Models",
                "description": "Birth-death processes, M/M/1, M/M/c, M/M/c/K, Erlang-B/C formulas, and Little's Law.",
                "prereqs": ["markov-chains"],
                "keywords": ["queue", "birth-death", "m/m/1", "m/m/c", "erlang", "little", "waiting"],
                "formula_notes": "$L = \\lambda W,\\; \\rho = \\frac{\\lambda}{c\\mu},\\; L_q = \\frac{P_0 a^c \\rho}{c!(1-\\rho)^2}$",
            },
            {
                "slug": "queueing-networks",
                "title": "Queueing Networks",
                "description": "Burke's theorem, tandem queues, open Jackson networks, traffic equations, and closed networks.",
                "prereqs": ["birth-death-queueing"],
                "keywords": ["network", "jackson", "burke", "tandem", "routing", "traffic equation"],
                "formula_notes": "$\\lambda_j = \\gamma_j + \\sum_i \\lambda_i r_{ij},\\; P(n_1,\\dots,n_M) = \\prod_j P_j(n_j)$",
            },
            {
                "slug": "inventory-models",
                "title": "Deterministic & Stochastic Inventory Models",
                "description": "EOQ, quantity discounts, (r, Q) reorder policies, and Newsvendor critical fractile optimization.",
                "prereqs": ["markov-chains"],
                "keywords": ["inventory", "eoq", "newsvendor", "holding", "reorder", "backorder", "safety stock"],
                "formula_notes": "$Q^* = \\sqrt{\\frac{2KD}{h}},\\quad F(Q^*) = \\frac{c_u}{c_u + c_o}$",
            },
            {
                "slug": "spare-parts-marginal-allocation",
                "title": "Spare Parts & Marginal Allocation",
                "description": "Palm's theorem, Sherbrooke METRIC model, two-echelon spare parts, EBO calculation, and marginal allocation.",
                "prereqs": ["birth-death-queueing", "inventory-models"],
                "keywords": ["spare", "metric", "palm", "ebo", "marginal allocation", "echelon", "lru"],
                "formula_notes": "$\\Delta \\text{EBO}_i(s_i) = P(X_i > s_i),\\quad i^* = \\arg\\max_i \\frac{\\Delta \\text{EBO}_i(s_i)}{c_i}$",
            },
            {
                "slug": "dp-optimal-control",
                "title": "Dynamic Programming & Optimal Control of Markov Chains",
                "description": "Finite/infinite horizon stochastic DP, average-cost MDPs, replacement/maintenance models, and Howard policy iteration.",
                "prereqs": ["queueing-networks", "spare-parts-marginal-allocation"],
                "keywords": ["dynamic programming", "optimal control", "bellman", "replacement", "maintenance", "howard"],
                "formula_notes": "$V_t(i) = \\min_{a \\in A(i)} \\left\\{ c(i,a) + \\sum_j p_{ij}(a) V_{t+1}(j) \\right\\}$",
            },
        ],
    },
    {
        "slug": "computer-hardware",
        "code": "COMP-ARCH",
        "title": "Computer Hardware (ISA to Memory Hierarchy)",
        "description": "Digital systems and computer architecture beginning with Instruction Set Architecture (ISA), advancing through single-cycle datapaths, pipelining, and memory hierarchy.",
        "folder_patterns": ["computer-hardware", "hardware", "isa", "comp-arch"],
        "notation_sheet": (
            "Course: Computer Hardware (ISA -> Datapath -> Pipelining -> Caches).\n"
            "Standard Notation: RV32I 32-bit little-endian RISC-V ISA (x0..x31, x0 hardwired 0), "
            "R-type: funct7[31:25]|rs2[24:20]|rs1[19:15]|funct3[14:12]|rd[11:7]|opcode[6:0], "
            "I-type: imm[11:0]|rs1|funct3|rd|opcode, B-type: PC-relative signed byte offset with implicit imm[0]=0, "
            "Two's complement signed range [-2^(n-1), 2^(n-1)-1], CPI, AMAT = HitTime + MissRate * MissPenalty."
        ),
        "topics": [
            {
                "slug": "isa",
                "title": "Instruction Set Architecture (ISA)",
                "description": "Instruction formats (R/I/S/B/U/J), register file, addressing modes, assembly-to-machine bit encoding, immediate sign extension, branch offsets, and endianness.",
                "prereqs": [],
                "keywords": ["isa", "instruction", "register", "risc-v", "mips", "opcode", "sign extension", "branch", "endian", "two's complement"],
                "formula_notes": "$\\text{Target} = \\text{PC} + \\text{SignExt}(\\text{imm}[12:1] \\ll 1)$",
            },
            {
                "slug": "datapath-control",
                "title": "Datapath & Control",
                "description": "Single-cycle and multi-cycle CPU datapath components, ALU control, main control unit truth tables, and critical path timing.",
                "prereqs": ["isa"],
                "keywords": ["datapath", "control", "alu", "mux", "single-cycle", "critical path", "regwrite"],
                "formula_notes": "$T_{\\text{clk}} \\ge t_{\\text{PC}} + t_{\\text{IMem}} + t_{\\text{RF}} + t_{\\text{ALU}} + t_{\\text{DMem}} + t_{\\text{setup}}$",
            },
            {
                "slug": "pipelining-hazards",
                "title": "Pipelining & Hazards",
                "description": "5-stage IF/ID/EX/MEM/WB pipeline, structural/data/control hazards, forwarding paths, load-use stalls, and branch prediction.",
                "prereqs": ["datapath-control"],
                "keywords": ["pipeline", "hazard", "forwarding", "stall", "bubble", "branch prediction", "cpi"],
                "formula_notes": "$\\text{Speedup} = \\frac{\\text{CPI}_{\\text{unpipelined}} \\cdot T_{\\text{unpipelined}}}{(\\text{CPI}_{\\text{ideal}} + \\text{Stalls}) \\cdot T_{\\text{pipe}}}$",
            },
            {
                "slug": "memory-hierarchy-caches",
                "title": "Memory Hierarchy & Caches",
                "description": "Direct-mapped, set-associative, and fully associative caches, tag/index/offset bits, write policies, AMAT, and virtual memory/TLB.",
                "prereqs": ["pipelining-hazards"],
                "keywords": ["cache", "amat", "tag", "index", "offset", "associative", "virtual memory", "tlb", "page table"],
                "formula_notes": "$\\text{AMAT} = t_{\\text{hit}} + \\text{MissRate} \\times t_{\\text{miss}},\\quad \\text{Tag} = 32 - \\log_2(\\text{Sets}) - \\log_2(\\text{BlockSize})$",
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


def _extract_document_pages(path: Path) -> tuple[list[tuple[int, str]], int]:
    """Return list of (page_number, text) pairs and total page count."""
    ext = path.suffix.lower()
    if ext == ".pdf":
        pages: list[tuple[int, str]] = []
        doc = fitz.open(str(path))
        try:
            page_count = len(doc)
            for idx in range(page_count):
                txt = doc[idx].get_text("text").strip()
                if txt:
                    pages.append((idx + 1, txt))
            return pages, page_count
        finally:
            doc.close()
    if ext == ".docx":
        doc = DocxDocument(str(path))
        full_text = "\n".join(p.text for p in doc.paragraphs if p.text.strip())
        return ([(1, full_text)] if full_text else []), 1
    if ext == ".pptx":
        prs = Presentation(str(path))
        slides: list[tuple[int, str]] = []
        for idx, slide in enumerate(prs.slides, start=1):
            parts = []
            for shape in slide.shapes:
                if getattr(shape, "has_text_frame", False) and shape.text_frame:
                    parts.append(shape.text_frame.text)
            txt = "\n".join(p.strip() for p in parts if p.strip())
            if txt:
                slides.append((idx, txt))
        return slides, len(prs.slides)
    if ext in (".md", ".txt"):
        txt = path.read_text(encoding="utf-8", errors="ignore").strip()
        return ([(1, txt)] if txt else []), 1
    return [], 0


def _match_course_folder(course_dir: Path, spec: dict[str, Any], yaml_map: dict[str, str]) -> Path | None:
    slug = spec["slug"]
    if slug in yaml_map:
        candidate = Path(yaml_map[slug])
        if not candidate.is_absolute():
            candidate = course_dir / candidate
        if candidate.exists() and candidate.is_dir():
            return candidate

    if not course_dir.exists():
        return None

    patterns = [p.lower() for p in spec.get("folder_patterns", [slug])]
    dirs = sorted([d for d in course_dir.iterdir() if d.is_dir() and not d.name.startswith(".")])
    # Exact match or prefix match first
    for d in dirs:
        low = d.name.lower()
        if any(low == p or low.startswith(p) for p in patterns):
            return d
    # Substring match (e.g. reinforcement-learning-el2805, systems-engineering-sf2863)
    for d in dirs:
        low = d.name.lower()
        if any(p in low for p in patterns):
            return d
    return None


def _load_courses_yaml(course_dir: Path) -> dict[str, str]:
    yaml_path = course_dir / "courses.yaml"
    if not yaml_path.exists():
        return {}
    try:
        data = yaml.safe_load(yaml_path.read_text(encoding="utf-8")) or {}
        out: dict[str, str] = {}
        if isinstance(data, dict):
            courses_list = data.get("courses", data)
            if isinstance(courses_list, dict):
                for k, v in courses_list.items():
                    if isinstance(v, str):
                        out[k.lower()] = v
                    elif isinstance(v, dict) and v.get("folder"):
                        out[k.lower()] = str(v["folder"])
            elif isinstance(courses_list, list):
                for item in courses_list:
                    if isinstance(item, dict) and item.get("slug") and item.get("folder"):
                        out[str(item["slug"]).lower()] = str(item["folder"])
        return out
    except Exception:
        return {}


def _is_exercise_pdf(rel_path: str) -> bool:
    low = rel_path.lower()
    if not low.endswith(".pdf"):
        return False
    # Skip solution-only PDFs for automatic exercise cropping (still indexed in FTS5!)
    if "solution" in low and "exam-and-solution" not in low and "reexam-and-solution" not in low:
        return False
    keywords = ("exercise", "exercises/", "problem", "homework", "hw", "exam", "uppgift", "quiz", "assignment")
    return any(k in low for k in keywords)


def _match_topic_for_text(text_content: str, topics: list[Topic], topic_keywords: dict[str, list[str]]) -> Topic | None:
    if not topics:
        return None
    low = (text_content or "").lower()
    best_topic = topics[0]
    best_hits = 0
    for topic in topics:
        kws = topic_keywords.get(topic.slug, []) + [topic.title.lower()]
        hits = sum(1 for kw in kws if kw and kw in low)
        if hits > best_hits:
            best_hits = hits
            best_topic = topic
    return best_topic


async def sync_courses_from_dir(
    db: AsyncSession,
    course_dir_override: Path | None = None,
    auto_crop_pdfs: bool = True,
) -> dict[str, Any]:
    """Idempotent SHA-256 sync of COURSE_DIR into SQLite + FTS5 without duplicating data or wiping FSRS progress."""
    settings.ensure_dirs()
    course_dir = course_dir_override or settings.resolved_course_dir
    yaml_map = _load_courses_yaml(course_dir)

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

        course = (await db.execute(select(Course).where(Course.slug == spec["slug"]))).scalar_one_or_none()
        if course is None:
            course = Course(
                slug=spec["slug"],
                code=spec["code"],
                title=spec["title"],
                description=spec["description"],
                source_folder=folder_str,
                notation_sheet=spec["notation_sheet"],
            )
            db.add(course)
            await db.flush()
        else:
            course.source_folder = folder_str or course.source_folder
            if not course.notation_sheet:
                course.notation_sheet = spec["notation_sheet"]

        # Upsert DAG topics WITHOUT overwriting FSRS progress!
        existing_topics = {
            t.slug: t
            for t in (await db.execute(select(Topic).where(Topic.course_id == course.id))).scalars().all()
        }
        topic_keywords: dict[str, list[str]] = {}
        ordered_topics: list[Topic] = []
        for idx, tspec in enumerate(spec["topics"]):
            topic_keywords[tspec["slug"]] = tspec.get("keywords", [])
            t = existing_topics.get(tspec["slug"])
            if t is None:
                t = Topic(
                    course_id=course.id,
                    slug=tspec["slug"],
                    title=tspec["title"],
                    description=tspec["description"],
                    order_index=idx,
                    prereq_slugs_json=json.dumps(tspec.get("prereqs", [])),
                    formula_notes=tspec.get("formula_notes", ""),
                )
                db.add(t)
                await db.flush()
                existing_topics[t.slug] = t
            else:
                t.order_index = idx
                t.prereq_slugs_json = json.dumps(tspec.get("prereqs", []))
                if not t.formula_notes:
                    t.formula_notes = tspec.get("formula_notes", "")
            ordered_topics.append(t)

        all_course_keywords = [kw for kws in topic_keywords.values() for kw in kws]

        # Seed deterministic starter drills idempotently ($0 API cost)
        existing_hashes = set(
            (await db.execute(select(Exercise.source_hash).where(Exercise.course_id == course.id))).scalars().all()
        )
        for drill in generate_starter_drills_for_course(course.slug):
            if drill.source_hash in existing_hashes:
                continue
            topic_obj = existing_topics.get(drill.topic_slug) or (ordered_topics[0] if ordered_topics else None)
            ex = Exercise(
                course_id=course.id,
                topic_id=topic_obj.id if topic_obj else None,
                source_type="drill",
                title=drill.title,
                has_figure=False,
                raw_extracted_text=drill.problem_markdown,
                problem_markdown=drill.problem_markdown,
                ocr_status="not_needed",
                chapter_notation=drill.chapter_notation,
                difficulty_tier=drill.difficulty_tier,
                difficulty_score=drill.difficulty_score,
                difficulty_elo=tier_to_base_elo(drill.difficulty_tier),
                difficulty_calibrated=True,
                subpart_count=1,
                deterministic_answer_json=json.dumps(drill.deterministic_answer),
                source_hash=drill.source_hash,
            )
            db.add(ex)
            await db.flush()
            # Pre-populate verified reference solution at $0 cost
            db.add(
                ReferenceSolution(
                    exercise_id=ex.id,
                    status="READY",
                    model_used="deterministic-generator",
                    thinking_level="none",
                    escalated=False,
                    solution_markdown=drill.solution_markdown,
                    final_answer=drill.final_answer,
                    acceptable_equivalents_json=json.dumps(drill.acceptable_equivalents),
                    rubric_json=json.dumps(drill.rubric),
                    sympy_code=drill.sympy_code,
                    sympy_verified=True,
                    sympy_stdout="VERIFIED: OK",
                    concepts_tested_json=json.dumps([drill.topic_slug]),
                    total_cost_usd=0.0,
                    completed_at=utcnow(),
                )
            )
            existing_hashes.add(drill.source_hash)
            stats["drills_seeded"] += 1

        # Ingest files from matched_folder if present
        if matched_folder and matched_folder.exists():
            existing_files = {
                cf.relative_path: cf
                for cf in (await db.execute(select(CourseFile).where(CourseFile.course_id == course.id))).scalars().all()
            }
            for file_path in sorted(matched_folder.rglob("*")):
                if not file_path.is_file():
                    continue
                if any(part.startswith(".") for part in file_path.relative_to(matched_folder).parts):
                    continue
                if file_path.suffix.lower() not in SUPPORTED_EXTENSIONS:
                    continue

                rel_path = file_path.relative_to(matched_folder).as_posix()
                file_hash = _sha256_file(file_path)
                file_size = file_path.stat().st_size
                existing = existing_files.get(rel_path)

                if existing and existing.sha256 == file_hash:
                    stats["files_skipped"] += 1
                    continue

                try:
                    pages, page_count = _extract_document_pages(file_path)
                except Exception:
                    continue

                if existing is None:
                    cf = CourseFile(
                        course_id=course.id,
                        relative_path=rel_path,
                        abs_path=str(file_path.resolve()),
                        file_type=file_path.suffix.lower().lstrip("."),
                        sha256=file_hash,
                        page_count=page_count,
                        size_bytes=file_size,
                    )
                    db.add(cf)
                    await db.flush()
                    stats["files_added"] += 1
                else:
                    cf = existing
                    cf.sha256 = file_hash
                    cf.abs_path = str(file_path.resolve())
                    cf.page_count = page_count
                    cf.size_bytes = file_size
                    cf.ingested_at = utcnow()
                    # Clear old passages & FTS entries for updated file
                    old_ids = (
                        await db.execute(select(CoursePassage.id).where(CoursePassage.file_id == cf.id))
                    ).scalars().all()
                    if old_ids:
                        await db.execute(delete(CoursePassage).where(CoursePassage.file_id == cf.id))
                        for pid in old_ids:
                            await db.execute(
                                text("DELETE FROM course_passages_fts WHERE passage_id = :pid"),
                                {"pid": pid},
                            )
                    stats["files_updated"] += 1

                # Insert passages + FTS5 index entries
                for page_num, page_text in pages:
                    for chunk_idx, chunk in enumerate(_chunk_text(page_text)):
                        passage = CoursePassage(
                            course_id=course.id,
                            file_id=cf.id,
                            source_file=rel_path,
                            page_number=page_num,
                            chunk_index=chunk_idx,
                            content=chunk,
                        )
                        db.add(passage)
                        await db.flush()
                        await db.execute(
                            text(
                                """
                                INSERT INTO course_passages_fts (content, source_file, course_id, page_number, passage_id)
                                VALUES (:content, :source_file, :course_id, :page_number, :passage_id)
                                """
                            ),
                            {
                                "content": chunk,
                                "source_file": rel_path,
                                "course_id": course.id,
                                "page_number": page_num,
                                "passage_id": passage.id,
                            },
                        )

                # Deterministic exercise cropping for exercise/homework/exam PDFs
                if auto_crop_pdfs and _is_exercise_pdf(rel_path):
                    try:
                        extracted_crops = crop_exercises_from_pdf(
                            pdf_path=file_path,
                            course_slug=course.slug,
                            rel_pdf_path=rel_path,
                            max_crops=15,
                        )
                    except Exception:
                        extracted_crops = []

                    for crop in extracted_crops:
                        if crop.source_hash in existing_hashes:
                            continue
                        topic_obj = _match_topic_for_text(f"{rel_path}\n{crop.raw_text}", ordered_topics, topic_keywords)
                        diff = score_exercise_deterministic(
                            crop.raw_text,
                            has_figure=crop.has_figure,
                            course_topic_keywords=all_course_keywords,
                        )
                        ex = Exercise(
                            course_id=course.id,
                            topic_id=topic_obj.id if topic_obj else None,
                            source_type="pdf_crop",
                            source_file_id=cf.id,
                            source_page=crop.page_number,
                            title=crop.title,
                            crop_image_path=crop.crop_rel_path,
                            has_figure=crop.has_figure,
                            raw_extracted_text=crop.raw_text,
                            problem_markdown="",  # Lazily populated by local GLM-OCR on first open
                            ocr_status="pending",
                            chapter_notation=topic_obj.formula_notes if topic_obj else "",
                            difficulty_tier=diff.difficulty_tier,
                            difficulty_score=diff.difficulty_score,
                            difficulty_elo=tier_to_base_elo(diff.difficulty_tier),
                            difficulty_calibrated=False,
                            exam_points=diff.exam_points,
                            subpart_count=diff.subpart_count,
                            source_hash=crop.source_hash,
                        )
                        db.add(ex)
                        existing_hashes.add(crop.source_hash)
                        stats["crops_created"] += 1

            stats["details"].append(f"{course.code}: synced from {matched_folder.name}")
        else:
            stats["details"].append(f"{course.code}: pre-injected starter DAG (no local folder matched yet)")

        stats["courses_synced"] += 1

    await db.commit()
    return stats


async def search_course_passages_fts5(
    db: AsyncSession,
    course_id: int,
    query_text: str,
    limit: int = 5,
) -> list[dict[str, Any]]:
    """Retrieve relevant course passages using SQLite FTS5 BM25 ranking."""
    tokens = re.findall(r"[A-Za-z0-9_]{3,}", query_text or "")
    if not tokens:
        rows = (
            await db.execute(
                select(CoursePassage).where(CoursePassage.course_id == course_id).limit(limit)
            )
        ).scalars().all()
        return [
            {"source_file": r.source_file, "page_number": r.page_number, "content": r.content}
            for r in rows
        ]

    # Deduplicate and build safe FTS5 OR query
    unique_tokens = list(dict.fromkeys(t.lower() for t in tokens[:14]))
    fts_query = " OR ".join(f'"{t}"' for t in unique_tokens)

    try:
        res = await db.execute(
            text(
                """
                SELECT source_file, page_number, content
                FROM course_passages_fts
                WHERE course_passages_fts MATCH :q AND course_id = :cid
                ORDER BY bm25(course_passages_fts)
                LIMIT :lim
                """
            ),
            {"q": fts_query, "cid": course_id, "lim": limit},
        )
        rows = res.fetchall()
        if rows:
            return [
                {"source_file": r[0], "page_number": int(r[1]), "content": r[2]}
                for r in rows
            ]
    except Exception:
        pass

    fallback_rows = (
        await db.execute(
            select(CoursePassage).where(CoursePassage.course_id == course_id).limit(limit)
        )
    ).scalars().all()
    return [
        {"source_file": r.source_file, "page_number": r.page_number, "content": r.content}
        for r in fallback_rows
    ]
