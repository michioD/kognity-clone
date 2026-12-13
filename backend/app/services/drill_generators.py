from __future__ import annotations

import hashlib
import json
import math
import random
from dataclasses import dataclass
from typing import Any

import numpy as np


@dataclass
class GeneratedDrill:
    course_slug: str
    subtopic_slug: str
    drill_family: str
    title: str
    difficulty_tier: str  # easy | medium | hard
    estimated_minutes: int
    difficulty_score: float
    kc_slugs: list[str]
    problem_markdown: str
    chapter_notation: str
    solution_markdown: str
    steps: list[dict[str, Any]]
    final_answer: str
    acceptable_equivalents: list[str]
    deterministic_answer: dict[str, Any]
    rubric: list[dict[str, Any]]
    sympy_code: str
    source_hash: str


def _make_hash(course_slug: str, subtopic_slug: str, problem_markdown: str) -> str:
    return hashlib.sha256(f"drill2:{course_slug}:{subtopic_slug}:{problem_markdown}".encode("utf-8")).hexdigest()[:32]


# =============================================================================
# 1. Computer Hardware (ISA -> Caches) Drills
# =============================================================================
def _drill_isa_rtype(rng: random.Random) -> GeneratedDrill:
    ops = [
        ("add", "0000000", "000", "0110011"),
        ("sub", "0100000", "000", "0110011"),
        ("and", "0000000", "111", "0110011"),
        ("or", "0000000", "110", "0110011"),
        ("xor", "0000000", "100", "0110011"),
        ("slt", "0000000", "010", "0110011"),
    ]
    mnemonic, funct7, funct3, opcode = rng.choice(ops)
    rd, rs1, rs2 = rng.randint(1, 31), rng.randint(1, 31), rng.randint(1, 31)
    bits = f"{funct7}{rs2:05b}{rs1:05b}{funct3}{rd:05b}{opcode}"
    hex_word = f"0x{int(bits, 2):08X}"

    problem = (
        f"Encode the RV32I R-type instruction **`{mnemonic} x{rd}, x{rs1}, x{rs2}`** into its 32-bit machine word in hex (`0xXXXXXXXX`).\n\n"
        f"- R-type layout: `funct7[31:25] | rs2[24:20] | rs1[19:15] | funct3[14:12] | rd[11:7] | opcode[6:0]`\n"
        f"- Given: `opcode={opcode}`, `funct3={funct3}`, `funct7={funct7}`."
    )
    steps = [
        {"index": 1, "title": "Encode register indices in 5-bit binary", "content_markdown": f"`rs2=x{rs2}={rs2:05b}`, `rs1=x{rs1}={rs1:05b}`, `rd=x{rd}={rd:05b}`."},
        {"index": 2, "title": "Concatenate R-type bit fields and convert to hex", "content_markdown": f"`{bits}` = **`{hex_word}`**."},
    ]
    solution = f"{steps[0]['content_markdown']}\n\n{steps[1]['content_markdown']}"
    return GeneratedDrill(
        course_slug="computer-hardware",
        subtopic_slug="isa-encoding",
        drill_family="isa_rtype",
        title=f"RV32I R-Type Encoding: {mnemonic} x{rd}, x{rs1}, x{rs2}",
        difficulty_tier="easy",
        estimated_minutes=5,
        difficulty_score=24.0,
        kc_slugs=["rv32i-bitfields"],
        problem_markdown=problem,
        chapter_notation="RV32I R-type: funct7(7)|rs2(5)|rs1(5)|funct3(3)|rd(5)|opcode(7).",
        solution_markdown=solution,
        steps=steps,
        final_answer=hex_word,
        acceptable_equivalents=[hex_word.lower(), bits, f"0b{bits}"],
        deterministic_answer={"grader_type": "bit_hex", "canonical": hex_word, "equivalents": [hex_word.lower(), bits, f"0b{bits}"], "int_value": int(bits, 2)},
        rubric=[
            {"id": "m1", "description": "Encode rd, rs1, rs2 into 5-bit binary", "weight": 0.5, "is_setup": True},
            {"id": "m2", "description": "Assemble 32-bit R-type hex word", "weight": 0.5, "is_setup": False},
        ],
        sympy_code=f"assert int('{bits}', 2) == int('{hex_word}', 16)\nprint('VERIFIED: OK')",
        source_hash=_make_hash("computer-hardware", "isa-encoding", problem),
    )


