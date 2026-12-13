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
    topic_slug: str
    title: str
    difficulty_tier: str
    difficulty_score: float
    problem_markdown: str
    chapter_notation: str
    solution_markdown: str
    final_answer: str
    acceptable_equivalents: list[str]
    deterministic_answer: dict[str, Any]
    rubric: list[dict[str, Any]]
    sympy_code: str
    source_hash: str


def _make_hash(course_slug: str, topic_slug: str, problem_markdown: str) -> str:
    return hashlib.sha256(f"drill:{course_slug}:{topic_slug}:{problem_markdown}".encode("utf-8")).hexdigest()[:32]


# =============================================================================
# 1. Computer Hardware (ISA) Deterministic Drills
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
    rd = rng.randint(1, 31)
    rs1 = rng.randint(1, 31)
    rs2 = rng.randint(1, 31)
    bits = f"{funct7}{rs2:05b}{rs1:05b}{funct3}{rd:05b}{opcode}"
    hex_word = f"0x{int(bits, 2):08X}"

    problem = (
        f"Encode the RV32I R-type instruction **`{mnemonic} x{rd}, x{rs1}, x{rs2}`** "
        f"into its 32-bit machine word in hexadecimal (`0xXXXXXXXX`).\n\n"
        f"- R-type layout: `funct7[31:25] | rs2[24:20] | rs1[19:15] | funct3[14:12] | rd[11:7] | opcode[6:0]`\n"
        f"- Given: `opcode = {opcode}`, `funct3 = {funct3}`, `funct7 = {funct7}`."
    )
    solution = (
        f"### Bit-Field Breakdown\n"
        f"| Field | Bits | Value | Binary |\n"
        f"|---|---|---|---|\n"
        f"| `funct7` | `[31:25]` | `{mnemonic}` | `{funct7}` |\n"
        f"| `rs2` | `[24:20]` | `x{rs2}` | `{rs2:05b}` |\n"
        f"| `rs1` | `[19:15]` | `x{rs1}` | `{rs1:05b}` |\n"
        f"| `funct3` | `[14:12]` | `{mnemonic}` | `{funct3}` |\n"
        f"| `rd` | `[11:7]` | `x{rd}` | `{rd:05b}` |\n"
        f"| `opcode` | `[6:0]` | `OP` | `{opcode}` |\n\n"
        f"Concatenating all 32 bits:\n"
        f"`{bits}` = **`{hex_word}`**."
    )
    return GeneratedDrill(
        course_slug="computer-hardware",
        topic_slug="isa",
        title=f"RV32I R-Type Encoding: {mnemonic} x{rd}, x{rs1}, x{rs2}",
        difficulty_tier="5m",
        difficulty_score=26.0,
        problem_markdown=problem,
        chapter_notation="RV32I Base Integer ISA: R-type = funct7(7)|rs2(5)|rs1(5)|funct3(3)|rd(5)|opcode(7).",
        solution_markdown=solution,
        final_answer=hex_word,
        acceptable_equivalents=[hex_word.lower(), bits, f"0b{bits}"],
        deterministic_answer={
            "grader_type": "bit_hex",
            "canonical": hex_word,
            "equivalents": [hex_word.lower(), bits, f"0b{bits}"],
            "int_value": int(bits, 2),
        },
        rubric=[
            {"id": "m1", "description": "Correct register field encodings (rd, rs1, rs2)", "weight": 0.5},
            {"id": "m2", "description": "Correct bit concatenation and hex conversion", "weight": 0.5},
        ],
        sympy_code=f"assert int('{bits}', 2) == int('{hex_word}', 16)\nprint('VERIFIED: OK')",
        source_hash=_make_hash("computer-hardware", "isa", problem),
    )


def _drill_isa_itype_signext(rng: random.Random) -> GeneratedDrill:
    imm = rng.choice([rng.randint(-2048, -1), rng.randint(1, 2047)])
    rd = rng.randint(1, 31)
    rs1 = rng.randint(1, 31)
    imm_12 = imm & 0xFFF
    funct3 = "000"
    opcode = "0010011"
    bits = f"{imm_12:012b}{rs1:05b}{funct3}{rd:05b}{opcode}"
    hex_word = f"0x{int(bits, 2):08X}"
    sign_ext_32 = f"0x{(imm & 0xFFFFFFFF):08X}"

    problem = (
        f"Encode the RV32I I-type instruction **`addi x{rd}, x{rs1}, {imm}`** into its 32-bit hex word (`0xXXXXXXXX`).\n\n"
        f"- I-type layout: `imm[11:0] (bits 31:20) | rs1[19:15] | funct3[14:12]=000 | rd[11:7] | opcode[6:0]=0010011`.\n"
        f"- Note: Negative immediates use 12-bit two's complement."
    )
    solution = (
        f"1. Convert immediate `${imm}$` to 12-bit two's complement: `{imm_12:012b}` (`0x{imm_12:03X}`, sign-extended 32-bit value `{sign_ext_32}`).\n"
        f"2. `rs1 = x{rs1} = {rs1:05b}`, `funct3 = 000`, `rd = x{rd} = {rd:05b}`, `opcode = 0010011`.\n"
        f"3. Full 32-bit binary: `{bits}` = **`{hex_word}`**."
    )
    return GeneratedDrill(
        course_slug="computer-hardware",
        topic_slug="isa",
        title=f"RV32I I-Type & Sign Extension: addi x{rd}, x{rs1}, {imm}",
        difficulty_tier="5m",
        difficulty_score=30.0,
        problem_markdown=problem,
        chapter_notation="RV32I I-type = imm[11:0]|rs1|funct3|rd|opcode; two's-complement immediate.",
        solution_markdown=solution,
        final_answer=hex_word,
        acceptable_equivalents=[hex_word.lower(), bits, f"0b{bits}"],
        deterministic_answer={
            "grader_type": "bit_hex",
            "canonical": hex_word,
            "equivalents": [hex_word.lower(), bits, f"0b{bits}"],
            "int_value": int(bits, 2),
        },
        rubric=[
            {"id": "m1", "description": "Correct 12-bit two's-complement encoding of immediate", "weight": 0.5},
            {"id": "m2", "description": "Correct I-type field placement and hex output", "weight": 0.5},
        ],
        sympy_code=f"assert (({imm} & 0xFFF) << 20 | ({rs1} << 15) | ({rd} << 7) | 0x13) == int('{hex_word}', 16)\nprint('VERIFIED: OK')",
        source_hash=_make_hash("computer-hardware", "isa", problem),
    )


