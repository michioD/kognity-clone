package grading

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"kognity-backend/internal/db"
	"kognity-backend/internal/difficulty"
	"kognity-backend/internal/drills"
	"kognity-backend/internal/llm"
)

type RemediationItem struct {
	ProblemID     int              `json:"problem_id"`
	Title         string           `json:"title"`
	DifficultyTier string          `json:"difficulty_tier"`
	EstimatedMin  int              `json:"estimated_minutes"`
	SubtopicID    *int64           `json:"subtopic_id"`
	SubtopicTitle *string          `json:"subtopic_title"`
	Conquered     bool             `json:"conquered"`
	PriorityScore float64          `json:"priority_score"`
	SharedKCs     []string         `json:"shared_kcs"`
	SharedKCSlugs []string         `json:"shared_kc_slugs"`
	Readings      []map[string]any `json:"readings"`
}

func GetRelatedEasyProblems(conn *sql.DB, problemID int, failedKCSlugs []string, limit int) (map[string]any, error) {
	t0 := time.Now()
	if limit <= 0 {
		limit = 8
	}

	var courseID int
	var pTitle string
	if err := conn.QueryRow("SELECT course_id, title FROM problems WHERE id = ?", problemID).Scan(&courseID, &pTitle); err != nil {
		return map[string]any{"problem_id": problemID, "items": []RemediationItem{}, "latency_ms": 0.0, "empty_for_failed_kc": false}, nil
	}

	type kcRow struct {
		id           int
		slug, name   string
		masteryScore float64
	}
	var probKCs []kcRow
	rows, err := conn.Query(`
		SELECT kc.id, kc.slug, kc.name, kc.mastery_score
		FROM problem_kcs pk
		JOIN knowledge_components kc ON kc.id = pk.kc_id
		WHERE pk.problem_id = ?
	`, problemID)
	if err == nil {
		for rows.Next() {
			var k kcRow
			if rows.Scan(&k.id, &k.slug, &k.name, &k.masteryScore) == nil {
				probKCs = append(probKCs, k)
			}
		}
		_ = rows.Close()
	}

	if len(probKCs) == 0 {
		return map[string]any{
			"problem_id":          problemID,
			"items":               []RemediationItem{},
			"latency_ms":          math.Round(float64(time.Since(t0).Microseconds())/10.0) / 100.0,
			"empty_for_failed_kc": false,
		}, nil
	}

	targetKCs := probKCs
	if len(failedKCSlugs) > 0 {
		slugSet := make(map[string]bool)
		for _, s := range failedKCSlugs {
			slugSet[strings.ToLower(strings.TrimSpace(s))] = true
		}
		var filtered []kcRow
		for _, k := range probKCs {
			if slugSet[strings.ToLower(k.slug)] || slugSet[strings.ToLower(k.name)] {
				filtered = append(filtered, k)
			}
		}
		if len(filtered) > 0 {
			targetKCs = filtered
		}
	}

	targetKCIDs := make(map[int]bool)
	expandedKCIDs := make(map[int]bool)
	for _, k := range targetKCs {
		targetKCIDs[k.id] = true
		expandedKCIDs[k.id] = true
	}

	if len(failedKCSlugs) == 0 && len(targetKCIDs) > 0 {
		ph := make([]string, 0, len(targetKCIDs))
		args := make([]any, 0, len(targetKCIDs))
		for id := range targetKCIDs {
			ph = append(ph, "?")
			args = append(args, id)
		}
		pr, err := conn.Query(fmt.Sprintf("SELECT prereq_kc_id FROM kc_prereqs WHERE kc_id IN (%s)", strings.Join(ph, ",")), args...)
		if err == nil {
			for pr.Next() {
				var pid int
				if pr.Scan(&pid) == nil {
					expandedKCIDs[pid] = true
				}
			}
			_ = pr.Close()
		}
	}

	ph := make([]string, 0, len(expandedKCIDs))
	args := []any{courseID, problemID}
	for id := range expandedKCIDs {
		ph = append(ph, "?")
		args = append(args, id)
	}
	candQ := fmt.Sprintf(`
		SELECT DISTINCT p.id, p.subtopic_id, p.title, p.difficulty_tier, p.estimated_minutes, p.conquered,
		       st.title AS subtopic_title
		FROM problems p
		JOIN problem_kcs pk ON pk.problem_id = p.id
		LEFT JOIN subtopics st ON st.id = p.subtopic_id
		WHERE p.course_id = ? AND p.id != ? AND p.difficulty_tier IN ('easy', 'medium')
		  AND pk.kc_id IN (%s)
	`, strings.Join(ph, ","))

	type candRow struct {
		id, estMin int
		subID      sql.NullInt64
		subTitle   sql.NullString
		title, tier string
		conquered  int
	}
	var cands []candRow
	cRows, err := conn.Query(candQ, args...)
	if err == nil {
		for cRows.Next() {
			var c candRow
			if cRows.Scan(&c.id, &c.subID, &c.title, &c.tier, &c.estMin, &c.conquered, &c.subTitle) == nil {
				cands = append(cands, c)
			}
		}
		_ = cRows.Close()
	}

	if len(cands) == 0 {
		return map[string]any{
			"problem_id":          problemID,
			"items":               []RemediationItem{},
			"latency_ms":          math.Round(float64(time.Since(t0).Microseconds())/10.0) / 100.0,
			"empty_for_failed_kc": true,
		}, nil
	}

	cPH := make([]string, len(cands))
	cArgs := make([]any, len(cands))
	for i, c := range cands {
		cPH[i] = "?"
		cArgs[i] = c.id
	}

	kcsByCand := make(map[int][]kcRow)
	ckRows, _ := conn.Query(fmt.Sprintf(`
		SELECT pk.problem_id, kc.id, kc.slug, kc.name, kc.mastery_score
		FROM problem_kcs pk
		JOIN knowledge_components kc ON kc.id = pk.kc_id
		WHERE pk.problem_id IN (%s)
	`, strings.Join(cPH, ",")), cArgs...)
	if ckRows != nil {
		for ckRows.Next() {
			var pid int
			var k kcRow
			if ckRows.Scan(&pid, &k.id, &k.slug, &k.name, &k.masteryScore) == nil {
				kcsByCand[pid] = append(kcsByCand[pid], k)
			}
		}
		_ = ckRows.Close()
	}

	readingsByCand := make(map[int][]map[string]any)
	rdRows, _ := conn.Query(fmt.Sprintf(`
		SELECT pr.problem_id, pr.doc_id, pr.label, pr.reading_type, pr.start_page, pr.end_page, pr.start_sec
		FROM problem_readings pr WHERE pr.problem_id IN (%s)
	`, strings.Join(cPH, ",")), cArgs...)
	if rdRows != nil {
		for rdRows.Next() {
			var pid, docID int
			var label, rtype string
			var sp, ep sql.NullInt64
			var ss sql.NullFloat64
			if rdRows.Scan(&pid, &docID, &label, &rtype, &sp, &ep, &ss) == nil {
				m := map[string]any{"doc_id": docID, "label": label, "reading_type": rtype}
				if sp.Valid {
					m["start_page"] = sp.Int64
				}
				if ep.Valid {
					m["end_page"] = ep.Int64
				}
				if ss.Valid {
					m["start_sec"] = ss.Float64
				}
				readingsByCand[pid] = append(readingsByCand[pid], m)
			}
		}
		_ = rdRows.Close()
	}

	var ranked []RemediationItem
	for _, c := range cands {
		cKCs := kcsByCand[c.id]
		if len(cKCs) == 0 {
			continue
		}
		var shared []kcRow
		for _, k := range cKCs {
			if len(failedKCSlugs) > 0 {
				if targetKCIDs[k.id] {
					shared = append(shared, k)
				}
			} else if expandedKCIDs[k.id] {
				shared = append(shared, k)
			}
		}
		if len(shared) == 0 {
			continue
		}

		purityRatio := float64(len(shared)) / float64(len(cKCs))
		avgMast := 0.0
		var sharedNames, sharedSlugs []string
		for _, k := range shared {
			avgMast += k.masteryScore
			sharedNames = append(sharedNames, k.name)
			sharedSlugs = append(sharedSlugs, k.slug)
		}
		avgMast /= float64(len(shared))
		tierBonus := 0.9
		if c.tier == "easy" {
			tierBonus = 2.0
		}
		singleBonus := 1.0
		if len(cKCs) == 1 && c.tier == "easy" {
			singleBonus = 1.25
		}
		weakFactor := math.Max(0.05, 1.0-avgMast)
		priority := math.Round(purityRatio*weakFactor*tierBonus*singleBonus*10000) / 10000

		var subID *int64
		if c.subID.Valid {
			v := c.subID.Int64
			subID = &v
		}
		var subT *string
		if c.subTitle.Valid {
			v := c.subTitle.String
			subT = &v
		}
		rds := readingsByCand[c.id]
		if rds == nil {
			rds = []map[string]any{}
		}
		ranked = append(ranked, RemediationItem{
			ProblemID:      c.id,
			Title:          c.title,
			DifficultyTier: c.tier,
			EstimatedMin:   c.estMin,
			SubtopicID:     subID,
			SubtopicTitle:  subT,
			Conquered:      c.conquered != 0,
			PriorityScore:  priority,
			SharedKCs:      sharedNames,
			SharedKCSlugs:  sharedSlugs,
			Readings:       rds,
		})
	}

	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].PriorityScore != ranked[j].PriorityScore {
			return ranked[i].PriorityScore > ranked[j].PriorityScore
		}
		ti := 1
		if ranked[i].DifficultyTier == "easy" {
			ti = 0
		}
		tj := 1
		if ranked[j].DifficultyTier == "easy" {
			tj = 0
		}
		if ti != tj {
			return ti < tj
		}
		return ranked[i].ProblemID < ranked[j].ProblemID
	})

	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	hasEasy := false
	for _, it := range ranked {
		if it.DifficultyTier == "easy" {
			hasEasy = true
			break
		}
	}
	if ranked == nil {
		ranked = []RemediationItem{}
	}

	return map[string]any{
		"problem_id":          problemID,
		"items":               ranked,
		"latency_ms":          math.Round(float64(time.Since(t0).Microseconds())/10.0) / 100.0,
		"empty_for_failed_kc": !hasEasy,
	}, nil
}

