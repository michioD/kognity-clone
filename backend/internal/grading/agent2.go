package grading

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"kognity-backend/internal/config"
	"kognity-backend/internal/coursesync"
	"kognity-backend/internal/db"
	"kognity-backend/internal/llm"
	"kognity-backend/internal/models"
	"kognity-backend/internal/workers"
)

type ReferenceRow struct {
	ID                        int
	ProblemID                 int
	VariantID                 int
	Status                    string
	ModelUsed                 string
	ThinkingLevel             string
	Escalated                 bool
	EscalationReason          *string
	SolutionMarkdown          string
	StepsJSON                 string
	FinalAnswer               string
	AcceptableEquivalentsJSON string
	RubricJSON                string
	SympyCode                 string
	SympyVerified             bool
	SympyStdout               string
	SympyError                string
	PrefixHash                string
	TotalCostUSD              float64
	LatencyMs                 int
	CompletedAt               *string
}

func LoadReferenceRow(conn *sql.DB, problemID, variantID int) (*ReferenceRow, error) {
	var r ReferenceRow
	var escInt, symInt int
	var escReason, compAt sql.NullString
	err := conn.QueryRow(`
		SELECT id, problem_id, variant_id, status, model_used, thinking_level, escalated, escalation_reason,
		       solution_markdown, steps_json, final_answer, acceptable_equivalents_json, rubric_json,
		       sympy_code, sympy_verified, sympy_stdout, sympy_error, prefix_hash,
		       total_cost_usd, latency_ms, completed_at
		FROM reference_solutions WHERE problem_id = ? AND variant_id = ?
	`, problemID, variantID).Scan(
		&r.ID, &r.ProblemID, &r.VariantID, &r.Status, &r.ModelUsed, &r.ThinkingLevel, &escInt, &escReason,
		&r.SolutionMarkdown, &r.StepsJSON, &r.FinalAnswer, &r.AcceptableEquivalentsJSON, &r.RubricJSON,
		&r.SympyCode, &symInt, &r.SympyStdout, &r.SympyError, &r.PrefixHash,
		&r.TotalCostUSD, &r.LatencyMs, &compAt,
	)
	if err != nil {
		return nil, err
	}
	r.Escalated = escInt != 0
	r.SympyVerified = symInt != 0
	if escReason.Valid {
		s := escReason.String
		r.EscalationReason = &s
	}
	if compAt.Valid {
		s := compAt.String
		r.CompletedAt = &s
	}
	return &r, nil
}

func BuildBlindSolverInput(conn *sql.DB, problemID, variantID int) (models.BlindSolverInput, int, string, error) {
	var courseID, hasFigInt int
	var title, problemMD, rawText, chapNot, diffTier, notationSheet string
	var cropPath sql.NullString
	err := conn.QueryRow(`
		SELECT p.course_id, p.title, p.problem_markdown, p.raw_extracted_text, p.chapter_notation,
		       p.difficulty_tier, p.has_figure, p.crop_image_path, c.notation_sheet
		FROM problems p
		JOIN courses c ON c.id = p.course_id
		WHERE p.id = ?
	`, problemID).Scan(&courseID, &title, &problemMD, &rawText, &chapNot, &diffTier, &hasFigInt, &cropPath, &notationSheet)
	if err != nil {
		return models.BlindSolverInput{}, 0, "", fmt.Errorf("Problem %d not found", problemID)
	}

	md := strings.TrimSpace(problemMD)
	if md == "" {
		md = strings.TrimSpace(rawText)
	}
	if md == "" {
		md = strings.TrimSpace(title)
	}

	if variantID > 0 {
		var vt, vmd, vnot string
		if conn.QueryRow("SELECT title, problem_markdown, chapter_notation FROM problem_variants WHERE problem_id = ? AND variant_index = ?", problemID, variantID).
			Scan(&vt, &vmd, &vnot) == nil {
			title = vt
			md = vmd
			if vnot != "" {
				chapNot = vnot
			}
		}
	}

	var kcTags []string
	if rows, err := conn.Query(`
		SELECT kc.slug FROM problem_kcs pk
		JOIN knowledge_components kc ON kc.id = pk.kc_id
		WHERE pk.problem_id = ?
	`, problemID); err == nil {
		for rows.Next() {
			var s string
			if rows.Scan(&s) == nil {
				kcTags = append(kcTags, s)
			}
		}
		_ = rows.Close()
	}

	passages := coursesync.SearchCoursePassagesFTS5(conn, courseID, title+" "+md, 4)
	var passageStrs []string
	for _, p := range passages {
		passageStrs = append(passageStrs, fmt.Sprintf("[%s p.%d]\n%s", p.SourceFile, p.PageNumber, p.Content))
	}

	var figure *string
	if hasFigInt != 0 && cropPath.Valid && cropPath.String != "" && variantID == 0 {
		s := cropPath.String
		figure = &s
	}
	if diffTier != "easy" && diffTier != "medium" && diffTier != "hard" {
		diffTier = "medium"
	}

	return models.BlindSolverInput{
		ProblemID:            problemID,
		VariantID:            variantID,
		ProblemMarkdown:      md,
		FigureImageIfPresent: figure,
		DifficultyTier:       diffTier,
		KCTags:               kcTags,
		ChapterNotation:      chapNot,
		FTS5CoursePassages:   passageStrs,
	}, courseID, notationSheet, nil
}

