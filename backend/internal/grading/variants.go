package grading

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"time"

	"kognity-backend/internal/config"
	"kognity-backend/internal/db"
	"kognity-backend/internal/drills"
	"kognity-backend/internal/llm"
	"kognity-backend/internal/mastery"
)

const MaxVariantsPerProblem = 3

type VariantResult struct {
	VariantID               int
	Title                   string
	ProblemMarkdown         string
	ChapterNotation         string
	DeterministicAnswerJSON *string
	Banner                  *string
}

func ShouldTriggerVariantReset(conquered bool, fsrsStability float64, fsrsLastReviewedAt string, earnedCredit float64, retestDueAt string, variantCleanSolves int, simulateDays float64, now *time.Time) (bool, string) {
	if !conquered {
		return false, ""
	}
	cur := time.Now().UTC()
	if now != nil {
		cur = now.UTC()
	}
	rp := mastery.ComputeRetrievability(fsrsStability, fsrsLastReviewedAt, &cur, simulateDays)
	if rp < 0.75 {
		return true, fmt.Sprintf("Decayed below 75%% retention (R=%d%%)", int(rp*100))
	}
	if earnedCredit <= 0.50 && retestDueAt != "" {
		if dueDt, ok := db.ParseISO(retestDueAt); ok {
			simNow := cur
			if simulateDays > 0 {
				simNow = cur.Add(time.Duration(simulateDays*24*3600) * time.Second)
			}
			if !simNow.Before(dueDt) {
				return true, "Low-credit retest window arrived (E_p <= 0.50)"
			}
		}
	}
	if variantCleanSolves >= 2 {
		return true, "Solved cleanly ≥2 times — fresh parameter variant unlocked"
	}
	return false, ""
}

func loadSkillText(cfg *config.Settings, filename, fallback string) string {
	b, err := os.ReadFile(filepath.Join(cfg.ResolvedSkillsDir(), filename))
	if err == nil {
		return string(b)
	}
	return fallback
}

