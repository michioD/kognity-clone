package ingestion

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"kognity-backend/internal/config"
	"kognity-backend/internal/coursesync"
	"kognity-backend/internal/db"
	"kognity-backend/internal/llm"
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

type UploadFile struct {
	Path, SHA256 string
	Size         int64
}

type folderJob struct {
	conn                            *sql.DB
	cfg                             *config.Settings
	router                          llm.Generator
	pdf                             *workers.PDFHelper
	course, topic                   int
	slug, id                        string
	local                           bool
	docs, media, exercises, skipped int
	scannedOK, failedScans          int
	firstScanErr                    string
	lastUpdate                      time.Time
}

// Report at most ten intermediate states a second, even for thousands of tiny files,
// while always flushing explicit analysis stage transitions.
func (j *folderJob) progress(fraction float64, message string) {
	if !strings.HasPrefix(message, "Analyzing ") && time.Since(j.lastUpdate) < 100*time.Millisecond {
		return
	}
	j.lastUpdate = time.Now()
	updateJob(j.conn, j.id, "running", fraction, message, nil, nil)
}

func RunCourseUploadJob(conn *sql.DB, cfg *config.Settings, pdfHelper *workers.PDFHelper, jobID string, courseID int, courseSlug string, targetTopicID int, files []UploadFile, router llm.Generator) {
	settings := router.GetRuntimeSettings(conn)
	j := folderJob{conn: conn, cfg: cfg, pdf: pdfHelper, router: router, course: courseID, topic: targetTopicID, slug: courseSlug, id: jobID, local: settings.OpenAICompatBaseURL == "" && (settings.GeminiAPIKey == "" || llm.MonthlyBudgetUSD() == 0)}
	j.progress(.01, "Preparing materials…")
	if err := j.index(files); err != nil {
		msg := err.Error()
		updateJob(conn, jobID, "failed", 1, "Indexing failed", nil, &msg)
		return
	}
	if j.failedScans > 0 && j.scannedOK == 0 && j.exercises == 0 {
		msg := j.firstScanErr
		updateJob(conn, jobID, "failed", 1, "Indexing failed", nil, &msg)
		return
	}
	if j.docs+j.media+j.exercises > 0 {
		_ = mastery.RecomputeCourseRollups(conn, courseID, 0)
	}
	msg := fmt.Sprintf("Indexed %d document(s), %d media file(s), %d new exercises.", j.docs, j.media, j.exercises)
	if j.skipped > 0 {
		msg += fmt.Sprintf(" %d unchanged.", j.skipped)
	}
	if j.failedScans > 0 {
		msg += fmt.Sprintf(" (%d file(s) failed exercise scan: %s)", j.failedScans, j.firstScanErr)
	}
	updateJob(conn, jobID, "completed", 1, msg, map[string]any{"local_only": j.local, "course_id": courseID, "added_docs": j.docs, "media_indexed": j.media, "crops_created": j.exercises, "unchanged": j.skipped, "failed_scans": j.failedScans}, nil)
}

type prepared struct {
	coursesync.Document
	id        int64
	scan      bool
	localScan bool
	textbook  bool
	crops     []workers.ExtractedCrop
	cropErr   error
	err       error
}

// Bound the number of Python interpreters across simultaneous folder imports.
var slots = make(chan struct{}, min(4, runtime.GOMAXPROCS(0)))

func (j *folderJob) index(files []UploadFile) error {
	root := filepath.Join(j.cfg.ResolvedMediaDir(), j.slug)
	var docs []prepared
	for _, f := range files {
		if strings.EqualFold(filepath.Ext(f.Path), ".zip") {
			j.progress(.03, "Extracting "+filepath.Base(f.Path))
			paths, err := workers.ExtractZipSafe(f.Path, strings.TrimSuffix(f.Path, filepath.Ext(f.Path)))
			if err != nil {
				return err
			}
			for _, path := range paths {
				docs = append(docs, prepared{Document: coursesync.Document{Path: path}})
			}
		} else {
			docs = append(docs, prepared{Document: coursesync.Document{Path: f.Path, SHA256: f.SHA256, Size: f.Size}})
		}
	}
	// Resolve archive collisions before any worker uses a cached file hash.
	last := map[string]int{}
	for i, d := range docs {
		last[d.Path] = i
	}
	queue := docs[:0]
	for i, d := range docs {
		ext := strings.ToLower(filepath.Ext(d.Path))
		if last[d.Path] != i || (!coursesync.SupportedExtensions[ext] && !MediaExtensions[ext]) {
			continue
		}
		rel, err := filepath.Rel(root, d.Path)
		if err != nil || !filepath.IsLocal(rel) {
			return fmt.Errorf("invalid document path")
		}
		d.RelativePath = filepath.ToSlash(rel)
		queue = append(queue, d)
	}
	if len(queue) == 0 {
		return fmt.Errorf("no supported course materials found")
	}
	// Reserve one slot, then take any spare slots without waiting on other jobs.
	slots <- struct{}{}
	helpers := []*workers.PDFHelper{j.pdf.Session()}
reserve:
	for len(helpers) < len(queue) {
		select {
		case slots <- struct{}{}:
			helpers = append(helpers, j.pdf.Session())
		default:
			break reserve
		}
	}
	defer func() {
		for _, h := range helpers {
			h.Close()
			<-slots
		}
	}()
	// Only one window of pages/crops is resident at a time. SQLite writes and
	// placement remain in input order, including for equal filenames in different folders.
	for start := 0; start < len(queue); start += len(helpers) {
		window := queue[start:min(len(queue), start+len(helpers))]
		j.progress(.05+.94*float64(start)/float64(len(queue)), fmt.Sprintf("Indexing %d of %d · %s", start+1, len(queue), filepath.Base(window[0].Path)))
		var wg sync.WaitGroup
		for i := range window {
			wg.Go(func() { window[i].err = j.prepare(&window[i], helpers[i]) })
		}
		wg.Wait()
		for i := range window {
			d := &window[i]
			if d.err != nil {
				return d.err
			}
			fileIdx := start + i
			j.progress(.05+.94*float64(fileIdx)/float64(len(queue)), fmt.Sprintf("Indexing %d of %d · %s", fileIdx+1, len(queue), filepath.Base(d.Path)))
			if err := j.commit(d, helpers[0], fileIdx, len(queue)); err != nil {
				return fmt.Errorf("%s: %w", d.RelativePath, err)
			}
			d.Pages = nil
			d.crops = nil
		}
	}
	return nil
}

