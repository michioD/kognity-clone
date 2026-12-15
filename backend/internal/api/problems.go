package api

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"kognity-backend/internal/db"
	"kognity-backend/internal/difficulty"
	"kognity-backend/internal/drills"
	"kognity-backend/internal/grading"
	"kognity-backend/internal/llm"
	"kognity-backend/internal/mastery"
	"kognity-backend/internal/models"
)

func (s *Server) buildProblemDetail(problemID int, simulateDays float64, variantInfo *grading.VariantResult) (models.ProblemDetailOut, error) {
	var p models.ProblemDetailOut
	var topID, subID sql.NullInt64
	var cropRel, rawText, detJSON, fsrsLast sql.NullString
	var examPts sql.NullFloat64
	var hasFig, conq, solRev int
	var fsrsStab float64

	err := s.readConn().QueryRow(`
		SELECT id, course_id, topic_id, subtopic_id, source_type, title, crop_image_path,
		       has_figure, raw_extracted_text, problem_markdown, ocr_status, chapter_notation,
		       difficulty_tier, estimated_minutes, review_mode, difficulty_elo, exam_points,
		       deterministic_answer_json, earned_credit, fsrs_stability, fsrs_last_reviewed_at,
		       conquered, failed_attempts_current, hints_used_current, steps_revealed_current,
		       solution_revealed, active_variant_index, active_seconds
		FROM problems WHERE id = ?
	`, problemID).Scan(
		&p.ID, &p.CourseID, &topID, &subID, &p.SourceType, &p.Title, &cropRel,
		&hasFig, &rawText, &p.ProblemMarkdown, &p.OCRStatus, &p.ChapterNotation,
		&p.DifficultyTier, &p.EstimatedMinutes, &p.ReviewMode, &p.DifficultyElo, &examPts,
		&detJSON, &p.EarnedCredit, &fsrsStab, &fsrsLast,
		&conq, &p.FailedAttemptsCurrent, &p.HintsUsedCurrent, &p.StepsRevealedCurrent,
		&solRev, &p.ActiveVariantIndex, &p.ActiveSeconds,
	)
	if err != nil {
		return p, err
	}

	if topID.Valid {
		v := topID.Int64
		p.TopicID = &v
		var tTitle string
		if s.readConn().QueryRow("SELECT title FROM topics WHERE id = ?", v).Scan(&tTitle) == nil {
			p.TopicTitle = &tTitle
		}
	}
	if subID.Valid {
		v := subID.Int64
		p.SubtopicID = &v
		var sTitle string
		if s.readConn().QueryRow("SELECT title FROM subtopics WHERE id = ?", v).Scan(&sTitle) == nil {
			p.SubtopicTitle = &sTitle
		}
	}
	_ = s.readConn().QueryRow("SELECT code, title FROM courses WHERE id = ?", p.CourseID).Scan(&p.CourseCode, &p.CourseTitle)

	if cropRel.Valid && cropRel.String != "" {
		u := "/api/uploads/" + cropRel.String
		p.CropImageURL = &u
	}
	p.HasFigure = hasFig != 0
	if examPts.Valid {
		v := examPts.Float64
		p.ExamPoints = &v
	}
	p.Conquered = conq != 0
	p.SolutionRevealed = solRev != 0

	vID := p.ActiveVariantIndex
	if variantInfo != nil {
		vID = variantInfo.VariantID
		p.Title = variantInfo.Title
		p.ProblemMarkdown = variantInfo.ProblemMarkdown
		p.ChapterNotation = variantInfo.ChapterNotation
		p.HasDeterministicGrader = variantInfo.DeterministicAnswerJSON != nil && *variantInfo.DeterministicAnswerJSON != ""
		p.VariantBanner = variantInfo.Banner
	} else {
		if p.ProblemMarkdown == "" {
			p.ProblemMarkdown = rawText.String
		}
		p.HasDeterministicGrader = detJSON.Valid && detJSON.String != ""
	}
	p.ActiveVariantIndex = vID

	var refStatus string
	var refSym int
	var stepsJSON string
	p.ReferenceStatus = "NONE"
	if s.readConn().QueryRow("SELECT status, sympy_verified, steps_json FROM reference_solutions WHERE problem_id = ? AND variant_id = ?", problemID, vID).
		Scan(&refStatus, &refSym, &stepsJSON) == nil {
		p.ReferenceStatus = refStatus
		p.ReferenceSympyVerified = refSym != 0
		if p.StepsRevealedCurrent > 0 {
			var allSteps []map[string]any
			_ = json.Unmarshal([]byte(stepsJSON), &allSteps)
			lim := p.StepsRevealedCurrent
			if lim > len(allSteps) {
				lim = len(allSteps)
			}
			p.RevealedSteps = allSteps[:lim]
		}
	}
	if p.RevealedSteps == nil {
		p.RevealedSteps = []map[string]any{}
	}

	kRows, _ := s.readConn().Query(`
		SELECT kc.id, kc.slug, kc.name, kc.description, kc.notation, kc.mastery_score, pk.role
		FROM problem_kcs pk
		JOIN knowledge_components kc ON kc.id = pk.kc_id
		WHERE pk.problem_id = ?
		ORDER BY CASE pk.role WHEN 'primary' THEN 0 ELSE 1 END, kc.id ASC
	`, problemID)
	if kRows != nil {
		for kRows.Next() {
			var kw models.KeyWordKC
			if kRows.Scan(&kw.KCID, &kw.Slug, &kw.Name, &kw.Description, &kw.Notation, &kw.MasteryScore, &kw.Role) == nil {
				p.KeyWords = append(p.KeyWords, kw)
			}
		}
		_ = kRows.Close()
	}
	if p.KeyWords == nil {
		p.KeyWords = []models.KeyWordKC{}
	}

	rRows, _ := s.readConn().Query(`
		SELECT pr.id, pr.doc_id, pr.label, pr.reading_type, pr.start_page, pr.end_page, pr.start_sec, pr.end_sec, cd.relative_path
		FROM problem_readings pr
		JOIN course_documents cd ON cd.id = pr.doc_id
		WHERE pr.problem_id = ?
		ORDER BY pr.id ASC
	`, problemID)
	if rRows != nil {
		for rRows.Next() {
			var rd models.AssignedReadingOut
			var sp, ep sql.NullInt64
			var ss, es sql.NullFloat64
			if rRows.Scan(&rd.ID, &rd.DocID, &rd.Label, &rd.ReadingType, &sp, &ep, &ss, &es, &rd.SourceFile) == nil {
				if sp.Valid {
					v := sp.Int64
					rd.StartPage = &v
				}
				if ep.Valid {
					v := ep.Int64
					rd.EndPage = &v
				}
				if ss.Valid {
					v := ss.Float64
					rd.StartSec = &v
				}
				if es.Valid {
					v := es.Float64
					rd.EndSec = &v
				}
				switch rd.ReadingType {
				case "pdf_slice", "slides":
					sPg := int64(1)
					if rd.StartPage != nil {
						sPg = *rd.StartPage
					}
					ePg := sPg
					if rd.EndPage != nil {
						ePg = *rd.EndPage
					}
					rd.URL = fmt.Sprintf("/api/materials/%d/slice?start=%d&end=%d", rd.DocID, sPg, ePg)
				case "media":
					rd.URL = fmt.Sprintf("/api/materials/%d/media", rd.DocID)
				default:
					rd.URL = fmt.Sprintf("/api/materials/%d/page/1", rd.DocID)
				}
				p.AssignedReadings = append(p.AssignedReadings, rd)
			}
		}
		_ = rRows.Close()
	}
	if p.AssignedReadings == nil {
		p.AssignedReadings = []models.AssignedReadingOut{}
	}

	sRows, _ := s.readConn().Query(`
		SELECT id FROM problems WHERE course_id = ?
		ORDER BY COALESCE(subtopic_id, 0) ASC,
		         CASE difficulty_tier WHEN 'easy' THEN 0 WHEN 'medium' THEN 1 ELSE 2 END,
		         id ASC
	`, p.CourseID)
	if sRows != nil {
		var seq []int64
		for sRows.Next() {
			var id64 int64
			if sRows.Scan(&id64) == nil {
				seq = append(seq, id64)
			}
		}
		_ = sRows.Close()
		for i, id64 := range seq {
			if int(id64) == problemID {
				if i > 0 {
					v := seq[i-1]
					p.PrevProblemID = &v
				}
				if i+1 < len(seq) {
					v := seq[i+1]
					p.NextProblemID = &v
				}
				break
			}
		}
	}

	if p.SubtopicID != nil {
		subRows, _ := s.readConn().Query(`
			SELECT pr.id, pr.topic_id, pr.subtopic_id, pr.title, pr.source_type, pr.difficulty_tier,
			       pr.estimated_minutes, pr.review_mode, pr.conquered, pr.earned_credit,
			       pr.fsrs_stability, pr.fsrs_last_reviewed_at, pr.retest_due_at,
			       pr.variant_clean_solves, pr.failed_attempts_current, pr.active_seconds,
			       pr.has_figure, COALESCE(rs.status, 'NONE')
			FROM problems pr
			LEFT JOIN reference_solutions rs ON rs.problem_id = pr.id AND rs.variant_id = pr.active_variant_index
			WHERE pr.course_id = ? AND pr.subtopic_id = ?
			ORDER BY CASE pr.difficulty_tier WHEN 'easy' THEN 0 WHEN 'medium' THEN 1 ELSE 2 END, pr.id ASC
		`, p.CourseID, *p.SubtopicID)
		if subRows != nil {
			for subRows.Next() {
				var spID int
				var spTop, spSub sql.NullInt64
				var spTitle, spSrc, spTier, spRevMode, spRefStatus string
				var spEst, spConq, spClean, spFail, spAct, spFig int
				var spEarned, spStab float64
				var spLast, spRetest sql.NullString
				if subRows.Scan(
					&spID, &spTop, &spSub, &spTitle, &spSrc, &spTier,
					&spEst, &spRevMode, &spConq, &spEarned,
					&spStab, &spLast, &spRetest,
					&spClean, &spFail, &spAct,
					&spFig, &spRefStatus,
				) == nil {
					srp := mastery.ComputeRetrievability(spStab, spLast.String, nil, simulateDays)
					sdue, _ := grading.ShouldTriggerVariantReset(spConq != 0, spStab, spLast.String, spEarned, spRetest.String, spClean, simulateDays, nil)
					sLbl := "Unseen"
					if sdue {
						sLbl = "Due for Variant Reset"
					} else if spConq != 0 {
						sLbl = "Conquered"
					} else if spFail > 0 || spAct > 0 {
						sLbl = "In Progress"
					}
					var tPtr, sPtr *int64
					if spTop.Valid {
						v := spTop.Int64
						tPtr = &v
					}
					if spSub.Valid {
						v := spSub.Int64
						sPtr = &v
					}
					p.SubtopicProblems = append(p.SubtopicProblems, models.ProblemListItem{
						ID:                    spID,
						CourseID:              p.CourseID,
						TopicID:               tPtr,
						SubtopicID:            sPtr,
						Title:                 spTitle,
						SourceType:            spSrc,
						DifficultyTier:        spTier,
						EstimatedMinutes:      spEst,
						ReviewMode:            spRevMode,
						Conquered:             spConq != 0,
						EarnedCredit:          spEarned,
						Retrievability:        srp,
						LiveMastery:           math.Round(spEarned*srp*10000) / 10000,
						DueForVariantReset:    sdue,
						StatusLabel:           sLbl,
						FailedAttemptsCurrent: spFail,
						ActiveSeconds:         spAct,
						HasFigure:             spFig != 0,
						ReferenceStatus:       spRefStatus,
					})
				}
			}
			_ = subRows.Close()
		}
	}
	if p.SubtopicProblems == nil {
		p.SubtopicProblems = []models.ProblemListItem{}
	}

	rp := mastery.ComputeRetrievability(fsrsStab, fsrsLast.String, nil, simulateDays)
	p.Retrievability = rp
	p.LiveMastery = float64(int(p.EarnedCredit*rp*10000+0.5)) / 10000.0
	p.HintGateUnlocked, p.HintTiersUnlocked = grading.ComputeHintGate(p.FailedAttemptsCurrent, p.HintsUsedCurrent, p.StepsRevealedCurrent)
	return p, nil
}