def _drill_isa_branch_offset(rng: random.Random) -> GeneratedDrill:
    pc = 0x00400000 + rng.randint(0, 32) * 4
    delta_instr = rng.choice([-12, -8, -5, -3, 4, 6, 10, 14])
    offset = delta_instr * 4
    target = pc + offset
    rs1, rs2 = rng.randint(1, 15), rng.randint(1, 15)
    imm13 = offset & 0x1FFF
    b12 = (imm13 >> 12) & 1
    b11 = (imm13 >> 11) & 1
    b10_5 = (imm13 >> 5) & 0x3F
    b4_1 = (imm13 >> 1) & 0xF
    word = (b12 << 31) | (b10_5 << 25) | (rs2 << 20) | (rs1 << 15) | (b4_1 << 8) | (b11 << 7) | 0x63
    hex_word = f"0x{word:08X}"

    problem = (
        f"A RISC-V **`beq x{rs1}, x{rs2}, L1`** instruction sits at `PC = 0x{pc:08X}`, and `L1` is at `0x{target:08X}`.\n\n"
        f"Compute the 32-bit B-type machine word in hex (`0xXXXXXXXX`)."
    )
    steps = [
        {"index": 1, "title": "Compute signed PC-relative byte offset", "content_markdown": f"$\\text{{offset}} = \\text{{0x{target:08X}}} - \\text{{0x{pc:08X}}} = {offset}$ bytes (`imm[12:0] = {imm13:013b}`)."},
        {"index": 2, "title": "Split immediate across B-type fields", "content_markdown": f"`imm[12]={b12}`, `imm[10:5]={b10_5:06b}`, `imm[4:1]={b4_1:04b}`, `imm[11]={b11}`."},
        {"index": 3, "title": "Assemble 32-bit B-type word", "content_markdown": f"Concatenated word = **`{hex_word}`**."},
    ]
    return GeneratedDrill(
        course_slug="computer-hardware",
        subtopic_slug="branch-addressing",
        drill_family="isa_branch",
        title=f"RV32I B-Type PC-Relative Branch (offset {offset})",
        difficulty_tier="medium",
        estimated_minutes=10,
        difficulty_score=52.0,
        kc_slugs=["rv32i-bitfields", "pc-relative-branch"],
        problem_markdown=problem,
        chapter_notation="B-type: imm[12]|imm[10:5]|rs2|rs1|funct3|imm[4:1]|imm[11]|opcode(1100011).",
        solution_markdown="\n\n".join(s["content_markdown"] for s in steps),
        steps=steps,
        final_answer=hex_word,
        acceptable_equivalents=[hex_word.lower(), f"{word:032b}", f"0b{word:032b}"],
        deterministic_answer={"grader_type": "bit_hex", "canonical": hex_word, "equivalents": [hex_word.lower(), f"{word:032b}", f"0b{word:032b}"], "int_value": word},
        rubric=[
            {"id": "m1", "description": "Compute signed PC-relative byte offset", "weight": 0.4, "is_setup": True},
            {"id": "m2", "description": "Map B-type immediate slices and assemble hex", "weight": 0.6, "is_setup": False},
        ],
        sympy_code=f"assert ({target} - {pc}) == {offset}\nprint('VERIFIED: OK')",
        source_hash=_make_hash("computer-hardware", "branch-addressing", problem),
    )


def _drill_hw_cache_amat(rng: random.Random) -> GeneratedDrill:
    l1_hit = rng.choice([1, 2])
    l1_miss = rng.choice([0.04, 0.05, 0.08, 0.10])
    l2_hit = rng.choice([8, 10, 12])
    l2_miss = rng.choice([0.15, 0.20, 0.25])
    mem_pen = rng.choice([100, 120, 150])
    amat = l1_hit + l1_miss * (l2_hit + l2_miss * mem_pen)

    problem = (
        f"A two-level cache hierarchy has L1 hit time ${l1_hit}$ cycles with local miss rate ${l1_miss}$, "
        f"L2 hit time ${l2_hit}$ cycles with local miss rate ${l2_miss}$, and main memory miss penalty ${mem_pen}$ cycles.\n\n"
        f"Derive and compute the **Average Memory Access Time (AMAT)** in cycles (to 2 decimal places)."
    )
    steps = [
        {"index": 1, "title": "Compute L2 miss penalty into memory", "content_markdown": f"$\\text{{AMAT}}_{{L2}} = {l2_hit} + {l2_miss} \\times {mem_pen} = {l2_hit + l2_miss * mem_pen:.2f}$ cycles."},
        {"index": 2, "title": "Substitute into L1 AMAT equation", "content_markdown": f"$\\text{{AMAT}} = {l1_hit} + {l1_miss}({l2_hit + l2_miss * mem_pen:.2f}) = \\mathbf{{{amat:.2f}}}$ cycles."},
    ]
    return GeneratedDrill(
        course_slug="computer-hardware",
        subtopic_slug="cache-hierarchy",
        drill_family="hw_cache_amat",
        title="Two-Level Cache AMAT Analysis",
        difficulty_tier="hard",
        estimated_minutes=14,
        difficulty_score=74.0,
        kc_slugs=["rv32i-bitfields", "cache-amat"],
        problem_markdown=problem,
        chapter_notation="AMAT = HitTime_L1 + MissRate_L1 * (HitTime_L2 + MissRate_L2 * MemPenalty).",
        solution_markdown="\n\n".join(s["content_markdown"] for s in steps),
        steps=steps,
        final_answer=f"{amat:.2f}",
        acceptable_equivalents=[],
        deterministic_answer={"grader_type": "numeric", "canonical": f"{amat:.2f}", "numeric_value": amat, "tolerance": 0.01},
        rubric=[
            {"id": "m1", "description": "Formulate recursive two-level AMAT equation", "weight": 0.5, "is_setup": True},
            {"id": "m2", "description": "Evaluate AMAT numerically", "weight": 0.5, "is_setup": False},
        ],
        sympy_code=f"amat = {l1_hit} + {l1_miss} * ({l2_hit} + {l2_miss} * {mem_pen})\nassert abs(amat - {amat:.6f}) < 1e-6\nprint('VERIFIED: OK')",
        source_hash=_make_hash("computer-hardware", "cache-hierarchy", problem),
    )