type solveFlight struct {
	done  chan struct{}
	ref   *ReferenceRow
	trace []map[string]any
	err   error
}

var (
	solveMu      sync.Mutex
	solveFlights = make(map[string]*solveFlight)
)

func SolveProblemBlind(
	ctx context.Context,
	conn *sql.DB,
	cfg *config.Settings,
	sympy workers.SymPyVerifier,
	problemID, variantID int,
	force bool,
	router llm.Generator,
) (*ReferenceRow, []map[string]any, error) {
	if !force {
		if existing, err := LoadReferenceRow(conn, problemID, variantID); err == nil && existing.Status == "READY" {
			return existing, []map[string]any{{
				"step":           "agent2_blind_solve",
				"status":         "cached",
				"model":          existing.ModelUsed,
				"thinking_level": existing.ThinkingLevel,
				"sympy_verified": existing.SympyVerified,
				"escalated":      existing.Escalated,
				"cost_usd":       0.0,
				"latency_ms":     0,
			}}, nil
		}

		key := fmt.Sprintf("%d:%d", problemID, variantID)
		solveMu.Lock()
		if inFlight, ok := solveFlights[key]; ok {
			solveMu.Unlock()
			select {
			case <-inFlight.done:
				return inFlight.ref, inFlight.trace, inFlight.err
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			}
		}
		flight := &solveFlight{done: make(chan struct{})}
		solveFlights[key] = flight
		solveMu.Unlock()

		defer func() {
			solveMu.Lock()
			delete(solveFlights, key)
			solveMu.Unlock()
			close(flight.done)
		}()
		solveCtx, solveCancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Minute)
		defer solveCancel()
		flight.ref, flight.trace, flight.err = solveProblemBlindUncached(solveCtx, conn, cfg, sympy, problemID, variantID, router)
		return flight.ref, flight.trace, flight.err
	}
	return solveProblemBlindUncached(ctx, conn, cfg, sympy, problemID, variantID, router)
}

