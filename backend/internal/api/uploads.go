package api

import (
	"bufio"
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
	"time"

	"kognity-backend/internal/coursesync"
	"kognity-backend/internal/db"
	"kognity-backend/internal/ingestion"
)

func (s *Server) handleUploadCourse(w http.ResponseWriter, r *http.Request) {
	reader, err := r.MultipartReader()
	if err != nil {
		writeError(w, 400, "Expected multipart upload")
		return
	}
	if err = s.Cfg.EnsureDirs(); err != nil {
		writeError(w, 500, "Storage unavailable")
		return
	}
	stage, err := os.MkdirTemp(s.Cfg.ResolvedDataDir(), "incoming-")
	if err != nil {
		writeError(w, 500, "Storage unavailable")
		return
	}
	defer os.RemoveAll(stage)
	upload := stagedUpload{dir: stage}
	if err = upload.read(reader); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	s.finalizeCourseUpload(w, &upload)
}

func (s *Server) finalizeCourseUpload(w http.ResponseWriter, upload *stagedUpload) {
	fields := upload.fields
	if fields["topic_id"] != "" && fields["course_id"] == "" {
		writeError(w, 400, "Course required")
		return
	}
	nowISO := db.UtcNowISO()

	var courseID int
	var courseSlug string

	if cidRaw := strings.TrimSpace(fields["course_id"]); cidRaw != "" {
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
		code := strings.TrimSpace(fields["course_code"])
		if code == "" {
			code = "CUSTOM"
		}
		title := strings.TrimSpace(fields["course_title"])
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
		res, err := s.DB.Exec("INSERT INTO courses (slug, code, title, description, source_folder, notation_sheet, created_at, updated_at) VALUES (?, ?, ?, '', '', '', ?, ?)",
			slug, strings.ToUpper(code), title, nowISO, nowISO)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		cid64, _ := res.LastInsertId()
		courseID = int(cid64)
		courseSlug = slug

	}

	topicID := 0
	if raw := strings.TrimSpace(fields["topic_id"]); raw != "" {
		var err error
		topicID, err = strconv.Atoi(raw)
		var exists int
		if err != nil || s.DB.QueryRow("SELECT 1 FROM topics WHERE id = ? AND course_id = ?", topicID, courseID).Scan(&exists) != nil {
			writeError(w, http.StatusBadRequest, "Invalid topic_id for course")
			return
		}
	}
	uploadDir := filepath.Join(s.Cfg.ResolvedMediaDir(), courseSlug)
	// Keep file contents stable while the background job uses the hashes
	// calculated during transfer. Other courses can still import concurrently.
	if _, busy := s.imports.LoadOrStore(courseID, true); busy {
		writeError(w, http.StatusConflict, "Another import is running for this course.")
		return
	}
	if !upload.verifyReuse(uploadDir) {
		s.imports.Delete(courseID)
		writeError(w, http.StatusPreconditionFailed, "Stored materials changed. Retry with original files.")
		return
	}
	if err := upload.publish(uploadDir); err != nil {
		s.imports.Delete(courseID)
		writeError(w, 500, "Could not store materials")
		return
	}
	jobID, err := ingestion.CreateIngestionJob(s.DB, "course_upload", fmt.Sprintf("Queued %d file(s) for %s", len(upload.files), courseSlug))
	if err != nil {
		s.imports.Delete(courseID)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	go func(files []ingestion.UploadFile) {
		defer s.imports.Delete(courseID)
		ingestion.RunCourseUploadJob(s.DB, s.Cfg, s.PDFHelper, jobID, courseID, courseSlug, topicID, files, s.Router)
	}(upload.files)

	writeJSON(w, http.StatusOK, map[string]any{
		"job_id":      jobID,
		"course_id":   courseID,
		"course_slug": courseSlug,
		"file_count":  len(upload.files),
	})
}

type chunkUploadMeta struct {
	Fields         map[string]string `json:"fields"`
	Mode           string            `json:"mode"`
	Paths          []string          `json:"paths,omitempty"`
	FolderManifest string            `json:"folder_manifest,omitempty"`
}

func isHexUploadID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func validChunkPart(part string) bool {
	if part == "payload" || part == "text_gzip" {
		return true
	}
	if strings.HasPrefix(part, "file_") {
		idx, err := strconv.Atoi(strings.TrimPrefix(part, "file_"))
		return err == nil && idx >= 0
	}
	return false
}

func (s *Server) handleInitChunkedUpload(w http.ResponseWriter, r *http.Request) {
	var meta chunkUploadMeta
	if err := json.NewDecoder(io.LimitReader(r.Body, 5<<20)).Decode(&meta); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid upload metadata")
		return
	}
	if meta.Fields == nil {
		meta.Fields = map[string]string{}
	}
	if meta.Fields["topic_id"] != "" && meta.Fields["course_id"] == "" {
		writeError(w, http.StatusBadRequest, "Course required")
		return
	}
	switch meta.Mode {
	case "files":
		if len(meta.Paths) == 0 {
			writeError(w, http.StatusBadRequest, "No files specified")
			return
		}
		seen := map[string]bool{}
		for _, p := range meta.Paths {
			if !validPath(p) || seen[p] {
				writeError(w, http.StatusBadRequest, "Invalid or duplicate file path")
				return
			}
			seen[p] = true
		}
	case "folder":
		var test stagedUpload
		if err := test.manifest([]byte(meta.FolderManifest)); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	default:
		writeError(w, http.StatusBadRequest, "Invalid upload mode")
		return
	}
	if err := s.Cfg.EnsureDirs(); err != nil {
		writeError(w, http.StatusInternalServerError, "Storage unavailable")
		return
	}
	var rb [16]byte
	if _, err := rand.Read(rb[:]); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to generate upload ID")
		return
	}
	uploadID := hex.EncodeToString(rb[:])
	stage := filepath.Join(s.Cfg.ResolvedDataDir(), "incoming-chunks-"+uploadID)
	if err := os.MkdirAll(stage, 0755); err != nil {
		writeError(w, http.StatusInternalServerError, "Storage unavailable")
		return
	}
	rawMeta, _ := json.Marshal(meta)
	if err := os.WriteFile(filepath.Join(stage, "meta.json"), rawMeta, 0644); err != nil {
		_ = os.RemoveAll(stage)
		writeError(w, http.StatusInternalServerError, "Storage unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"upload_id": uploadID})
}

func (s *Server) handleChunkedUploadPart(w http.ResponseWriter, r *http.Request) {
	uploadID := r.URL.Query().Get("upload_id")
	part := r.URL.Query().Get("part")
	idxRaw := r.URL.Query().Get("index")
	idx, err := strconv.Atoi(idxRaw)
	if !isHexUploadID(uploadID) || !validChunkPart(part) || err != nil || idx < 0 {
		writeError(w, http.StatusBadRequest, "Invalid chunk parameters")
		return
	}
	stage := filepath.Join(s.Cfg.ResolvedDataDir(), "incoming-chunks-"+uploadID)
	if _, err := os.Stat(filepath.Join(stage, "meta.json")); err != nil {
		writeError(w, http.StatusNotFound, "Upload session not found")
		return
	}

	seqPath := filepath.Join(stage, part+".seq")
	expected := 0
	if rawSeq, err := os.ReadFile(seqPath); err == nil {
		if v, convErr := strconv.Atoi(strings.TrimSpace(string(rawSeq))); convErr == nil {
			expected = v
		}
	}
	if idx < expected {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deduped": true})
		return
	}
	if idx > expected {
		writeError(w, http.StatusConflict, "Out of order chunk")
		return
	}

	binPath := filepath.Join(stage, part+".bin")
	f, err := os.OpenFile(binPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Storage unavailable")
		return
	}
	_, copyErr := io.Copy(f, r.Body)
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil {
		writeError(w, http.StatusInternalServerError, "Failed to write chunk")
		return
	}
	if err := os.WriteFile(seqPath, []byte(strconv.Itoa(expected+1)), 0644); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to update chunk state")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "next_index": expected + 1})
}

func (s *Server) handleCompleteChunkedUpload(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UploadID string `json:"upload_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !isHexUploadID(req.UploadID) {
		writeError(w, http.StatusBadRequest, "Invalid upload_id")
		return
	}
	stage := filepath.Join(s.Cfg.ResolvedDataDir(), "incoming-chunks-"+req.UploadID)
	rawMeta, err := os.ReadFile(filepath.Join(stage, "meta.json"))
	if err != nil {
		writeError(w, http.StatusNotFound, "Upload session not found")
		return
	}
	defer os.RemoveAll(stage)

	var meta chunkUploadMeta
	if err := json.Unmarshal(rawMeta, &meta); err != nil {
		writeError(w, http.StatusBadRequest, "Corrupt upload metadata")
		return
	}

	upload := stagedUpload{
		dir:    stage,
		fields: meta.Fields,
		writer: bufio.NewWriterSize(io.Discard, 128<<10),
		buffer: make([]byte, 32<<10),
	}

	switch meta.Mode {
	case "folder":
		if err := upload.manifest([]byte(meta.FolderManifest)); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if f, err := os.Open(filepath.Join(stage, "payload.bin")); err == nil {
			pErr := upload.payload(f, false)
			_ = f.Close()
			if pErr != nil {
				writeError(w, http.StatusBadRequest, pErr.Error())
				return
			}
		}
		if f, err := os.Open(filepath.Join(stage, "text_gzip.bin")); err == nil {
			pErr := upload.payload(f, true)
			_ = f.Close()
			if pErr != nil {
				writeError(w, http.StatusBadRequest, pErr.Error())
				return
			}
		}
		for i, entry := range upload.entries {
			if entry.Reuse != "" && upload.fields["course_id"] == "" {
				writeError(w, http.StatusBadRequest, "cannot reuse files in a new course")
				return
			}
			if entry.Reuse == "" && upload.files[i].Path == "" {
				writeError(w, http.StatusBadRequest, "missing folder stream")
				return
			}
		}
	case "files":
		upload.files = make([]ingestion.UploadFile, len(meta.Paths))
		upload.entries = make([]folderEntry, len(meta.Paths))
		for i, p := range meta.Paths {
			binPath := filepath.Join(stage, fmt.Sprintf("file_%d.bin", i))
			hash, size, err := coursesync.SHA256File(binPath)
			if err != nil {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("missing uploaded file %s", p))
				return
			}
			upload.files[i] = ingestion.UploadFile{Path: binPath, SHA256: hash, Size: size}
			upload.entries[i] = folderEntry{Path: p}
		}
	default:
		writeError(w, http.StatusBadRequest, "Invalid upload mode")
		return
	}

	s.finalizeCourseUpload(w, &upload)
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
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("Connection", "keep-alive")
	flusher, _ := w.(http.Flusher)

	interval := 50 * time.Millisecond
	for {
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
		case <-time.After(interval):
			interval = min(500*time.Millisecond, interval*2)
		}
	}
}

func (s *Server) review(w http.ResponseWriter, r *http.Request) {
	course, _ := strconv.Atoi(r.PathValue("course"))
	if r.Method == "POST" {
		id, _ := strconv.Atoi(r.PathValue("id"))
		if e := ingestion.Resolve(s.DB, course, id, r.URL.Query().Get("choice")); e != nil {
			writeError(w, 409, "Placement unavailable. Refresh the course.")
			return
		}
		writeJSON(w, 200, true)
		return
	}
	rows, e := s.readConn().Query("SELECT id,payload FROM bank_review WHERE course_id=? ORDER BY id", course)
	if e != nil {
		writeError(w, 500, e.Error())
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id int
		var raw string
		if rows.Scan(&id, &raw) == nil {
			items = append(items, map[string]any{"id": id, "question": json.RawMessage(raw)})
		}
	}
	writeJSON(w, 200, items)
}