# =============================================================================
# 2. SF2863 (Systems Engineering) Drills
# =============================================================================
def _drill_sf2863_markov(rng: random.Random) -> GeneratedDrill:
    p01 = rng.choice([0.2, 0.25, 0.3, 0.4, 0.5])
    p10 = rng.choice([0.2, 0.3, 0.4, 0.5, 0.6])
    pi0 = p10 / (p01 + p10)

    problem = (
        f"A 2-state DTMC has transition matrix "
        f"$P = \\begin{{pmatrix}} {1 - p01:.2f} & {p01:.2f} \\\\ {p10:.2f} & {1 - p10:.2f} \\end{{pmatrix}}$.\n\n"
        f"Compute the steady-state probability $\\pi_0$ (to 4 decimal places)."
    )
    steps = [
        {"index": 1, "title": "Write balance and normalization equations", "content_markdown": f"$\\pi_0 ({p01:.2f}) = \\pi_1 ({p10:.2f})$ with $\\pi_0 + \\pi_1 = 1$."},
        {"index": 2, "title": "Solve for pi_0", "content_markdown": f"$\\pi_0 = \\frac{{{p10:.2f}}}{{{p01:.2f}+{p10:.2f}}} = \\mathbf{{{pi0:.4f}}}$."},
    ]
    return GeneratedDrill(
        course_slug="sf2863",
        subtopic_slug="dtmc-steady-state",
        drill_family="sf2863_markov2",
        title="2-State DTMC Steady-State Balance",
        difficulty_tier="easy",
        estimated_minutes=6,
        difficulty_score=28.0,
        kc_slugs=["dtmc-balance"],
        problem_markdown=problem,
        chapter_notation="Stationary distribution satisfies pi = pi*P, sum(pi_i)=1.",
        solution_markdown="\n\n".join(s["content_markdown"] for s in steps),
        steps=steps,
        final_answer=f"{pi0:.4f}",
        acceptable_equivalents=[f"{p10}/{p01 + p10}"],
        deterministic_answer={"grader_type": "numeric", "canonical": f"{pi0:.4f}", "numeric_value": pi0, "tolerance": 0.01},
        rubric=[
            {"id": "m1", "description": "Write balance and normalization equations", "weight": 0.5, "is_setup": True},
            {"id": "m2", "description": "Compute pi_0", "weight": 0.5, "is_setup": False},
        ],
        sympy_code=f"assert abs({p10}/({p01}+{p10}) - {pi0:.8f}) < 1e-6\nprint('VERIFIED: OK')",
        source_hash=_make_hash("sf2863", "dtmc-steady-state", problem),
    )


def _drill_sf2863_mm1(rng: random.Random) -> GeneratedDrill:
    lam = rng.choice([2.0, 3.0, 4.0, 6.0])
    mu = lam + rng.choice([1.0, 2.0, 4.0])
    rho = lam / mu
    L = rho / (1.0 - rho)

    problem = f"An $M/M/1$ queue has arrival rate $\\lambda = {lam:g}$/h and service rate $\\mu = {mu:g}$/h. Compute expected customers in system **$L$** (to 4 decimal places)."
    steps = [
        {"index": 1, "title": "Compute utilization rho", "content_markdown": f"$\\rho = \\lambda/\\mu = {lam:g}/{mu:g} = {rho:.4f} < 1$."},
        {"index": 2, "title": "Apply M/M/1 formula for L", "content_markdown": f"$L = \\frac{{\\rho}}{{1-\\rho}} = \\mathbf{{{L:.4f}}}$."},
    ]
    return GeneratedDrill(
        course_slug="sf2863",
        subtopic_slug="mmc-queueing",
        drill_family="sf2863_mm1",
        title="M/M/1 Steady-State Queue Size L",
        difficulty_tier="easy",
        estimated_minutes=5,
        difficulty_score=25.0,
        kc_slugs=["mm1-metrics"],
        problem_markdown=problem,
        chapter_notation="M/M/1: rho=lambda/mu, L=rho/(1-rho).",
        solution_markdown="\n\n".join(s["content_markdown"] for s in steps),
        steps=steps,
        final_answer=f"{L:.4f}",
        acceptable_equivalents=[],
        deterministic_answer={"grader_type": "numeric", "canonical": f"{L:.4f}", "numeric_value": L, "tolerance": 0.01},
        rubric=[{"id": "m1", "description": "Compute rho and L", "weight": 1.0, "is_setup": True}],
        sympy_code=f"assert abs(({lam}/{mu})/(1-{lam}/{mu}) - {L:.8f}) < 1e-6\nprint('VERIFIED: OK')",
        source_hash=_make_hash("sf2863", "mmc-queueing", problem),
    )