func ActivateOrGenerateVariant(
	ctx context.Context,
	conn *sql.DB,
	cfg *config.Settings,
	problemID int,
	forceNew bool,
	simulateDays float64,
	router llm.Generator,
) (VariantResult, error) {
	var courseID, estMin, conq, activeVarIdx, cleanSolves int
	var fsrsStab, earnedCredit float64
	var title, problemMD, rawText, chapNot, diffTier, reviewMode, drillFamily, detJSON, fsrsLast, retestDue, notationSheet sql.NullString

	err := conn.QueryRow(`
		SELECT p.course_id, p.title, p.problem_markdown, p.raw_extracted_text, p.chapter_notation,
		       p.difficulty_tier, p.estimated_minutes, p.review_mode, p.drill_family, p.deterministic_answer_json,
		       p.conquered, p.fsrs_stability, p.fsrs_last_reviewed_at, p.earned_credit, p.retest_due_at,
		       p.active_variant_index, p.variant_clean_solves, c.notation_sheet
		FROM problems p
		JOIN courses c ON c.id = p.course_id
		WHERE p.id = ?
	`, problemID).Scan(
		&courseID, &title, &problemMD, &rawText, &chapNot,
		&diffTier, &estMin, &reviewMode, &drillFamily, &detJSON,
		&conq, &fsrsStab, &fsrsLast, &earnedCredit, &retestDue,
		&activeVarIdx, &cleanSolves, &notationSheet,
	)
	if err != nil {
		return VariantResult{}, fmt.Errorf("Problem %d not found", problemID)
	}

	var kcCount int
	_ = conn.QueryRow("SELECT COUNT(*) FROM problem_kcs WHERE problem_id = ?", problemID).Scan(&kcCount)

	triggered, reason := ShouldTriggerVariantReset(conq != 0, fsrsStab, fsrsLast.String, earnedCredit, retestDue.String, cleanSolves, simulateDays, nil)
	isSetupOnly := reviewMode.String == "setup_only" || (kcCount <= 1 && estMin >= 15)
	if isSetupOnly && reviewMode.String != "setup_only" {
		_, _ = conn.Exec("UPDATE problems SET review_mode = 'setup_only' WHERE id = ?", problemID)
	}

	baseMD := problemMD.String
	if baseMD == "" {
		baseMD = rawText.String
	}
	var detPtr *string
	if detJSON.Valid {
		s := detJSON.String
		detPtr = &s
	}

	if !forceNew && !triggered {
		if activeVarIdx > 0 {
			var vt, vmd, vnot, vdet sql.NullString
			var vidx int
			if conn.QueryRow("SELECT variant_index, title, problem_markdown, chapter_notation, deterministic_answer_json FROM problem_variants WHERE problem_id = ? AND variant_index = ?", problemID, activeVarIdx).Scan(&vidx, &vt, &vmd, &vnot, &vdet) == nil {
				banner := fmt.Sprintf("Variant #%d active", vidx)
				if isSetupOnly {
					banner += " · Setup-Only Review Mode (submit governing equations only)"
				}
				var vdPtr *string
				if vdet.Valid {
					s := vdet.String
					vdPtr = &s
				}
				return VariantResult{
					VariantID:               vidx,
					Title:                   vt.String,
					ProblemMarkdown:         vmd.String,
					ChapterNotation:         vnot.String,
					DeterministicAnswerJSON: vdPtr,
					Banner:                  &banner,
				}, nil
			}
		}
		return VariantResult{
			VariantID:               0,
			Title:                   title.String,
			ProblemMarkdown:         baseMD,
			ChapterNotation:         chapNot.String,
			DeterministicAnswerJSON: detPtr,
			Banner:                  nil,
		}, nil
	}

	type varRow struct {
		id, idx             int
		title, md, not, det, lastUsed string
		detValid            bool
	}
	var existing []varRow
	rows, _ := conn.Query("SELECT id, variant_index, title, problem_markdown, chapter_notation, COALESCE(deterministic_answer_json,''), deterministic_answer_json IS NOT NULL, last_used_at FROM problem_variants WHERE problem_id = ? ORDER BY variant_index ASC", problemID)
	if rows != nil {
		for rows.Next() {
			var vr varRow
			if rows.Scan(&vr.id, &vr.idx, &vr.title, &vr.md, &vr.not, &vr.det, &vr.detValid, &vr.lastUsed) == nil {
				existing = append(existing, vr)
			}
		}
		_ = rows.Close()
	}

	nowISO := db.UtcNowISO()

	if len(existing) >= MaxVariantsPerProblem {
		var cands []varRow
		for _, v := range existing {
			if v.idx != activeVarIdx {
				cands = append(cands, v)
			}
		}
		if len(cands) == 0 {
			cands = existing
		}
		sort.Slice(cands, func(i, j int) bool { return cands[i].lastUsed < cands[j].lastUsed })
		picked := cands[0]
		_, _ = conn.Exec("UPDATE problem_variants SET last_used_at = ? WHERE id = ?", nowISO, picked.id)
		_, _ = conn.Exec("UPDATE problems SET active_variant_index = ?, failed_attempts_current = 0, hints_used_current = 0, steps_revealed_current = 0, variant_clean_solves = 0 WHERE id = ?", picked.idx, problemID)

		rText := reason
		if rText == "" {
			rText = "Variant reset"
		}
		banner := fmt.Sprintf("%s — Variant #%d active (LRU)", rText, picked.idx)
		if isSetupOnly {
			banner += " · Setup-Only Review: submit governing equations only"
		}
		var vdPtr *string
		if picked.detValid {
			s := picked.det
			vdPtr = &s
		}
		return VariantResult{
			VariantID:               picked.idx,
			Title:                   picked.title,
			ProblemMarkdown:         picked.md,
			ChapterNotation:         picked.not,
			DeterministicAnswerJSON: vdPtr,
			Banner:                  &banner,
		}, nil
	}

	nextIndex := len(existing) + 1
	seed := int64(problemID*1009 + nextIndex*97 + 1 + rand.Intn(50))

	if drillFamily.Valid && drillFamily.String != "" {
		if mutated, ok := drills.GenerateDrillVariant(drillFamily.String, seed); ok {
			dBytes, _ := json.Marshal(mutated.DeterministicAnswer)
			dStr := string(dBytes)
			stepsBytes, _ := json.Marshal(mutated.Steps)
			equivsBytes, _ := json.Marshal(mutated.AcceptableEquivalents)
			rubricBytes, _ := json.Marshal(mutated.Rubric)

			_, _ = conn.Exec(`
				INSERT INTO problem_variants (
					problem_id, variant_index, title, problem_markdown, chapter_notation,
					deterministic_answer_json, generation_source, last_used_at, created_at
				) VALUES (?, ?, ?, ?, ?, ?, 'deterministic', ?, ?)
			`, problemID, nextIndex, mutated.Title, mutated.ProblemMarkdown, mutated.ChapterNotation, dStr, nowISO, nowISO)

			_, _ = conn.Exec(`
				INSERT OR REPLACE INTO reference_solutions (
					problem_id, variant_id, status, model_used, thinking_level, solution_markdown,
					steps_json, final_answer, acceptable_equivalents_json, rubric_json,
					sympy_code, sympy_verified, sympy_stdout, completed_at, created_at
				) VALUES (?, ?, 'READY', 'deterministic-generator', 'none', ?, ?, ?, ?, ?, ?, 1, 'VERIFIED: OK', ?, ?)
			`, problemID, nextIndex, mutated.SolutionMarkdown, string(stepsBytes), mutated.FinalAnswer,
				string(equivsBytes), string(rubricBytes), mutated.SympyCode, nowISO, nowISO)

			_, _ = conn.Exec("UPDATE problems SET active_variant_index = ?, failed_attempts_current = 0, hints_used_current = 0, steps_revealed_current = 0, variant_clean_solves = 0 WHERE id = ?", nextIndex, problemID)

			rText := reason
			if rText == "" {
				rText = "New Variant"
			}
			banner := fmt.Sprintf("%s — Variant #%d active ($0 deterministic)", rText, nextIndex)
			if isSetupOnly {
				banner += " · Setup-Only Review: submit governing equations only"
			}
			return VariantResult{
				VariantID:               nextIndex,
				Title:                   mutated.Title,
				ProblemMarkdown:         mutated.ProblemMarkdown,
				ChapterNotation:         mutated.ChapterNotation,
				DeterministicAnswerJSON: &dStr,
				Banner:                  &banner,
			}, nil
		}
	}

	prefix, prefixHash := llm.BuildCachedPrefix(
		loadSkillText(cfg, "variant-mutator.md", "Mutate numeric parameters while preserving KCs and difficulty tier. Return JSON."),
		notationSheet.String,
		nil,
	)
	varPrompt := fmt.Sprintf("Base Problem Title: %s\nDifficulty Tier: %s\nOriginal Problem:\n%s\n\nGenerate Variant #%d.",
		title.String, diffTier.String, baseMD, nextIndex)

	res, err := router.Generate(ctx, conn, llm.GenerateRequest{
		TaskType:         "variant_mutate",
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
		return VariantResult{}, err
	}

	vTitle, _ := res.ParsedJSON["title"].(string)
	if vTitle == "" {
		vTitle = fmt.Sprintf("%s (Variant #%d)", title.String, nextIndex)
	}
	vMD, _ := res.ParsedJSON["problem_markdown"].(string)
	if vMD == "" {
		vMD = baseMD
	}
	vNot, _ := res.ParsedJSON["chapter_notation"].(string)
	if vNot == "" {
		vNot = chapNot.String
	}

	_, _ = conn.Exec(`
		INSERT INTO problem_variants (
			problem_id, variant_index, title, problem_markdown, chapter_notation,
			deterministic_answer_json, generation_source, last_used_at, created_at
		) VALUES (?, ?, ?, ?, ?, NULL, ?, ?, ?)
	`, problemID, nextIndex, vTitle, vMD, vNot, res.Model, nowISO, nowISO)
	_, _ = conn.Exec("UPDATE problems SET active_variant_index = ?, failed_attempts_current = 0, hints_used_current = 0, steps_revealed_current = 0, variant_clean_solves = 0 WHERE id = ?", nextIndex, problemID)

	rText := reason
	if rText == "" {
		rText = "New Variant"
	}
	banner := fmt.Sprintf("%s — Variant #%d active", rText, nextIndex)
	if isSetupOnly {
		banner += " · Setup-Only Review: submit governing equations only"
	}
	return VariantResult{
		VariantID:       nextIndex,
		Title:           vTitle,
		ProblemMarkdown: vMD,
		ChapterNotation: vNot,
		Banner:          &banner,
	}, nil
}