func GenerateMicroDrillsStage3(ctx context.Context, conn *sql.DB, problemID int, kcSlug string, router llm.Generator) ([]map[string]any, error) {
	var courseID int
	var topicID, subtopicID sql.NullInt64
	var title, chapNot, courseSlug, notationSheet, subSlug sql.NullString
	err := conn.QueryRow(`
		SELECT p.course_id, p.topic_id, p.subtopic_id, p.title, p.chapter_notation,
		       c.slug, c.notation_sheet, st.slug
		FROM problems p
		JOIN courses c ON c.id = p.course_id
		LEFT JOIN subtopics st ON st.id = p.subtopic_id
		WHERE p.id = ?
	`, problemID).Scan(&courseID, &topicID, &subtopicID, &title, &chapNot, &courseSlug, &notationSheet, &subSlug)
	if err != nil {
		return []map[string]any{}, nil
	}

	nowISO := db.UtcNowISO()
	var created []map[string]any

	seedVal := int64(problemID*17 + 5)
	if genDrills, derr := drills.GenerateDrills(courseSlug.String, subSlug.String, "easy", 2, &seedVal); derr == nil && len(genDrills) > 0 {
		kcMap := make(map[string]int)
		kRows, _ := conn.Query("SELECT id, slug FROM knowledge_components WHERE course_id = ?", courseID)
		if kRows != nil {
			for kRows.Next() {
				var kid int
				var ks string
				if kRows.Scan(&kid, &ks) == nil {
					kcMap[ks] = kid
				}
			}
			_ = kRows.Close()
		}

		for _, d := range genDrills {
			sum := sha256.Sum256([]byte(fmt.Sprintf("micro:%d:%s", courseID, d.SourceHash)))
			h := hex.EncodeToString(sum[:])[:32]
			var ex int
			if conn.QueryRow("SELECT id FROM problems WHERE course_id = ? AND source_hash = ?", courseID, h).Scan(&ex) == nil {
				continue
			}
			detJSON, _ := json.Marshal(d.DeterministicAnswer)
			stepsJSON, _ := json.Marshal(d.Steps)
			equivsJSON, _ := json.Marshal(d.AcceptableEquivalents)
			rubricJSON, _ := json.Marshal(d.Rubric)

			res, ierr := conn.Exec(`
				INSERT INTO problems (
					course_id, topic_id, subtopic_id, source_type, title, problem_markdown,
					ocr_status, chapter_notation, difficulty_tier, estimated_minutes, review_mode,
					difficulty_score, difficulty_elo, difficulty_calibrated, deterministic_answer_json,
					drill_family, source_hash, created_at, updated_at
				) VALUES (?, ?, ?, 'drill', ?, ?, 'not_needed', ?, 'easy', ?, 'full', ?, ?, 1, ?, ?, ?, ?, ?)
			`, courseID, topicID, subtopicID, d.Title, d.ProblemMarkdown, d.ChapterNotation, d.EstimatedMinutes,
				d.DifficultyScore, difficulty.TierToBaseElo("easy"), string(detJSON), d.DrillFamily, h, nowISO, nowISO)
			if ierr == nil {
				newPID, _ := res.LastInsertId()
				for _, ks := range d.KCSlugs {
					if kid, ok := kcMap[ks]; ok {
						_, _ = conn.Exec("INSERT OR IGNORE INTO problem_kcs (problem_id, kc_id, role) VALUES (?, ?, 'primary')", newPID, kid)
					}
				}
				_, _ = conn.Exec(`
					INSERT INTO reference_solutions (
						problem_id, variant_id, status, model_used, thinking_level, solution_markdown,
						steps_json, final_answer, acceptable_equivalents_json, rubric_json,
						sympy_code, sympy_verified, sympy_stdout, completed_at, created_at
					) VALUES (?, 0, 'READY', 'deterministic-generator', 'none', ?, ?, ?, ?, ?, ?, 1, 'VERIFIED: OK', ?, ?)
				`, newPID, d.SolutionMarkdown, string(stepsJSON), d.FinalAnswer, string(equivsJSON),
					string(rubricJSON), d.SympyCode, nowISO, nowISO)
				created = append(created, map[string]any{"problem_id": newPID, "title": d.Title, "difficulty_tier": "easy"})
			}
		}
		if len(created) > 0 {
			return created, nil
		}
	}

	// Step 2: Single one-time LLM fallback
	type kcInfo struct {
		id         int
		slug, name string
	}
	var targetKC *kcInfo
	kRows, _ := conn.Query(`
		SELECT kc.id, kc.slug, kc.name FROM problem_kcs pk
		JOIN knowledge_components kc ON kc.id = pk.kc_id WHERE pk.problem_id = ?
	`, problemID)
	if kRows != nil {
		for kRows.Next() {
			var k kcInfo
			if kRows.Scan(&k.id, &k.slug, &k.name) == nil {
				if targetKC == nil || (kcSlug != "" && k.slug == kcSlug) {
					cp := k
					targetKC = &cp
					if kcSlug != "" && k.slug == kcSlug {
						break
					}
				}
			}
		}
		_ = kRows.Close()
	}
	if targetKC == nil {
		return []map[string]any{}, nil
	}

	var passages []string
	pRows, _ := conn.Query("SELECT source_file, page_number, content FROM course_passages WHERE course_id = ? LIMIT 3", courseID)
	if pRows != nil {
		for pRows.Next() {
			var sf, ct string
			var pg int
			if pRows.Scan(&sf, &pg, &ct) == nil {
				passages = append(passages, fmt.Sprintf("[%s p.%d]\n%s", sf, pg, ct))
			}
		}
		_ = pRows.Close()
	}

	prefix, prefixHash := llm.BuildCachedPrefix(
		"Create 2 isolated Easy (single-KC) foundational micro-drill problems targeting the specified Knowledge Component. Return JSON: {\"drills\": [{\"title\": \"...\", \"problem_markdown\": \"...\", \"estimated_minutes\": 5}]}",
		notationSheet.String,
		passages,
	)
	varPrompt := fmt.Sprintf("Target Knowledge Component: %s (%s)\nOriginal Hard Problem: %s\n\nGenerate 2 focused Easy warm-up drills.",
		targetKC.name, targetKC.slug, title.String)

	res, err := router.Generate(ctx, conn, llm.GenerateRequest{
		TaskType:         "micro_drill_fallback",
		Slot:             "grader_standard",
		ThinkingLevel:    "medium",
		StaticPrefix:     prefix,
		PrefixHash:       prefixHash,
		VariablePrompt:   varPrompt,
		ResponseMimeType: "application/json",
		MaxOutputTokens:  2048,
		CourseID:         &courseID,
		ProblemID:        &problemID,
	})
	if err != nil {
		return []map[string]any{}, err
	}

	if list, ok := res.ParsedJSON["drills"].([]any); ok {
		for idx, rawItem := range list {
			if idx >= 2 {
				break
			}
			item, ok := rawItem.(map[string]any)
			if !ok {
				continue
			}
			dTitle, _ := item["title"].(string)
			if dTitle == "" {
				dTitle = fmt.Sprintf("%s Warm-up #%d", targetKC.name, idx+1)
			}
			md, _ := item["problem_markdown"].(string)
			md = strings.TrimSpace(md)
			if md == "" {
				continue
			}
			cold := difficulty.ScoreProblemColdStart(md, false, 1, nil)
			estMin := cold.EstimatedMinutes
			if em, ok := item["estimated_minutes"].(float64); ok && em > 0 {
				estMin = int(em)
			}
			sum := sha256.Sum256([]byte(fmt.Sprintf("llm-micro:%d:%s:%s", problemID, targetKC.slug, md)))
			h := hex.EncodeToString(sum[:])[:32]
			iRes, ierr := conn.Exec(`
				INSERT OR IGNORE INTO problems (
					course_id, topic_id, subtopic_id, source_type, title, problem_markdown,
					ocr_status, chapter_notation, difficulty_tier, estimated_minutes, review_mode,
					difficulty_score, difficulty_elo, source_hash, created_at, updated_at
				) VALUES (?, ?, ?, 'micro_drill', ?, ?, 'not_needed', ?, 'easy', ?, 'full', ?, ?, ?, ?, ?)
			`, courseID, topicID, subtopicID, dTitle, md, chapNot.String, estMin, cold.DifficultyScore,
				difficulty.TierToBaseElo("easy"), h, nowISO, nowISO)
			if ierr == nil {
				if aff, _ := iRes.RowsAffected(); aff > 0 {
					pid, _ := iRes.LastInsertId()
					_, _ = conn.Exec("INSERT OR IGNORE INTO problem_kcs (problem_id, kc_id, role) VALUES (?, ?, 'primary')", pid, targetKC.id)
					created = append(created, map[string]any{"problem_id": pid, "title": dTitle, "difficulty_tier": "easy"})
				}
			}
		}
	}
	return created, nil
}