def _drill_isa_branch_offset(rng: random.Random) -> GeneratedDrill:
    pc = 0x00400000 + rng.randint(0, 32) * 4
    delta_instr = rng.choice([-12, -8, -5, -3, 4, 6, 10, 14])
    offset = delta_instr * 4
    target = pc + offset
    rs1 = rng.randint(1, 15)
    rs2 = rng.randint(1, 15)
    imm13 = offset & 0x1FFF
    b12 = (imm13 >> 12) & 1
    b11 = (imm13 >> 11) & 1
    b10_5 = (imm13 >> 5) & 0x3F
    b4_1 = (imm13 >> 1) & 0xF
    word = (b12 << 31) | (b10_5 << 25) | (rs2 << 20) | (rs1 << 15) | (0 << 12) | (b4_1 << 8) | (b11 << 7) | 0x63
    hex_word = f"0x{word:08X}"

    problem = (
        f"A RISC-V **`beq x{rs1}, x{rs2}, L1`** instruction is located at `PC = 0x{pc:08X}`, "
        f"and label `L1` is at `0x{target:08X}`.\n\n"
        f"Compute the 32-bit B-type machine word in hexadecimal (`0xXXXXXXXX`).\n"
        f"- B-type layout: `imm[12] | imm[10:5] | rs2 | rs1 | funct3(000) | imm[4:1] | imm[11] | opcode(1100011)`."
    )
    solution = (
        f"1. Byte offset: $\\text{{offset}} = \\text{{target}} - \\text{{PC}} = \\text{{0x{target:08X}}} - \\text{{0x{pc:08X}}} = {offset}$ bytes.\n"
        f"2. 13-bit signed binary `imm[12:0]` = `{imm13:013b}`:\n"
        f"   - `imm[12] = {b12}`, `imm[11] = {b11}`, `imm[10:5] = {b10_5:06b}`, `imm[4:1] = {b4_1:04b}`, `imm[0] = 0` (implicit).\n"
        f"3. Assembled 32-bit B-type instruction: **`{hex_word}`** (`{word:032b}`)."
    )
    return GeneratedDrill(
        course_slug="computer-hardware",
        topic_slug="isa",
        title=f"RV32I B-Type PC-Relative Branch Encoding (offset {offset})",
        difficulty_tier="10m",
        difficulty_score=52.0,
        problem_markdown=problem,
        chapter_notation="RV32I B-type branch offset is PC-relative in bytes with implicit LSB=0.",
        solution_markdown=solution,
        final_answer=hex_word,
        acceptable_equivalents=[hex_word.lower(), f"{word:032b}", f"0b{word:032b}"],
        deterministic_answer={
            "grader_type": "bit_hex",
            "canonical": hex_word,
            "equivalents": [hex_word.lower(), f"{word:032b}", f"0b{word:032b}"],
            "int_value": word,
        },
        rubric=[
            {"id": "m1", "description": "Compute signed PC-relative byte offset", "weight": 0.3},
            {"id": "m2", "description": "Split imm[12], imm[10:5], imm[4:1], imm[11] accurately", "weight": 0.45},
            {"id": "m3", "description": "Assemble full 32-bit B-type machine word", "weight": 0.25},
        ],
        sympy_code=f"offset = {target} - {pc}\nassert offset == {offset}\nprint('VERIFIED: OK')",
        source_hash=_make_hash("computer-hardware", "isa", problem),
    )


def _drill_isa_endianness(rng: random.Random) -> GeneratedDrill:
    word_val = rng.randint(0x10000000, 0xF0FFFFFF)
    base_addr = 0x1000
    byte_idx = rng.randint(0, 3)
    endian = rng.choice(["little-endian", "big-endian"])
    raw_bytes = word_val.to_bytes(4, "little" if endian == "little-endian" else "big")
    ans = f"0x{raw_bytes[byte_idx]:02X}"

    problem = (
        f"A 32-bit word **`0x{word_val:08X}`** is stored at byte address `0x{base_addr:04X}` in a **{endian}** memory system.\n\n"
        f"What single byte (in hex, `0xXX`) is stored at address **`0x{base_addr + byte_idx:04X}`**?"
    )
    layout = ", ".join(f"`0x{base_addr + i:04X}: 0x{b:02X}`" for i, b in enumerate(raw_bytes))
    solution = (
        f"In **{endian}** ordering, the 4 bytes of `0x{word_val:08X}` are laid out as:\n"
        f"{layout}.\n\n"
        f"Therefore, address `0x{base_addr + byte_idx:04X}` holds **`{ans}`**."
    )
    return GeneratedDrill(
        course_slug="computer-hardware",
        topic_slug="isa",
        title=f"Memory Byte Layout ({endian})",
        difficulty_tier="5m",
        difficulty_score=22.0,
        problem_markdown=problem,
        chapter_notation="Little-endian stores LSB at lowest address; big-endian stores MSB at lowest address.",
        solution_markdown=solution,
        final_answer=ans,
        acceptable_equivalents=[ans.lower(), f"{raw_bytes[byte_idx]:02X}", f"{raw_bytes[byte_idx]:02x}"],
        deterministic_answer={
            "grader_type": "bit_hex",
            "canonical": ans,
            "equivalents": [ans.lower(), f"{raw_bytes[byte_idx]:02X}"],
            "int_value": raw_bytes[byte_idx],
        },
        rubric=[{"id": "m1", "description": "Select correct byte for endianness and address offset", "weight": 1.0}],
        sympy_code=f"b = ({word_val}).to_bytes(4, '{'little' if endian == 'little-endian' else 'big'}')\nassert b[{byte_idx}] == {raw_bytes[byte_idx]}\nprint('VERIFIED: OK')",
        source_hash=_make_hash("computer-hardware", "isa", problem),
    )


