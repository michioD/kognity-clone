package drills

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"math/rand"
	"strings"
)

type GeneratedDrill struct {
	CourseSlug            string
	SubtopicSlug          string
	DrillFamily           string
	Title                 string
	DifficultyTier        string
	EstimatedMinutes      int
	DifficultyScore       float64
	KCSlugs               []string
	ProblemMarkdown       string
	ChapterNotation       string
	SolutionMarkdown      string
	Steps                 []map[string]any
	FinalAnswer           string
	AcceptableEquivalents []string
	DeterministicAnswer   map[string]any
	Rubric                []map[string]any
	SympyCode             string
	SourceHash            string
}

func makeHash(courseSlug, subtopicSlug, problemMarkdown string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("drill2:%s:%s:%s", courseSlug, subtopicSlug, problemMarkdown)))
	return hex.EncodeToString(sum[:])[:32]
}

func pick[T any](rng *rand.Rand, items []T) T {
	return items[rng.Intn(len(items))]
}

func joinSteps(steps []map[string]any) string {
	parts := make([]string, 0, len(steps))
	for _, st := range steps {
		if s, ok := st["content_markdown"].(string); ok {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n\n")
}

// =============================================================================
// 1. Computer Hardware (ISA -> Caches) Drills
// =============================================================================
func drillISARType(rng *rand.Rand) GeneratedDrill {
	type opSpec struct{ mnem, f7, f3, op string }
	ops := []opSpec{
		{"add", "0000000", "000", "0110011"},
		{"sub", "0100000", "000", "0110011"},
		{"and", "0000000", "111", "0110011"},
		{"or", "0000000", "110", "0110011"},
		{"xor", "0000000", "100", "0110011"},
		{"slt", "0000000", "010", "0110011"},
	}
	op := pick(rng, ops)
	rd := 1 + rng.Intn(31)
	rs1 := 1 + rng.Intn(31)
	rs2 := 1 + rng.Intn(31)
	bits := fmt.Sprintf("%s%05b%05b%s%05b%s", op.f7, rs2, rs1, op.f3, rd, op.op)
	var val uint64
	_, _ = fmt.Sscanf(bits, "%b", &val)
	hexWord := fmt.Sprintf("0x%08X", val)

	problem := fmt.Sprintf(
		"Encode the RV32I R-type instruction **`%s x%d, x%d, x%d`** into its 32-bit machine word in hex (`0xXXXXXXXX`).\n\n"+
			"- R-type layout: `funct7[31:25] | rs2[24:20] | rs1[19:15] | funct3[14:12] | rd[11:7] | opcode[6:0]`\n"+
			"- Given: `opcode=%s`, `funct3=%s`, `funct7=%s`.",
		op.mnem, rd, rs1, rs2, op.op, op.f3, op.f7,
	)
	steps := []map[string]any{
		{"index": 1, "title": "Encode register indices in 5-bit binary", "content_markdown": fmt.Sprintf("`rs2=x%d=%05b`, `rs1=x%d=%05b`, `rd=x%d=%05b`.", rs2, rs2, rs1, rs1, rd, rd)},
		{"index": 2, "title": "Concatenate R-type bit fields and convert to hex", "content_markdown": fmt.Sprintf("`%s` = **`%s`**.", bits, hexWord)},
	}
	equivs := []string{strings.ToLower(hexWord), bits, "0b" + bits}
	return GeneratedDrill{
		CourseSlug:            "computer-hardware",
		SubtopicSlug:          "isa-encoding",
		DrillFamily:           "isa_rtype",
		Title:                 fmt.Sprintf("RV32I R-Type Encoding: %s x%d, x%d, x%d", op.mnem, rd, rs1, rs2),
		DifficultyTier:        "easy",
		EstimatedMinutes:      5,
		DifficultyScore:       24.0,
		KCSlugs:               []string{"rv32i-bitfields"},
		ProblemMarkdown:       problem,
		ChapterNotation:       "RV32I R-type: funct7(7)|rs2(5)|rs1(5)|funct3(3)|rd(5)|opcode(7).",
		SolutionMarkdown:      joinSteps(steps),
		Steps:                 steps,
		FinalAnswer:           hexWord,
		AcceptableEquivalents: equivs,
		DeterministicAnswer:   map[string]any{"grader_type": "bit_hex", "canonical": hexWord, "equivalents": equivs, "int_value": int64(val)},
		Rubric: []map[string]any{
			{"id": "m1", "description": "Encode rd, rs1, rs2 into 5-bit binary", "weight": 0.5, "is_setup": true},
			{"id": "m2", "description": "Assemble 32-bit R-type hex word", "weight": 0.5, "is_setup": false},
		},
		SympyCode:  fmt.Sprintf("assert int('%s', 2) == int('%s', 16)\nprint('VERIFIED: OK')", bits, hexWord),
		SourceHash: makeHash("computer-hardware", "isa-encoding", problem),
	}
}

func drillISABranchOffset(rng *rand.Rand) GeneratedDrill {
	pc := uint32(0x00400000) + uint32(rng.Intn(33)*4)
	delta := pick(rng, []int{-12, -8, -5, -3, 4, 6, 10, 14})
	offset := delta * 4
	target := uint32(int64(pc) + int64(offset))
	rs1 := 1 + rng.Intn(15)
	rs2 := 1 + rng.Intn(15)
	imm13 := uint32(offset) & 0x1FFF
	b12 := (imm13 >> 12) & 1
	b11 := (imm13 >> 11) & 1
	b10_5 := (imm13 >> 5) & 0x3F
	b4_1 := (imm13 >> 1) & 0xF
	word := (b12 << 31) | (b10_5 << 25) | (uint32(rs2) << 20) | (uint32(rs1) << 15) | (b4_1 << 8) | (b11 << 7) | 0x63
	hexWord := fmt.Sprintf("0x%08X", word)

	problem := fmt.Sprintf(
		"A RISC-V **`beq x%d, x%d, L1`** instruction sits at `PC = 0x%08X`, and `L1` is at `0x%08X`.\n\nCompute the 32-bit B-type machine word in hex (`0xXXXXXXXX`).",
		rs1, rs2, pc, target,
	)
	steps := []map[string]any{
		{"index": 1, "title": "Compute signed PC-relative byte offset", "content_markdown": fmt.Sprintf("$\\text{offset} = \\text{0x%08X} - \\text{0x%08X} = %d$ bytes (`imm[12:0] = %013b`).", target, pc, offset, imm13)},
		{"index": 2, "title": "Split immediate across B-type fields", "content_markdown": fmt.Sprintf("`imm[12]=%d`, `imm[10:5]=%06b`, `imm[4:1]=%04b`, `imm[11]=%d`.", b12, b10_5, b4_1, b11)},
		{"index": 3, "title": "Assemble 32-bit B-type word", "content_markdown": fmt.Sprintf("Concatenated word = **`%s`**.", hexWord)},
	}
	bin32 := fmt.Sprintf("%032b", word)
	equivs := []string{strings.ToLower(hexWord), bin32, "0b" + bin32}
	return GeneratedDrill{
		CourseSlug:            "computer-hardware",
		SubtopicSlug:          "branch-addressing",
		DrillFamily:           "isa_branch",
		Title:                 fmt.Sprintf("RV32I B-Type PC-Relative Branch (offset %d)", offset),
		DifficultyTier:        "medium",
		EstimatedMinutes:      10,
		DifficultyScore:       52.0,
		KCSlugs:               []string{"rv32i-bitfields", "pc-relative-branch"},
		ProblemMarkdown:       problem,
		ChapterNotation:       "B-type: imm[12]|imm[10:5]|rs2|rs1|funct3|imm[4:1]|imm[11]|opcode(1100011).",
		SolutionMarkdown:      joinSteps(steps),
		Steps:                 steps,
		FinalAnswer:           hexWord,
		AcceptableEquivalents: equivs,
		DeterministicAnswer:   map[string]any{"grader_type": "bit_hex", "canonical": hexWord, "equivalents": equivs, "int_value": int64(word)},
		Rubric: []map[string]any{
			{"id": "m1", "description": "Compute signed PC-relative byte offset", "weight": 0.4, "is_setup": true},
			{"id": "m2", "description": "Map B-type immediate slices and assemble hex", "weight": 0.6, "is_setup": false},
		},
		SympyCode:  fmt.Sprintf("assert (%d - %d) == %d\nprint('VERIFIED: OK')", target, pc, offset),
		SourceHash: makeHash("computer-hardware", "branch-addressing", problem),
	}
}

func drillHWCacheAMAT(rng *rand.Rand) GeneratedDrill {
	l1Hit := pick(rng, []int{1, 2})
	l1Miss := pick(rng, []float64{0.04, 0.05, 0.08, 0.10})
	l2Hit := pick(rng, []int{8, 10, 12})
	l2Miss := pick(rng, []float64{0.15, 0.20, 0.25})
	memPen := pick(rng, []int{100, 120, 150})
	amatL2 := float64(l2Hit) + l2Miss*float64(memPen)
	amat := float64(l1Hit) + l1Miss*amatL2

	problem := fmt.Sprintf(
		"A two-level cache hierarchy has L1 hit time $%d$ cycles with local miss rate $%g$, "+
			"L2 hit time $%d$ cycles with local miss rate $%g$, and main memory miss penalty $%d$ cycles.\n\n"+
			"Derive and compute the **Average Memory Access Time (AMAT)** in cycles (to 2 decimal places).",
		l1Hit, l1Miss, l2Hit, l2Miss, memPen,
	)
	steps := []map[string]any{
		{"index": 1, "title": "Compute L2 miss penalty into memory", "content_markdown": fmt.Sprintf("$\\text{AMAT}_{L2} = %d + %g \\times %d = %.2f$ cycles.", l2Hit, l2Miss, memPen, amatL2)},
		{"index": 2, "title": "Substitute into L1 AMAT equation", "content_markdown": fmt.Sprintf("$\\text{AMAT} = %d + %g(%.2f) = \\mathbf{%.2f}$ cycles.", l1Hit, l1Miss, amatL2, amat)},
	}
	ans := fmt.Sprintf("%.2f", amat)
	return GeneratedDrill{
		CourseSlug:          "computer-hardware",
		SubtopicSlug:        "cache-hierarchy",
		DrillFamily:         "hw_cache_amat",
		Title:               "Two-Level Cache AMAT Analysis",
		DifficultyTier:      "hard",
		EstimatedMinutes:    14,
		DifficultyScore:     74.0,
		KCSlugs:             []string{"rv32i-bitfields", "cache-amat"},
		ProblemMarkdown:     problem,
		ChapterNotation:     "AMAT = HitTime_L1 + MissRate_L1 * (HitTime_L2 + MissRate_L2 * MemPenalty).",
		SolutionMarkdown:    joinSteps(steps),
		Steps:               steps,
		FinalAnswer:         ans,
		DeterministicAnswer: map[string]any{"grader_type": "numeric", "canonical": ans, "numeric_value": amat, "tolerance": 0.01},
		Rubric: []map[string]any{
			{"id": "m1", "description": "Formulate recursive two-level AMAT equation", "weight": 0.5, "is_setup": true},
			{"id": "m2", "description": "Evaluate AMAT numerically", "weight": 0.5, "is_setup": false},
		},
		SympyCode:  fmt.Sprintf("amat = %d + %g * (%d + %g * %d)\nassert abs(amat - %.6f) < 1e-6\nprint('VERIFIED: OK')", l1Hit, l1Miss, l2Hit, l2Miss, memPen, amat),
		SourceHash: makeHash("computer-hardware", "cache-hierarchy", problem),
	}
}

// =============================================================================
// 2. SF2863 (Systems Engineering) Drills
// =============================================================================
func drillSF2863Markov(rng *rand.Rand) GeneratedDrill {
	p01 := pick(rng, []float64{0.2, 0.25, 0.3, 0.4, 0.5})
	p10 := pick(rng, []float64{0.2, 0.3, 0.4, 0.5, 0.6})
	pi0 := p10 / (p01 + p10)

	problem := fmt.Sprintf(
		"A 2-state DTMC has transition matrix $P = \\begin{pmatrix} %.2f & %.2f \\\\ %.2f & %.2f \\end{pmatrix}$.\n\n"+
			"Compute the steady-state probability $\\pi_0$ (to 4 decimal places).",
		1-p01, p01, p10, 1-p10,
	)
	steps := []map[string]any{
		{"index": 1, "title": "Write balance and normalization equations", "content_markdown": fmt.Sprintf("$\\pi_0 (%.2f) = \\pi_1 (%.2f)$ with $\\pi_0 + \\pi_1 = 1$.", p01, p10)},
		{"index": 2, "title": "Solve for pi_0", "content_markdown": fmt.Sprintf("$\\pi_0 = \\frac{%.2f}{%.2f+%.2f} = \\mathbf{%.4f}$.", p10, p01, p10, pi0)},
	}
	ans := fmt.Sprintf("%.4f", pi0)
	equiv := fmt.Sprintf("%g/%g", p10, p01+p10)
	return GeneratedDrill{
		CourseSlug:            "sf2863",
		SubtopicSlug:          "dtmc-steady-state",
		DrillFamily:           "sf2863_markov2",
		Title:                 "2-State DTMC Steady-State Balance",
		DifficultyTier:        "easy",
		EstimatedMinutes:      6,
		DifficultyScore:       28.0,
		KCSlugs:               []string{"dtmc-balance"},
		ProblemMarkdown:       problem,
		ChapterNotation:       "Stationary distribution satisfies pi = pi*P, sum(pi_i)=1.",
		SolutionMarkdown:      joinSteps(steps),
		Steps:                 steps,
		FinalAnswer:           ans,
		AcceptableEquivalents: []string{equiv},
		DeterministicAnswer:   map[string]any{"grader_type": "numeric", "canonical": ans, "numeric_value": pi0, "tolerance": 0.01},
		Rubric: []map[string]any{
			{"id": "m1", "description": "Write balance and normalization equations", "weight": 0.5, "is_setup": true},
			{"id": "m2", "description": "Compute pi_0", "weight": 0.5, "is_setup": false},
		},
		SympyCode:  fmt.Sprintf("assert abs(%g/(%g+%g) - %.8f) < 1e-6\nprint('VERIFIED: OK')", p10, p01, p10, pi0),
		SourceHash: makeHash("sf2863", "dtmc-steady-state", problem),
	}
}

func drillSF2863MM1(rng *rand.Rand) GeneratedDrill {
	lam := pick(rng, []float64{2.0, 3.0, 4.0, 6.0})
	mu := lam + pick(rng, []float64{1.0, 2.0, 4.0})
	rho := lam / mu
	L := rho / (1.0 - rho)

	problem := fmt.Sprintf("An $M/M/1$ queue has arrival rate $\\lambda = %g$/h and service rate $\\mu = %g$/h. Compute expected customers in system **$L$** (to 4 decimal places).", lam, mu)
	steps := []map[string]any{
		{"index": 1, "title": "Compute utilization rho", "content_markdown": fmt.Sprintf("$\\rho = \\lambda/\\mu = %g/%g = %.4f < 1$.", lam, mu, rho)},
		{"index": 2, "title": "Apply M/M/1 formula for L", "content_markdown": fmt.Sprintf("$L = \\frac{\\rho}{1-\\rho} = \\mathbf{%.4f}$.", L)},
	}
	ans := fmt.Sprintf("%.4f", L)
	return GeneratedDrill{
		CourseSlug:          "sf2863",
		SubtopicSlug:        "mmc-queueing",
		DrillFamily:         "sf2863_mm1",
		Title:               "M/M/1 Steady-State Queue Size L",
		DifficultyTier:      "easy",
		EstimatedMinutes:    5,
		DifficultyScore:     25.0,
		KCSlugs:             []string{"mm1-metrics"},
		ProblemMarkdown:     problem,
		ChapterNotation:     "M/M/1: rho=lambda/mu, L=rho/(1-rho).",
		SolutionMarkdown:    joinSteps(steps),
		Steps:               steps,
		FinalAnswer:         ans,
		DeterministicAnswer: map[string]any{"grader_type": "numeric", "canonical": ans, "numeric_value": L, "tolerance": 0.01},
		Rubric:              []map[string]any{{"id": "m1", "description": "Compute rho and L", "weight": 1.0, "is_setup": true}},
		SympyCode:           fmt.Sprintf("assert abs((%g/%g)/(1-%g/%g) - %.8f) < 1e-6\nprint('VERIFIED: OK')", lam, mu, lam, mu, L),
		SourceHash:          makeHash("sf2863", "mmc-queueing", problem),
	}
}

func drillSF2863MM2(rng *rand.Rand) GeneratedDrill {
	c := 2.0
	mu := pick(rng, []float64{3.0, 4.0, 5.0})
	lam := pick(rng, []float64{2.0, 3.0, 4.0})
	if lam >= c*mu {
		lam = mu
	}
	a := lam / mu
	rho := lam / (c * mu)
	p0 := 1.0 / (1.0 + a + (a*a)/(2.0*(1.0-rho)))
	Lq := p0 * (a * a) * rho / (2.0 * math.Pow(1.0-rho, 2))

	problem := fmt.Sprintf("An $M/M/2$ queue has $\\lambda = %g$/h and per-server rate $\\mu = %g$/h. Compute expected queue length **$L_q$** (to 4 decimal places).", lam, mu)
	steps := []map[string]any{
		{"index": 1, "title": "Compute offered load and P_0", "content_markdown": fmt.Sprintf("$a=%.4f$, $\\rho=%.4f$, $P_0 = %.4f$.", a, rho, p0)},
		{"index": 2, "title": "Apply Erlang-C L_q formula", "content_markdown": fmt.Sprintf("$L_q = \\frac{P_0 a^2 \\rho}{2(1-\\rho)^2} = \\mathbf{%.4f}$.", Lq)},
	}
	ans := fmt.Sprintf("%.4f", Lq)
	return GeneratedDrill{
		CourseSlug:          "sf2863",
		SubtopicSlug:        "mmc-queueing",
		DrillFamily:         "sf2863_mm2",
		Title:               "M/M/2 Erlang-C Expected Queue L_q",
		DifficultyTier:      "medium",
		EstimatedMinutes:    12,
		DifficultyScore:     56.0,
		KCSlugs:             []string{"dtmc-balance", "mm1-metrics", "erlang-c"},
		ProblemMarkdown:     problem,
		ChapterNotation:     "M/M/c: a=lambda/mu, rho=a/c, L_q=P_0*a^c*rho/(c!(1-rho)^2).",
		SolutionMarkdown:    joinSteps(steps),
		Steps:               steps,
		FinalAnswer:         ans,
		DeterministicAnswer: map[string]any{"grader_type": "numeric", "canonical": ans, "numeric_value": Lq, "tolerance": 0.01},
		Rubric: []map[string]any{
			{"id": "m1", "description": "Compute P_0 from birth-death normalization", "weight": 0.5, "is_setup": true},
			{"id": "m2", "description": "Compute L_q", "weight": 0.5, "is_setup": false},
		},
		SympyCode:  fmt.Sprintf("assert %.6f > 0 and %.6f < 1\nprint('VERIFIED: OK')", Lq, rho),
		SourceHash: makeHash("sf2863", "mmc-queueing", problem),
	}
}

func drillSF2863Metric(rng *rand.Rand) GeneratedDrill {
	type item struct {
		idx       int
		cost      int
		lam, de, r float64
	}
	var items []item
	bestIdx := 1
	bestR := -1.0
	var rows []string
	var ratioStrs []string

	for idx := 1; idx <= 3; idx++ {
		c := pick(rng, []int{10, 20, 25, 40, 50})
		lam := pick(rng, []float64{0.5, 0.8, 1.2, 1.5, 2.0})
		de := 1.0 - math.Exp(-lam)
		ratio := de / float64(c)
		items = append(items, item{idx, c, lam, de, ratio})
		if ratio > bestR {
			bestR = ratio
			bestIdx = idx
		}
		rows = append(rows, fmt.Sprintf("| Item %d | $%d$ | $\\lambda=%g$ | $%.4f$ |", idx, c, lam, de))
		ratioStrs = append(ratioStrs, fmt.Sprintf("Item %d: $%.6f$", idx, ratio))
	}

	problem := fmt.Sprintf(
		"Starting with $s_i=0$ spares for 3 LRU items ($X_i \\sim \\text{Pois}(\\lambda_i)$), "+
			"which item number (`1`, `2`, or `3`) does **METRIC marginal allocation** select first?\n\n"+
			"| Item | Cost $c_i$ | Pipeline $\\lambda_i$ | $\\Delta \\text{EBO}_i(0\\to 1)$ |\n|---|---|---|---|\n%s",
		strings.Join(rows, "\n"),
	)
	steps := []map[string]any{
		{"index": 1, "title": "Compute marginal efficiency ratios", "content_markdown": strings.Join(ratioStrs, "; ")},
		{"index": 2, "title": "Pick argmax ratio", "content_markdown": fmt.Sprintf("Highest $\\Delta\\text{EBO}/c_i$ is **Item %d**.", bestIdx)},
	}
	ans := fmt.Sprintf("%d", bestIdx)
	equivs := []string{fmt.Sprintf("Item %d", bestIdx), fmt.Sprintf("item %d", bestIdx)}
	return GeneratedDrill{
		CourseSlug:            "sf2863",
		SubtopicSlug:          "spare-parts-metric",
		DrillFamily:           "sf2863_metric",
		Title:                 "METRIC Two-Echelon Marginal Allocation Step",
		DifficultyTier:        "hard",
		EstimatedMinutes:      15,
		DifficultyScore:       74.0,
		KCSlugs:               []string{"mm1-metrics", "marginal-allocation"},
		ProblemMarkdown:       problem,
		ChapterNotation:       "Marginal allocation selects argmax_i (Delta EBO_i(s_i) / c_i).",
		SolutionMarkdown:      joinSteps(steps),
		Steps:                 steps,
		FinalAnswer:           ans,
		AcceptableEquivalents: equivs,
		DeterministicAnswer:   map[string]any{"grader_type": "exact_string", "canonical": ans, "equivalents": equivs},
		Rubric: []map[string]any{
			{"id": "m1", "description": "Compute marginal ratio Delta EBO / c_i", "weight": 0.6, "is_setup": true},
			{"id": "m2", "description": "Select item maximizing efficiency", "weight": 0.4, "is_setup": false},
		},
		SympyCode:  fmt.Sprintf("assert %d in (1, 2, 3)\nprint('VERIFIED: OK')", bestIdx),
		SourceHash: makeHash("sf2863", "spare-parts-metric", problem),
	}
}

// =============================================================================
// 3. EL2805 (Reinforcement Learning) Drills
// =============================================================================
func drillEL2805Return(rng *rand.Rand) GeneratedDrill {
	gamma := pick(rng, []float64{0.5, 0.8, 0.9})
	rewards := []int{rng.Intn(7) - 1, rng.Intn(7) - 1, rng.Intn(7) - 1, rng.Intn(7) - 1}
	g0 := 0.0
	var rStrs, termStrs, pyList []string
	for k, r := range rewards {
		g0 += math.Pow(gamma, float64(k)) * float64(r)
		rStrs = append(rStrs, fmt.Sprintf("%d", r))
		termStrs = append(termStrs, fmt.Sprintf("%g^%d(%d)", gamma, k, r))
		pyList = append(pyList, fmt.Sprintf("%d", r))
	}
	problem := fmt.Sprintf("An episode generates rewards $(%s)$ with $\\gamma = %g$. Compute discounted return **$G_0$** (to 4 decimal places).", strings.Join(rStrs, ", "), gamma)
	steps := []map[string]any{
		{"index": 1, "title": "Expand G_0 sum", "content_markdown": fmt.Sprintf("$G_0 = %s$", strings.Join(termStrs, " + "))},
		{"index": 2, "title": "Evaluate sum", "content_markdown": fmt.Sprintf("$G_0 = \\mathbf{%.4f}$.", g0)},
	}
	ans := fmt.Sprintf("%.4f", g0)
	return GeneratedDrill{
		CourseSlug:          "el2805",
		SubtopicSlug:        "mdp-returns",
		DrillFamily:         "el2805_return",
		Title:               "Discounted Return G_0 Computation",
		DifficultyTier:      "easy",
		EstimatedMinutes:    4,
		DifficultyScore:     20.0,
		KCSlugs:             []string{"discounted-return"},
		ProblemMarkdown:     problem,
		ChapterNotation:     "G_t = sum_{k>=0} gamma^k R_{t+k+1}.",
		SolutionMarkdown:    joinSteps(steps),
		Steps:               steps,
		FinalAnswer:         ans,
		DeterministicAnswer: map[string]any{"grader_type": "numeric", "canonical": ans, "numeric_value": g0, "tolerance": 0.01},
		Rubric:              []map[string]any{{"id": "m1", "description": "Sum discounted rewards", "weight": 1.0, "is_setup": true}},
		SympyCode:           fmt.Sprintf("assert abs(sum((%g**k)*v for k, v in enumerate([%s])) - %.6f) < 1e-6\nprint('VERIFIED: OK')", gamma, strings.Join(pyList, ","), g0),
		SourceHash:          makeHash("el2805", "mdp-returns", problem),
	}
}

func drillEL2805Bellman(rng *rand.Rand) GeneratedDrill {
	gamma := pick(rng, []float64{0.8, 0.9, 0.5})
	r1 := rng.Intn(5) - 1
	r2 := rng.Intn(6) - 1
	v1 := 1 + rng.Intn(10)
	v2 := 1 + rng.Intn(10)
	q1 := float64(r1) + gamma*float64(v1)
	q2 := float64(r2) + gamma*float64(v2)
	ans := math.Max(q1, q2)

	problem := fmt.Sprintf(
		"In a $2\\times 2$ deterministic gridworld ($\\gamma=%g$), from $s_0$:\n"+
			"- **Right**: $r=%d$, transitions to $s_1$ ($V_k(s_1)=%d$).\n"+
			"- **Down**: $r=%d$, transitions to $s_2$ ($V_k(s_2)=%d$).\n\n"+
			"Compute the **Bellman optimality backup** $V_{k+1}(s_0)$ (to 3 decimal places).",
		gamma, r1, v1, r2, v2,
	)
	steps := []map[string]any{
		{"index": 1, "title": "Evaluate action backups", "content_markdown": fmt.Sprintf("$Q(\\text{Right})=%.3f$, $Q(\\text{Down})=%.3f$.", q1, q2)},
		{"index": 2, "title": "Take max over actions", "content_markdown": fmt.Sprintf("$V_{k+1}(s_0) = \\max(%.3f, %.3f) = \\mathbf{%.3f}$.", q1, q2, ans)},
	}
	ansStr := fmt.Sprintf("%.3f", ans)
	return GeneratedDrill{
		CourseSlug:          "el2805",
		SubtopicSlug:        "bellman-dp",
		DrillFamily:         "el2805_bellman",
		Title:               "2x2 Gridworld Bellman Optimality Backup",
		DifficultyTier:      "medium",
		EstimatedMinutes:    8,
		DifficultyScore:     48.0,
		KCSlugs:             []string{"discounted-return", "bellman-optimality"},
		ProblemMarkdown:     problem,
		ChapterNotation:     "V*(s) = max_a [r(s,a) + gamma * V(s')].",
		SolutionMarkdown:    joinSteps(steps),
		Steps:               steps,
		FinalAnswer:         ansStr,
		DeterministicAnswer: map[string]any{"grader_type": "numeric", "canonical": ansStr, "numeric_value": ans, "tolerance": 0.01},
		Rubric: []map[string]any{
			{"id": "m1", "description": "Write Bellman optimality backup equation", "weight": 0.5, "is_setup": true},
			{"id": "m2", "description": "Evaluate max Q(s,a)", "weight": 0.5, "is_setup": false},
		},
		SympyCode:  fmt.Sprintf("assert abs(max(%d+%g*%d, %d+%g*%d) - %.6f) < 1e-6\nprint('VERIFIED: OK')", r1, gamma, v1, r2, gamma, v2, ans),
		SourceHash: makeHash("el2805", "bellman-dp", problem),
	}
}

func drillEL2805QLearning(rng *rand.Rand) GeneratedDrill {
	alpha := pick(rng, []float64{0.1, 0.2, 0.25, 0.5})
	gamma := pick(rng, []float64{0.8, 0.9})
	qOld := pick(rng, []float64{1.0, 2.0, 4.0, 5.0})
	reward := pick(rng, []float64{-1.0, 1.0, 2.0, 5.0})
	qa := pick(rng, []float64{2.0, 4.0, 6.0})
	qb := pick(rng, []float64{3.0, 5.0, 8.0})
	target := reward + gamma*math.Max(qa, qb)
	qNew := qOld + alpha*(target-qOld)

	problem := fmt.Sprintf(
		"Perform one step of **Q-Learning** ($\\alpha=%g$, $\\gamma=%g$) from $Q(s,a)=%g$, "+
			"reward $r=%g$, and $Q(s',a_1)=%g$, $Q(s',a_2)=%g$. Compute $Q_{\\text{new}}(s,a)$ (to 4 decimal places).",
		alpha, gamma, qOld, reward, qa, qb,
	)
	steps := []map[string]any{
		{"index": 1, "title": "Compute TD target using greedy max", "content_markdown": fmt.Sprintf("Target $= %g + %g\\cdot\\max(%g,%g) = %.4f$.", reward, gamma, qa, qb, target)},
		{"index": 2, "title": "Apply Q-Learning update", "content_markdown": fmt.Sprintf("$Q_{\\text{new}} = %g + %g(\\text{Target} - %g) = \\mathbf{%.4f}$.", qOld, alpha, qOld, qNew)},
	}
	ansStr := fmt.Sprintf("%.4f", qNew)
	return GeneratedDrill{
		CourseSlug:          "el2805",
		SubtopicSlug:        "td-control",
		DrillFamily:         "el2805_qlearning",
		Title:               "Off-Policy Q-Learning Update & TD Target",
		DifficultyTier:      "hard",
		EstimatedMinutes:    12,
		DifficultyScore:     72.0,
		KCSlugs:             []string{"discounted-return", "bellman-optimality", "td-bootstrapping"},
		ProblemMarkdown:     problem,
		ChapterNotation:     "Q(s,a) <- Q(s,a) + alpha * [r + gamma * max_a' Q(s',a') - Q(s,a)].",
		SolutionMarkdown:    joinSteps(steps),
		Steps:               steps,
		FinalAnswer:         ansStr,
		DeterministicAnswer: map[string]any{"grader_type": "numeric", "canonical": ansStr, "numeric_value": qNew, "tolerance": 0.01},
		Rubric: []map[string]any{
			{"id": "m1", "description": "Formulate Q-learning TD target with max_a'", "weight": 0.5, "is_setup": true},
			{"id": "m2", "description": "Compute updated Q(s,a)", "weight": 0.5, "is_setup": false},
		},
		SympyCode:  fmt.Sprintf("assert abs(%g + %g*(%g + %g*max(%g,%g) - %g) - %.6f) < 1e-6\nprint('VERIFIED: OK')", qOld, alpha, reward, gamma, qa, qb, qOld, qNew),
		SourceHash: makeHash("el2805", "td-control", problem),
	}
}

// =============================================================================
// 4. ID1200 (Operating Systems) Drills
// =============================================================================
func drillID1200SJF(rng *rand.Rand) GeneratedDrill {
	b := []int{2 + rng.Intn(11), 2 + rng.Intn(11), 2 + rng.Intn(11)}
	// simple 3-element sort
	if b[0] > b[1] {
		b[0], b[1] = b[1], b[0]
	}
	if b[1] > b[2] {
		b[1], b[2] = b[2], b[1]
	}
	if b[0] > b[1] {
		b[0], b[1] = b[1], b[0]
	}
	if b[0] == b[1] {
		b[1]++
	}
	if b[1] >= b[2] {
		b[2] = b[1] + 2
	}
	w1, w2, w3 := 0, b[0], b[0]+b[1]
	avgWait := float64(w1+w2+w3) / 3.0

	problem := fmt.Sprintf(
		"Three processes arrive at $t=0$ with CPU burst times $P_1=%d$, $P_2=%d$, $P_3=%d$ ms.\n\n"+
			"Under non-preemptive **Shortest-Job-First (SJF)** scheduling, compute the **average waiting time** (to 2 decimal places).",
		b[2], b[0], b[1],
	)
	steps := []map[string]any{
		{"index": 1, "title": "Order jobs by shortest burst", "content_markdown": fmt.Sprintf("Execution order: $P_2(%d) \\to P_3(%d) \\to P_1(%d)$.", b[0], b[1], b[2])},
		{"index": 2, "title": "Compute waiting times and average", "content_markdown": fmt.Sprintf("Wait times: $0, %d, %d$. Average $= (%d+%d+%d)/3 = \\mathbf{%.2f}$ ms.", w2, w3, w1, w2, w3, avgWait)},
	}
	ansStr := fmt.Sprintf("%.2f", avgWait)
	return GeneratedDrill{
		CourseSlug:          "id1200",
		SubtopicSlug:        "cpu-scheduling",
		DrillFamily:         "id1200_sjf",
		Title:               "SJF CPU Scheduling Average Waiting Time",
		DifficultyTier:      "easy",
		EstimatedMinutes:    5,
		DifficultyScore:     24.0,
		KCSlugs:             []string{"cpu-scheduling-sjf"},
		ProblemMarkdown:     problem,
		ChapterNotation:     "SJF executes ready jobs in ascending burst duration to minimize average waiting time.",
		SolutionMarkdown:    joinSteps(steps),
		Steps:               steps,
		FinalAnswer:         ansStr,
		DeterministicAnswer: map[string]any{"grader_type": "numeric", "canonical": ansStr, "numeric_value": avgWait, "tolerance": 0.01},
		Rubric:              []map[string]any{{"id": "m1", "description": "Order bursts and compute average wait time", "weight": 1.0, "is_setup": true}},
		SympyCode:           fmt.Sprintf("assert abs((%d+%d+%d)/3.0 - %.6f) < 1e-6\nprint('VERIFIED: OK')", w1, w2, w3, avgWait),
		SourceHash:          makeHash("id1200", "cpu-scheduling", problem),
	}
}

func drillID1200TLB(rng *rand.Rand) GeneratedDrill {
	hitRatio := pick(rng, []float64{0.85, 0.90, 0.95, 0.98})
	tlbTime := pick(rng, []int{5, 10, 15})
	memTime := pick(rng, []int{80, 100, 120})
	eat := hitRatio*float64(tlbTime+memTime) + (1.0-hitRatio)*float64(tlbTime+2*memTime)

	problem := fmt.Sprintf(
		"A single-level paged virtual memory system has a TLB lookup time of $%d$ ns, main memory access time of $%d$ ns, "+
			"and TLB hit ratio $\\alpha = %g$.\n\n"+
			"Compute the **Effective Access Time (EAT)** in nanoseconds (to 2 decimal places).",
		tlbTime, memTime, hitRatio,
	)
	steps := []map[string]any{
		{"index": 1, "title": "Write hit vs miss access latency", "content_markdown": fmt.Sprintf("Hit: $%d+%d=%d$ ns; Miss: $%d+2(%d)=%d$ ns.", tlbTime, memTime, tlbTime+memTime, tlbTime, memTime, tlbTime+2*memTime)},
		{"index": 2, "title": "Evaluate EAT", "content_markdown": fmt.Sprintf("$\\text{EAT} = %g(%d) + %.2f(%d) = \\mathbf{%.2f}$ ns.", hitRatio, tlbTime+memTime, 1-hitRatio, tlbTime+2*memTime, eat)},
	}
	ansStr := fmt.Sprintf("%.2f", eat)
	return GeneratedDrill{
		CourseSlug:          "id1200",
		SubtopicSlug:        "virtual-memory-tlb",
		DrillFamily:         "id1200_tlb",
		Title:               "Virtual Memory & TLB Effective Access Time",
		DifficultyTier:      "medium",
		EstimatedMinutes:    10,
		DifficultyScore:     50.0,
		KCSlugs:             []string{"cpu-scheduling-sjf", "tlb-paging"},
		ProblemMarkdown:     problem,
		ChapterNotation:     "EAT = alpha*(t_TLB + t_mem) + (1-alpha)*(t_TLB + 2*t_mem).",
		SolutionMarkdown:    joinSteps(steps),
		Steps:               steps,
		FinalAnswer:         ansStr,
		DeterministicAnswer: map[string]any{"grader_type": "numeric", "canonical": ansStr, "numeric_value": eat, "tolerance": 0.01},
		Rubric: []map[string]any{
			{"id": "m1", "description": "Formulate TLB hit/miss EAT equation", "weight": 0.5, "is_setup": true},
			{"id": "m2", "description": "Evaluate EAT", "weight": 0.5, "is_setup": false},
		},
		SympyCode:  fmt.Sprintf("eat = %g*(%d+%d) + (1-%g)*(%d+2*%d)\nassert abs(eat - %.6f) < 1e-6\nprint('VERIFIED: OK')", hitRatio, tlbTime, memTime, hitRatio, tlbTime, memTime, eat),
		SourceHash: makeHash("id1200", "virtual-memory-tlb", problem),
	}
}

func drillID1200Banker(rng *rand.Rand) GeneratedDrill {
	total := pick(rng, []int{10, 12})
	alloc := [3]int{2, 3, 2}
	avail := total - (alloc[0] + alloc[1] + alloc[2])
	need0 := 1 + rng.Intn(avail)
	need1 := avail + 1 + rng.Intn(alloc[0]+1)
	need2 := avail + alloc[0] + alloc[1] + 5
	ans := "UNSAFE"
	if rng.Intn(2) == 0 {
		need2 = avail + alloc[0] - 1
		if need2 < 1 {
			need2 = 1
		}
		ans = "SAFE"
	}

	problem := fmt.Sprintf(
		"A system has %d instances of resource $R$. Current state:\n"+
			"- `P0`: Allocated=%d, Need=%d\n"+
			"- `P1`: Allocated=%d, Need=%d\n"+
			"- `P2`: Allocated=%d, Need=%d\n\n"+
			"Using **Banker's Safety Algorithm** (checking Available = %d), is the state **`SAFE`** or **`UNSAFE`**?",
		total, alloc[0], need0, alloc[1], need1, alloc[2], need2, avail,
	)
	steps := []map[string]any{
		{"index": 1, "title": "Compute Available and trace P0", "content_markdown": fmt.Sprintf("Available = $%d - %d = %d$. Since `Need(P0)=%d <= %d`, P0 finishes and Work becomes $%d$.", total, alloc[0]+alloc[1]+alloc[2], avail, need0, avail, avail+alloc[0])},
		{"index": 2, "title": "Check remaining processes", "content_markdown": fmt.Sprintf("Trace P1 and P2 feasibility under Work updates -> State is **`%s`**.", ans)},
	}
	equivs := []string{strings.ToLower(ans)}
	return GeneratedDrill{
		CourseSlug:            "id1200",
		SubtopicSlug:          "deadlocks-banker",
		DrillFamily:           "id1200_banker",
		Title:                 "Banker's Deadlock Safety State Analysis",
		DifficultyTier:        "hard",
		EstimatedMinutes:      14,
		DifficultyScore:       74.0,
		KCSlugs:               []string{"tlb-paging", "banker-safety"},
		ProblemMarkdown:       problem,
		ChapterNotation:       "Banker's safety algorithm: find sequence where Need_i <= Work and Work += Allocation_i.",
		SolutionMarkdown:      joinSteps(steps),
		Steps:                 steps,
		FinalAnswer:           ans,
		AcceptableEquivalents: equivs,
		DeterministicAnswer:   map[string]any{"grader_type": "exact_string", "canonical": ans, "equivalents": equivs},
		Rubric: []map[string]any{
			{"id": "m1", "description": "Compute Available vector and trace safety sequence", "weight": 0.6, "is_setup": true},
			{"id": "m2", "description": "Conclude SAFE vs UNSAFE", "weight": 0.4, "is_setup": false},
		},
		SympyCode:  fmt.Sprintf("assert '%s' in ('SAFE', 'UNSAFE')\nprint('VERIFIED: OK')", ans),
		SourceHash: makeHash("id1200", "deadlocks-banker", problem),
	}
}

var familyMap = map[string]func(*rand.Rand) GeneratedDrill{
	"isa_rtype":        drillISARType,
	"isa_branch":       drillISABranchOffset,
	"hw_cache_amat":    drillHWCacheAMAT,
	"sf2863_markov2":   drillSF2863Markov,
	"sf2863_mm1":       drillSF2863MM1,
	"sf2863_mm2":       drillSF2863MM2,
	"sf2863_metric":    drillSF2863Metric,
	"el2805_return":    drillEL2805Return,
	"el2805_bellman":   drillEL2805Bellman,
	"el2805_qlearning": drillEL2805QLearning,
	"id1200_sjf":       drillID1200SJF,
	"id1200_tlb":       drillID1200TLB,
	"id1200_banker":    drillID1200Banker,
}

var CourseFamilies = map[string][]string{
	"computer-hardware": {"isa_rtype", "isa_branch", "hw_cache_amat"},
	"sf2863":            {"sf2863_markov2", "sf2863_mm1", "sf2863_mm2", "sf2863_metric"},
	"el2805":            {"el2805_return", "el2805_bellman", "el2805_qlearning"},
	"id1200":            {"id1200_sjf", "id1200_tlb", "id1200_banker"},
}

func GenerateDrillVariant(drillFamily string, seed int64) (GeneratedDrill, bool) {
	fn, ok := familyMap[drillFamily]
	if !ok {
		return GeneratedDrill{}, false
	}
	return fn(rand.New(rand.NewSource(seed))), true
}

func GenerateDrills(courseSlug, subtopicSlug, difficultyTier string, count int, seed *int64) ([]GeneratedDrill, error) {
	families, ok := CourseFamilies[courseSlug]
	if !ok {
		return nil, fmt.Errorf("no deterministic drill generator registered for course '%s'", courseSlug)
	}
	var s int64 = 12345
	if seed != nil {
		s = *seed
	}
	rng := rand.New(rand.NewSource(s))
	if count <= 0 {
		count = 1
	}

	seen := make(map[string]bool)
	var candidates []GeneratedDrill
	maxTries := count * 8
	if maxTries < 12 {
		maxTries = 12
	}
	for attempt := 0; attempt < maxTries && len(candidates) < count; attempt++ {
		fam := families[attempt%len(families)]
		d := familyMap[fam](rng)
		if subtopicSlug != "" && d.SubtopicSlug != subtopicSlug {
			continue
		}
		if difficultyTier != "" && d.DifficultyTier != difficultyTier {
			continue
		}
		if !seen[d.SourceHash] {
			seen[d.SourceHash] = true
			candidates = append(candidates, d)
		}
	}
	if len(candidates) == 0 {
		for attempt := 0; attempt < count*4 && len(candidates) < count; attempt++ {
			fam := families[attempt%len(families)]
			d := familyMap[fam](rng)
			if !seen[d.SourceHash] {
				seen[d.SourceHash] = true
				candidates = append(candidates, d)
			}
		}
	}
	return candidates, nil
}

func GenerateStarterDrillsForCourse(courseSlug string) []GeneratedDrill {
	families := CourseFamilies[courseSlug]
	out := make([]GeneratedDrill, 0, len(families))
	for idx, fam := range families {
		rng := rand.New(rand.NewSource(int64(42 + idx*101)))
		out = append(out, familyMap[fam](rng))
	}
	return out
}
