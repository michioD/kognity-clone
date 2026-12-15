package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"kognity-backend/internal/db"
	"kognity-backend/internal/grading"
	"kognity-backend/internal/mastery"
	"kognity-backend/internal/models"
)

var slugSanitizeRe = regexp.MustCompile(`[^a-z0-9-]+`)

func slugify(raw string) string {
	s := slugSanitizeRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(raw)), "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "custom-course"
	}
	return s
}

func (s *Server) resolveCourseRow(idOrSlug string) (id int, slug, code, title, desc, srcFolder, notation string, ok bool) {
	if num, err := strconv.Atoi(idOrSlug); err == nil {
		err = s.readConn().QueryRow(`
			SELECT id, slug, code, title, description, source_folder, notation_sheet
			FROM courses WHERE id = ?
		`, num).Scan(&id, &slug, &code, &title, &desc, &srcFolder, &notation)
		if err == nil {
			return id, slug, code, title, desc, srcFolder, notation, true
		}
	}
	err := s.readConn().QueryRow(`
		SELECT id, slug, code, title, description, source_folder, notation_sheet
		FROM courses WHERE slug = ?
	`, idOrSlug).Scan(&id, &slug, &code, &title, &desc, &srcFolder, &notation)
	return id, slug, code, title, desc, srcFolder, notation, err == nil
}

func (s *Server) handleListCourses(w http.ResponseWriter, r *http.Request) {
	simDays := queryFloat(r, "simulate_days", 0.0, 0.0, 30.0)
	courses, err := mastery.GetCourseRollupsFast(s.readConn(), simDays)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, courses)
}

var errCourseTitleRequired = errors.New("course name is required")

func (s *Server) createCourse(req models.CourseCreateRequest) (id int, slug string, err error) {
	code, title := strings.TrimSpace(req.Code), strings.TrimSpace(req.Title)
	if title == "" {
		if code == "" {
			return 0, "", errCourseTitleRequired
		}
		title = code + " Course"
	}
	base := slugify(title)
	if code != "" {
		base = slugify(code)
	}
	now := db.UtcNowISO()
	slug = base
	for suffix := 2; ; suffix++ {
		err = s.DB.QueryRow(`INSERT INTO courses (slug, code, title, description, source_folder, notation_sheet, created_at, updated_at)
			VALUES (?, ?, ?, ?, '', ?, ?, ?) ON CONFLICT(slug) DO NOTHING RETURNING id`,
			slug, strings.ToUpper(code), title, req.Description, req.NotationSheet, now, now).Scan(&id)
		if !errors.Is(err, sql.ErrNoRows) {
			return id, slug, err
		}
		slug = fmt.Sprintf("%s-%d", base, suffix)
	}
}

func (s *Server) handleCreateCourse(w http.ResponseWriter, r *http.Request) {
	var req models.CourseCreateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	courseID, _, err := s.createCourse(req)
	if errors.Is(err, errCourseTitleRequired) {
		writeError(w, http.StatusBadRequest, "Course name is required")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not create course")
		return
	}

	_ = mastery.RecomputeCourseRollups(s.DB, courseID, 0.0)

	courses, _ := mastery.GetCourseRollupsFast(s.DB, 0.0)
	for _, c := range courses {
		if c.ID == courseID {
			writeJSON(w, http.StatusOK, c)
			return
		}
	}
	writeError(w, http.StatusInternalServerError, "Course created but lookup failed")
}