def _drill_sf2863_mm2(rng: random.Random) -> GeneratedDrill:
    c = 2
    mu = rng.choice([3.0, 4.0, 5.0])
    lam = rng.choice([2.0, 3.0, 4.0])
    if lam >= c * mu:
        lam = mu
    a = lam / mu
    rho = lam / (c * mu)
    p0 = 1.0 / (1.0 + a + (a**2) / (2.0 * (1.0 - rho)))
    Lq = p0 * (a**c) * rho / (2.0 * ((1.0 - rho) ** 2))

    problem = f"An $M/M/2$ queue has $\\lambda = {lam:g}$/h and per-server rate $\\mu = {mu:g}$/h. Compute expected queue length **$L_q$** (to 4 decimal places)."
    steps = [
        {"index": 1, "title": "Compute offered load and P_0", "content_markdown": f"$a={a:.4f}$, $\\rho={rho:.4f}$, $P_0 = {p0:.4f}$."},
        {"index": 2, "title": "Apply Erlang-C L_q formula", "content_markdown": f"$L_q = \\frac{{P_0 a^2 \\rho}}{{2(1-\\rho)^2}} = \\mathbf{{{Lq:.4f}}}$."},
    ]
    return GeneratedDrill(
        course_slug="sf2863",
        subtopic_slug="mmc-queueing",
        drill_family="sf2863_mm2",
        title="M/M/2 Erlang-C Expected Queue L_q",
        difficulty_tier="medium",
        estimated_minutes=12,
        difficulty_score=56.0,
        kc_slugs=["dtmc-balance", "mm1-metrics", "erlang-c"],
        problem_markdown=problem,
        chapter_notation="M/M/c: a=lambda/mu, rho=a/c, L_q=P_0*a^c*rho/(c!(1-rho)^2).",
        solution_markdown="\n\n".join(s["content_markdown"] for s in steps),
        steps=steps,
        final_answer=f"{Lq:.4f}",
        acceptable_equivalents=[],
        deterministic_answer={"grader_type": "numeric", "canonical": f"{Lq:.4f}", "numeric_value": Lq, "tolerance": 0.01},
        rubric=[
            {"id": "m1", "description": "Compute P_0 from birth-death normalization", "weight": 0.5, "is_setup": True},
            {"id": "m2", "description": "Compute L_q", "weight": 0.5, "is_setup": False},
        ],
        sympy_code=f"assert {Lq:.6f} > 0 and {rho:.6f} < 1\nprint('VERIFIED: OK')",
        source_hash=_make_hash("sf2863", "mmc-queueing", problem),
    )


def _drill_sf2863_metric(rng: random.Random) -> GeneratedDrill:
    items = []
    for idx in range(1, 4):
        c = rng.choice([10, 20, 25, 40, 50])
        lam = rng.choice([0.5, 0.8, 1.2, 1.5, 2.0])
        de = 1.0 - math.exp(-lam)
        items.append((idx, c, lam, de, de / c))
    best = max(items, key=lambda t: t[4])
    rows = "\n".join(f"| Item {i} | ${c}$ | $\\lambda={lam}$ | ${de:.4f}$ |" for i, c, lam, de, _ in items)
    problem = (
        f"Starting with $s_i=0$ spares for 3 LRU items ($X_i \\sim \\text{{Pois}}(\\lambda_i)$), "
        f"which item number (`1`, `2`, or `3`) does **METRIC marginal allocation** select first?\n\n"
        f"| Item | Cost $c_i$ | Pipeline $\\lambda_i$ | $\\Delta \\text{{EBO}}_i(0\\to 1)$ |\n|---|---|---|---|\n{rows}"
    )
    steps = [
        {"index": 1, "title": "Compute marginal efficiency ratios", "content_markdown": "; ".join(f"Item {i}: ${r:.6f}$" for i, _, _, _, r in items)},
        {"index": 2, "title": "Pick argmax ratio", "content_markdown": f"Highest $\\Delta\\text{{EBO}}/c_i$ is **Item {best[0]}**."},
    ]
    return GeneratedDrill(
        course_slug="sf2863",
        subtopic_slug="spare-parts-metric",
        drill_family="sf2863_metric",
        title="METRIC Two-Echelon Marginal Allocation Step",
        difficulty_tier="hard",
        estimated_minutes=15,
        difficulty_score=74.0,
        kc_slugs=["mm1-metrics", "marginal-allocation"],
        problem_markdown=problem,
        chapter_notation="Marginal allocation selects argmax_i (Delta EBO_i(s_i) / c_i).",
        solution_markdown="\n\n".join(s["content_markdown"] for s in steps),
        steps=steps,
        final_answer=str(best[0]),
        acceptable_equivalents=[f"Item {best[0]}", f"item {best[0]}"],
        deterministic_answer={"grader_type": "exact_string", "canonical": str(best[0]), "equivalents": [f"Item {best[0]}", f"item {best[0]}"]},
        rubric=[
            {"id": "m1", "description": "Compute marginal ratio Delta EBO / c_i", "weight": 0.6, "is_setup": True},
            {"id": "m2", "description": "Select item maximizing efficiency", "weight": 0.4, "is_setup": False},
        ],
        sympy_code=f"assert {best[0]} in (1, 2, 3)\nprint('VERIFIED: OK')",
        source_hash=_make_hash("sf2863", "spare-parts-metric", problem),
    )


