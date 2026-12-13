package grading

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"kognity-backend/internal/config"
	"kognity-backend/internal/coursesync"
	"kognity-backend/internal/db"
	"kognity-backend/internal/llm"
)

var ErrHintGateLocked = errors.New("hint gate locked")

func ComputeHintGate(failedAttempts, hintsUsed, stepsRevealed int) (bool, int) {
	tiersUnlocked := failedAttempts / 3
	usedTotal := hintsUsed + stepsRevealed
	unlocked := failedAttempts >= 3 && tiersUnlocked > 0 && usedTotal < tiersUnlocked
	return unlocked, tiersUnlocked
}

func RevealNextDiscreteStep(conn *sql.DB, problemID int) (map[string]any, error) {
	var failedCurr, hintsUsed, stepsRev, activeVar int
	if err := conn.QueryRow("SELECT failed_attempts_current, hints_used_current, steps_revealed_current, active_variant_index FROM problems WHERE id = ?", problemID).
		Scan(&failedCurr, &hintsUsed, &stepsRev, &activeVar); err != nil {
		return nil, fmt.Errorf("Problem %d not found", problemID)
	}
	unlocked, tiers := ComputeHintGate(failedCurr, hintsUsed, stepsRev)
	if !unlocked {
		return nil, fmt.Errorf("%w: 3-attempt gate locked: %d failed attempts (tiers unlocked: %d)", ErrHintGateLocked, failedCurr, tiers)
	}

	var solMD, stepsJSON string
	if err := conn.QueryRow("SELECT solution_markdown, steps_json FROM reference_solutions WHERE problem_id = ? AND variant_id = ? AND status = 'READY'", problemID, activeVar).
		Scan(&solMD, &stepsJSON); err != nil {
		return nil, errors.New("Agent 2 reference solution not READY yet")
	}

	var steps []map[string]any
	_ = json.Unmarshal([]byte(stepsJSON), &steps)
	if len(steps) == 0 {
		snippet := solMD
		if len(snippet) > 400 {
			snippet = snippet[:400]
		}
		steps = []map[string]any{{"index": 1, "title": "First Step", "content_markdown": snippet}}
	}

	idx := stepsRev
	if idx >= len(steps) {
		idx = len(steps) - 1
	}
	nextStep := steps[idx]
	newStepsRev := stepsRev + 1
	_, _ = conn.Exec("UPDATE problems SET steps_revealed_current = ? WHERE id = ?", newStepsRev, problemID)

	return map[string]any{
		"step":                   nextStep,
		"steps_revealed_current": newStepsRev,
		"total_steps":            len(steps),
	}, nil
}

func StreamSocraticHint(
	ctx context.Context,
	conn *sql.DB,
	problemID int,
	userQuestion string,
	router llm.Generator,
	onEvent func(llm.StreamEvent) error,
) error {
	var courseID, failedCurr, hintsUsed, stepsRev, activeVar int
	var probMD, rawText, chapNot, notationSheet string
	if err := conn.QueryRow(`
		SELECT p.course_id, p.problem_markdown, p.raw_extracted_text, p.chapter_notation,
		       p.failed_attempts_current, p.hints_used_current, p.steps_revealed_current,
		       p.active_variant_index, c.notation_sheet
		FROM problems p
		JOIN courses c ON c.id = p.course_id
		WHERE p.id = ?
	`, problemID).Scan(&courseID, &probMD, &rawText, &chapNot, &failedCurr, &hintsUsed, &stepsRev, &activeVar, &notationSheet); err != nil {
		return fmt.Errorf("Problem %d not found", problemID)
	}

	unlocked, _ := ComputeHintGate(failedCurr, hintsUsed, stepsRev)
	if !unlocked {
		return fmt.Errorf("%w: Socratic hints unlock every 3 failed attempts (currently %d failures)", ErrHintGateLocked, failedCurr)
	}

	var stepsJSON, finalAns string
	_ = conn.QueryRow("SELECT steps_json, final_answer FROM reference_solutions WHERE problem_id = ? AND variant_id = ? AND status = 'READY'", problemID, activeVar).
		Scan(&stepsJSON, &finalAns)

	var steps []map[string]any
	if stepsJSON != "" {
		_ = json.Unmarshal([]byte(stepsJSON), &steps)
	}
	var hiddenStep map[string]any
	if len(steps) > 0 {
		idx := stepsRev
		if idx >= len(steps) {
			idx = len(steps) - 1
		}
		hiddenStep = steps[idx]
	}
	hiddenBytes, _ := json.Marshal(hiddenStep)

	var recent []map[string]any
	attRows, _ := conn.Query(`
		SELECT attempt_number, user_answer_text, COALESCE(verdict,''), COALESCE(error_location,''), feedback_markdown
		FROM attempts WHERE problem_id = ? AND variant_id = ? AND status = 'graded'
		ORDER BY id DESC LIMIT 3
	`, problemID, activeVar)
	if attRows != nil {
		for attRows.Next() {
			var num int
			var uAns, verd, eloc, fb string
			if attRows.Scan(&num, &uAns, &verd, &eloc, &fb) == nil {
				recent = append(recent, map[string]any{
					"attempt_number": num, "user_answer_text": uAns, "verdict": verd,
					"error_location": eloc, "feedback_markdown": fb,
				})
			}
		}
		_ = attRows.Close()
	}
	recentBytes, _ := json.Marshal(recent)

	skillMD := "You are a Socratic STEM Hint Coach. Give ONE concise, targeted Socratic hint (plus 1 guiding question) " +
		"grounded in the student's failed attempts and the next logical step. " +
		"STRICT RULE: NEVER reveal or state the final numerical/symbolic answer or full solution."

	prefix, prefixHash := llm.BuildCachedPrefix(skillMD, notationSheet+"\n"+chapNot, nil)
	stmt := probMD
	if stmt == "" {
		stmt = rawText
	}
	qText := strings.TrimSpace(userQuestion)
	if qText == "" {
		qText = "I am stuck after 3 attempts — guide my next step."
	}
	varPrompt := fmt.Sprintf(
		"Problem:\n%s\n\nTarget Next Step (DO NOT reveal verbatim or leak final answer '%s'):\n%s\n\nStudent's Recent Failed Attempts:\n%s\n\nStudent Question: %s",
		stmt, finalAns, string(hiddenBytes), string(recentBytes), qText,
	)

	_, _ = conn.Exec("UPDATE problems SET hints_used_current = hints_used_current + 1 WHERE id = ?", problemID)

	return router.StreamGenerate(ctx, conn, llm.GenerateRequest{
		TaskType:        "socratic_hint",
		Slot:            "socratic_hint",
		ThinkingLevel:   "high",
		StaticPrefix:    prefix,
		PrefixHash:      prefixHash,
		VariablePrompt:  varPrompt,
		MaxOutputTokens: 2048,
		CourseID:        &courseID,
		ProblemID:       &problemID,
	}, onEvent)
}

