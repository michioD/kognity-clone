package ingestion

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"kognity-backend/internal/config"
	"kognity-backend/internal/coursesync"
	"kognity-backend/internal/db"
	"kognity-backend/internal/mastery"
	"kognity-backend/internal/workers"
)

var MediaExtensions = map[string]bool{
	".mp4": true,
	".mp3": true,
	".wav": true,
	".m4a": true,
}

func CreateIngestionJob(conn *sql.DB, jobType, message string) (string, error) {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	jobID := hex.EncodeToString(b)
	nowISO := db.UtcNowISO()
	_, err := conn.Exec(`
		INSERT INTO background_jobs (id, job_type, status, progress, message, result_json, created_at, updated_at)
		VALUES (?, ?, 'queued', 0.0, ?, '{}', ?, ?)
	`, jobID, jobType, message, nowISO, nowISO)
	return jobID, err
}

func updateJob(conn *sql.DB, jobID, status string, progress float64, message string, result map[string]any, errMsg *string) {
	var resJSON *string
	if result != nil {
		b, _ := json.Marshal(result)
		s := string(b)
		resJSON = &s
	}
	_, _ = conn.Exec(`
		UPDATE background_jobs
		SET status = ?, progress = ?, message = ?, result_json = COALESCE(?, result_json), error = ?, updated_at = ?
		WHERE id = ?
	`, status, progress, message, resJSON, errMsg, db.UtcNowISO(), jobID)
}

