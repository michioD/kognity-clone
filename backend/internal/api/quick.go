package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"kognity-backend/internal/db"
	"kognity-backend/internal/drills"
	"kognity-backend/internal/mastery"
)

var quickBank = drills.QuickQuestions()
var quickByID = func() map[string]drills.QuickQuestion {
	bank := make(map[string]drills.QuickQuestion, len(quickBank))
	for _, q := range quickBank {
		bank[q.ID] = q
	}
	return bank
}()

func validQuickCourse(course string) bool {
	return course == "" || course == "is1200" || course == "el2805"
}

func (s *Server) nextQuick(r *http.Request, course, skip string) (*drills.QuickQuestion, error) {
	rows, err := s.readConn().QueryContext(r.Context(), `SELECT question_id, is_correct FROM quick_attempts ORDER BY id DESC LIMIT 512`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen, skills := map[string]int{}, map[string]int{}
	var latest, previous, repair string
	for rank := 0; rows.Next(); rank++ {
		var id string
		var correct bool
		if err := rows.Scan(&id, &correct); err != nil {
			return nil, err
		}
		skill := quickByID[id].Skill
		if _, ok := seen[id]; !ok {
			seen[id] = rank
		}
		if _, ok := skills[skill]; !ok {
			skills[skill] = rank
		}
		switch rank {
		case 0:
			latest = skill
		case 1:
			previous = skill
		case 2:
			if !correct && skill != latest && skill != previous {
				repair = skill
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	excluded := map[string]bool{}
	for _, id := range strings.Split(skip, ",") {
		excluded[id] = true
	}
	var selected *drills.QuickQuestion
	best := -1
	for i := range quickBank {
		q := &quickBank[i]
		if excluded[q.ID] || course != "" && q.Course != course {
			continue
		}
		score := 2048
		if rank, ok := seen[q.ID]; ok {
			score = rank * 2
		}
		if rank, ok := skills[q.Skill]; ok {
			score += min(rank, 8) * 8
		} else {
			score += 80
		}
		if q.Skill == repair {
			score += 256
		}
		if score > best {
			best, selected = score, q
		}
	}
	return selected, nil
}

func (s *Server) handleQuickQuestion(w http.ResponseWriter, r *http.Request) {
	course, skip := r.URL.Query().Get("course"), r.URL.Query().Get("skip")
	if !validQuickCourse(course) || len(skip) > 1024 {
		writeError(w, 400, "Invalid practice selection")
		return
	}
	q, err := s.nextQuick(r, course, skip)
	if err != nil {
		writeError(w, 500, "Could not load a quick question")
		return
	}
	writeJSON(w, 200, q)
}

func (s *Server) handleQuickAnswer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID        string `json:"id"`
		RequestID string `json:"request_id"`
		Choice    *int   `json:"choice"`
		Course    string `json:"course"`
		Skip      string `json:"skip"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil || len(req.RequestID) != 36 || req.Choice == nil || len(req.Skip) > 1024 || !validQuickCourse(req.Course) {
		writeError(w, 400, "Invalid practice answer")
		return
	}
	q, exists := quickByID[req.ID]
	if !exists || *req.Choice < 0 || *req.Choice >= len(q.Choices) || req.Course != "" && req.Course != q.Course {
		writeError(w, 400, "Invalid practice answer")
		return
	}
	correct := q.Correct == *req.Choice
	var id string
	var choice int
	err := s.DB.QueryRowContext(r.Context(), `INSERT INTO quick_attempts(question_id, request_id, choice, is_correct, created_at)
		VALUES(?,?,?,?,?) ON CONFLICT(request_id) DO NOTHING RETURNING question_id, choice`, q.ID, req.RequestID, *req.Choice, correct, db.UtcNowISO()).Scan(&id, &choice)
	if errors.Is(err, sql.ErrNoRows) {
		err = s.readConn().QueryRowContext(r.Context(), `SELECT question_id,choice FROM quick_attempts WHERE request_id=?`, req.RequestID).Scan(&id, &choice)
	}
	if err != nil {
		writeError(w, 500, "Could not save your practice answer")
		return
	}
	if id != q.ID || choice != *req.Choice {
		writeError(w, 409, "An answer has already been saved for this question card")
		return
	}
	next, err := s.nextQuick(r, req.Course, req.Skip+","+q.ID)
	if err != nil {
		writeError(w, 500, "Your answer was saved. The next question could not be loaded")
		return
	}
	credits, err := mastery.QuickPracticeCredits(s.readConn())
	if err != nil {
		writeError(w, 500, "Your answer was saved. Mastery credit could not be calculated")
		return
	}
	writeJSON(w, 200, map[string]any{"correct": correct, "correct_choice": q.Correct,
		"explanation": q.Explanation, "mastery_points": credits[q.Course], "next": next})
}
