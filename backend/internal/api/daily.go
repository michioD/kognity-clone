package api

import (
	"net/http"
	"strconv"
	"time"
)

// Daily progress counts distinct correctly answered exercises within the student's local day.
func (s *Server) handleDailyProgress(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("subtopic_id"))
	if err != nil {
		writeError(w, 400, "Invalid subtopic")
		return
	}
	start, e1 := time.Parse(time.RFC3339, r.URL.Query().Get("start"))
	end, e2 := time.Parse(time.RFC3339, r.URL.Query().Get("end"))
	if e1 != nil || e2 != nil || end.Sub(start) < 23*time.Hour || end.Sub(start) > 25*time.Hour || time.Since(start) > 48*time.Hour || time.Until(end) > 48*time.Hour {
		writeError(w, 400, "A current local day interval is required")
		return
	}
	var exists int
	if s.readConn().QueryRow("SELECT 1 FROM subtopics WHERE id = ?", id).Scan(&exists) != nil {
		writeError(w, 404, "Subtopic not found")
		return
	}
	rows, err := s.readConn().Query(`SELECT DISTINCT a.problem_id FROM attempts a JOIN problems p ON p.id=a.problem_id WHERE p.subtopic_id=? AND a.is_correct=1 AND julianday(a.created_at)>=julianday(?) AND julianday(a.created_at)<julianday(?)`, id, start.UTC().Format(time.RFC3339), end.UTC().Format(time.RFC3339))
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	defer rows.Close()
	ids := []int{}
	for rows.Next() {
		var n int
		if rows.Scan(&n) == nil {
			ids = append(ids, n)
		}
	}
	if err := rows.Err(); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"solved_problem_ids": ids, "count": len(ids), "daily_goal": 10, "mastery_goal": 25})
}