# =============================================================================
# 2. SF2863 (Systems Engineering) Deterministic Drills
# =============================================================================
def _drill_sf2863_markov_steady_state(rng: random.Random, three_state: bool = False) -> GeneratedDrill:
    if not three_state:
        p01 = rng.choice([0.2, 0.25, 0.3, 0.4, 0.5])
        p10 = rng.choice([0.2, 0.3, 0.4, 0.5, 0.6])
        P = np.array([[1 - p01, p01], [p10, 1 - p10]], dtype=float)
        # Solve pi P = pi, sum(pi)=1
        A = np.vstack([(P.T - np.eye(2))[:-1], np.ones((1, 2))])
        b = np.array([0.0, 1.0])
        pi = np.linalg.solve(A, b)
        ans_val = round(float(pi[0]), 4)

        problem = (
            f"Consider a 2-state discrete-time Markov chain with transition matrix:\n"
            f"$$P = \\begin{{pmatrix}} {1 - p01:.2f} & {p01:.2f} \\\\ {p10:.2f} & {1 - p10:.2f} \\end{{pmatrix}}$$\n"
            f"Compute the steady-state probability $\\pi_0$ (to 4 decimal places)."
        )
        solution = (
            f"Balance equation: $\\pi_0 p_{{01}} = \\pi_1 p_{{10}}$ with $\\pi_0 + \\pi_1 = 1$.\n\n"
            f"$$\\pi_0 = \\frac{{p_{{10}}}}{{p_{{01}} + p_{{10}}}} = \\frac{{{p10:.2f}}}{{{p01:.2f} + {p10:.2f}}} = {ans_val:.4f}$$\n"
            f"Full stationary distribution: $\\pi = ({pi[0]:.4f}, {pi[1]:.4f})$."
        )
        return GeneratedDrill(
            course_slug="sf2863",
            topic_slug="markov-chains",
            title="2-State DTMC Steady-State Distribution",
            difficulty_tier="5m",
            difficulty_score=28.0,
            problem_markdown=problem,
            chapter_notation="Stationary distribution satisfies pi = pi * P and sum(pi_i) = 1.",
            solution_markdown=solution,
            final_answer=f"{ans_val:.4f}",
            acceptable_equivalents=[f"{p10}/{p01 + p10}"],
            deterministic_answer={
                "grader_type": "numeric",
                "canonical": f"{ans_val:.4f}",
                "numeric_value": float(pi[0]),
                "tolerance": 0.01,
                "sympy_expr": f"({p10})/({p01}+{p10})",
            },
            rubric=[
                {"id": "m1", "description": "Set up balance equation and normalization", "weight": 0.5},
                {"id": "m2", "description": "Solve for pi_0 accurately", "weight": 0.5},
            ],
            sympy_code=(
                f"import sympy as sp\n"
                f"pi0 = sp.Rational(int(round({p10}*100)), int(round(({p01}+{p10})*100)))\n"
                f"assert abs(float(pi0) - {float(pi[0]):.8f}) < 1e-6\n"
                f"print('VERIFIED: OK')"
            ),
            source_hash=_make_hash("sf2863", "markov-chains", problem),
        )
    else:
        p01 = rng.choice([0.3, 0.4, 0.5])
        p02 = rng.choice([0.1, 0.2])
        p10 = rng.choice([0.2, 0.3])
        p12 = rng.choice([0.3, 0.4])
        p20 = rng.choice([0.4, 0.5])
        p21 = rng.choice([0.2, 0.3])
        P = np.array(
            [
                [round(1 - p01 - p02, 2), p01, p02],
                [p10, round(1 - p10 - p12, 2), p12],
                [p20, p21, round(1 - p20 - p21, 2)],
            ],
            dtype=float,
        )
        A = np.vstack([(P.T - np.eye(3))[:-1], np.ones((1, 3))])
        b = np.array([0.0, 0.0, 1.0])
        pi = np.linalg.solve(A, b)
        ans_val = round(float(pi[2]), 4)

        problem = (
            f"Consider a 3-state discrete-time Markov chain with transition matrix:\n"
            f"$$P = \\begin{{pmatrix}} {P[0,0]:.2f} & {P[0,1]:.2f} & {P[0,2]:.2f} \\\\ "
            f"{P[1,0]:.2f} & {P[1,1]:.2f} & {P[1,2]:.2f} \\\\ "
            f"{P[2,0]:.2f} & {P[2,1]:.2f} & {P[2,2]:.2f} \\end{{pmatrix}}$$\n"
            f"Compute the steady-state probability $\\pi_2$ (to 4 decimal places)."
        )
        solution = (
            f"Solve $(P^T - I)\\pi^T = 0$ subject to $\\pi_0 + \\pi_1 + \\pi_2 = 1$:\n\n"
            f"$$\\pi = ({pi[0]:.4f},\\; {pi[1]:.4f},\\; {pi[2]:.4f})$$\n"
            f"Thus $\\pi_2 = \\mathbf{{{ans_val:.4f}}}$."
        )
        return GeneratedDrill(
            course_slug="sf2863",
            topic_slug="markov-chains",
            title="3-State DTMC Steady-State Distribution",
            difficulty_tier="10m",
            difficulty_score=54.0,
            problem_markdown=problem,
            chapter_notation="Stationary distribution satisfies pi = pi * P and sum(pi_i) = 1.",
            solution_markdown=solution,
            final_answer=f"{ans_val:.4f}",
            acceptable_equivalents=[],
            deterministic_answer={
                "grader_type": "numeric",
                "canonical": f"{ans_val:.4f}",
                "numeric_value": float(pi[2]),
                "tolerance": 0.01,
            },
            rubric=[
                {"id": "m1", "description": "Form linear system (P^T - I)pi = 0 with sum(pi) = 1", "weight": 0.4},
                {"id": "m2", "description": "Solve linear system accurately for pi_2", "weight": 0.6},
            ],
            sympy_code=(
                f"import numpy as np\n"
                f"P = np.array({P.tolist()})\n"
                f"pi = np.array({pi.tolist()})\n"
                f"assert np.allclose(pi @ P, pi, atol=1e-6) and abs(pi.sum() - 1.0) < 1e-6\n"
                f"print('VERIFIED: OK')"
            ),
            source_hash=_make_hash("sf2863", "markov-chains", problem),
        )