func StreamLectureTutor(
	ctx context.Context,
	conn *sql.DB,
	cfg *config.Settings,
	courseID int,
	subtopicID, problemID *int,
	message string,
	activePage *int,
	router llm.Generator,
	onEvent func(map[string]any) error,
) error {
	var notationSheet string
	if err := conn.QueryRow("SELECT notation_sheet FROM courses WHERE id = ?", courseID).Scan(&notationSheet); err != nil {
		return errors.New("Course not found")
	}

	nowISO := db.UtcNowISO()
	_, _ = conn.Exec(`
		INSERT INTO socratic_messages (course_id, subtopic_id, problem_id, role, content_markdown, created_at)
		VALUES (?, ?, ?, 'user', ?, ?)
	`, courseID, subtopicID, problemID, message, nowISO)

	passages := coursesync.SearchCoursePassagesFTS5(conn, courseID, message, 5)
	var passageStrs []string
	var citations []map[string]any
	for i, p := range passages {
		passageStrs = append(passageStrs, fmt.Sprintf("[%s, p. %d]\n%s", p.SourceFile, p.PageNumber, p.Content))
		if i < 3 {
			exc := p.Content
			if len(exc) > 160 {
				exc = exc[:160]
			}
			citations = append(citations, map[string]any{"source_file": p.SourceFile, "page": p.PageNumber, "excerpt": exc})
		}
	}

	var kcLines []string
	if rows, err := conn.Query("SELECT slug, name FROM knowledge_components WHERE course_id = ?", courseID); err == nil {
		for rows.Next() {
			var s, n string
			if rows.Scan(&s, &n) == nil {
				kcLines = append(kcLines, fmt.Sprintf("- %s: %s", s, n))
			}
		}
		_ = rows.Close()
	}

	skillMD := loadSkillText(cfg, "socratic-tutor.md", "You are a Socratic STEM Tutor.") +
		"\n\nRespond directly in clean Markdown + KaTeX math with [filename, p. N] citations."
	prefix, prefixHash := llm.BuildCachedPrefix(skillMD, notationSheet+"\n\nKNOWLEDGE COMPONENTS:\n"+strings.Join(kcLines, "\n"), passageStrs)

	var histLines []string
	if rows, err := conn.Query("SELECT role, content_markdown FROM socratic_messages WHERE course_id = ? ORDER BY id DESC LIMIT 8", courseID); err == nil {
		var tmp []string
		for rows.Next() {
			var role, md string
			if rows.Scan(&role, &md) == nil {
				tmp = append(tmp, strings.ToUpper(role)+": "+md)
			}
		}
		_ = rows.Close()
		for i := len(tmp) - 1; i >= 0; i-- {
			histLines = append(histLines, tmp[i])
		}
	}
	pgLabel := "N/A"
	if activePage != nil {
		pgLabel = fmt.Sprintf("%d", *activePage)
	}
	varPrompt := fmt.Sprintf("Active Page: %s\nRecent Dialogue:\n%s\n\nStudent Message:\n%s", pgLabel, strings.Join(histLines, "\n"), message)

	return router.StreamGenerate(ctx, conn, llm.GenerateRequest{
		TaskType:        "socratic_lecture",
		Slot:            "socratic_hint",
		ThinkingLevel:   "high",
		StaticPrefix:    prefix,
		PrefixHash:      prefixHash,
		VariablePrompt:  varPrompt,
		MaxOutputTokens: 2048,
		CourseID:        &courseID,
		ProblemID:       problemID,
	}, func(evt llm.StreamEvent) error {
		b, _ := json.Marshal(evt)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		if evt.Event == "done" {
			citJSON, _ := json.Marshal(citations)
			_, _ = conn.Exec(`
				INSERT INTO socratic_messages (course_id, subtopic_id, problem_id, role, content_markdown, citations_json, cost_usd, created_at)
				VALUES (?, ?, ?, 'assistant', ?, ?, ?, ?)
			`, courseID, subtopicID, problemID, evt.FullText, string(citJSON), evt.CostUSD, db.UtcNowISO())
			m["citations"] = citations
		}
		return onEvent(m)
	})
}