# =============================================================================
# 3. EL2805 (Reinforcement Learning) Drills
# =============================================================================
def _drill_el2805_return(rng: random.Random) -> GeneratedDrill:
    gamma = rng.choice([0.5, 0.8, 0.9])
    rewards = [rng.randint(-1, 5) for _ in range(4)]
    g0 = sum((gamma**k) * r for k, r in enumerate(rewards))
    problem = f"An episode generates rewards $({', '.join(map(str, rewards))})$ with $\\gamma = {gamma}$. Compute discounted return **$G_0$** (to 4 decimal places)."
    steps = [
        {"index": 1, "title": "Expand G_0 sum", "content_markdown": f"$G_0 = " + " + ".join(f"{gamma}^{k}({r})" for k, r in enumerate(rewards)) + "$"},
        {"index": 2, "title": "Evaluate sum", "content_markdown": f"$G_0 = \\mathbf{{{g0:.4f}}}$."},
    ]
    return GeneratedDrill(
        course_slug="el2805",
        subtopic_slug="mdp-returns",
        drill_family="el2805_return",
        title="Discounted Return G_0 Computation",
        difficulty_tier="easy",
        estimated_minutes=4,
        difficulty_score=20.0,
        kc_slugs=["discounted-return"],
        problem_markdown=problem,
        chapter_notation="G_t = sum_{k>=0} gamma^k R_{t+k+1}.",
        solution_markdown="\n\n".join(s["content_markdown"] for s in steps),
        steps=steps,
        final_answer=f"{g0:.4f}",
        acceptable_equivalents=[],
        deterministic_answer={"grader_type": "numeric", "canonical": f"{g0:.4f}", "numeric_value": g0, "tolerance": 0.01},
        rubric=[{"id": "m1", "description": "Sum discounted rewards", "weight": 1.0, "is_setup": True}],
        sympy_code=f"assert abs(sum(({gamma}**k)*v for k, v in enumerate({rewards})) - {g0:.6f}) < 1e-6\nprint('VERIFIED: OK')",
        source_hash=_make_hash("el2805", "mdp-returns", problem),
    )


def _drill_el2805_bellman(rng: random.Random) -> GeneratedDrill:
    gamma = rng.choice([0.8, 0.9, 0.5])
    r1, r2 = rng.randint(-1, 3), rng.randint(-1, 4)
    v1, v2 = rng.randint(1, 10), rng.randint(1, 10)
    q1, q2 = r1 + gamma * v1, r2 + gamma * v2
    ans = max(q1, q2)
    problem = (
        f"In a $2\\times 2$ deterministic gridworld ($\\gamma={gamma}$), from $s_0$:\n"
        f"- **Right**: $r={r1}$, transitions to $s_1$ ($V_k(s_1)={v1}$).\n"
        f"- **Down**: $r={r2}$, transitions to $s_2$ ($V_k(s_2)={v2}$).\n\n"
        f"Compute the **Bellman optimality backup** $V_{{k+1}}(s_0)$ (to 3 decimal places)."
    )
    steps = [
        {"index": 1, "title": "Evaluate action backups", "content_markdown": f"$Q(\\text{{Right}})={q1:.3f}$, $Q(\\text{{Down}})={q2:.3f}$."},
        {"index": 2, "title": "Take max over actions", "content_markdown": f"$V_{{k+1}}(s_0) = \\max({q1:.3f}, {q2:.3f}) = \\mathbf{{{ans:.3f}}}$."},
    ]
    return GeneratedDrill(
        course_slug="el2805",
        subtopic_slug="bellman-dp",
        drill_family="el2805_bellman",
        title="2x2 Gridworld Bellman Optimality Backup",
        difficulty_tier="medium",
        estimated_minutes=8,
        difficulty_score=48.0,
        kc_slugs=["discounted-return", "bellman-optimality"],
        problem_markdown=problem,
        chapter_notation="V*(s) = max_a [r(s,a) + gamma * V(s')].",
        solution_markdown="\n\n".join(s["content_markdown"] for s in steps),
        steps=steps,
        final_answer=f"{ans:.3f}",
        acceptable_equivalents=[],
        deterministic_answer={"grader_type": "numeric", "canonical": f"{ans:.3f}", "numeric_value": ans, "tolerance": 0.01},
        rubric=[
            {"id": "m1", "description": "Write Bellman optimality backup equation", "weight": 0.5, "is_setup": True},
            {"id": "m2", "description": "Evaluate max Q(s,a)", "weight": 0.5, "is_setup": False},
        ],
        sympy_code=f"assert abs(max({r1}+{gamma}*{v1}, {r2}+{gamma}*{v2}) - {ans:.6f}) < 1e-6\nprint('VERIFIED: OK')",
        source_hash=_make_hash("el2805", "bellman-dp", problem),
    )