func solveProblemBlindUncached(
	ctx context.Context,
	conn *sql.DB,
	cfg *config.Settings,
	sympy workers.SymPyVerifier,
	problemID, variantID int,
	router llm.Generator,
) (*ReferenceRow, []map[string]any, error) {

	tStart := time.Now()
	blindInput, courseID, courseNotation, err := BuildBlindSolverInput(conn, problemID, variantID)
	if err != nil {
		return nil, nil, err
	}

	skillMD := loadSkillText(cfg, "agent2-blind-solver.md", "Solve the STEM problem accurately and return valid JSON.")
	fullNotation := strings.TrimSpace(courseNotation + "\n" + blindInput.ChapterNotation)
	staticPrefix, prefixHash := llm.BuildCachedPrefix(skillMD, fullNotation, blindInput.FTS5CoursePassages)

	kcJoined := "general"
	if len(blindInput.KCTags) > 0 {
		kcJoined = strings.Join(blindInput.KCTags, ", ")
	}
	varPrompt := fmt.Sprintf(
		"Problem ID: %d (Variant %d)\nDifficulty Tier: %s\nKnowledge Components: %s\n\nProblem Statement:\n%s\n\nSolve blindly from first principles and return ONLY the required JSON object.",
		blindInput.ProblemID, blindInput.VariantID, blindInput.DifficultyTier, kcJoined, blindInput.ProblemMarkdown,
	)

	var imagePaths []string
	if blindInput.FigureImageIfPresent != nil {
		imgAbs := filepath.Join(cfg.ResolvedUploadsDir(), *blindInput.FigureImageIfPresent)
		if _, err := os.Stat(imgAbs); err == nil {
			imagePaths = append(imagePaths, imgAbs)
		}
	}

	rtCfg := router.GetRuntimeSettings(conn)
	var trace []map[string]any
	totalCost := 0.0
	escalated := false
	var escReason *string

	pidPtr := &problemID
	cidPtr := &courseID

	initThinking := ""
	if blindInput.DifficultyTier == "easy" {
		initThinking = "low"
	} else if blindInput.DifficultyTier == "medium" && (rtCfg.SolutionThinkingLevel == "" || rtCfg.SolutionThinkingLevel == "high") {
		initThinking = "medium"
	}

	res, err := router.Generate(ctx, conn, llm.GenerateRequest{
		TaskType:         "agent2_solve",
		Slot:             "solution",
		ThinkingLevel:    initThinking,
		StaticPrefix:     staticPrefix,
		PrefixHash:       prefixHash,
		VariablePrompt:   varPrompt,
		ImagePaths:       imagePaths,
		ResponseMimeType: "application/json",
		MaxOutputTokens:  12288,
		CourseID:         cidPtr,
		ProblemID:        pidPtr,
	})
	if err != nil {
		return nil, nil, err
	}
	totalCost += res.CostUSD
	data := res.ParsedJSON
	if data == nil {
		data = map[string]any{}
	}
	sympyCode, _ := data["sympy_code"].(string)
	sympyRes := sympy.VerifyScript(sympyCode, 5*time.Second)

	trace = append(trace, map[string]any{
		"step":                "agent2_blind_solve",
		"status":              "completed",
		"model":               res.Model,
		"thinking_level":      res.ThinkingLevel,
		"input_tokens":        res.InputTokens,
		"cached_input_tokens": res.CachedInputTokens,
		"output_tokens":       res.OutputTokens,
		"cost_usd":            res.CostUSD,
		"latency_ms":          res.LatencyMs,
	})
	sStatus := "failed"
	if sympyRes.Passed {
		sStatus = "passed"
	}
	trace = append(trace, map[string]any{
		"step":       "sympy_verify",
		"status":     sStatus,
		"stdout":     truncateStr(sympyRes.Stdout, 240),
		"error":      truncateStr(sympyRes.Error, 240),
		"latency_ms": sympyRes.LatencyMs,
		"cost_usd":   0.0,
	})

	usedModel := res.Model
	usedThinking := res.ThinkingLevel

	if !sympyRes.Passed && rtCfg.EscalateOnSympyFail {
		escalated = true
		reason := fmt.Sprintf("SymPy check failed on %s/%s: %s", res.Model, res.ThinkingLevel, sympyRes.Error)
		escReason = &reason
		escPrompt := varPrompt + "\n\nNOTE: Warm SymPy verification failed on the initial derivation. Re-derive carefully from first principles and guarantee your SymPy verification assertions pass."
		escRes, eerr := router.Generate(ctx, conn, llm.GenerateRequest{
			TaskType:         "agent2_retry_high",
			Slot:             "solution",
			ThinkingLevel:    "high",
			StaticPrefix:     staticPrefix,
			PrefixHash:       prefixHash,
			VariablePrompt:   escPrompt,
			ImagePaths:       imagePaths,
			ResponseMimeType: "application/json",
			MaxOutputTokens:  16384,
			CourseID:         cidPtr,
			ProblemID:        pidPtr,
		})
		if eerr == nil {
			totalCost += escRes.CostUSD
			if escRes.ParsedJSON != nil {
				data = escRes.ParsedJSON
			}
			sympyCode, _ = data["sympy_code"].(string)
			sympyRes = sympy.VerifyScript(sympyCode, 5*time.Second)
			usedModel = escRes.Model
			usedThinking = escRes.ThinkingLevel
			trace = append(trace, map[string]any{
				"step":           "agent2_retry_high",
				"status":         "completed",
				"model":          escRes.Model,
				"thinking_level": escRes.ThinkingLevel,
				"cost_usd":       escRes.CostUSD,
				"latency_ms":     escRes.LatencyMs,
				"reason":         truncateStr(reason, 200),
			})
			rsStatus := "failed"
			if sympyRes.Passed {
				rsStatus = "passed"
			}
			trace = append(trace, map[string]any{
				"step":       "sympy_reverify",
				"status":     rsStatus,
				"stdout":     truncateStr(sympyRes.Stdout, 240),
				"error":      truncateStr(sympyRes.Error, 240),
				"latency_ms": sympyRes.LatencyMs,
				"cost_usd":   0.0,
			})
		}
	}

	solMD, _ := data["solution_markdown"].(string)
	solMD = strings.TrimSpace(solMD)
	if solMD == "" {
		solMD = strings.TrimSpace(res.Text)
	}
	stepsVal := data["steps"]
	if stepsVal == nil {
		stepsVal = []map[string]any{{"index": 1, "title": "Solution", "content_markdown": solMD}}
	}
	finalAns, _ := data["final_answer"].(string)
	finalAns = strings.TrimSpace(finalAns)
	equivVal := data["acceptable_equivalents"]
	if equivVal == nil {
		equivVal = []string{}
	}
	rubricVal := data["rubric"]
	if rubricVal == nil {
		rubricVal = []map[string]any{
			{"id": "m1", "description": "Problem formulation and governing equations", "weight": 0.5, "is_setup": true},
			{"id": "m2", "description": "Execution and final answer", "weight": 0.5, "is_setup": false},
		}
	}

	stepsBytes, _ := json.Marshal(stepsVal)
	equivBytes, _ := json.Marshal(equivVal)
	rubricBytes, _ := json.Marshal(rubricVal)

	totalLatency := int(time.Since(tStart).Milliseconds())
	nowISO := db.UtcNowISO()
	escInt := 0
	if escalated {
		escInt = 1
	}
	symInt := 0
	if sympyRes.Passed {
		symInt = 1
	}

	_, err = conn.Exec(`
		INSERT INTO reference_solutions (
			problem_id, variant_id, status, model_used, thinking_level, escalated, escalation_reason,
			solution_markdown, steps_json, final_answer, acceptable_equivalents_json, rubric_json,
			sympy_code, sympy_verified, sympy_stdout, sympy_error, prefix_hash,
			total_cost_usd, latency_ms, completed_at, created_at
		) VALUES (?, ?, 'READY', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(problem_id, variant_id) DO UPDATE SET
			status = 'READY',
			model_used = excluded.model_used,
			thinking_level = excluded.thinking_level,
			escalated = excluded.escalated,
			escalation_reason = excluded.escalation_reason,
			solution_markdown = excluded.solution_markdown,
			steps_json = excluded.steps_json,
			final_answer = excluded.final_answer,
			acceptable_equivalents_json = excluded.acceptable_equivalents_json,
			rubric_json = excluded.rubric_json,
			sympy_code = excluded.sympy_code,
			sympy_verified = excluded.sympy_verified,
			sympy_stdout = excluded.sympy_stdout,
			sympy_error = excluded.sympy_error,
			prefix_hash = excluded.prefix_hash,
			total_cost_usd = excluded.total_cost_usd,
			latency_ms = excluded.latency_ms,
			completed_at = excluded.completed_at
	`,
		problemID, variantID, usedModel, usedThinking, escInt, escReason,
		solMD, string(stepsBytes), finalAns, string(equivBytes), string(rubricBytes),
		sympyCode, symInt, sympyRes.Stdout, sympyRes.Error, prefixHash,
		math.Round(totalCost*1e8)/1e8, totalLatency, nowISO, nowISO,
	)
	if err != nil {
		return nil, nil, err
	}

	saved, err := LoadReferenceRow(conn, problemID, variantID)
	return saved, trace, err
}

func truncateStr(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}