func (s *Server) handleGetCourseAccordion(w http.ResponseWriter, r *http.Request) {
	idOrSlug := r.PathValue("course_id_or_slug")
	courseID, slug, code, title, desc, srcFolder, notation, ok := s.resolveCourseRow(idOrSlug)
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("Course '%s' not found", idOrSlug))
		return
	}
	simDays := queryFloat(r, "simulate_days", 0.0, 0.0, 30.0)

	type tRow struct {
		id, orderIdx      int
		slug, title, desc string
	}
	var topics []tRow
	tRows, _ := s.readConn().Query("SELECT id, slug, title, description, order_index FROM topics WHERE course_id = ? ORDER BY order_index ASC, id ASC", courseID)
	if tRows != nil {
		for tRows.Next() {
			var t tRow
			if tRows.Scan(&t.id, &t.slug, &t.title, &t.desc, &t.orderIdx) == nil {
				topics = append(topics, t)
			}
		}
		_ = tRows.Close()
	}

	type sRow struct {
		id, topicID, orderIdx, activeSec int
		slug, title, desc, formula       string
	}
	var subs []sRow
	sRows, _ := s.readConn().Query("SELECT id, topic_id, slug, title, description, order_index, formula_notes, active_seconds FROM subtopics WHERE course_id = ? ORDER BY order_index ASC, id ASC", courseID)
	if sRows != nil {
		for sRows.Next() {
			var st sRow
			if sRows.Scan(&st.id, &st.topicID, &st.slug, &st.title, &st.desc, &st.orderIdx, &st.formula, &st.activeSec) == nil {
				subs = append(subs, st)
			}
		}
		_ = sRows.Close()
	}

	type pRow struct {
		id, estMin, failedCurr, activeSec, hasFig, conq, cleanSolves int
		topicID, subtopicID                                          sql.NullInt64
		title, srcType, tier, reviewMode, refStatus                  string
		earnedCredit, fsrsStab                                       float64
		fsrsLast, retestDue                                          sql.NullString
	}
	var probs []pRow
	probsBySub := make(map[int][]pRow)
	pRows, _ := s.readConn().Query(`
		SELECT p.id, p.topic_id, p.subtopic_id, p.title, p.source_type, p.difficulty_tier,
		       p.estimated_minutes, p.review_mode, p.conquered, p.earned_credit,
		       p.fsrs_stability, p.fsrs_last_reviewed_at, p.retest_due_at,
		       p.variant_clean_solves, p.failed_attempts_current, p.active_seconds,
		       p.has_figure, COALESCE(rs.status, 'NONE')
		FROM problems p
		LEFT JOIN reference_solutions rs ON rs.problem_id = p.id AND rs.variant_id = p.active_variant_index
		WHERE p.course_id = ?
		ORDER BY CASE p.difficulty_tier WHEN 'easy' THEN 0 WHEN 'medium' THEN 1 ELSE 2 END, p.id ASC
	`, courseID)
	if pRows != nil {
		for pRows.Next() {
			var p pRow
			if pRows.Scan(
				&p.id, &p.topicID, &p.subtopicID, &p.title, &p.srcType, &p.tier,
				&p.estMin, &p.reviewMode, &p.conq, &p.earnedCredit,
				&p.fsrsStab, &p.fsrsLast, &p.retestDue,
				&p.cleanSolves, &p.failedCurr, &p.activeSec,
				&p.hasFig, &p.refStatus,
			) == nil {
				probs = append(probs, p)
				if p.subtopicID.Valid {
					probsBySub[int(p.subtopicID.Int64)] = append(probsBySub[int(p.subtopicID.Int64)], p)
				}
			}
		}
		_ = pRows.Close()
	}

	subsByTopic := make(map[int][]models.SubtopicSummary)
	var cTotW, cWSum float64
	var cEC, cET, cMC, cMT, cHC, cHT, cAct int

	for _, st := range subs {
		stProbs := probsBySub[st.id]
		var masteryInputs []mastery.ProblemMasteryRow
		pActSum := 0
		var probItems []models.ProblemListItem

		for _, p := range stProbs {
			pActSum += p.activeSec
			masteryInputs = append(masteryInputs, mastery.ProblemMasteryRow{
				ID:                 p.id,
				DifficultyTier:     p.tier,
				Conquered:          p.conq != 0,
				EarnedCredit:       p.earnedCredit,
				FSRSStability:      p.fsrsStab,
				FSRSLastReviewedAt: p.fsrsLast.String,
				ActiveSeconds:      p.activeSec,
			})

			rp := mastery.ComputeRetrievability(p.fsrsStab, p.fsrsLast.String, nil, simDays)
			dueReset, _ := grading.ShouldTriggerVariantReset(p.conq != 0, p.fsrsStab, p.fsrsLast.String, p.earnedCredit, p.retestDue.String, p.cleanSolves, simDays, nil)
			statusLbl := "Unseen"
			if dueReset {
				statusLbl = "Due for Variant Reset"
			} else if p.conq != 0 {
				statusLbl = "Conquered"
			} else if p.failedCurr > 0 || p.activeSec > 0 {
				statusLbl = "In Progress"
			}

			var topPtr, subPtr *int64
			if p.topicID.Valid {
				v := p.topicID.Int64
				topPtr = &v
			}
			if p.subtopicID.Valid {
				v := p.subtopicID.Int64
				subPtr = &v
			}
			probItems = append(probItems, models.ProblemListItem{
				ID:                    p.id,
				CourseID:              courseID,
				TopicID:               topPtr,
				SubtopicID:            subPtr,
				Title:                 p.title,
				SourceType:            p.srcType,
				DifficultyTier:        p.tier,
				EstimatedMinutes:      p.estMin,
				ReviewMode:            p.reviewMode,
				Conquered:             p.conq != 0,
				EarnedCredit:          p.earnedCredit,
				Retrievability:        rp,
				LiveMastery:           math.Round(p.earnedCredit*rp*10000) / 10000,
				DueForVariantReset:    dueReset,
				StatusLabel:           statusLbl,
				FailedAttemptsCurrent: p.failedCurr,
				ActiveSeconds:         p.activeSec,
				HasFigure:             p.hasFig != 0,
				ReferenceStatus:       p.refStatus,
			})
		}
		if probItems == nil {
			probItems = []models.ProblemListItem{}
		}

		stStats := mastery.ComputeSubtopicMastery(masteryInputs, simDays, nil)
		stAct := st.activeSec
		if pActSum > stAct {
			stAct = pActSum
		}

		subsByTopic[st.topicID] = append(subsByTopic[st.topicID], models.SubtopicSummary{
			ID:              st.id,
			CourseID:        courseID,
			TopicID:         st.topicID,
			Slug:            st.slug,
			Title:           st.title,
			Description:     st.desc,
			OrderIndex:      st.orderIdx,
			FormulaNotes:    st.formula,
			MasteryPct:      stStats.MasteryPct,
			StrengthColor:   mastery.MasteryColor(stStats.MasteryPct),
			HoursSpent:      math.Round(float64(stAct)/3600.0*100) / 100,
			ActiveSeconds:   stAct,
			EasyConquered:   stStats.EasyConquered,
			EasyTotal:       stStats.EasyTotal,
			MediumConquered: stStats.MediumConquered,
			MediumTotal:     stStats.MediumTotal,
			HardConquered:   stStats.HardConquered,
			HardTotal:       stStats.HardTotal,
			Problems:        probItems,
			TotalWeight:     stStats.TotalWeight,
		})
	}

	var topicItems []models.TopicAccordionItem
	for _, t := range topics {
		childSubs := subsByTopic[t.id]
		if childSubs == nil {
			childSubs = []models.SubtopicSummary{}
		}
		var tW, tWSum float64
		var ec, et, mc, mt, hc, ht, act int
		for _, ch := range childSubs {
			tW += ch.TotalWeight
			tWSum += ch.MasteryPct * ch.TotalWeight
			ec += ch.EasyConquered
			et += ch.EasyTotal
			mc += ch.MediumConquered
			mt += ch.MediumTotal
			hc += ch.HardConquered
			ht += ch.HardTotal
			act += ch.ActiveSeconds
		}
		tPct := 0.0
		if tW > 0 {
			tPct = math.Round((tWSum/tW)*100) / 100
		}
		cTotW += tW
		cWSum += tPct * tW
		cEC += ec
		cET += et
		cMC += mc
		cMT += mt
		cHC += hc
		cHT += ht
		cAct += act

		topicItems = append(topicItems, models.TopicAccordionItem{
			ID:              t.id,
			CourseID:        courseID,
			Slug:            t.slug,
			Title:           t.title,
			Description:     t.desc,
			OrderIndex:      t.orderIdx,
			MasteryPct:      tPct,
			StrengthColor:   mastery.MasteryColor(tPct),
			HoursSpent:      math.Round(float64(act)/3600.0*100) / 100,
			EasyConquered:   ec,
			EasyTotal:       et,
			MediumConquered: mc,
			MediumTotal:     mt,
			HardConquered:   hc,
			HardTotal:       ht,
			Subtopics:       childSubs,
		})
	}
	if topicItems == nil {
		topicItems = []models.TopicAccordionItem{}
	}

	coursePct := 0.0
	if cTotW > 0 {
		coursePct = math.Round((cWSum/cTotW)*100) / 100
	}

	var docs []models.CourseDocumentOut
	dRows, _ := s.readConn().Query("SELECT id, course_id, relative_path, file_type, page_count, size_bytes, toc_json, ingested_at, sha256 FROM course_documents WHERE course_id = ? ORDER BY relative_path ASC", courseID)
	if dRows != nil {
		for dRows.Next() {
			var d models.CourseDocumentOut
			var tocJSON string
			if dRows.Scan(&d.ID, &d.CourseID, &d.RelativePath, &d.FileType, &d.PageCount, &d.SizeBytes, &tocJSON, &d.IngestedAt, &d.SHA256) == nil {
				_ = json.Unmarshal([]byte(tocJSON), &d.TOC)
				if d.TOC == nil {
					d.TOC = []map[string]any{}
				}
				docs = append(docs, d)
			}
		}
		_ = dRows.Close()
	}
	if docs == nil {
		docs = []models.CourseDocumentOut{}
	}

	quickCredits, err := mastery.QuickPracticeCredits(s.readConn())
	if err != nil {
		writeError(w, 500, "Could not calculate course mastery")
		return
	}
	writeJSON(w, http.StatusOK, models.CourseAccordionDetail{
		CourseSummary: mastery.WithQuickPracticeCredit(models.CourseSummary{
			ID:              courseID,
			Slug:            slug,
			Code:            code,
			Title:           title,
			Description:     desc,
			SourceFolder:    srcFolder,
			MasteryPct:      coursePct,
			HoursSpent:      math.Round(float64(cAct)/3600.0*100) / 100,
			FileCount:       len(docs),
			ProblemCount:    len(probs),
			EasyConquered:   cEC,
			EasyTotal:       cET,
			MediumConquered: cMC,
			MediumTotal:     cMT,
			HardConquered:   cHC,
			HardTotal:       cHT,
		}, quickCredits),
		NotationSheet: notation,
		Topics:        topicItems,
		Documents:     docs,
	})
}