func (s *Server) handleGetProblem(w http.ResponseWriter, r *http.Request) {
	pid, err := strconv.Atoi(r.PathValue("problem_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid problem_id")
		return
	}
	lazyOCR := queryBool(r, "lazy_ocr", true)
	simDays := queryFloat(r, "simulate_days", 0.0, 0.0, 30.0)

	var ocrStatus string
	if err := s.readConn().QueryRow("SELECT ocr_status FROM problems WHERE id = ?", pid).Scan(&ocrStatus); err != nil {
		writeError(w, http.StatusNotFound, "Problem not found")
		return
	}
	if lazyOCR && ocrStatus == "pending" {
		s.triggerOCRAsync(pid)
	}

	vInfo, err := grading.ActivateOrGenerateVariant(r.Context(), s.DB, s.Cfg, pid, false, simDays, s.Router)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	detail, err := s.buildProblemDetail(pid, simDays, &vInfo)
	if err != nil {
		writeError(w, http.StatusNotFound, "Problem not found")
		return
	}
	if detail.ReferenceStatus != "READY" && !detail.Conquered {
		s.triggerSolveAsync(pid, vInfo.VariantID)
	}
	if detail.NextProblemID != nil {
		s.triggerOCRAsync(int(*detail.NextProblemID))
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handlePrefetchProblem(w http.ResponseWriter, r *http.Request) {
	pid, err := strconv.Atoi(r.PathValue("problem_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid problem_id")
		return
	}
	var varIdx int
	var ocrStatus string
	if err := s.DB.QueryRow("SELECT active_variant_index, ocr_status FROM problems WHERE id = ?", pid).Scan(&varIdx, &ocrStatus); err != nil {
		writeError(w, http.StatusNotFound, "Problem not found")
		return
	}
	if ocrStatus == "pending" {
		_, _, _ = llm.ConvertProblemCropLocalOCR(r.Context(), s.DB, s.Cfg, pid, false)
	}
	ref, trace, err := grading.SolveProblemBlind(r.Context(), s.DB, s.Cfg, s.SymPy, pid, varIdx, false, s.Router)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         ref.Status,
		"model_used":     ref.ModelUsed,
		"thinking_level": ref.ThinkingLevel,
		"sympy_verified": ref.SympyVerified,
		"pipeline_trace": trace,
	})
}