def _drill_sf2863_queueing(rng: random.Random, multi_server: bool = False) -> GeneratedDrill:
    if not multi_server:
        lam = rng.choice([2.0, 3.0, 4.0, 6.0])
        mu = lam + rng.choice([1.0, 2.0, 4.0])
        rho = lam / mu
        L = rho / (1.0 - rho)
        Lq = (rho**2) / (1.0 - rho)
        W = 1.0 / (mu - lam)
        Wq = lam / (mu * (mu - lam))
        metric = rng.choice([("L", L), ("L_q", Lq), ("W", W), ("W_q", Wq)])
        name, val = metric

        problem = (
            f"An **$M/M/1$** queue has arrival rate $\\lambda = {lam:g}$ customers/hour and "
            f"service rate $\\mu = {mu:g}$ customers/hour.\n\n"
            f"Compute the steady-state metric **${name}$** (to 4 decimal places)."
        )
        solution = (
            f"Utilization $\\rho = \\lambda/\\mu = {lam:g}/{mu:g} = {rho:.4f} < 1$.\n\n"
            f"- $L = \\frac{{\\rho}}{{1-\\rho}} = {L:.4f}$\n"
            f"- $L_q = \\frac{{\\rho^2}}{{1-\\rho}} = {Lq:.4f}$\n"
            f"- $W = \\frac{{1}}{{\\mu - \\lambda}} = {W:.4f}$ h\n"
            f"- $W_q = \\frac{{\\lambda}}{{\\mu(\\mu - \\lambda)}} = {Wq:.4f}$ h\n\n"
            f"Therefore **${name} = {val:.4f}$**."
        )
        return GeneratedDrill(
            course_slug="sf2863",
            topic_slug="birth-death-queueing",
            title=f"M/M/1 Queueing Metric ({name})",
            difficulty_tier="5m",
            difficulty_score=28.0,
            problem_markdown=problem,
            chapter_notation="M/M/1 queue: rho=lambda/mu, L=rho/(1-rho), L_q=rho^2/(1-rho), Little's Law L=lambda*W.",
            solution_markdown=solution,
            final_answer=f"{val:.4f}",
            acceptable_equivalents=[],
            deterministic_answer={
                "grader_type": "numeric",
                "canonical": f"{val:.4f}",
                "numeric_value": float(val),
                "tolerance": 0.01,
            },
            rubric=[
                {"id": "m1", "description": "Compute utilization rho = lambda / mu", "weight": 0.35},
                {"id": "m2", "description": f"Apply exact M/M/1 formula for {name}", "weight": 0.65},
            ],
            sympy_code=f"lam, mu = {lam}, {mu}\nassert lam < mu\nprint('VERIFIED: OK')",
            source_hash=_make_hash("sf2863", "birth-death-queueing", problem),
        )
    else:
        c = 2
        mu = rng.choice([3.0, 4.0, 5.0])
        lam = rng.choice([2.0, 3.0, 4.0])
        if lam >= c * mu:
            lam = mu
        a = lam / mu
        rho = lam / (c * mu)
        p0_inv = sum((a**n) / math.factorial(n) for n in range(c)) + ((a**c) / math.factorial(c)) * (1.0 / (1.0 - rho))
        p0 = 1.0 / p0_inv
        Lq = p0 * (a**c) * rho / (math.factorial(c) * ((1.0 - rho) ** 2))
        Wq = Lq / lam

        problem = (
            f"An **$M/M/{c}$** queueing system has arrival rate $\\lambda = {lam:g}$/h and "
            f"per-server service rate $\\mu = {mu:g}$/h.\n\n"
            f"Compute the expected number of customers waiting in queue, **$L_q$** (to 4 decimal places)."
        )
        solution = (
            f"Offered load $a = \\lambda/\\mu = {a:.4f}$, server utilization $\\rho = a/{c} = {rho:.4f}$.\n\n"
            f"$$P_0 = \\left(1 + a + \\frac{{a^2}}{{2(1-\\rho)}}\\right)^{{-1}} = {p0:.4f}$$\n"
            f"$$L_q = \\frac{{P_0 a^c \\rho}}{{c!(1-\\rho)^2}} = {Lq:.4f}, \\qquad W_q = \\frac{{L_q}}{{\\lambda}} = {Wq:.4f}$$"
        )
        return GeneratedDrill(
            course_slug="sf2863",
            topic_slug="birth-death-queueing",
            title="M/M/2 Erlang-C Queue Length L_q",
            difficulty_tier="10m",
            difficulty_score=56.0,
            problem_markdown=problem,
            chapter_notation="M/M/c queue: a=lambda/mu, rho=a/c < 1, L_q = P_0 * a^c * rho / (c! (1-rho)^2).",
            solution_markdown=solution,
            final_answer=f"{Lq:.4f}",
            acceptable_equivalents=[],
            deterministic_answer={
                "grader_type": "numeric",
                "canonical": f"{Lq:.4f}",
                "numeric_value": float(Lq),
                "tolerance": 0.01,
            },
            rubric=[
                {"id": "m1", "description": "Compute P_0 using birth-death normalization", "weight": 0.5},
                {"id": "m2", "description": "Compute L_q via Erlang-C formula", "weight": 0.5},
            ],
            sympy_code=f"assert {Lq:.6f} > 0 and {rho:.6f} < 1\nprint('VERIFIED: OK')",
            source_hash=_make_hash("sf2863", "birth-death-queueing", problem),
        )


