package api

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"kognity-backend/internal/db"
	"kognity-backend/internal/ingestion"
	"kognity-backend/internal/mastery"
)

func (s *Server) handleUploadCourse(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(256 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid multipart upload")
		return
	}
	_ = s.Cfg.EnsureDirs()
	nowISO := db.UtcNowISO()

	var courseID int
	var courseSlug string

	if cidRaw := strings.TrimSpace(r.FormValue("course_id")); cidRaw != "" {
		cid, err := strconv.Atoi(cidRaw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "Invalid course_id")
			return
		}
		if err := s.DB.QueryRow("SELECT slug FROM courses WHERE id = ?", cid).Scan(&courseSlug); err != nil {
			writeError(w, http.StatusNotFound, "Course not found")
			return
		}
		courseID = cid
	} else {
		code := strings.TrimSpace(r.FormValue("course_code"))
		if code == "" {
			code = "CUSTOM"
		}
		title := strings.TrimSpace(r.FormValue("course_title"))
		if title == "" {
			title = code + " Course"
		}
		slug := slugify(code)
		if code == "" {
			slug = slugify(title)
		}
		var ex int
		if s.DB.QueryRow("SELECT id FROM courses WHERE slug = ?", slug).Scan(&ex) == nil {
			slug = fmt.Sprintf("%s-%d", slug, len(title)*131%10000)
		}
		res, err := s.DB.Exec("INSERT INTO courses (slug, code, title, description, created_at, updated_at) VALUES (?, ?, ?, '', ?, ?)",
			slug, strings.ToUpper(code), title, nowISO, nowISO)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		cid64, _ := res.LastInsertId()
		courseID = int(cid64)
		courseSlug = slug

		tRes, _ := s.DB.Exec("INSERT INTO topics (course_id, slug, title, order_index) VALUES (?, 'topic-1', 'Topic 1: Core Materials', 0)", courseID)
		tid, _ := tRes.LastInsertId()
		_, _ = s.DB.Exec("INSERT INTO subtopics (course_id, topic_id, slug, title, order_index) VALUES (?, ?, 'topic-1-1', '1.1 Uploaded Unit', 0)", courseID, tid)
		_, _ = s.DB.Exec("INSERT INTO knowledge_components (course_id, slug, name) VALUES (?, 'core-unit', 'Core Unit')", courseID)
		_ = mastery.RecomputeCourseRollups(s.DB, courseID, 0.0)
	}

	uploadDir := filepath.Join(s.Cfg.ResolvedMediaDir(), courseSlug)
	_ = os.MkdirAll(uploadDir, 0o755)

	formFiles := r.MultipartForm.File["files"]
	if len(formFiles) == 0 {
		writeError(w, http.StatusBadRequest, "No files uploaded")
		return
	}
	var savedPaths []string
	for _, fh := range formFiles {
		fname := filepath.Base(fh.Filename)
		if fname == "" || fname == "." {
			fname = "upload.bin"
		}
		dest := filepath.Join(uploadDir, fname)
		src, err := fh.Open()
		if err != nil {
			continue
		}
		dst, err := os.Create(dest)
		if err != nil {
			_ = src.Close()
			continue
		}
		_, _ = io.Copy(dst, src)
		_ = dst.Close()
		_ = src.Close()
		savedPaths = append(savedPaths, dest)
	}

	jobID, err := ingestion.CreateIngestionJob(s.DB, "course_upload", fmt.Sprintf("Queued %d file(s) for %s", len(savedPaths), courseSlug))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	go ingestion.RunCourseUploadJob(s.DB, s.Cfg, s.PDFHelper, jobID, courseID, courseSlug, savedPaths)

	writeJSON(w, http.StatusOK, map[string]any{
		"job_id":      jobID,
		"course_id":   courseID,
		"course_slug": courseSlug,
		"file_count":  len(savedPaths),
	})
}

func (s *Server) handleGetJobStatus(w http.ResponseWriter, r *http.Request) {
	jobID := r.PathValue("job_id")
	var id, jType, status, msg, resJSON, createdAt, updatedAt string
	var progress float64
	var errText sql.NullString
	if err := s.readConn().QueryRow(`
		SELECT id, job_type, status, progress, message, result_json, error, created_at, updated_at
		FROM background_jobs WHERE id = ?
	`, jobID).Scan(&id, &jType, &status, &progress, &msg, &resJSON, &errText, &createdAt, &updatedAt); err != nil {
		writeError(w, http.StatusNotFound, "Job not found")
		return
	}
	var resMap map[string]any
	_ = json.Unmarshal([]byte(resJSON), &resMap)
	var ep *string
	if errText.Valid {
		s := errText.String
		ep = &s
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": id, "job_type": jType, "status": status, "progress": progress,
		"message": msg, "result": resMap, "error": ep, "created_at": createdAt, "updated_at": updatedAt,
	})
}

func (s *Server) handleStreamJobProgress(w http.ResponseWriter, r *http.Request) {
	jobID := r.PathValue("job_id")
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher, _ := w.(http.Flusher)

	for i := 0; i < 180; i++ {
		var id, status, msg, resJSON string
		var progress float64
		var errText sql.NullString
		err := s.readConn().QueryRow(`
			SELECT id, status, progress, message, result_json, error
			FROM background_jobs WHERE id = ?
		`, jobID).Scan(&id, &status, &progress, &msg, &resJSON, &errText)
		if err != nil {
			b, _ := json.Marshal(map[string]string{"status": "not_found"})
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			if flusher != nil {
				flusher.Flush()
			}
			return
		}
		var resMap map[string]any
		_ = json.Unmarshal([]byte(resJSON), &resMap)
		var ep *string
		if errText.Valid {
			v := errText.String
			ep = &v
		}
		b, _ := json.Marshal(map[string]any{
			"id": id, "status": status, "progress": progress, "message": msg, "result": resMap, "error": ep,
		})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		if flusher != nil {
			flusher.Flush()
		}
		if status == "completed" || status == "failed" {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}
