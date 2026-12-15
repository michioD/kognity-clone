package grading

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"kognity-backend/internal/config"
	"kognity-backend/internal/llm"
	"kognity-backend/internal/workers"
)

var ErrReferenceNotReady = errors.New("Agent 1 strictly blocked: ReferenceSolution is not READY")

type DeterministicGradeOutcome struct {
	Resolved         bool
	IsCorrect        bool
	Score            float64
	Verdict          string
	FeedbackMarkdown string
	Method           string
}

var spaceRe = regexp.MustCompile(`\s+`)
var stripBitJunkRe = regexp.MustCompile("[" + `\s_` + "`" + `,$]+`)
var binBitsRe = regexp.MustCompile(`^[01]{8,64}$`)
var hexBitsRe = regexp.MustCompile(`^[0-9a-f]{2,16}$`)
var stripNumJunkRe = regexp.MustCompile("[" + `\s,$` + "`" + `]+`)
var fracRe = regexp.MustCompile(`^-?\d+(?:\.\d+)?/-?\d+(?:\.\d+)?$`)

var stripPartPrefixRe = regexp.MustCompile(`^(?:\([a-zA-Z0-9]+\)|[a-zA-Z0-9]+[).:])\s*`)
var inlineSubPartSplitRe = regexp.MustCompile(`\s*(?:\([a-zA-Z0-9]+\)|[;\n]+)\s*`)

func stripPartLabel(s string) string {
	t := strings.TrimSpace(s)
	return strings.TrimSpace(stripPartPrefixRe.ReplaceAllString(t, ""))
}

func splitAnswerParts(s string) []string {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return nil
	}
	var chunks []string
	if strings.Contains(raw, "\n") || strings.Contains(raw, ";") || inlineSubPartSplitRe.MatchString(raw) {
		chunks = inlineSubPartSplitRe.Split(raw, -1)
	} else if strings.Contains(raw, ",") {
		chunks = strings.Split(raw, ",")
	} else {
		chunks = []string{raw}
	}
	var out []string
	for _, c := range chunks {
		c = stripPartLabel(c)
		if c != "" {
			out = append(out, c)
		}
	}
	return out
}

func sameRadixKind(a, b string) (int64, int64, bool) {
	ca := strings.ToLower(stripBitJunkRe.ReplaceAllString(strings.TrimSpace(a), ""))
	cb := strings.ToLower(stripBitJunkRe.ReplaceAllString(strings.TrimSpace(b), ""))
	isBin := func(x string) bool { return strings.HasPrefix(x, "0b") || binBitsRe.MatchString(x) }
	isHex := func(x string) bool { return strings.HasPrefix(x, "0x") || (hexBitsRe.MatchString(x) && strings.ContainsAny(x, "abcdef")) }
	if (isBin(ca) && isBin(cb)) || (isHex(ca) && isHex(cb)) {
		va, oka := parseIntBitOrHex(a)
		vb, okb := parseIntBitOrHex(b)
		return va, vb, oka && okb
	}
	return 0, 0, false
}

func partEquivalent(u, c string, tol float64, sympy workers.SymPyVerifier) bool {
	if normalizeText(u) == normalizeText(c) {
		return true
	}
	if va, vb, ok := sameRadixKind(u, c); ok {
		return va == vb
	}
	if ua, ok1 := parseFloatVal(u); ok1 {
		if ca, ok2 := parseFloatVal(c); ok2 {
			allow := math.Max(1e-4, math.Abs(ca)*tol)
			if math.Abs(ua-ca) <= allow {
				return true
			}
		}
	}
	if strings.Contains(u, ",") && strings.Contains(c, ",") {
		us := strings.Split(u, ",")
		cs := strings.Split(c, ",")
		if len(us) == len(cs) && len(us) > 1 {
			for i := range us {
				if !partEquivalent(stripPartLabel(us[i]), stripPartLabel(cs[i]), tol, sympy) {
					return false
				}
			}
			return true
		}
	}
	if sympy != nil && len(u) <= 48 && len(c) <= 48 && strings.ContainsAny(u+c, "+-*/^=") {
		return sympy.CheckEquivalence(u, c, 1500*time.Millisecond)
	}
	return false
}