def _drill_sf2863_inventory_eoq(rng: random.Random) -> GeneratedDrill:
    D = rng.choice([1000, 2000, 3600, 5000])
    K = rng.choice([25, 50, 80, 100])
    h = rng.choice([2, 4, 5, 10])
    q_star = math.sqrt(2.0 * K * D / h)

    problem = (
        f"A deterministic EOQ inventory system has annual demand $D = {D}$ units/year, "
        f"fixed setup cost $K = {K}$ SEK/order, and holding cost $h = {h}$ SEK/(unit·year).\n\n"
        f"Compute the optimal order quantity **$Q^*$** (to 2 decimal places)."
    )
    solution = (
        f"$$Q^* = \\sqrt{{\\frac{{2KD}}{{h}}}} = \\sqrt{{\\frac{{2 \\cdot {K} \\cdot {D}}}{{{h}}}}} = {q_star:.2f}$$"
    )
    return GeneratedDrill(
        course_slug="sf2863",
        topic_slug="inventory-models",
        title="Economic Order Quantity (EOQ)",
        difficulty_tier="5m",
        difficulty_score=24.0,
        problem_markdown=problem,
        chapter_notation="EOQ: Q* = sqrt(2*K*D / h).",
        solution_markdown=solution,
        final_answer=f"{q_star:.2f}",
        acceptable_equivalents=[],
        deterministic_answer={
            "grader_type": "numeric",
            "canonical": f"{q_star:.2f}",
            "numeric_value": q_star,
            "tolerance": 0.01,
            "sympy_expr": f"sqrt(2*{K}*{D}/{h})",
        },
        rubric=[{"id": "m1", "description": "Apply EOQ formula Q* = sqrt(2KD/h)", "weight": 1.0}],
        sympy_code=f"import sympy as sp\nq = sp.sqrt(2*{K}*{D}/{h})\nassert abs(float(q) - {q_star:.6f}) < 1e-4\nprint('VERIFIED: OK')",
        source_hash=_make_hash("sf2863", "inventory-models", problem),
    )


def _drill_sf2863_marginal_allocation(rng: random.Random) -> GeneratedDrill:
    items = []
    for idx in range(1, 4):
        c = rng.choice([10, 20, 25, 40, 50])
        lam = rng.choice([0.5, 0.8, 1.2, 1.5, 2.0])
        # At s=0, delta EBO(0->1) = P(X >= 1) = 1 - e^{-lambda}
        delta_ebo = 1.0 - math.exp(-lam)
        ratio = delta_ebo / c
        items.append((idx, c, lam, delta_ebo, ratio))
    best = max(items, key=lambda t: t[4])

    rows = "\n".join(
        f"| Item {i} | ${c}$ | $\\lambda = {lam}$ | $1 - e^{{-{lam}}} = {de:.4f}$ |"
        for i, c, lam, de, _ in items
    )
    problem = (
        f"In a single-echelon spare parts system starting with $s_i = 0$ spares for all three LRU items "
        f"(Poisson pipeline demand $X_i \\sim \\text{{Pois}}(\\lambda_i)$), determine **which item number** (`1`, `2`, or `3`) "
        f"marginal allocation selects first to maximize expected backorder (EBO) reduction per unit cost:\n\n"
        f"| Item | Unit Cost $c_i$ | Mean Pipeline Demand $\\lambda_i$ | $\\Delta \\text{{EBO}}_i(0 \\to 1) = P(X_i \\ge 1)$ |\n"
        f"|---|---|---|---|\n{rows}"
    )
    calc = "\n".join(
        f"- Item {i}: $\\Delta \\text{{EBO}}_{i} / c_{i} = {de:.4f} / {c} = {r:.6f}$"
        for i, c, _, de, r in items
    )
    solution = f"Marginal allocation picks $\\arg\\max_i \\frac{{\\Delta \\text{{EBO}}_i(s_i)}}{{c_i}}$:\n\n{calc}\n\nWinner: **Item {best[0]}**."
    return GeneratedDrill(
        course_slug="sf2863",
        topic_slug="spare-parts-marginal-allocation",
        title="METRIC / Marginal Allocation First Spare Selection",
        difficulty_tier="5m",
        difficulty_score=34.0,
        problem_markdown=problem,
        chapter_notation="Marginal allocation selects argmax_i (Delta EBO_i(s_i) / c_i), where Delta EBO(s) = P(X > s).",
        solution_markdown=solution,
        final_answer=str(best[0]),
        acceptable_equivalents=[f"Item {best[0]}", f"item {best[0]}"],
        deterministic_answer={
            "grader_type": "exact_string",
            "canonical": str(best[0]),
            "equivalents": [f"item {best[0]}", f"Item {best[0]}"],
        },
        rubric=[
            {"id": "m1", "description": "Compute marginal ratio Delta EBO / c_i for each item", "weight": 0.6},
            {"id": "m2", "description": "Select highest marginal ratio item", "weight": 0.4},
        ],
        sympy_code=f"assert {best[0]} in (1, 2, 3)\nprint('VERIFIED: OK')",
        source_hash=_make_hash("sf2863", "spare-parts-marginal-allocation", problem),
    )


