package grading

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"sync"
	"time"

	"kognity-backend/internal/config"
	"kognity-backend/internal/db"
	"kognity-backend/internal/difficulty"
	"kognity-backend/internal/llm"
	"kognity-backend/internal/mastery"
	"kognity-backend/internal/models"
	"kognity-backend/internal/workers"
)

func loadProblemContext(conn *sql.DB, problemID int) (ProblemContext, error) {
	var p ProblemContext
	var subID sql.NullInt64
	var detJSON sql.NullString
	err := conn.QueryRow(`
		SELECT id, course_id, subtopic_id, source_type, title, problem_markdown, raw_extracted_text,
		       chapter_notation, difficulty_tier, difficulty_score, difficulty_elo, estimated_minutes,
		       review_mode, deterministic_answer_json, active_variant_index, failed_attempts_current,
		       hints_used_current
		FROM problems WHERE id = ?
	`, problemID).Scan(
		&p.ID, &p.CourseID, &subID, &p.SourceType, &p.Title, &p.ProblemMarkdown, &p.RawExtractedText,
		&p.ChapterNotation, &p.DifficultyTier, &p.DifficultyScore, &p.DifficultyElo, &p.EstimatedMinutes,
		&p.ReviewMode, &detJSON, &p.ActiveVariantIndex, &p.FailedAttemptsCurrent,
		&p.HintsUsedCurrent,
	)
	if err != nil {
		return p, fmt.Errorf("Problem %d not found", problemID)
	}
	if subID.Valid {
		v := subID.Int64
		p.SubtopicID = &v
	}
	if detJSON.Valid {
		s := detJSON.String
		p.DeterministicAnswerJSON = &s
	}
	return p, nil
}

func EnsureAgent2Ready(
	ctx context.Context,
	conn *sql.DB,
	cfg *config.Settings,
	sympy workers.SymPyVerifier,
	problemID, variantID int,
	router llm.Generator,
) (*ReferenceRow, []map[string]any, error) {
	var ocrStatus string
	if conn.QueryRow("SELECT ocr_status FROM problems WHERE id = ?", problemID).Scan(&ocrStatus) == nil && ocrStatus == "pending" {
		_, _, _ = llm.ConvertProblemCropLocalOCR(ctx, conn, cfg, problemID, false)
	}
	ref, trace, err := SolveProblemBlind(ctx, conn, cfg, sympy, problemID, variantID, false, router)
	if err != nil {
		return nil, nil, err
	}
	if ref == nil || ref.Status != "READY" {
		return nil, nil, fmt.Errorf("Agent 2 failed to produce READY reference for problem %d", problemID)
	}
	return ref, trace, nil
}

func postGradeUpdates(
	conn *sql.DB,
	prob ProblemContext,
	ref *ReferenceRow,
	verdict string,
	score float64,
	isCorrect bool,
	activeSeconds int,
) {
	var kcCount int
	_ = conn.QueryRow("SELECT COUNT(*) FROM problem_kcs WHERE problem_id = ?", prob.ID).Scan(&kcCount)
	if kcCount < 1 {
		kcCount = 1
	}
	var rubric []map[string]any
	if ref != nil {
		_ = json.Unmarshal([]byte(ref.RubricJSON), &rubric)
	}

	newEstMin := difficulty.UpdateEstimatedMinutesEMA(prob.EstimatedMinutes, activeSeconds)
	newElo, newScore, newTier := difficulty.RecalibrateConceptualDifficulty(
		prob.DifficultyTier, prob.DifficultyElo, prob.DifficultyScore,
		kcCount, len(rubric), verdict, score, prob.HintsUsedCurrent,
	)
	newReviewMode := difficulty.ComputeReviewMode(kcCount, newEstMin)

	_, _ = conn.Exec(`
		UPDATE problems SET
			estimated_minutes = ?, review_mode = ?, difficulty_elo = ?,
			difficulty_score = ?, difficulty_tier = ?, updated_at = ?
		WHERE id = ?
	`, newEstMin, newReviewMode, newElo, newScore, newTier, db.UtcNowISO(), prob.ID)

	_, _ = mastery.ApplyProblemReviewAndFIRE(conn, prob.ID, isCorrect, score, activeSeconds, nil)
}