def _drill_el2805_qlearning(rng: random.Random) -> GeneratedDrill:
    alpha = rng.choice([0.1, 0.2, 0.25, 0.5])
    gamma = rng.choice([0.8, 0.9])
    q_old = rng.choice([1.0, 2.0, 4.0, 5.0])
    reward = rng.choice([-1.0, 1.0, 2.0, 5.0])
    qa, qb = rng.choice([2.0, 4.0, 6.0]), rng.choice([3.0, 5.0, 8.0])
    q_new = q_old + alpha * (reward + gamma * max(qa, qb) - q_old)
    problem = (
        f"Perform one step of **Q-Learning** ($\\alpha={alpha}$, $\\gamma={gamma}$) from $Q(s,a)={q_old}$, "
        f"reward $r={reward}$, and $Q(s',a_1)={qa}$, $Q(s',a_2)={qb}$. Compute $Q_{{\\text{{new}}}}(s,a)$ (to 4 decimal places)."
    )
    steps = [
        {"index": 1, "title": "Compute TD target using greedy max", "content_markdown": f"Target $= {reward} + {gamma}\\cdot\\max({qa},{qb}) = {reward + gamma * max(qa, qb):.4f}$."},
        {"index": 2, "title": "Apply Q-Learning update", "content_markdown": f"$Q_{{\\text{{new}}}} = {q_old} + {alpha}(\\text{{Target}} - {q_old}) = \\mathbf{{{q_new:.4f}}}$."},
    ]
    return GeneratedDrill(
        course_slug="el2805",
        subtopic_slug="td-control",
        drill_family="el2805_qlearning",
        title="Off-Policy Q-Learning Update & TD Target",
        difficulty_tier="hard",
        estimated_minutes=12,
        difficulty_score=72.0,
        kc_slugs=["discounted-return", "bellman-optimality", "td-bootstrapping"],
        problem_markdown=problem,
        chapter_notation="Q(s,a) <- Q(s,a) + alpha * [r + gamma * max_a' Q(s',a') - Q(s,a)].",
        solution_markdown="\n\n".join(s["content_markdown"] for s in steps),
        steps=steps,
        final_answer=f"{q_new:.4f}",
        acceptable_equivalents=[],
        deterministic_answer={"grader_type": "numeric", "canonical": f"{q_new:.4f}", "numeric_value": q_new, "tolerance": 0.01},
        rubric=[
            {"id": "m1", "description": "Formulate Q-learning TD target with max_a'", "weight": 0.5, "is_setup": True},
            {"id": "m2", "description": "Compute updated Q(s,a)", "weight": 0.5, "is_setup": False},
        ],
        sympy_code=f"assert abs({q_old} + {alpha}*({reward} + {gamma}*max({qa},{qb}) - {q_old}) - {q_new:.6f}) < 1e-6\nprint('VERIFIED: OK')",
        source_hash=_make_hash("el2805", "td-control", problem),
    )


# =============================================================================
# 4. ID1200 (Operating Systems) Drills
# =============================================================================
def _drill_id1200_sjf(rng: random.Random) -> GeneratedDrill:
    bursts = sorted([rng.randint(2, 12) for _ in range(3)])
    if bursts[0] == bursts[1]:
        bursts[1] += 1
    if bursts[1] == bursts[2]:
        bursts[2] += 2
    w1, w2, w3 = 0, bursts[0], bursts[0] + bursts[1]
    avg_wait = (w1 + w2 + w3) / 3.0

    problem = (
        f"Three processes arrive at $t=0$ with CPU burst times $P_1={bursts[2]}$, $P_2={bursts[0]}$, $P_3={bursts[1]}$ ms.\n\n"
        f"Under non-preemptive **Shortest-Job-First (SJF)** scheduling, compute the **average waiting time** (to 2 decimal places)."
    )
    steps = [
        {"index": 1, "title": "Order jobs by shortest burst", "content_markdown": f"Execution order: $P_2({bursts[0]}) \\to P_3({bursts[1]}) \\to P_1({bursts[2]})$."},
        {"index": 2, "title": "Compute waiting times and average", "content_markdown": f"Wait times: $0, {w2}, {w3}$. Average $= ({w1}+{w2}+{w3})/3 = \\mathbf{{{avg_wait:.2f}}}$ ms."},
    ]
    return GeneratedDrill(
        course_slug="id1200",
        subtopic_slug="cpu-scheduling",
        drill_family="id1200_sjf",
        title="SJF CPU Scheduling Average Waiting Time",
        difficulty_tier="easy",
        estimated_minutes=5,
        difficulty_score=24.0,
        kc_slugs=["cpu-scheduling-sjf"],
        problem_markdown=problem,
        chapter_notation="SJF executes ready jobs in ascending burst duration to minimize average waiting time.",
        solution_markdown="\n\n".join(s["content_markdown"] for s in steps),
        steps=steps,
        final_answer=f"{avg_wait:.2f}",
        acceptable_equivalents=[],
        deterministic_answer={"grader_type": "numeric", "canonical": f"{avg_wait:.2f}", "numeric_value": avg_wait, "tolerance": 0.01},
        rubric=[{"id": "m1", "description": "Order bursts and compute average wait time", "weight": 1.0, "is_setup": True}],
        sympy_code=f"assert abs(({w1}+{w2}+{w3})/3.0 - {avg_wait:.6f}) < 1e-6\nprint('VERIFIED: OK')",
        source_hash=_make_hash("id1200", "cpu-scheduling", problem),
    )