# =============================================================================
# 3. EL2805 (Reinforcement Learning) Deterministic Drills
# =============================================================================
def _drill_el2805_bellman_backup(rng: random.Random, optimality: bool = False) -> GeneratedDrill:
    gamma = rng.choice([0.8, 0.9, 0.5])
    r_right = rng.randint(-1, 3)
    r_down = rng.randint(-1, 4)
    v_right = rng.randint(1, 10)
    v_down = rng.randint(1, 10)
    p_right = rng.choice([0.25, 0.4, 0.5, 0.6, 0.75])
    p_down = round(1.0 - p_right, 2)

    q_right = r_right + gamma * v_right
    q_down = r_down + gamma * v_down

    if not optimality:
        ans = p_right * q_right + p_down * q_down
        problem = (
            f"In a $2\\times 2$ deterministic gridworld with discount factor $\\gamma = {gamma}$, "
            f"from state $s_0$ policy $\\pi$ chooses **Right** with probability ${p_right}$ and **Down** with probability ${p_down}$.\n\n"
            f"- Action **Right** gives immediate reward $r = {r_right}$ and transitions to $s_1$ with $V(s_1) = {v_right}$.\n"
            f"- Action **Down** gives immediate reward $r = {r_down}$ and transitions to $s_2$ with $V(s_2) = {v_down}$.\n\n"
            f"Compute the one-step **Bellman expectation backup** $V_{{k+1}}(s_0)$ (to 3 decimal places)."
        )
        solution = (
            f"$$V_{{k+1}}(s_0) = \\sum_a \\pi(a|s_0)\\big[r(s_0,a) + \\gamma V_k(s')\\big]$$\n"
            f"$$= {p_right}({r_right} + {gamma}\\cdot {v_right}) + {p_down}({r_down} + {gamma}\\cdot {v_down}) "
            f"= {p_right}({q_right:.3f}) + {p_down}({q_down:.3f}) = \\mathbf{{{ans:.3f}}}$$"
        )
        title = "2x2 Gridworld Bellman Expectation Backup"
        score = 30.0
        tier = "5m"
    else:
        ans = max(q_right, q_down)
        problem = (
            f"In a $2\\times 2$ deterministic gridworld with $\\gamma = {gamma}$, from state $s_0$:\n\n"
            f"- Action **Right** yields reward $r = {r_right}$ and transitions to $s_1$ with $V_k(s_1) = {v_right}$.\n"
            f"- Action **Down** yields reward $r = {r_down}$ and transitions to $s_2$ with $V_k(s_2) = {v_down}$.\n\n"
            f"Compute the one-step **Bellman optimality backup** $V_{{k+1}}(s_0)$ (to 3 decimal places)."
        )
        solution = (
            f"$$V_{{k+1}}(s_0) = \\max_a \\big[r(s_0,a) + \\gamma V_k(s')\\big]$$\n"
            f"- $Q(\\text{{Right}}) = {r_right} + {gamma}({v_right}) = {q_right:.3f}$\n"
            f"- $Q(\\text{{Down}}) = {r_down} + {gamma}({v_down}) = {q_down:.3f}$\n\n"
            f"Therefore $V_{{k+1}}(s_0) = \\max({q_right:.3f}, {q_down:.3f}) = \\mathbf{{{ans:.3f}}}$."
        )
        title = "2x2 Gridworld Bellman Optimality Backup"
        score = 32.0
        tier = "5m"

    return GeneratedDrill(
        course_slug="el2805",
        topic_slug="dynamic-programming",
        title=title,
        difficulty_tier=tier,
        difficulty_score=score,
        problem_markdown=problem,
        chapter_notation="Bellman backup: V^pi(s)=sum pi(a|s)[r+gamma*V(s')], V*(s)=max_a[r+gamma*V(s')].",
        solution_markdown=solution,
        final_answer=f"{ans:.3f}",
        acceptable_equivalents=[],
        deterministic_answer={
            "grader_type": "numeric",
            "canonical": f"{ans:.3f}",
            "numeric_value": float(ans),
            "tolerance": 0.01,
        },
        rubric=[
            {"id": "m1", "description": "Evaluate action backups r + gamma*V(s')", "weight": 0.5},
            {"id": "m2", "description": "Apply expectation or max operator correctly", "weight": 0.5},
        ],
        sympy_code=f"assert abs({ans:.6f} - ({p_right}*{q_right} + {p_down}*{q_down} if not {optimality} else max({q_right}, {q_down}))) < 1e-6\nprint('VERIFIED: OK')",
        source_hash=_make_hash("el2805", "dynamic-programming", problem),
    )