func SerializeRef(ref *ReferenceRow) *models.ReferenceSolutionOut {
	if ref == nil {
		return nil
	}
	var steps []map[string]any
	_ = json.Unmarshal([]byte(ref.StepsJSON), &steps)
	if steps == nil {
		steps = []map[string]any{}
	}
	var equivs []string
	_ = json.Unmarshal([]byte(ref.AcceptableEquivalentsJSON), &equivs)
	if equivs == nil {
		equivs = []string{}
	}
	var rubric []map[string]any
	_ = json.Unmarshal([]byte(ref.RubricJSON), &rubric)
	if rubric == nil {
		rubric = []map[string]any{}
	}
	return &models.ReferenceSolutionOut{
		ID:                    ref.ID,
		ProblemID:             ref.ProblemID,
		VariantID:             ref.VariantID,
		Status:                ref.Status,
		ModelUsed:             ref.ModelUsed,
		ThinkingLevel:         ref.ThinkingLevel,
		Escalated:             ref.Escalated,
		EscalationReason:      ref.EscalationReason,
		SolutionMarkdown:      ref.SolutionMarkdown,
		Steps:                 steps,
		FinalAnswer:           ref.FinalAnswer,
		AcceptableEquivalents: equivs,
		Rubric:                rubric,
		SympyCode:             ref.SympyCode,
		SympyVerified:         ref.SympyVerified,
		SympyStdout:           ref.SympyStdout,
		SympyError:            ref.SympyError,
		TotalCostUSD:          ref.TotalCostUSD,
		LatencyMs:             ref.LatencyMs,
		CompletedAt:           ref.CompletedAt,
	}
}

func LoadAttemptOut(conn *sql.DB, attemptID int64, ref *ReferenceRow) (models.AttemptOut, error) {
	var a models.AttemptOut
	var subID sql.NullInt64
	var upImg, transMD, verd, errLoc, socHint, a2At, a1Start, a1Comp sql.NullString
	var transConfInt, isCorrInt int
	var rbJSON, failedKCsJSON, traceJSON string

	err := conn.QueryRow(`
		SELECT id, problem_id, variant_id, course_id, subtopic_id, attempt_number, review_mode,
		       submission_mode, user_answer_text, uploaded_image_path, transcription_markdown,
		       transcription_confirmed, active_seconds, status, verdict, score, is_correct,
		       rubric_breakdown_json, error_location, feedback_markdown, socratic_hint,
		       failed_kc_ids_json, grader_model, agent2_completed_at, agent1_started_at,
		       agent1_completed_at, pipeline_trace_json, total_cost_usd, latency_ms, created_at
		FROM attempts WHERE id = ?
	`, attemptID).Scan(
		&a.ID, &a.ProblemID, &a.VariantID, &a.CourseID, &subID, &a.AttemptNumber, &a.ReviewMode,
		&a.SubmissionMode, &a.UserAnswerText, &upImg, &transMD,
		&transConfInt, &a.ActiveSeconds, &a.Status, &verd, &a.Score, &isCorrInt,
		&rbJSON, &errLoc, &a.FeedbackMarkdown, &socHint,
		&failedKCsJSON, &a.GraderModel, &a2At, &a1Start,
		&a1Comp, &traceJSON, &a.TotalCostUSD, &a.LatencyMs, &a.CreatedAt,
	)
	if err != nil {
		return a, err
	}
	if subID.Valid {
		v := subID.Int64
		a.SubtopicID = &v
	}
	if upImg.Valid && upImg.String != "" {
		u := "/api/uploads/" + upImg.String
		a.UploadedImageURL = &u
	}
	if transMD.Valid {
		s := transMD.String
		a.TranscriptionMarkdown = &s
	}
	a.TranscriptionConfirmed = transConfInt != 0
	if verd.Valid {
		s := verd.String
		a.Verdict = &s
	}
	a.IsCorrect = isCorrInt != 0
	_ = json.Unmarshal([]byte(rbJSON), &a.RubricBreakdown)
	if a.RubricBreakdown == nil {
		a.RubricBreakdown = []map[string]any{}
	}
	if errLoc.Valid {
		s := errLoc.String
		a.ErrorLocation = &s
	}
	if socHint.Valid {
		s := socHint.String
		a.SocraticHint = &s
	}
	_ = json.Unmarshal([]byte(failedKCsJSON), &a.FailedKCIDs)
	if a.FailedKCIDs == nil {
		a.FailedKCIDs = []string{}
	}
	if a2At.Valid {
		s := a2At.String
		a.Agent2CompletedAt = &s
	}
	if a1Start.Valid {
		s := a1Start.String
		a.Agent1StartedAt = &s
	}
	if a1Comp.Valid {
		s := a1Comp.String
		a.Agent1CompletedAt = &s
	}
	_ = json.Unmarshal([]byte(traceJSON), &a.PipelineTrace)
	if a.PipelineTrace == nil {
		a.PipelineTrace = []map[string]any{}
	}

	var failedCurr, hintsUsed, stepsRev int
	_ = conn.QueryRow("SELECT failed_attempts_current, hints_used_current, steps_revealed_current FROM problems WHERE id = ?", a.ProblemID).
		Scan(&failedCurr, &hintsUsed, &stepsRev)
	a.HintGateUnlocked, a.HintTiersUnlocked = ComputeHintGate(failedCurr, hintsUsed, stepsRev)
	a.ReferenceSolution = SerializeRef(ref)
	return a, nil
}

