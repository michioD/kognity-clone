package api

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"kognity-backend/internal/grading"
	"kognity-backend/internal/models"
)

var allowedImageExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".webp": true,
}

func (s *Server) handleSubmitAnswer(w http.ResponseWriter, r *http.Request) {
	var req models.SubmitAnswerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if req.ActiveSeconds < 0 {
		req.ActiveSeconds = 0
	}
	att, err := grading.SubmitTextAttempt(r.Context(), s.DB, s.Cfg, s.SymPy, req.ProblemID, req.UserAnswerText, req.ActiveSeconds, s.Router)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, att)
}

func (s *Server) handleSubmitAnswerStream(w http.ResponseWriter, r *http.Request) {
	var req models.SubmitAnswerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if req.ActiveSeconds < 0 {
		req.ActiveSeconds = 0
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher, _ := w.(http.Flusher)

	emit := func(payload any) {
		b, _ := json.Marshal(payload)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		if flusher != nil {
			flusher.Flush()
		}
	}

	att, err := grading.SubmitTextAttemptStream(
		r.Context(), s.DB, s.Cfg, s.SymPy, req.ProblemID, req.UserAnswerText, req.ActiveSeconds, s.Router,
		func(stage string) {
			emit(map[string]any{"event": "stage", "stage": stage})
		},
		func(delta string) {
			emit(map[string]any{"event": "delta", "text": delta})
		},
	)
	if err != nil {
		emit(map[string]any{"event": "error", "detail": err.Error()})
		return
	}
	emit(map[string]any{"event": "done", "attempt": att})
}

func (s *Server) handlePhotoTranscribe(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid multipart form")
		return
	}
	pid, err := strconv.Atoi(r.FormValue("problem_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid problem_id")
		return
	}
	activeSec, _ := strconv.Atoi(r.FormValue("active_seconds"))
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "Missing uploaded image file")
		return
	}
	defer file.Close()

	ext := strings.ToLower(filepath.Ext(header.Filename))
	if ext == "" {
		ext = ".png"
	}
	if !allowedImageExts[ext] {
		writeError(w, http.StatusBadRequest, "Only .png, .jpg, .jpeg, .webp files supported")
		return
	}
	content, err := io.ReadAll(file)
	if err != nil || len(content) == 0 {
		writeError(w, http.StatusBadRequest, "Uploaded image is empty")
		return
	}
	_ = s.Cfg.EnsureDirs()
	rnd := make([]byte, 6)
	_, _ = rand.Read(rnd)
	relPath := filepath.ToSlash(filepath.Join("submissions", "sub_"+strconv.Itoa(pid)+"_"+hex.EncodeToString(rnd)+ext))
	if err := os.WriteFile(filepath.Join(s.Cfg.ResolvedUploadsDir(), relPath), content, 0o644); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	att, err := grading.SubmitPhotoStepA(r.Context(), s.DB, s.Cfg, s.SymPy, pid, relPath, activeSec, s.Router)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, att)
}

func (s *Server) handlePhotoConfirm(w http.ResponseWriter, r *http.Request) {
	aid, err := strconv.Atoi(r.PathValue("attempt_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid attempt_id")
		return
	}
	var req models.ConfirmTranscriptionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	att, err := grading.ConfirmPhotoStepB(r.Context(), s.DB, s.Cfg, s.SymPy, aid, req.TranscriptionMarkdown, req.ActiveSeconds, s.Router)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, att)
}

func (s *Server) handleListAttempts(w http.ResponseWriter, r *http.Request) {
	pidRaw := r.URL.Query().Get("problem_id")
	cidRaw := r.URL.Query().Get("course_id")

	var rows *sql.Rows
	var err error
	if pidRaw != "" {
		pid, _ := strconv.Atoi(pidRaw)
		rows, err = s.readConn().Query("SELECT id, problem_id, variant_id FROM attempts WHERE problem_id = ? ORDER BY id DESC LIMIT 50", pid)
	} else if cidRaw != "" {
		cid, _ := strconv.Atoi(cidRaw)
		rows, err = s.readConn().Query("SELECT id, problem_id, variant_id FROM attempts WHERE course_id = ? ORDER BY id DESC LIMIT 50", cid)
	} else {
		rows, err = s.readConn().Query("SELECT id, problem_id, variant_id FROM attempts ORDER BY id DESC LIMIT 50")
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	type pair struct{ aid, pid, vid int }
	var list []pair
	for rows.Next() {
		var p pair
		if rows.Scan(&p.aid, &p.pid, &p.vid) == nil {
			list = append(list, p)
		}
	}
	_ = rows.Close()

	out := []models.AttemptOut{}
	for _, p := range list {
		ref, _ := grading.LoadReferenceRow(s.readConn(), p.pid, p.vid)
		if att, err := grading.LoadAttemptOut(s.readConn(), int64(p.aid), ref); err == nil {
			out = append(out, att)
		}
	}
	writeJSON(w, http.StatusOK, out)
}