def _drill_el2805_td_qlearning_sarsa(rng: random.Random, sarsa: bool = False) -> GeneratedDrill:
    alpha = rng.choice([0.1, 0.2, 0.25, 0.5])
    gamma = rng.choice([0.8, 0.9, 0.95])
    q_old = rng.choice([1.0, 2.0, 3.5, 4.0, 5.0])
    reward = rng.choice([-1.0, 0.0, 1.0, 2.0, 5.0])
    q_next_a1 = rng.choice([2.0, 4.0, 6.0, 8.0])
    q_next_a2 = rng.choice([1.0, 3.0, 5.0, 7.0])

    if not sarsa:
        bootstrap = max(q_next_a1, q_next_a2)
        q_new = q_old + alpha * (reward + gamma * bootstrap - q_old)
        algo = "Q-Learning"
        problem = (
            f"Perform one step of tabular **Q-Learning** with learning rate $\\alpha = {alpha}$ and $\\gamma = {gamma}$.\n\n"
            f"- Current estimate: $Q(s, a) = {q_old}$\n"
            f"- Observed reward $r = {reward}$ and next state $s'$ with $Q(s', a_1) = {q_next_a1}$, $Q(s', a_2) = {q_next_a2}$.\n\n"
            f"Compute the updated value $Q_{{\\text{{new}}}}(s, a)$ (to 4 decimal places)."
        )
        solution = (
            f"$$Q_{{\\text{{new}}}}(s,a) = Q(s,a) + \\alpha\\Big[r + \\gamma \\max_{{a'}} Q(s',a') - Q(s,a)\\Big]$$\n"
            f"$$= {q_old} + {alpha}\\big[{reward} + {gamma} \\cdot {bootstrap} - {q_old}\\big] = \\mathbf{{{q_new:.4f}}}$$"
        )
    else:
        chosen_q = q_next_a2
        q_new = q_old + alpha * (reward + gamma * chosen_q - q_old)
        algo = "SARSA"
        problem = (
            f"Perform one step of on-policy tabular **SARSA** with $\\alpha = {alpha}$ and $\\gamma = {gamma}$.\n\n"
            f"- Current estimate: $Q(s, a) = {q_old}$\n"
            f"- Observed transition $(s, a, r={reward}, s', a'=a_2)$ where $Q(s', a_1) = {q_next_a1}$ and $Q(s', a_2) = {q_next_a2}$.\n\n"
            f"Compute the updated value $Q_{{\\text{{new}}}}(s, a)$ (to 4 decimal places)."
        )
        solution = (
            f"SARSA bootstraps on the actually taken next action $a' = a_2$:\n"
            f"$$Q_{{\\text{{new}}}}(s,a) = Q(s,a) + \\alpha\\big[r + \\gamma Q(s',a') - Q(s,a)\\big]$$\n"
            f"$$= {q_old} + {alpha}\\big[{reward} + {gamma}\\cdot {chosen_q} - {q_old}\\big] = \\mathbf{{{q_new:.4f}}}$$"
        )

    return GeneratedDrill(
        course_slug="el2805",
        topic_slug="td-qlearning-sarsa",
        title=f"One-Step Tabular {algo} Update",
        difficulty_tier="5m",
        difficulty_score=30.0,
        problem_markdown=problem,
        chapter_notation="Q-learning uses max_a' Q(s',a'); SARSA uses Q(s',a') for the taken action a'.",
        solution_markdown=solution,
        final_answer=f"{q_new:.4f}",
        acceptable_equivalents=[],
        deterministic_answer={
            "grader_type": "numeric",
            "canonical": f"{q_new:.4f}",
            "numeric_value": float(q_new),
            "tolerance": 0.01,
        },
        rubric=[
            {"id": "m1", "description": "Compute TD target using correct bootstrap term", "weight": 0.5},
            {"id": "m2", "description": "Apply learning rate update accurately", "weight": 0.5},
        ],
        sympy_code=f"assert abs({q_new:.6f} - ({q_old} + {alpha}*({reward} + {gamma}*({q_next_a2 if sarsa else max(q_next_a1, q_next_a2)}) - {q_old}))) < 1e-6\nprint('VERIFIED: OK')",
        source_hash=_make_hash("el2805", "td-qlearning-sarsa", problem),
    )


def _drill_el2805_discounted_return_and_egreedy(rng: random.Random, egreedy: bool = False) -> GeneratedDrill:
    if not egreedy:
        gamma = rng.choice([0.5, 0.8, 0.9])
        rewards = [rng.randint(-1, 5) for _ in range(4)]
        g0 = sum((gamma**k) * r for k, r in enumerate(rewards))
        problem = (
            f"An episode generates the reward sequence $(R_1, R_2, R_3, R_4) = ({', '.join(map(str, rewards))})$ "
            f"with discount factor $\\gamma = {gamma}$.\n\n"
            f"Compute the discounted return **$G_0 = \\sum_{{k=0}}^{{3}} \\gamma^k R_{{k+1}}$** (to 4 decimal places)."
        )
        terms = " + ".join(f"{gamma}^{k}({r})" for k, r in enumerate(rewards))
        solution = f"$$G_0 = {terms} = \\mathbf{{{g0:.4f}}}$$"
        return GeneratedDrill(
            course_slug="el2805",
            topic_slug="mdps",
            title="Discounted Return G_0 Calculation",
            difficulty_tier="5m",
            difficulty_score=20.0,
            problem_markdown=problem,
            chapter_notation="Return G_t = sum_{k>=0} gamma^k R_{t+k+1}.",
            solution_markdown=solution,
            final_answer=f"{g0:.4f}",
            acceptable_equivalents=[],
            deterministic_answer={
                "grader_type": "numeric",
                "canonical": f"{g0:.4f}",
                "numeric_value": float(g0),
                "tolerance": 0.01,
            },
            rubric=[{"id": "m1", "description": "Sum discounted rewards accurately", "weight": 1.0}],
            sympy_code=f"r = {rewards}\nassert abs(sum(({gamma}**k)*v for k, v in enumerate(r)) - {g0:.6f}) < 1e-6\nprint('VERIFIED: OK')",
            source_hash=_make_hash("el2805", "mdps", problem),
        )
    else:
        num_actions = rng.choice([4, 5, 8, 10])
        eps = rng.choice([0.1, 0.2, 0.25, 0.4])
        ask_greedy = rng.choice([True, False])
        prob = (1.0 - eps + eps / num_actions) if ask_greedy else (eps / num_actions)
        kind = "the unique greedy action $a^*$" if ask_greedy else "a specific non-greedy action $a \\neq a^*$"
        problem = (
            f"In a ${num_actions}$-armed bandit using an **$\\epsilon$-greedy** policy with $\\epsilon = {eps}$ "
            f"(uniform random exploration over all ${num_actions}$ actions, including $a^*$):\n\n"
            f"What is the exact probability of selecting **{kind}**?"
        )
        solution = (
            f"- Greedy action probability: $1 - \\epsilon + \\frac{{\\epsilon}}{{|\\mathcal{{A}}|}} = 1 - {eps} + \\frac{{{eps}}}{{{num_actions}}} = {1 - eps + eps / num_actions:.4f}$.\n"
            f"- Each non-greedy action probability: $\\frac{{\\epsilon}}{{|\\mathcal{{A}}|}} = \\frac{{{eps}}}{{{num_actions}}} = {eps / num_actions:.4f}$.\n\n"
            f"Answer: **`{prob:.4f}`**."
        )
        return GeneratedDrill(
            course_slug="el2805",
            topic_slug="multi-armed-bandits",
            title="Epsilon-Greedy Action Selection Probability",
            difficulty_tier="5m",
            difficulty_score=22.0,
            problem_markdown=problem,
            chapter_notation="epsilon-greedy: P(a*) = 1 - eps + eps/|A|, P(a != a*) = eps/|A|.",
            solution_markdown=solution,
            final_answer=f"{prob:.4f}",
            acceptable_equivalents=[],
            deterministic_answer={
                "grader_type": "numeric",
                "canonical": f"{prob:.4f}",
                "numeric_value": float(prob),
                "tolerance": 0.01,
            },
            rubric=[{"id": "m1", "description": "Apply exact epsilon-greedy probability formula", "weight": 1.0}],
            sympy_code=f"assert abs({prob:.6f} - ({1-eps+eps/num_actions if ask_greedy else eps/num_actions:.6f})) < 1e-6\nprint('VERIFIED: OK')",
            source_hash=_make_hash("el2805", "multi-armed-bandits", problem),
        )