func (s *Server) handleVariantProblem(w http.ResponseWriter, r *http.Request) {
	pid, err := strconv.Atoi(r.PathValue("problem_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid problem_id")
		return
	}
	vInfo, err := grading.ActivateOrGenerateVariant(r.Context(), s.DB, s.Cfg, pid, true, 0.0, s.Router)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	detail, err := s.buildProblemDetail(pid, 0.0, &vInfo)
	if err != nil {
		writeError(w, http.StatusNotFound, "Problem not found")
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleRevealProblem(w http.ResponseWriter, r *http.Request) {
	pid, err := strconv.Atoi(r.PathValue("problem_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid problem_id")
		return
	}
	var varIdx int
	if err := s.DB.QueryRow("SELECT active_variant_index FROM problems WHERE id = ?", pid).Scan(&varIdx); err != nil {
		writeError(w, http.StatusNotFound, "Problem not found")
		return
	}
	ref, trace, err := grading.SolveProblemBlind(r.Context(), s.DB, s.Cfg, s.SymPy, pid, varIdx, false, s.Router)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, _ = s.DB.Exec("UPDATE problems SET solution_revealed = 1, earned_credit = MIN(CASE WHEN conquered=1 THEN earned_credit ELSE 0.25 END, 0.25) WHERE id = ?", pid)
	var steps []map[string]any
	_ = json.Unmarshal([]byte(ref.StepsJSON), &steps)
	if steps == nil {
		steps = []map[string]any{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"solution_markdown": ref.SolutionMarkdown,
		"steps":             steps,
		"final_answer":      ref.FinalAnswer,
		"sympy_verified":    ref.SympyVerified,
		"model_used":        ref.ModelUsed,
		"pipeline_trace":    trace,
	})
}

func (s *Server) handleCreateManualProblem(w http.ResponseWriter, r *http.Request) {
	var req models.ManualProblemCreate
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	var cid int
	if err := s.DB.QueryRow("SELECT id FROM courses WHERE id = ?", req.CourseID).Scan(&cid); err != nil {
		writeError(w, http.StatusNotFound, "Course not found")
		return
	}
	var subID, topicID sql.NullInt64
	if req.SubtopicID == nil {
		_ = s.DB.QueryRow("SELECT id, topic_id FROM subtopics WHERE course_id = ? ORDER BY id ASC LIMIT 1", req.CourseID).Scan(&subID, &topicID)
	} else {
		subID = sql.NullInt64{Int64: *req.SubtopicID, Valid: true}
		_ = s.DB.QueryRow("SELECT topic_id FROM subtopics WHERE id = ?", *req.SubtopicID).Scan(&topicID)
	}
	kcSpan := len(req.KCSlugs)
	if kcSpan < 1 {
		kcSpan = 1
	}
	cold := difficulty.ScoreProblemColdStart(req.ProblemMarkdown, false, kcSpan, nil)
	tier := cold.DifficultyTier
	calibrated := 0
	if req.DifficultyTier != nil && (*req.DifficultyTier == "easy" || *req.DifficultyTier == "medium" || *req.DifficultyTier == "hard") {
		tier = *req.DifficultyTier
		calibrated = 1
	}
	estMin := cold.EstimatedMinutes
	if req.EstimatedMinutes != nil && *req.EstimatedMinutes > 0 {
		estMin = *req.EstimatedMinutes
	}
	var detJSON sql.NullString
	if req.CanonicalAnswer != nil && strings.TrimSpace(*req.CanonicalAnswer) != "" {
		b, _ := json.Marshal(map[string]any{"canonical": strings.TrimSpace(*req.CanonicalAnswer), "grader_type": "exact_string"})
		detJSON = sql.NullString{String: string(b), Valid: true}
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("manual:%d:%s:%s", req.CourseID, req.Title, req.ProblemMarkdown)))
	srcHash := hex.EncodeToString(sum[:])[:32]
	nowISO := db.UtcNowISO()

	res, err := s.DB.Exec(`
		INSERT INTO problems (
			course_id, topic_id, subtopic_id, source_type, title, problem_markdown,
			ocr_status, chapter_notation, difficulty_tier, estimated_minutes, review_mode,
			difficulty_score, difficulty_elo, difficulty_calibrated, deterministic_answer_json,
			source_hash, created_at, updated_at
		) VALUES (?, ?, ?, 'manual_text', ?, ?, 'not_needed', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, req.CourseID, topicID, subID, strings.TrimSpace(req.Title), req.ProblemMarkdown,
		req.ChapterNotation, tier, estMin, cold.ReviewMode, cold.DifficultyScore,
		difficulty.TierToBaseElo(tier), calibrated, detJSON, srcHash, nowISO, nowISO)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	pid, _ := res.LastInsertId()
	for _, ks := range req.KCSlugs {
		var kid int
		if s.DB.QueryRow("SELECT id FROM knowledge_components WHERE course_id = ? AND slug = ?", req.CourseID, ks).Scan(&kid) == nil {
			_, _ = s.DB.Exec("INSERT OR IGNORE INTO problem_kcs (problem_id, kc_id, role) VALUES (?, ?, 'primary')", pid, kid)
		}
	}
	_ = mastery.RecomputeCourseRollups(s.DB, req.CourseID, 0.0)
	writeJSON(w, http.StatusOK, map[string]any{"id": pid, "title": req.Title, "difficulty_tier": tier, "estimated_minutes": estMin})
}

func (s *Server) handleCreateManualCrop(w http.ResponseWriter, r *http.Request) {
	var req models.ManualCropCreate
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	var courseID int
	var relPath, absPath, fileType, courseSlug string
	if err := s.DB.QueryRow(`
		SELECT cd.course_id, cd.relative_path, cd.abs_path, cd.file_type, c.slug
		FROM course_documents cd JOIN courses c ON c.id = cd.course_id
		WHERE cd.id = ?
	`, req.DocID).Scan(&courseID, &relPath, &absPath, &fileType, &courseSlug); err != nil || fileType != "pdf" {
		writeError(w, http.StatusNotFound, "PDF document not found")
		return
	}
	titleStr := ""
	if req.Title != nil {
		titleStr = *req.Title
	}
	crop, err := s.PDFHelper.CropManualRegion(absPath, courseSlug, relPath, s.Cfg.ResolvedCropsDir(), req.PageNumber, req.X0, req.Y0, req.X1, req.Y1, titleStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var subID, topicID sql.NullInt64
	if req.SubtopicID != nil {
		subID = sql.NullInt64{Int64: *req.SubtopicID, Valid: true}
		_ = s.DB.QueryRow("SELECT topic_id FROM subtopics WHERE id = ?", *req.SubtopicID).Scan(&topicID)
	} else {
		_ = s.DB.QueryRow("SELECT id, topic_id FROM subtopics WHERE course_id = ? ORDER BY id ASC LIMIT 1", courseID).Scan(&subID, &topicID)
	}

	cold := difficulty.ScoreProblemColdStart(crop.RawText, crop.HasFigure, 1, nil)
	nowISO := db.UtcNowISO()
	hasFig := 0
	if crop.HasFigure {
		hasFig = 1
	}
	res, err := s.DB.Exec(`
		INSERT OR IGNORE INTO problems (
			course_id, topic_id, subtopic_id, source_type, source_doc_id, source_page,
			title, crop_image_path, has_figure, raw_extracted_text, ocr_status,
			difficulty_tier, estimated_minutes, review_mode, difficulty_score, difficulty_elo,
			exam_points, subpart_count, source_hash, created_at, updated_at
		) VALUES (?, ?, ?, 'manual_snip', ?, ?, ?, ?, ?, ?, 'pending', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, courseID, topicID, subID, req.DocID, crop.PageNumber, crop.Title, crop.CropRelPath,
		hasFig, crop.RawText, cold.DifficultyTier, cold.EstimatedMinutes, cold.ReviewMode,
		cold.DifficultyScore, difficulty.TierToBaseElo(cold.DifficultyTier), cold.ExamPoints,
		cold.SubpartCount, crop.SourceHash, nowISO, nowISO)
	var pid int64
	if err == nil {
		if aff, _ := res.RowsAffected(); aff > 0 {
			pid, _ = res.LastInsertId()
		}
	}
	if pid == 0 {
		_ = s.DB.QueryRow("SELECT id FROM problems WHERE course_id = ? AND source_hash = ?", courseID, crop.SourceHash).Scan(&pid)
	}
	_ = mastery.RecomputeCourseRollups(s.DB, courseID, 0.0)
	runOCR := req.RunOCRNow == nil || *req.RunOCRNow
	if runOCR && pid > 0 {
		_, _, _ = llm.ConvertProblemCropLocalOCR(r.Context(), s.DB, s.Cfg, int(pid), false)
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": pid, "title": crop.Title, "difficulty_tier": cold.DifficultyTier, "estimated_minutes": cold.EstimatedMinutes})
}

func (s *Server) handleGenerateDrills(w http.ResponseWriter, r *http.Request) {
	var req models.DrillGenerateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	var courseID int
	if err := s.DB.QueryRow("SELECT id FROM courses WHERE slug = ?", req.CourseSlug).Scan(&courseID); err != nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("Course '%s' not found", req.CourseSlug))
		return
	}
	subSlug := ""
	if req.SubtopicSlug != nil {
		subSlug = *req.SubtopicSlug
	}
	genDrills, err := drills.GenerateDrills(req.CourseSlug, subSlug, req.DifficultyTier, req.Count, req.Seed)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	subMap := make(map[string][2]int64)
	if sRows, err := s.DB.Query("SELECT id, topic_id, slug FROM subtopics WHERE course_id = ?", courseID); err == nil {
		for sRows.Next() {
			var sid, tid int64
			var sl string
			if sRows.Scan(&sid, &tid, &sl) == nil {
				subMap[sl] = [2]int64{sid, tid}
			}
		}
		_ = sRows.Close()
	}
	kcMap := make(map[string]int64)
	if kRows, err := s.DB.Query("SELECT id, slug FROM knowledge_components WHERE course_id = ?", courseID); err == nil {
		for kRows.Next() {
			var kid int64
			var sl string
			if kRows.Scan(&kid, &sl) == nil {
				kcMap[sl] = kid
			}
		}
		_ = kRows.Close()
	}

	nowISO := db.UtcNowISO()
	created := []map[string]any{}
	for _, d := range genDrills {
		var subID, topicID sql.NullInt64
		if ids, ok := subMap[d.SubtopicSlug]; ok {
			subID = sql.NullInt64{Int64: ids[0], Valid: true}
			topicID = sql.NullInt64{Int64: ids[1], Valid: true}
		}
		detJSON, _ := json.Marshal(d.DeterministicAnswer)
		stepsJSON, _ := json.Marshal(d.Steps)
		equivJSON, _ := json.Marshal(d.AcceptableEquivalents)
		rubricJSON, _ := json.Marshal(d.Rubric)

		res, ierr := s.DB.Exec(`
			INSERT OR IGNORE INTO problems (
				course_id, topic_id, subtopic_id, source_type, title, problem_markdown,
				ocr_status, chapter_notation, difficulty_tier, estimated_minutes, review_mode,
				difficulty_score, difficulty_elo, difficulty_calibrated, deterministic_answer_json,
				drill_family, source_hash, created_at, updated_at
			) VALUES (?, ?, ?, 'drill', ?, ?, 'not_needed', ?, ?, ?, 'full', ?, ?, 1, ?, ?, ?, ?, ?)
		`, courseID, topicID, subID, d.Title, d.ProblemMarkdown, d.ChapterNotation, d.DifficultyTier,
			d.EstimatedMinutes, d.DifficultyScore, difficulty.TierToBaseElo(d.DifficultyTier),
			string(detJSON), d.DrillFamily, d.SourceHash, nowISO, nowISO)
		if ierr == nil {
			if aff, _ := res.RowsAffected(); aff > 0 {
				pid, _ := res.LastInsertId()
				for _, ks := range d.KCSlugs {
					if kid, ok := kcMap[ks]; ok {
						_, _ = s.DB.Exec("INSERT OR IGNORE INTO problem_kcs (problem_id, kc_id, role) VALUES (?, ?, 'primary')", pid, kid)
					}
				}
				_, _ = s.DB.Exec(`
					INSERT OR IGNORE INTO reference_solutions (
						problem_id, variant_id, status, model_used, thinking_level, solution_markdown,
						steps_json, final_answer, acceptable_equivalents_json, rubric_json,
						sympy_code, sympy_verified, sympy_stdout, completed_at, created_at
					) VALUES (?, 0, 'READY', 'deterministic-generator', 'none', ?, ?, ?, ?, ?, ?, 1, 'VERIFIED: OK', ?, ?)
				`, pid, d.SolutionMarkdown, string(stepsJSON), d.FinalAnswer, string(equivJSON),
					string(rubricJSON), d.SympyCode, nowISO, nowISO)
				created = append(created, map[string]any{"id": pid, "title": d.Title, "difficulty_tier": d.DifficultyTier, "estimated_minutes": d.EstimatedMinutes})
			}
		}
	}
	_ = mastery.RecomputeCourseRollups(s.DB, courseID, 0.0)
	writeJSON(w, http.StatusOK, created)
}

func (s *Server) handleConvertBankOCR(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 25, 1, 100)
	cidRaw := r.URL.Query().Get("course_id")

	var rows *sql.Rows
	var err error
	if cidRaw != "" {
		cid, cerr := strconv.Atoi(cidRaw)
		if cerr != nil {
			writeError(w, http.StatusBadRequest, "Invalid course_id")
			return
		}
		rows, err = s.DB.Query("SELECT id FROM problems WHERE course_id = ? AND ocr_status IN ('pending','fallback_text') LIMIT ?", cid, limit)
	} else {
		rows, err = s.DB.Query("SELECT id FROM problems WHERE ocr_status IN ('pending','fallback_text') LIMIT ?", limit)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var pids []int
	for rows.Next() {
		var id int
		if rows.Scan(&id) == nil {
			pids = append(pids, id)
		}
	}
	_ = rows.Close()

	done, fallback := 0, 0
	for _, pid := range pids {
		_, st, _ := llm.ConvertProblemCropLocalOCR(r.Context(), s.DB, s.Cfg, pid, true)
		if st == "done" {
			done++
		} else {
			fallback++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"processed": len(pids), "ocr_done": done, "fallback_text": fallback})
}

func (s *Server) handleCalibrateBatch(w http.ResponseWriter, r *http.Request) {
	var cidPtr *int
	if cidRaw := r.URL.Query().Get("course_id"); cidRaw != "" {
		cid, err := strconv.Atoi(cidRaw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "Invalid course_id")
			return
		}
		cidPtr = &cid
	}
	res, err := grading.CalibrateUnscoredBankBatch(r.Context(), s.DB, cidPtr, 25, s.Router)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}