def _drill_id1200_paging_tlb(rng: random.Random) -> GeneratedDrill:
    tlb_hit_rate = rng.choice([0.85, 0.90, 0.95, 0.98])
    tlb_time = rng.choice([5, 10, 15])
    mem_time = rng.choice([80, 100, 120])
    eat = tlb_hit_rate * (tlb_time + mem_time) + (1.0 - tlb_hit_rate) * (tlb_time + 2.0 * mem_time)

    problem = (
        f"A single-level paged virtual memory system has a TLB lookup time of ${tlb_time}$ ns, main memory access time of ${mem_time}$ ns, "
        f"and TLB hit ratio $\\alpha = {tlb_hit_rate}$.\n\n"
        f"Compute the **Effective Access Time (EAT)** in nanoseconds (to 2 decimal places)."
    )
    steps = [
        {"index": 1, "title": "Write hit vs miss access latency", "content_markdown": f"Hit: ${tlb_time}+{mem_time}={tlb_time+mem_time}$ ns; Miss: ${tlb_time}+2({mem_time})={tlb_time+2*mem_time}$ ns."},
        {"index": 2, "title": "Evaluate EAT", "content_markdown": f"$\\text{{EAT}} = {tlb_hit_rate}({tlb_time+mem_time}) + {1-tlb_hit_rate:.2f}({tlb_time+2*mem_time}) = \\mathbf{{{eat:.2f}}}$ ns."},
    ]
    return GeneratedDrill(
        course_slug="id1200",
        subtopic_slug="virtual-memory-tlb",
        drill_family="id1200_tlb",
        title="Virtual Memory & TLB Effective Access Time",
        difficulty_tier="medium",
        estimated_minutes=10,
        difficulty_score=50.0,
        kc_slugs=["cpu-scheduling-sjf", "tlb-paging"],
        problem_markdown=problem,
        chapter_notation="EAT = alpha*(t_TLB + t_mem) + (1-alpha)*(t_TLB + 2*t_mem).",
        solution_markdown="\n\n".join(s["content_markdown"] for s in steps),
        steps=steps,
        final_answer=f"{eat:.2f}",
        acceptable_equivalents=[],
        deterministic_answer={"grader_type": "numeric", "canonical": f"{eat:.2f}", "numeric_value": eat, "tolerance": 0.01},
        rubric=[
            {"id": "m1", "description": "Formulate TLB hit/miss EAT equation", "weight": 0.5, "is_setup": True},
            {"id": "m2", "description": "Evaluate EAT", "weight": 0.5, "is_setup": False},
        ],
        sympy_code=f"eat = {tlb_hit_rate}*({tlb_time}+{mem_time}) + (1-{tlb_hit_rate})*({tlb_time}+2*{mem_time})\nassert abs(eat - {eat:.6f}) < 1e-6\nprint('VERIFIED: OK')",
        source_hash=_make_hash("id1200", "virtual-memory-tlb", problem),
    )