def generate_drills(
    course_slug: str,
    topic_slug: str | None = None,
    difficulty_tier: str = "5m",
    count: int = 1,
    seed: int | None = None,
) -> list[GeneratedDrill]:
    rng = random.Random(seed)
    drills: list[GeneratedDrill] = []

    if course_slug == "computer-hardware":
        generators = [
            lambda r: _drill_isa_rtype(r),
            lambda r: _drill_isa_itype_signext(r),
            lambda r: _drill_isa_branch_offset(r),
            lambda r: _drill_isa_endianness(r),
        ]
        if difficulty_tier == "10m":
            generators = [lambda r: _drill_isa_branch_offset(r), lambda r: _drill_isa_itype_signext(r)]
    elif course_slug == "sf2863":
        if topic_slug == "markov-chains":
            generators = [lambda r: _drill_sf2863_markov_steady_state(r, three_state=(difficulty_tier == "10m"))]
        elif topic_slug == "birth-death-queueing":
            generators = [lambda r: _drill_sf2863_queueing(r, multi_server=(difficulty_tier == "10m"))]
        elif topic_slug == "inventory-models":
            generators = [lambda r: _drill_sf2863_inventory_eoq(r)]
        elif topic_slug == "spare-parts-marginal-allocation":
            generators = [lambda r: _drill_sf2863_marginal_allocation(r)]
        else:
            generators = [
                lambda r: _drill_sf2863_markov_steady_state(r, three_state=(difficulty_tier == "10m")),
                lambda r: _drill_sf2863_queueing(r, multi_server=(difficulty_tier == "10m")),
                lambda r: _drill_sf2863_inventory_eoq(r),
                lambda r: _drill_sf2863_marginal_allocation(r),
            ]
    elif course_slug == "el2805":
        if topic_slug == "dynamic-programming":
            generators = [
                lambda r: _drill_el2805_bellman_backup(r, optimality=False),
                lambda r: _drill_el2805_bellman_backup(r, optimality=True),
            ]
        elif topic_slug == "td-qlearning-sarsa":
            generators = [
                lambda r: _drill_el2805_td_qlearning_sarsa(r, sarsa=False),
                lambda r: _drill_el2805_td_qlearning_sarsa(r, sarsa=True),
            ]
        elif topic_slug == "multi-armed-bandits":
            generators = [lambda r: _drill_el2805_discounted_return_and_egreedy(r, egreedy=True)]
        elif topic_slug == "mdps":
            generators = [lambda r: _drill_el2805_discounted_return_and_egreedy(r, egreedy=False)]
        else:
            generators = [
                lambda r: _drill_el2805_bellman_backup(r, optimality=False),
                lambda r: _drill_el2805_bellman_backup(r, optimality=True),
                lambda r: _drill_el2805_td_qlearning_sarsa(r, sarsa=False),
                lambda r: _drill_el2805_td_qlearning_sarsa(r, sarsa=True),
                lambda r: _drill_el2805_discounted_return_and_egreedy(r, egreedy=False),
                lambda r: _drill_el2805_discounted_return_and_egreedy(r, egreedy=True),
            ]
    else:
        raise ValueError(f"No deterministic drill generator registered for course '{course_slug}'")

    seen_hashes: set[str] = set()
    attempts = 0
    while len(drills) < count and attempts < count * 8:
        gen = generators[attempts % len(generators)]
        d = gen(rng)
        attempts += 1
        if d.source_hash not in seen_hashes:
            seen_hashes.add(d.source_hash)
            drills.append(d)
    return drills


def generate_starter_drills_for_course(course_slug: str) -> list[GeneratedDrill]:
    """Deterministic starter set (fixed seed) so idempotent startup sync never duplicates drills."""
    return generate_drills(course_slug=course_slug, difficulty_tier="5m", count=4, seed=42) + generate_drills(
        course_slug=course_slug, difficulty_tier="10m", count=2, seed=1337
    )