func SubmitTextAttempt(
	ctx context.Context,
	conn *sql.DB,
	cfg *config.Settings,
	sympy workers.SymPyVerifier,
	problemID int,
	userAnswerText string,
	activeSeconds int,
	router llm.Generator,
) (models.AttemptOut, error) {
	return submitTextAttemptCore(ctx, conn, cfg, sympy, problemID, userAnswerText, activeSeconds, router, nil, nil)
}

func SubmitTextAttemptStream(
	ctx context.Context,
	conn *sql.DB,
	cfg *config.Settings,
	sympy workers.SymPyVerifier,
	problemID int,
	userAnswerText string,
	activeSeconds int,
	router llm.Generator,
	onStage func(string),
	onDelta func(string),
) (models.AttemptOut, error) {
	return submitTextAttemptCore(ctx, conn, cfg, sympy, problemID, userAnswerText, activeSeconds, router, onStage, onDelta)
}

func submitTextAttemptCore(
	ctx context.Context,
	conn *sql.DB,
	cfg *config.Settings,
	sympy workers.SymPyVerifier,
	problemID int,
	userAnswerText string,
	activeSeconds int,
	router llm.Generator,
	onStage func(string),
	onDelta func(string),
) (models.AttemptOut, error) {
	tStart := time.Now()
	prob, err := loadProblemContext(conn, problemID)
	if err != nil {
		return models.AttemptOut{}, err
	}

	variantID := prob.ActiveVariantIndex
	var detOverride *string
	if variantID > 0 {
		var vt, vmd, vnot string
		var vdet sql.NullString
		if conn.QueryRow("SELECT title, problem_markdown, chapter_notation, deterministic_answer_json FROM problem_variants WHERE problem_id = ? AND variant_index = ?", problemID, variantID).
			Scan(&vt, &vmd, &vnot, &vdet) == nil {
			prob.Title = vt
			prob.ProblemMarkdown = vmd
			if vnot != "" {
				prob.ChapterNotation = vnot
			}
			if vdet.Valid {
				s := vdet.String
				detOverride = &s
			}
		}
	}

	// Step 1: Hard dependency gate — Agent 2 MUST be READY first
	if onStage != nil {
		onStage("agent2")
	}
	ref, agent2Trace, err := EnsureAgent2Ready(ctx, conn, cfg, sympy, problemID, variantID, router)
	if err != nil {
		return models.AttemptOut{}, err
	}

	agent2CompletedDt := time.Now().UTC()
	if ref.CompletedAt != nil {
		if dt, ok := db.ParseISO(*ref.CompletedAt); ok {
			agent2CompletedDt = dt
		}
	}
	// Step 2: Strictly enforce agent2_completed_at < agent1_started_at
	agent1StartedDt := time.Now().UTC()
	if !agent1StartedDt.After(agent2CompletedDt) {
		time.Sleep(2 * time.Millisecond)
		agent1StartedDt = time.Now().UTC()
	}

	pipelineTrace := append([]map[string]any{}, agent2Trace...)
	totalCost := 0.0
	for _, s := range agent2Trace {
		if c, ok := s["cost_usd"].(float64); ok {
			totalCost += c
		}
	}
	attemptNumber := prob.FailedAttemptsCurrent + 1
	reviewMode := prob.ReviewMode

	// Step 3: Deterministic-First ($0, <10ms)
	det := TryDeterministicGrade(userAnswerText, prob, ref, detOverride, reviewMode, sympy)
	var attemptID int64
	var verdict string
	var score float64
	var isCorrect bool

	if det.Resolved {
		agent1CompISO := db.UtcNowISO()
		latencyMs := int(time.Since(tStart).Milliseconds())
		pipelineTrace = append(pipelineTrace, map[string]any{
			"step":       "deterministic_grader",
			"status":     "completed",
			"method":     det.Method,
			"model":      "deterministic",
			"verdict":    det.Verdict,
			"score":      det.Score,
			"cost_usd":   0.0,
			"latency_ms": latencyMs,
		})
		traceBytes, _ := json.Marshal(pipelineTrace)
		isCorrInt := 0
		if det.IsCorrect {
			isCorrInt = 1
		}
		var socHint *string
		if !det.IsCorrect {
			s := "Review the governing formula in the right sidebar."
			socHint = &s
		}
		res, ierr := conn.Exec(`
			INSERT INTO attempts (
				problem_id, variant_id, course_id, subtopic_id, attempt_number, review_mode,
				submission_mode, user_answer_text, active_seconds, status, verdict, score, is_correct,
				rubric_breakdown_json, feedback_markdown, socratic_hint, failed_kc_ids_json,
				grader_model, agent2_completed_at, agent1_started_at, agent1_completed_at,
				pipeline_trace_json, total_cost_usd, latency_ms, created_at
			) VALUES (?, ?, ?, ?, ?, ?, 'deterministic', ?, ?, 'graded', ?, ?, ?, '[]', ?, ?, '[]', 'deterministic', ?, ?, ?, ?, ?, ?, ?)
		`,
			problemID, variantID, prob.CourseID, prob.SubtopicID, attemptNumber, reviewMode,
			userAnswerText, activeSeconds, det.Verdict, det.Score, isCorrInt,
			det.FeedbackMarkdown, socHint,
			agent2CompletedDt.Format(time.RFC3339Nano), agent1StartedDt.Format(time.RFC3339Nano), agent1CompISO,
			string(traceBytes), math.Round(totalCost*1e8)/1e8, latencyMs, agent1CompISO,
		)
		if ierr != nil {
			return models.AttemptOut{}, ierr
		}
		attemptID, _ = res.LastInsertId()
		verdict = det.Verdict
		score = det.Score
		isCorrect = det.IsCorrect
	} else {
		if onStage != nil {
			onStage("agent1")
		}
		res, ierr := conn.Exec(`
			INSERT INTO attempts (
				problem_id, variant_id, course_id, subtopic_id, attempt_number, review_mode,
				submission_mode, user_answer_text, active_seconds, status,
				agent2_completed_at, agent1_started_at, created_at
			) VALUES (?, ?, ?, ?, ?, ?, 'worded', ?, ?, 'grading', ?, ?, ?)
		`,
			problemID, variantID, prob.CourseID, prob.SubtopicID, attemptNumber, reviewMode,
			userAnswerText, activeSeconds, agent2CompletedDt.Format(time.RFC3339Nano),
			agent1StartedDt.Format(time.RFC3339Nano), db.UtcNowISO(),
		)
		if ierr != nil {
			return models.AttemptOut{}, ierr
		}
		attemptID, _ = res.LastInsertId()
		attInt := int(attemptID)

		var gradeOut Agent1GradeOutcome
		var agent1Trace map[string]any
		var gerr error
		if onDelta != nil {
			gradeOut, agent1Trace, gerr = StreamGradeWithAgent1(ctx, conn, cfg, prob, ref, userAnswerText, reviewMode, "", &attInt, router, func(d string) error {
				onDelta(d)
				return nil
			})
		} else {
			gradeOut, agent1Trace, gerr = GradeWithAgent1(ctx, conn, cfg, prob, ref, userAnswerText, reviewMode, "", &attInt, router)
		}
		if gerr != nil {
			_, _ = conn.Exec("DELETE FROM attempts WHERE id = ?", attemptID)
			return models.AttemptOut{}, gerr
		}
		pipelineTrace = append(pipelineTrace, agent1Trace)
		totalCost += gradeOut.CostUSD
		latencyMs := int(time.Since(tStart).Milliseconds())

		rbBytes, _ := json.Marshal(gradeOut.RubricBreakdown)
		fkBytes, _ := json.Marshal(gradeOut.FailedKCIDs)
		trBytes, _ := json.Marshal(pipelineTrace)
		isCorrInt := 0
		if gradeOut.IsCorrect {
			isCorrInt = 1
		}
		_, _ = conn.Exec(`
			UPDATE attempts SET
				status = 'graded', verdict = ?, score = ?, is_correct = ?, rubric_breakdown_json = ?,
				error_location = ?, feedback_markdown = ?, socratic_hint = ?,
				failed_kc_ids_json = ?, grader_model = ?, agent1_completed_at = ?,
				pipeline_trace_json = ?, total_cost_usd = ?, latency_ms = ?
			WHERE id = ?
		`,
			gradeOut.Verdict, gradeOut.Score, isCorrInt, string(rbBytes),
			gradeOut.ErrorLocation, gradeOut.FeedbackMarkdown, gradeOut.SocraticHint,
			string(fkBytes), gradeOut.GraderModel, db.UtcNowISO(),
			string(trBytes), math.Round(totalCost*1e8)/1e8, latencyMs, attemptID,
		)
		verdict = gradeOut.Verdict
		score = gradeOut.Score
		isCorrect = gradeOut.IsCorrect
	}

	postGradeUpdates(conn, prob, ref, verdict, score, isCorrect, activeSeconds)
	return LoadAttemptOut(conn, attemptID, ref)
}

