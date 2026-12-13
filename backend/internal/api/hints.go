package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"kognity-backend/internal/grading"
	"kognity-backend/internal/llm"
	"kognity-backend/internal/models"
)

func (s *Server) handleStreamSocraticHint(w http.ResponseWriter, r *http.Request) {
	pid, err := strconv.Atoi(r.PathValue("problem_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid problem_id")
		return
	}
	var req models.HintRequest
	_ = json.NewDecoder(r.Body).Decode(&req)

	var failedCurr, hintsUsed, stepsRev int
	if err := s.DB.QueryRow("SELECT failed_attempts_current, hints_used_current, steps_revealed_current FROM problems WHERE id = ?", pid).
		Scan(&failedCurr, &hintsUsed, &stepsRev); err != nil {
		writeError(w, http.StatusNotFound, "Problem not found")
		return
	}
	unlocked, tiers := grading.ComputeHintGate(failedCurr, hintsUsed, stepsRev)
	if !unlocked {
		writeError(w, http.StatusForbidden, fmt.Sprintf("Socratic hints unlock every 3 failed attempts (currently %d failures, %d tier(s) unlocked).", failedCurr, tiers))
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher, _ := w.(http.Flusher)

	err = grading.StreamSocraticHint(r.Context(), s.DB, pid, req.UserQuestion, s.Router, func(evt llm.StreamEvent) error {
		b, _ := json.Marshal(evt)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		if flusher != nil {
			flusher.Flush()
		}
		return nil
	})
	if err != nil {
		b, _ := json.Marshal(map[string]string{"event": "error", "error": err.Error()})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		if flusher != nil {
			flusher.Flush()
		}
	}
}

func (s *Server) handleRevealStep(w http.ResponseWriter, r *http.Request) {
	pid, err := strconv.Atoi(r.PathValue("problem_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid problem_id")
		return
	}
	res, err := grading.RevealNextDiscreteStep(s.DB, pid)
	if err != nil {
		if errors.Is(err, grading.ErrHintGateLocked) {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleStreamLectureChat(w http.ResponseWriter, r *http.Request) {
	var req models.SocraticChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher, _ := w.(http.Flusher)

	var subPtr, probPtr *int
	if req.SubtopicID != nil {
		v := int(*req.SubtopicID)
		subPtr = &v
	}
	if req.ProblemID != nil {
		v := int(*req.ProblemID)
		probPtr = &v
	}

	err := grading.StreamLectureTutor(r.Context(), s.DB, s.Cfg, req.CourseID, subPtr, probPtr, req.Message, req.ActivePage, s.Router, func(evt map[string]any) error {
		b, _ := json.Marshal(evt)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		if flusher != nil {
			flusher.Flush()
		}
		return nil
	})
	if err != nil {
		b, _ := json.Marshal(map[string]string{"event": "error", "error": err.Error()})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		if flusher != nil {
			flusher.Flush()
		}
	}
}