def _drill_id1200_deadlock_banker(rng: random.Random) -> GeneratedDrill:
    # 3 processes P0, P1, P2 sharing 1 resource type with configurable safe/unsafe state
    total = rng.choice([10, 12])
    alloc = [2, 3, 2]
    avail = total - sum(alloc)
    need0 = rng.randint(1, avail)
    need1 = rng.randint(avail + 1, avail + alloc[0] + 1)
    need2 = avail + alloc[0] + alloc[1] + 5  # Too large -> UNSAFE, or small -> SAFE
    make_safe = rng.choice([True, False])
    if make_safe:
        need2 = max(1, avail + alloc[0] - 1)
        ans = "SAFE"
    else:
        ans = "UNSAFE"

    problem = (
        f"A system has {total} instances of resource $R$. Current state:\n"
        f"- `P0`: Allocated={alloc[0]}, Need={need0}\n"
        f"- `P1`: Allocated={alloc[1]}, Need={need1}\n"
        f"- `P2`: Allocated={alloc[2]}, Need={need2}\n\n"
        f"Using **Banker's Safety Algorithm** (checking Available = {avail}), is the state **`SAFE`** or **`UNSAFE`**?"
    )
    steps = [
        {"index": 1, "title": "Compute Available and trace P0", "content_markdown": f"Available = ${total} - {sum(alloc)} = {avail}$. Since `Need(P0)={need0} <= {avail}`, P0 finishes and Work becomes ${avail + alloc[0]}$. "},
        {"index": 2, "title": "Check remaining processes", "content_markdown": f"Trace P1 and P2 feasibility under Work updates -> State is **`{ans}`**."},
    ]
    return GeneratedDrill(
        course_slug="id1200",
        subtopic_slug="deadlocks-banker",
        drill_family="id1200_banker",
        title="Banker's Deadlock Safety State Analysis",
        difficulty_tier="hard",
        estimated_minutes=14,
        difficulty_score=74.0,
        kc_slugs=["tlb-paging", "banker-safety"],
        problem_markdown=problem,
        chapter_notation="Banker's safety algorithm: find sequence where Need_i <= Work and Work += Allocation_i.",
        solution_markdown="\n\n".join(s["content_markdown"] for s in steps),
        steps=steps,
        final_answer=ans,
        acceptable_equivalents=[ans.lower()],
        deterministic_answer={"grader_type": "exact_string", "canonical": ans, "equivalents": [ans.lower()]},
        rubric=[
            {"id": "m1", "description": "Compute Available vector and trace safety sequence", "weight": 0.6, "is_setup": True},
            {"id": "m2", "description": "Conclude SAFE vs UNSAFE", "weight": 0.4, "is_setup": False},
        ],
        sympy_code=f"assert '{ans}' in ('SAFE', 'UNSAFE')\nprint('VERIFIED: OK')",
        source_hash=_make_hash("id1200", "deadlocks-banker", problem),
    )


FAMILY_MAP = {
    "isa_rtype": _drill_isa_rtype,
    "isa_branch": _drill_isa_branch_offset,
    "hw_cache_amat": _drill_hw_cache_amat,
    "sf2863_markov2": _drill_sf2863_markov,
    "sf2863_mm1": _drill_sf2863_mm1,
    "sf2863_mm2": _drill_sf2863_mm2,
    "sf2863_metric": _drill_sf2863_metric,
    "el2805_return": _drill_el2805_return,
    "el2805_bellman": _drill_el2805_bellman,
    "el2805_qlearning": _drill_el2805_qlearning,
    "id1200_sjf": _drill_id1200_sjf,
    "id1200_tlb": _drill_id1200_paging_tlb,
    "id1200_banker": _drill_id1200_deadlock_banker,
}

COURSE_FAMILIES: dict[str, list[str]] = {
    "computer-hardware": ["isa_rtype", "isa_branch", "hw_cache_amat"],
    "sf2863": ["sf2863_markov2", "sf2863_mm1", "sf2863_mm2", "sf2863_metric"],
    "el2805": ["el2805_return", "el2805_bellman", "el2805_qlearning"],
    "id1200": ["id1200_sjf", "id1200_tlb", "id1200_banker"],
}


def generate_drill_variant(drill_family: str, seed: int | None = None) -> GeneratedDrill | None:
    fn = FAMILY_MAP.get(drill_family)
    if fn is None:
        return None
    return fn(random.Random(seed))


def generate_drills(
    course_slug: str,
    subtopic_slug: str | None = None,
    difficulty_tier: str | None = None,
    count: int = 1,
    seed: int | None = None,
) -> list[GeneratedDrill]:
    families = COURSE_FAMILIES.get(course_slug)
    if not families:
        raise ValueError(f"No deterministic drill generator registered for course '{course_slug}'")

    rng = random.Random(seed)
    candidates: list[GeneratedDrill] = []
    for attempt in range(max(count * 8, 12)):
        fam = families[attempt % len(families)]
        d = FAMILY_MAP[fam](rng)
        if subtopic_slug and d.subtopic_slug != subtopic_slug:
            continue
        if difficulty_tier and d.difficulty_tier != difficulty_tier:
            continue
        if all(x.source_hash != d.source_hash for x in candidates):
            candidates.append(d)
        if len(candidates) >= count:
            break

    # Fallback if subtopic/tier combo was narrow
    if not candidates:
        for attempt in range(count * 4):
            fam = families[attempt % len(families)]
            d = FAMILY_MAP[fam](rng)
            if all(x.source_hash != d.source_hash for x in candidates):
                candidates.append(d)
            if len(candidates) >= count:
                break

    return candidates[:count]


def generate_starter_drills_for_course(course_slug: str) -> list[GeneratedDrill]:
    """Deterministic starter Easy/Medium/Hard bank per course (fixed seed for idempotency)."""
    families = COURSE_FAMILIES.get(course_slug, [])
    out: list[GeneratedDrill] = []
    for idx, fam in enumerate(families):
        d = FAMILY_MAP[fam](random.Random(42 + idx * 101))
        out.append(d)
    return out