func (s *Server) handleUpdateCourse(w http.ResponseWriter, r *http.Request) {
	idOrSlug := r.PathValue("course_id_or_slug")
	courseID, _, curCode, curTitle, _, _, _, ok := s.resolveCourseRow(idOrSlug)
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("Course '%s' not found", idOrSlug))
		return
	}
	var req models.CourseUpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	newCode := curCode
	if req.Code != nil {
		newCode = strings.ToUpper(strings.TrimSpace(*req.Code))
	}
	newTitle := curTitle
	if req.Title != nil {
		t := strings.TrimSpace(*req.Title)
		if t == "" {
			writeError(w, http.StatusBadRequest, "Course title cannot be empty")
			return
		}
		newTitle = t
	}
	if req.ExamDate != nil && *req.ExamDate != "" {
		if _, err := time.Parse(time.DateOnly, *req.ExamDate); err != nil {
			writeError(w, 400, "Enter a valid exam date")
			return
		}
	}
	tx, err := s.DB.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, 500, "Could not update course")
		return
	}
	defer tx.Rollback()
	if _, err = tx.Exec("UPDATE courses SET code = ?, title = ?, updated_at = ? WHERE id = ?", newCode, newTitle, db.UtcNowISO(), courseID); err == nil && req.ExamDate != nil {
		_, err = tx.Exec(`INSERT INTO study_exams VALUES (?,?) ON CONFLICT(course_id) DO UPDATE SET exam_date=excluded.exam_date`, courseID, *req.ExamDate)
	}
	if err != nil || tx.Commit() != nil {
		writeError(w, 500, "Could not update course")
		return
	}

	courses, _ := mastery.GetCourseRollupsFast(s.DB, 0.0)
	for _, c := range courses {
		if c.ID == courseID {
			writeJSON(w, http.StatusOK, c)
			return
		}
	}
	writeError(w, http.StatusNotFound, "Course not found after update")
}

func (s *Server) handleDeleteCourse(w http.ResponseWriter, r *http.Request) {
	idOrSlug := r.PathValue("course_id_or_slug")
	courseID, _, _, _, _, _, _, ok := s.resolveCourseRow(idOrSlug)
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("Course '%s' not found", idOrSlug))
		return
	}
	_, _ = s.DB.Exec("DELETE FROM course_passages_fts WHERE course_id = ?", courseID)
	_, _ = s.DB.Exec(`
		DELETE FROM mastery_rollups
		WHERE (entity_type = 'course' AND entity_id = ?)
		   OR (entity_type = 'topic' AND entity_id IN (SELECT id FROM topics WHERE course_id = ?))
		   OR (entity_type = 'subtopic' AND entity_id IN (SELECT id FROM subtopics WHERE course_id = ?))
	`, courseID, courseID, courseID)
	_, _ = s.DB.Exec("DELETE FROM courses WHERE id = ?", courseID)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": courseID})
}