func RunCourseUploadJob(
	conn *sql.DB,
	cfg *config.Settings,
	pdfHelper *workers.PDFHelper,
	jobID string,
	courseID int,
	courseSlug string,
	uploadedFiles []string,
) {
	updateJob(conn, jobID, "running", 0.1, "Preparing uploaded files...", nil, nil)

	var subID, topicID int64
	var subIDs []int
	var topicPtr *int64
	if err := conn.QueryRow("SELECT id, topic_id FROM subtopics WHERE course_id = ? ORDER BY id ASC LIMIT 1", courseID).Scan(&subID, &topicID); err == nil {
		subIDs = []int{int(subID)}
		topicPtr = &topicID
	}

	var kcIDs []int
	if rows, err := conn.Query("SELECT id FROM knowledge_components WHERE course_id = ? ORDER BY id ASC", courseID); err == nil {
		for rows.Next() {
			var kid int
			if rows.Scan(&kid) == nil {
				kcIDs = append(kcIDs, kid)
			}
		}
		_ = rows.Close()
	}

	uploadRoot := filepath.Join(cfg.ResolvedMediaDir(), courseSlug)
	_ = os.MkdirAll(uploadRoot, 0o755)

	var expanded []string
	for _, f := range uploadedFiles {
		if strings.EqualFold(filepath.Ext(f), ".zip") {
			updateJob(conn, jobID, "running", 0.2, "Extracting "+filepath.Base(f)+"...", nil, nil)
			stem := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
			extFiles, err := workers.ExtractZipSafe(f, filepath.Join(uploadRoot, stem))
			if err != nil {
				msg := err.Error()
				updateJob(conn, jobID, "failed", 1.0, "ZIP extraction failed", nil, &msg)
				return
			}
			expanded = append(expanded, extFiles...)
		} else {
			expanded = append(expanded, f)
		}
	}

	total := len(expanded)
	if total < 1 {
		total = 1
	}
	addedDocs, cropsCreated, mediaIndexed := 0, 0, 0

	for idx, fp := range expanded {
		ext := strings.ToLower(filepath.Ext(fp))
		pct := 0.25 + 0.65*(float64(idx)/float64(total))
		relPath := filepath.Base(fp)
		if rel, err := filepath.Rel(uploadRoot, fp); err == nil && !strings.HasPrefix(rel, "..") {
			relPath = filepath.ToSlash(rel)
		}

		if coursesync.SupportedExtensions[ext] {
			updateJob(conn, jobID, "running", pct, "Indexing "+filepath.Base(fp)+"...", nil, nil)
			res, err := coursesync.IndexDocumentIntoCourse(conn, cfg, pdfHelper, courseID, courseSlug, fp, relPath, subIDs, topicPtr, kcIDs, true)
			if err == nil {
				if res.Status == "added" || res.Status == "updated" {
					addedDocs++
				}
				cropsCreated += res.CropsCreated
			}
		} else if MediaExtensions[ext] {
			updateJob(conn, jobID, "running", pct, "Transcribing media "+filepath.Base(fp)+"...", nil, nil)
			segs := pdfHelper.TranscribeMedia(fp)
			rawBytes, _ := os.ReadFile(fp)
			sum := sha256.Sum256(rawBytes)
			fileHash := hex.EncodeToString(sum[:])
			st, _ := os.Stat(fp)
			var sizeBytes int64
			if st != nil {
				sizeBytes = st.Size()
			}
			absPath, _ := filepath.Abs(fp)
			nowISO := db.UtcNowISO()

			var tocEntries []map[string]any
			for i, s := range segs {
				if i >= 20 {
					break
				}
				t := s.Text
				if len(t) > 45 {
					t = t[:45]
				}
				tocEntries = append(tocEntries, map[string]any{"title": t, "start_sec": s.Start, "end_sec": s.End})
			}
			tocBytes, _ := json.Marshal(tocEntries)

			resD, err := conn.Exec(`
				INSERT OR REPLACE INTO course_documents (
					course_id, relative_path, abs_path, file_type, sha256, page_count, size_bytes, toc_json, ingested_at
				) VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?)
			`, courseID, relPath, absPath, strings.TrimPrefix(ext, "."), fileHash, sizeBytes, string(tocBytes), nowISO)
			if err == nil {
				docID, _ := resD.LastInsertId()
				for sIdx, seg := range segs {
					pRes, perr := conn.Exec(`
						INSERT INTO course_passages (course_id, doc_id, source_file, page_number, start_sec, end_sec, chunk_index, content)
						VALUES (?, ?, ?, 1, ?, ?, ?, ?)
					`, courseID, docID, relPath, seg.Start, seg.End, sIdx, seg.Text)
					if perr == nil {
						pid, _ := pRes.LastInsertId()
						_, _ = conn.Exec(`
							INSERT INTO course_passages_fts (content, source_file, course_id, doc_id, page_number, start_sec, passage_id)
							VALUES (?, ?, ?, ?, 1, ?, ?)
						`, seg.Text, relPath, courseID, docID, seg.Start, pid)
					}
				}
				endSec := 60.0
				if len(segs) > 0 {
					endSec = segs[0].End
				}
				stem := strings.TrimSuffix(filepath.Base(fp), filepath.Ext(fp))
				pRows, _ := conn.Query("SELECT id FROM problems WHERE course_id = ? LIMIT 10", courseID)
				if pRows != nil {
					var pids []int
					for pRows.Next() {
						var pid int
						if pRows.Scan(&pid) == nil {
							pids = append(pids, pid)
						}
					}
					_ = pRows.Close()
					for _, pid := range pids {
						_, _ = conn.Exec(`
							INSERT INTO problem_readings (problem_id, doc_id, label, reading_type, start_sec, end_sec)
							VALUES (?, ?, ?, 'media', ?, ?)
						`, pid, docID, stem+" @ 0:00", 0.0, endSec)
					}
				}
				mediaIndexed++
			}
		}
	}

	_ = mastery.RecomputeCourseRollups(conn, courseID, 0.0)
	updateJob(
		conn,
		jobID,
		"completed",
		1.0,
		fmt.Sprintf("Indexed %d document(s), %d media file(s), %d PDF exercise crops.", addedDocs, mediaIndexed, cropsCreated),
		map[string]any{"course_id": courseID, "added_docs": addedDocs, "media_indexed": mediaIndexed, "crops_created": cropsCreated},
		nil,
	)
}