func SubmitPhotoStepA(
	ctx context.Context,
	conn *sql.DB,
	cfg *config.Settings,
	sympy workers.SymPyVerifier,
	problemID int,
	imageRelPath string,
	activeSeconds int,
	router llm.Generator,
) (models.AttemptOut, error) {
	prob, err := loadProblemContext(conn, problemID)
	if err != nil {
		return models.AttemptOut{}, err
	}
	var courseNotation string
	_ = conn.QueryRow("SELECT notation_sheet FROM courses WHERE id = ?", prob.CourseID).Scan(&courseNotation)

	variantID := prob.ActiveVariantIndex
	imgAbs := filepath.Join(cfg.ResolvedUploadsDir(), imageRelPath)

	// Run isolated Agent 2 blind solve concurrently with Step A handwriting transcription
	var transData, transTrace map[string]any
	var transErr error
	var ref *ReferenceRow
	var agent2Trace []map[string]any
	var refErr error

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		transData, transTrace, transErr = TranscribeHandwrittenImage(ctx, conn, cfg, courseNotation, prob, imgAbs, router)
	}()
	go func() {
		defer wg.Done()
		ref, agent2Trace, refErr = EnsureAgent2Ready(ctx, conn, cfg, sympy, problemID, variantID, router)
	}()
	wg.Wait()

	if transErr != nil {
		return models.AttemptOut{}, transErr
	}
	if refErr != nil {
		return models.AttemptOut{}, refErr
	}

	trace := append([]map[string]any{transTrace}, agent2Trace...)
	totalCost := 0.0
	for _, s := range trace {
		if c, ok := s["cost_usd"].(float64); ok {
			totalCost += c
		}
	}
	nowISO := db.UtcNowISO()
	compAt := nowISO
	if ref.CompletedAt != nil {
		compAt = *ref.CompletedAt
	}

	extractedFinal, _ := transData["extracted_final_answer"].(string)
	transMD, _ := transData["transcribed_markdown"].(string)
	metaBytes, _ := json.Marshal(map[string]any{
		"diagram_type":    transData["diagram_type"],
		"confidence":      transData["confidence"],
		"uncertain_spans": transData["uncertain_spans"],
	})
	traceBytes, _ := json.Marshal(trace)

	res, err := conn.Exec(`
		INSERT INTO attempts (
			problem_id, variant_id, course_id, subtopic_id, attempt_number, review_mode,
			submission_mode, user_answer_text, uploaded_image_path, transcription_markdown,
			transcription_confirmed, transcription_meta_json, active_seconds, status,
			agent2_completed_at, pipeline_trace_json, total_cost_usd, created_at
		) VALUES (?, ?, ?, ?, ?, ?, 'photo_diagram', ?, ?, ?, 0, ?, ?, 'pending_confirm', ?, ?, ?, ?)
	`,
		problemID, variantID, prob.CourseID, prob.SubtopicID, prob.FailedAttemptsCurrent+1, prob.ReviewMode,
		extractedFinal, imageRelPath, transMD, string(metaBytes), activeSeconds,
		compAt, string(traceBytes), math.Round(totalCost*1e8)/1e8, nowISO,
	)
	if err != nil {
		return models.AttemptOut{}, err
	}
	aid, _ := res.LastInsertId()
	return LoadAttemptOut(conn, aid, ref)
}