func (j *folderJob) prepare(d *prepared, pdf *workers.PDFHelper) error {
	if d.SHA256 == "" {
		var err error
		d.SHA256, d.Size, err = coursesync.SHA256File(d.Path)
		if err != nil {
			return err
		}
	}
	err := j.conn.QueryRow(`SELECT id FROM course_documents WHERE course_id=? AND sha256=?
		AND (relative_path=? OR NOT EXISTS(SELECT 1 FROM course_documents WHERE course_id=? AND relative_path=?))
		ORDER BY (relative_path=?) DESC,id LIMIT 1`, j.course, d.SHA256, d.RelativePath, j.course, d.RelativePath, d.RelativePath).Scan(&d.id)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	ext := strings.ToLower(filepath.Ext(d.Path))
	if MediaExtensions[ext] {
		return nil
	}
	if d.id == 0 {
		d.Extract(pdf)
	}
	if ext == ".pdf" {
		if d.id > 0 {
			if err := j.conn.QueryRow(`SELECT EXISTS(SELECT 1 FROM course_passages WHERE doc_id=? AND lower(content) LIKE '%practice problem % (solution page %')`, d.id).Scan(&d.textbook); err != nil {
				return err
			}
		} else {
			for _, page := range d.Pages {
				text := strings.ToLower(page.Text)
				if strings.Contains(text, "practice problem ") && strings.Contains(text, " (solution page ") {
					d.textbook = true
					break
				}
			}
		}
	}
	d.localScan = j.local || d.textbook
	if d.localScan {
		if ext != ".pdf" {
			return nil
		}
		var done int
		if j.conn.QueryRow("SELECT 1 FROM bank_scans WHERE course_id=? AND hash IN (?,?)", j.course, d.SHA256, localScanKey(j.topic, d.SHA256)).Scan(&done) == nil {
			return nil
		}
		// A changed file at the same path must not reuse stale screenshots.
		d.crops, err = pdf.ExtractCrops(d.Path, j.slug, d.SHA256, j.cfg.ResolvedCropsDir(), 1000, d.textbook)
		if err != nil {
			// Store the searchable document even if the PDF worker cannot crop it.
			d.cropErr = err
		}
	}
	d.scan = true
	return nil
}

func (j *folderJob) commit(d *prepared, pdf *workers.PDFHelper, fileIdx, totalFiles int) error {
	if d.id != 0 {
		j.skipped++
	} else if MediaExtensions[strings.ToLower(filepath.Ext(d.Path))] {
		if err := j.indexMedia(d); err != nil {
			return err
		}
		j.media++
		return nil
	} else {
		res, err := coursesync.StoreDocument(j.conn, j.course, d.Document)
		if err != nil {
			return err
		}
		d.id = res.DocID
		j.docs++
	}
	if !d.scan {
		return nil
	}
	base := filepath.Base(d.Path)
	n, err := 0, d.cropErr
	if err == nil {
		n, err = scanBankWithProgress(j.conn, j.cfg, pdf, j.router, j.course, j.topic, d.id, j.slug, d.Path, d.localScan, d.crops, func(start, end, total int) {
			j.progress(.05+.94*float64(fileIdx)/float64(max(totalFiles, 1)), fmt.Sprintf("Analyzing %d of %d · %s (p.%d-%d/%d)", fileIdx+1, totalFiles, base, start, end, total))
		})
	}
	if err != nil && !d.localScan && strings.EqualFold(filepath.Ext(d.Path), ".pdf") {
		crops, cropErr := pdf.ExtractCrops(d.Path, j.slug, d.SHA256, j.cfg.ResolvedCropsDir(), 1000, d.textbook)
		if cropErr == nil {
			localCount, localErr := scanBank(j.conn, j.cfg, pdf, j.router, j.course, j.topic, d.id, j.slug, d.Path, true, crops)
			n += localCount
			if localErr == nil && localCount > 0 {
				err = fmt.Errorf("used local extraction after %w", err)
			}
		}
	}
	j.exercises += n
	if err != nil {
		log.Printf("[ingestion] scanBank failed for %s: %v", d.RelativePath, err)
		j.failedScans++
		if j.firstScanErr == "" {
			j.firstScanErr = fmt.Sprintf("%s: %v", d.RelativePath, err)
		}
		return nil
	}
	j.scannedOK++
	return nil
}

func (j *folderJob) indexMedia(d *prepared) error {
	conn, courseID, fp, relPath := j.conn, j.course, d.Path, d.RelativePath
	ext := strings.ToLower(filepath.Ext(fp))
	segs := j.pdf.TranscribeMedia(fp)
	fileHash, sizeBytes := d.SHA256, d.Size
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
	}
	return err
}