func parseIntBitOrHex(s string) (int64, bool) {
	clean := strings.ToLower(stripBitJunkRe.ReplaceAllString(strings.TrimSpace(s), ""))
	if clean == "" {
		return 0, false
	}
	if strings.HasPrefix(clean, "0x") {
		v, err := strconv.ParseInt(clean[2:], 16, 64)
		return v, err == nil
	}
	if strings.HasPrefix(clean, "0b") {
		v, err := strconv.ParseInt(clean[2:], 2, 64)
		return v, err == nil
	}
	if binBitsRe.MatchString(clean) {
		v, err := strconv.ParseInt(clean, 2, 64)
		return v, err == nil
	}
	if hexBitsRe.MatchString(clean) && strings.ContainsAny(clean, "abcdef") {
		v, err := strconv.ParseInt(clean, 16, 64)
		return v, err == nil
	}
	return 0, false
}

func parseFloatVal(s string) (float64, bool) {
	clean := stripNumJunkRe.ReplaceAllString(strings.TrimSpace(s), "")
	if clean == "" {
		return 0, false
	}
	if fracRe.MatchString(clean) {
		parts := strings.SplitN(clean, "/", 2)
		num, err1 := strconv.ParseFloat(parts[0], 64)
		den, err2 := strconv.ParseFloat(parts[1], 64)
		if err1 == nil && err2 == nil && den != 0 {
			return num / den, true
		}
		return 0, false
	}
	v, err := strconv.ParseFloat(clean, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

type ProblemContext struct {
	ID                      int
	CourseID                int
	SubtopicID              *int64
	SourceType              string
	Title                   string
	ProblemMarkdown         string
	RawExtractedText        string
	ChapterNotation         string
	DifficultyTier          string
	DifficultyScore         float64
	DifficultyElo           float64
	EstimatedMinutes        int
	ReviewMode              string
	DeterministicAnswerJSON *string
	ActiveVariantIndex      int
	FailedAttemptsCurrent   int
	HintsUsedCurrent        int
}

func normalizeText(s string) string {
	t := strings.ToLower(strings.TrimSpace(s))
	t = strings.ReplaceAll(t, "$", "")
	t = strings.ReplaceAll(t, "`", "")
	return spaceRe.ReplaceAllString(t, " ")
}

func TryDeterministicGrade(
	userAnswer string,
	prob ProblemContext,
	ref *ReferenceRow,
	detOverride *string,
	reviewMode string,
	sympy workers.SymPyVerifier,
) DeterministicGradeOutcome {
	userRaw := strings.TrimSpace(userAnswer)
	if userRaw == "" || reviewMode == "setup_only" || ref == nil {
		return DeterministicGradeOutcome{Resolved: false}
	}

	rawDet := ""
	if detOverride != nil && *detOverride != "" {
		rawDet = *detOverride
	} else if prob.DeterministicAnswerJSON != nil {
		rawDet = *prob.DeterministicAnswerJSON
	}
	var detMeta map[string]any
	if rawDet != "" {
		_ = json.Unmarshal([]byte(rawDet), &detMeta)
	}

	canonical, _ := detMeta["canonical"].(string)
	if canonical == "" {
		canonical = ref.FinalAnswer
	}
	canonical = strings.TrimSpace(canonical)

	var equivs []string
	if eqAny, ok := detMeta["equivalents"].([]any); ok {
		for _, it := range eqAny {
			if s, ok := it.(string); ok {
				equivs = append(equivs, s)
			}
		}
	}
	var refEquivs []string
	_ = json.Unmarshal([]byte(ref.AcceptableEquivalentsJSON), &refEquivs)
	equivs = append(equivs, refEquivs...)

	var allTargets []string
	if canonical != "" {
		allTargets = append(allTargets, canonical)
	}
	for _, e := range equivs {
		if strings.TrimSpace(e) != "" {
			allTargets = append(allTargets, e)
		}
	}

	isShort := len(userRaw) <= 120 && !strings.Contains(userRaw, "\n")
	isPureDrill := len(detMeta) > 0 && prob.SourceType == "drill"
	graderType, _ := detMeta["grader_type"].(string)

	// 1. Normalized string match
	uNorm := normalizeText(userRaw)
	for _, tgt := range allTargets {
		if uNorm == normalizeText(tgt) {
			return DeterministicGradeOutcome{
				Resolved:         true,
				IsCorrect:        true,
				Score:            1.0,
				Verdict:          "CORRECT",
				FeedbackMarkdown: fmt.Sprintf("Exact match with verified answer **`%s`** ($0.00 deterministic check).", canonical),
				Method:           "exact_string",
			}
		}
	}

	// 2. Bit / hex equality
	canLow := strings.ToLower(canonical)
	if graderType == "bit_hex" || ((strings.HasPrefix(canLow, "0x") || strings.HasPrefix(canLow, "0b")) && isShort) {
		var targetInt int64
		hasTarget := false
		if iv, ok := detMeta["int_value"].(float64); ok {
			targetInt = int64(iv)
			hasTarget = true
		} else {
			targetInt, hasTarget = parseIntBitOrHex(canonical)
		}
		userInt, hasUser := parseIntBitOrHex(userRaw)
		if hasTarget && hasUser {
			if userInt == targetInt {
				return DeterministicGradeOutcome{
					Resolved:         true,
					IsCorrect:        true,
					Score:            1.0,
					Verdict:          "CORRECT",
					FeedbackMarkdown: fmt.Sprintf("Bit/hex value matches **`%s`** ($0.00 deterministic check).", canonical),
					Method:           "bit_hex",
				}
			}
			if isPureDrill {
				return DeterministicGradeOutcome{
					Resolved:         true,
					IsCorrect:        false,
					Score:            0.0,
					Verdict:          "EXECUTION_SLIP",
					FeedbackMarkdown: fmt.Sprintf("Submitted `%s` (`0x%X`) != expected **`%s`**.", userRaw, userInt, canonical),
					Method:           "bit_hex",
				}
			}
		}
	}

	// 3. Numeric tolerance (±1%)
	var targetNum float64
	hasTargetNum := false
	if nv, ok := detMeta["numeric_value"].(float64); ok {
		targetNum = nv
		hasTargetNum = true
	} else if canonical != "" {
		targetNum, hasTargetNum = parseFloatVal(canonical)
	}
	if hasTargetNum && isShort {
		if userNum, hasUser := parseFloatVal(userRaw); hasUser {
			tol := 0.01
			if tv, ok := detMeta["tolerance"].(float64); ok && tv > 0 {
				tol = tv
			}
			allow := math.Max(1e-4, math.Abs(targetNum)*tol)
			if math.Abs(userNum-targetNum) <= allow {
				return DeterministicGradeOutcome{
					Resolved:         true,
					IsCorrect:        true,
					Score:            1.0,
					Verdict:          "CORRECT",
					FeedbackMarkdown: fmt.Sprintf("Numeric answer `%s` is within ±%d%% of **`%s`** ($0.00 check).", userRaw, int(tol*100), canonical),
					Method:           "numeric_tolerance",
				}
			}
			if isPureDrill {
				return DeterministicGradeOutcome{
					Resolved:         true,
					IsCorrect:        false,
					Score:            0.0,
					Verdict:          "EXECUTION_SLIP",
					FeedbackMarkdown: fmt.Sprintf("Numeric answer `%s` differs from expected **`%s`**.", userRaw, canonical),
					Method:           "numeric_tolerance",
				}
			}
		}
	}

	// 4. Warm SymPy symbolic equivalence
	sympyTarget, _ := detMeta["sympy_expr"].(string)
	if sympyTarget == "" {
		sympyTarget = canonical
	}
	if isShort && sympyTarget != "" && sympy.CheckEquivalence(userRaw, sympyTarget, 2*time.Second) {
		return DeterministicGradeOutcome{
			Resolved:         true,
			IsCorrect:        true,
			Score:            1.0,
			Verdict:          "CORRECT",
			FeedbackMarkdown: fmt.Sprintf("Symbolically equivalent to **`%s`** via warm SymPy check ($0.00).", canonical),
			Method:           "sympy_equivalence",
		}
	}

	if isPureDrill && graderType == "exact_string" {
		return DeterministicGradeOutcome{
			Resolved:         true,
			IsCorrect:        false,
			Score:            0.0,
			Verdict:          "CONCEPTUAL_GAP",
			FeedbackMarkdown: fmt.Sprintf("Submitted `%s`, expected **`%s`**.", userRaw, canonical),
			Method:           "exact_string",
		}
	}

	// 5. Multi-part deterministic equivalence ((a)/(b)/(c), newline/semicolon/comma lists)
	tol := 0.01
	if tv, ok := detMeta["tolerance"].(float64); ok && tv > 0 {
		tol = tv
	}
	userParts := splitAnswerParts(userRaw)
	if len(userParts) >= 2 && len(userParts) <= 20 {
		for _, tgt := range allTargets {
			canonParts := splitAnswerParts(tgt)
			if len(canonParts) != len(userParts) {
				continue
			}
			allMatch := true
			for i := range userParts {
				if !partEquivalent(userParts[i], canonParts[i], tol, sympy) {
					allMatch = false
					break
				}
			}
			if allMatch {
				return DeterministicGradeOutcome{
					Resolved:         true,
					IsCorrect:        true,
					Score:            1.0,
					Verdict:          "CORRECT",
					FeedbackMarkdown: fmt.Sprintf("All %d parts match the verified reference answer **`%s`** ($0.00 deterministic check).", len(userParts), canonical),
					Method:           "multi_part_deterministic",
				}
			}
		}
	}

	return DeterministicGradeOutcome{Resolved: false}
}

func TranscribeHandwrittenImage(
	ctx context.Context,
	conn *sql.DB,
	cfg *config.Settings,
	courseNotation string,
	prob ProblemContext,
	imageAbsPath string,
	router llm.Generator,
) (map[string]any, map[string]any, error) {
	skillMD := loadSkillText(cfg, "diagram-transcriber.md", "Transcribe handwritten math and diagrams cleanly to JSON.")
	notation := strings.TrimSpace(courseNotation + "\n" + prob.ChapterNotation)
	prefix, prefixHash := llm.BuildCachedPrefix(skillMD, notation, nil)

	stmt := strings.TrimSpace(prob.ProblemMarkdown)
	if stmt == "" {
		stmt = strings.TrimSpace(prob.RawExtractedText)
	}
	if stmt == "" {
		stmt = prob.Title
	}
	if len(stmt) > 1500 {
		stmt = stmt[:1500]
	}

	varPrompt := fmt.Sprintf("Problem Context (notation alignment only, DO NOT solve or fix student errors):\n%s\n\nTranscribe the attached handwritten derivation or diagram faithfully into JSON.", stmt)
	cid := prob.CourseID
	pid := prob.ID
	res, err := router.Generate(ctx, conn, llm.GenerateRequest{
		TaskType:         "diagram_transcribe",
		Slot:             "transcriber",
		ThinkingLevel:    "low",
		StaticPrefix:     prefix,
		PrefixHash:       prefixHash,
		VariablePrompt:   varPrompt,
		ImagePaths:       []string{imageAbsPath},
		ResponseMimeType: "application/json",
		MaxOutputTokens:  4096,
		CourseID:         &cid,
		ProblemID:        &pid,
	})
	if err != nil {
		return nil, nil, err
	}

	parsed := res.ParsedJSON
	if parsed == nil {
		parsed = map[string]any{}
	}
	if t, _ := parsed["transcribed_markdown"].(string); t == "" {
		parsed["transcribed_markdown"] = res.Text
	}
	traceEntry := map[string]any{
		"step":           "step_a_diagram_transcribe",
		"status":         "completed",
		"model":          res.Model,
		"thinking_level": res.ThinkingLevel,
		"cost_usd":       res.CostUSD,
		"latency_ms":     res.LatencyMs,
	}
	return parsed, traceEntry, nil
}

type Agent1GradeOutcome struct {
	Verdict          string
	Score            float64
	IsCorrect        bool
	RubricBreakdown  []map[string]any
	ErrorLocation    *string
	FeedbackMarkdown string
	SocraticHint     *string
	FailedKCIDs      []string
	GraderModel      string
	CostUSD          float64
	LatencyMs        int
}

func buildAgent1GradeRequest(
	conn *sql.DB,
	cfg *config.Settings,
	prob ProblemContext,
	ref *ReferenceRow,
	userSubmissionMD string,
	reviewMode string,
	uploadedImageAbsPath string,
	attemptID *int,
) (llm.GenerateRequest, map[string]bool) {
	var courseNotation string
	_ = conn.QueryRow("SELECT notation_sheet FROM courses WHERE id = ?", prob.CourseID).Scan(&courseNotation)

	var qmatrixKCs []string
	validKCSlugs := make(map[string]bool)
	if rows, err := conn.Query(`
		SELECT kc.slug, kc.name FROM problem_kcs pk
		JOIN knowledge_components kc ON kc.id = pk.kc_id WHERE pk.problem_id = ?
	`, prob.ID); err == nil {
		for rows.Next() {
			var slug, name string
			if rows.Scan(&slug, &name) == nil {
				qmatrixKCs = append(qmatrixKCs, fmt.Sprintf("%s (%s)", slug, name))
				validKCSlugs[slug] = true
			}
		}
		_ = rows.Close()
	}

	skillMD := loadSkillText(cfg, "agent1-grader.md", "Grade student answer strictly against reference solution and return valid JSON.")
	notation := strings.TrimSpace(courseNotation + "\n" + prob.ChapterNotation)
	staticPrefix, prefixHash := llm.BuildCachedPrefix(skillMD, notation, nil)

	stmt := prob.ProblemMarkdown
	if stmt == "" {
		stmt = prob.RawExtractedText
	}
	kcLabel := "none"
	if len(qmatrixKCs) > 0 {
		kcLabel = strings.Join(qmatrixKCs, ", ")
	}
	varPrompt := fmt.Sprintf(
		"Review Mode: %s\n"+
			"Problem Q-Matrix Knowledge Components (ONLY emit failed_kc_ids from this exact list): %s\n\n"+
			"=== PROBLEM STATEMENT ===\n%s\n\n"+
			"=== AGENT 2 VERIFIED REFERENCE SOLUTION (SymPy Verified: %v) ===\n%s\n\n"+
			"Canonical Answer: %s\nRubric JSON: %s\n\n"+
			"=== STUDENT SUBMISSION ===\n%s\n\n"+
			"Grade strictly against Agent 2's reference solution and rubric. Keep notes and feedback_markdown concise and surgical (1-3 sentences). Return ONLY valid JSON.",
		reviewMode, kcLabel, stmt, ref.SympyVerified, ref.SolutionMarkdown, ref.FinalAnswer, ref.RubricJSON, userSubmissionMD,
	)

	slot := "grader_standard"
	thinkingLevel := "low"
	if prob.DifficultyTier == "hard" {
		slot = "grader_hard"
		thinkingLevel = "medium"
	}
	var imagePaths []string
	if uploadedImageAbsPath != "" {
		if _, err := os.Stat(uploadedImageAbsPath); err == nil {
			imagePaths = append(imagePaths, uploadedImageAbsPath)
		}
	}

	cid := prob.CourseID
	pid := prob.ID
	return llm.GenerateRequest{
		TaskType:         "agent1_grade",
		Slot:             slot,
		ThinkingLevel:    thinkingLevel,
		StaticPrefix:     staticPrefix,
		PrefixHash:       prefixHash,
		VariablePrompt:   varPrompt,
		ImagePaths:       imagePaths,
		ResponseMimeType: "application/json",
		MaxOutputTokens:  2048,
		CourseID:         &cid,
		ProblemID:        &pid,
		AttemptID:        attemptID,
	}, validKCSlugs
}

func buildAgent1Outcome(data map[string]any, fallbackText, model, thinkingLevel string, costUSD float64, latencyMs int, validKCSlugs map[string]bool) (Agent1GradeOutcome, map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	verdict, _ := data["verdict"].(string)
	verdict = strings.ToUpper(strings.TrimSpace(verdict))
	scoreVal := -1.0
	if sv, ok := data["score"].(float64); ok {
		scoreVal = sv
	}
	if verdict != "CORRECT" && verdict != "VALID_ALTERNATIVE" && verdict != "EXECUTION_SLIP" && verdict != "CONCEPTUAL_GAP" {
		if scoreVal >= 0.85 {
			verdict = "CORRECT"
		} else {
			verdict = "CONCEPTUAL_GAP"
		}
	}
	if scoreVal < 0 {
		if verdict == "CORRECT" || verdict == "VALID_ALTERNATIVE" {
			scoreVal = 1.0
		} else {
			scoreVal = 0.0
		}
	}
	scoreVal = math.Max(0.0, math.Min(1.0, scoreVal))
	isCorrect := verdict == "CORRECT" || verdict == "VALID_ALTERNATIVE" || scoreVal >= 0.85
	if ic, ok := data["is_correct"].(bool); ok {
		isCorrect = ic
	}
	if verdict == "VALID_ALTERNATIVE" {
		scoreVal = 1.0
		isCorrect = true
	}

	var failedKCs []string
	if rawF, ok := data["failed_kc_ids"].([]any); ok {
		for _, item := range rawF {
			if s, ok := item.(string); ok && (len(validKCSlugs) == 0 || validKCSlugs[s]) {
				failedKCs = append(failedKCs, s)
			}
		}
	}
	if failedKCs == nil {
		failedKCs = []string{}
	}

	var breakdown []map[string]any
	if rb, ok := data["rubric_breakdown"].([]any); ok {
		for _, item := range rb {
			if m, ok := item.(map[string]any); ok {
				breakdown = append(breakdown, m)
			}
		}
	}
	if breakdown == nil {
		breakdown = []map[string]any{}
	}

	var errLoc *string
	if s, ok := data["error_location"].(string); ok && s != "" {
		errLoc = &s
	}
	var socHint *string
	if s, ok := data["socratic_hint"].(string); ok && s != "" {
		socHint = &s
	}
	fb, _ := data["feedback_markdown"].(string)
	if fb == "" {
		fb = fallbackText
	}

	outcome := Agent1GradeOutcome{
		Verdict:          verdict,
		Score:            math.Round(scoreVal*10000) / 10000,
		IsCorrect:        isCorrect,
		RubricBreakdown:  breakdown,
		ErrorLocation:    errLoc,
		FeedbackMarkdown: fb,
		SocraticHint:     socHint,
		FailedKCIDs:      failedKCs,
		GraderModel:      model,
		CostUSD:          costUSD,
		LatencyMs:        latencyMs,
	}
	traceEntry := map[string]any{
		"step":           "agent1_grade",
		"status":         "completed",
		"model":          model,
		"thinking_level": thinkingLevel,
		"verdict":        verdict,
		"score":          outcome.Score,
		"cost_usd":       costUSD,
		"latency_ms":     latencyMs,
	}
	return outcome, traceEntry
}

func GradeWithAgent1(
	ctx context.Context,
	conn *sql.DB,
	cfg *config.Settings,
	prob ProblemContext,
	ref *ReferenceRow,
	userSubmissionMD string,
	reviewMode string,
	uploadedImageAbsPath string,
	attemptID *int,
	router llm.Generator,
) (Agent1GradeOutcome, map[string]any, error) {
	if ref == nil || ref.Status != "READY" {
		return Agent1GradeOutcome{}, nil, fmt.Errorf("%w (problem %d)", ErrReferenceNotReady, prob.ID)
	}

	req, validKCSlugs := buildAgent1GradeRequest(conn, cfg, prob, ref, userSubmissionMD, reviewMode, uploadedImageAbsPath, attemptID)
	res, err := router.Generate(ctx, conn, req)
	if err != nil {
		return Agent1GradeOutcome{}, nil, err
	}
	out, trace := buildAgent1Outcome(res.ParsedJSON, res.Text, res.Model, res.ThinkingLevel, res.CostUSD, res.LatencyMs, validKCSlugs)
	return out, trace, nil
}

func StreamGradeWithAgent1(
	ctx context.Context,
	conn *sql.DB,
	cfg *config.Settings,
	prob ProblemContext,
	ref *ReferenceRow,
	userSubmissionMD string,
	reviewMode string,
	uploadedImageAbsPath string,
	attemptID *int,
	router llm.Generator,
	onDelta func(string) error,
) (Agent1GradeOutcome, map[string]any, error) {
	if ref == nil || ref.Status != "READY" {
		return Agent1GradeOutcome{}, nil, fmt.Errorf("%w (problem %d)", ErrReferenceNotReady, prob.ID)
	}

	req, validKCSlugs := buildAgent1GradeRequest(conn, cfg, prob, ref, userSubmissionMD, reviewMode, uploadedImageAbsPath, attemptID)
	var doneEv llm.StreamEvent
	err := router.StreamGenerate(ctx, conn, req, func(ev llm.StreamEvent) error {
		switch ev.Event {
		case "delta":
			if onDelta != nil && ev.Text != "" {
				return onDelta(ev.Text)
			}
		case "done":
			doneEv = ev
		}
		return nil
	})
	if err != nil {
		return Agent1GradeOutcome{}, nil, err
	}
	parsed := llm.ParseJSONResponse(doneEv.FullText)
	out, trace := buildAgent1Outcome(parsed, doneEv.FullText, doneEv.Model, doneEv.ThinkingLevel, doneEv.CostUSD, doneEv.LatencyMs, validKCSlugs)
	return out, trace, nil
}