func ConfirmPhotoStepB(
	ctx context.Context,
	conn *sql.DB,
	cfg *config.Settings,
	sympy workers.SymPyVerifier,
	attemptID int,
	confirmedTranscriptionMD string,
	activeSeconds int,
	router llm.Generator,
) (models.AttemptOut, error) {
	var probID, variantID, prevActive int
	var reviewMode, priorTraceJSON string
	var uploadedRel sql.NullString
	var priorCost float64
	if err := conn.QueryRow(`
		SELECT problem_id, variant_id, review_mode, uploaded_image_path, active_seconds, pipeline_trace_json, total_cost_usd
		FROM attempts WHERE id = ?
	`, attemptID).Scan(&probID, &variantID, &reviewMode, &uploadedRel, &prevActive, &priorTraceJSON, &priorCost); err != nil {
		return models.AttemptOut{}, fmt.Errorf("Attempt %d not found", attemptID)
	}

	prob, err := loadProblemContext(conn, probID)
	if err != nil {
		return models.AttemptOut{}, err
	}
	ref, _, err := EnsureAgent2Ready(ctx, conn, cfg, sympy, prob.ID, variantID, router)
	if err != nil {
		return models.AttemptOut{}, err
	}

	agent2CompletedDt := time.Now().UTC()
	if ref.CompletedAt != nil {
		if dt, ok := db.ParseISO(*ref.CompletedAt); ok {
			agent2CompletedDt = dt
		}
	}
	agent1StartedDt := time.Now().UTC()
	if !agent1StartedDt.After(agent2CompletedDt) {
		time.Sleep(2 * time.Millisecond)
		agent1StartedDt = time.Now().UTC()
	}

	imgAbs := ""
	if uploadedRel.Valid && uploadedRel.String != "" {
		imgAbs = filepath.Join(cfg.ResolvedUploadsDir(), uploadedRel.String)
	}
	attPtr := &attemptID
	gradeOut, agent1Trace, err := GradeWithAgent1(ctx, conn, cfg, prob, ref, confirmedTranscriptionMD, reviewMode, imgAbs, attPtr, router)
	if err != nil {
		return models.AttemptOut{}, err
	}

	var priorTrace []map[string]any
	_ = json.Unmarshal([]byte(priorTraceJSON), &priorTrace)
	fullTrace := append(priorTrace, agent1Trace)
	effSeconds := prevActive
	if activeSeconds > effSeconds {
		effSeconds = activeSeconds
	}
	totalCost := math.Round((priorCost+gradeOut.CostUSD)*1e8) / 1e8

	rbBytes, _ := json.Marshal(gradeOut.RubricBreakdown)
	fkBytes, _ := json.Marshal(gradeOut.FailedKCIDs)
	trBytes, _ := json.Marshal(fullTrace)
	isCorrInt := 0
	if gradeOut.IsCorrect {
		isCorrInt = 1
	}

	_, _ = conn.Exec(`
		UPDATE attempts SET
			transcription_markdown = ?, transcription_confirmed = 1, active_seconds = ?,
			status = 'graded', verdict = ?, score = ?, is_correct = ?,
			rubric_breakdown_json = ?, error_location = ?, feedback_markdown = ?,
			socratic_hint = ?, failed_kc_ids_json = ?, grader_model = ?,
			agent2_completed_at = ?, agent1_started_at = ?, agent1_completed_at = ?,
			pipeline_trace_json = ?, total_cost_usd = ?
		WHERE id = ?
	`,
		confirmedTranscriptionMD, effSeconds, gradeOut.Verdict, gradeOut.Score, isCorrInt,
		string(rbBytes), gradeOut.ErrorLocation, gradeOut.FeedbackMarkdown,
		gradeOut.SocraticHint, string(fkBytes), gradeOut.GraderModel,
		agent2CompletedDt.Format(time.RFC3339Nano), agent1StartedDt.Format(time.RFC3339Nano), db.UtcNowISO(),
		string(trBytes), totalCost, attemptID,
	)

	postGradeUpdates(conn, prob, ref, gradeOut.Verdict, gradeOut.Score, gradeOut.IsCorrect, effSeconds)
	return LoadAttemptOut(conn, int64(attemptID), ref)
}
