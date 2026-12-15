package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kognity-backend/internal/config"
	"kognity-backend/internal/db"
	"kognity-backend/internal/llm"
	"kognity-backend/internal/models"
	"kognity-backend/internal/workers"
)

func doReq(h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestCourseCRUDAndDrillSubmitHTTP(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Load()
	cfg.DataDir = filepath.Join(tmp, "data")
	cfg.CourseDir = filepath.Join(tmp, "course-dir")
	cfg.SkillsDir = filepath.Join(tmp, "skills")

	conn, err := db.InitDB(filepath.Join(tmp, "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	sympy := workers.NewWarmSymPyWorker(cfg.PythonExecutable(), cfg.WorkersDir())
	pdfHelper := workers.NewPDFHelper(cfg.PythonExecutable(), cfg.WorkersDir())
	h := NewServer(conn, cfg, sympy, pdfHelper, llm.NewRouter(cfg)).Handler()

	// 1. Health check
	wHealth := doReq(h, http.MethodGet, "/api/health", nil)
	if wHealth.Code != 200 {
		t.Fatalf("health check failed: status=%d body=%s", wHealth.Code, wHealth.Body.String())
	}

	// 2. Create course & list courses
	wPost := doReq(h, http.MethodPost, "/api/courses", models.CourseCreateRequest{Code: "SF2863", Title: "Systems Eng"})
	if wPost.Code != 200 {
		t.Fatalf("POST /api/courses failed: status=%d body=%s", wPost.Code, wPost.Body.String())
	}
	var created models.CourseSummary
	_ = json.NewDecoder(wPost.Body).Decode(&created)

	// 3. Seed deterministic drill & check GET /api/courses/{id}
	wDrill := doReq(h, http.MethodPost, "/api/problems/drills/generate", map[string]any{
		"course_slug": "sf2863", "difficulty_tier": "easy", "count": 1, "seed": 42,
	})
	if wDrill.Code != 200 {
		t.Fatalf("POST /api/problems/drills/generate failed: status=%d body=%s", wDrill.Code, wDrill.Body.String())
	}
	var drillList []map[string]any
	_ = json.NewDecoder(wDrill.Body).Decode(&drillList)
	if len(drillList) != 1 {
		t.Fatalf("Expected 1 drill created, got %d", len(drillList))
	}

	// 4. Deterministic grading ($0) on seeded drill via HTTP /api/grading/submit
	pid := int(drillList[0]["id"].(float64))
	var finalAns string
	_ = conn.QueryRow("SELECT final_answer FROM reference_solutions WHERE problem_id = ? AND variant_id = 0", pid).Scan(&finalAns)
	wSub := doReq(h, http.MethodPost, "/api/grading/submit", models.SubmitAnswerRequest{
		ProblemID: pid, UserAnswerText: finalAns, ActiveSeconds: 45,
	})
	if wSub.Code != 200 {
		t.Fatalf("POST /api/grading/submit failed: status=%d body=%s", wSub.Code, wSub.Body.String())
	}
	var att models.AttemptOut
	_ = json.NewDecoder(wSub.Body).Decode(&att)
	if !att.IsCorrect || att.GraderModel != "deterministic" {
		t.Fatalf("Expected deterministic correct attempt, got %+v", att)
	}

	// 5. Patch rename course
	wPatch := doReq(h, http.MethodPatch, fmt.Sprintf("/api/courses/%d", created.ID), map[string]string{
		"code": "SF2863X", "title": "Renamed SE",
	})
	if wPatch.Code != 200 {
		t.Fatalf("PATCH /api/courses failed: status=%d body=%s", wPatch.Code, wPatch.Body.String())
	}
	var renamed models.CourseSummary
	_ = json.NewDecoder(wPatch.Body).Decode(&renamed)
	if renamed.Code != "SF2863X" || renamed.Title != "Renamed SE" {
		t.Fatalf("Unexpected renamed course: %+v", renamed)
	}

	// 6. Delete course & verify 404
	wDel := doReq(h, http.MethodDelete, fmt.Sprintf("/api/courses/%d", created.ID), nil)
	if wDel.Code != 200 {
		t.Fatalf("DELETE /api/courses failed: status=%d body=%s", wDel.Code, wDel.Body.String())
	}
	wGone := doReq(h, http.MethodGet, fmt.Sprintf("/api/courses/%d", created.ID), nil)
	if wGone.Code != 404 {
		t.Fatalf("Expected 404 after course deletion, got %d", wGone.Code)
	}

	// 7. Runtime settings GET/PUT check
	wSet := doReq(h, http.MethodGet, "/api/usage/settings", nil)
	if wSet.Code != 200 {
		t.Fatalf("GET /api/usage/settings failed: status=%d", wSet.Code)
	}
}

func TestGetProblemIncludesSubtopicSiblingsAndNonBlockingOCR(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Load()
	cfg.DataDir = filepath.Join(tmp, "data")
	cfg.CourseDir = filepath.Join(tmp, "course-dir")
	cfg.SkillsDir = filepath.Join(tmp, "skills")

	dbPath := filepath.Join(tmp, "api_read.db")
	conn, err := db.InitDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	readConn, err := db.OpenReadDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer readConn.Close()

	sympy := workers.NewWarmSymPyWorker(cfg.PythonExecutable(), cfg.WorkersDir())
	pdfHelper := workers.NewPDFHelper(cfg.PythonExecutable(), cfg.WorkersDir())
	srv := NewServer(conn, cfg, sympy, pdfHelper, llm.NewRouter(cfg))
	srv.ReadDB = readConn
	h := srv.Handler()

	wPost := doReq(h, http.MethodPost, "/api/courses", models.CourseCreateRequest{Code: "EL2805", Title: "RL"})
	if wPost.Code != 200 {
		t.Fatalf("POST /api/courses failed: status=%d body=%s", wPost.Code, wPost.Body.String())
	}
	var course models.CourseSummary
	_ = json.NewDecoder(wPost.Body).Decode(&course)

	topicResp := doReq(h, http.MethodPost, fmt.Sprintf("/api/courses/%d/topics", course.ID), map[string]string{"title": "Foundations"})
	if topicResp.Code != http.StatusCreated {
		t.Fatalf("create topic: %s", topicResp.Body.String())
	}
	var topic struct {
		ID int `json:"id"`
	}
	_ = json.NewDecoder(topicResp.Body).Decode(&topic)
	subResp := doReq(h, http.MethodPost, fmt.Sprintf("/api/topics/%d/subtopics", topic.ID), map[string]string{"title": "Basics"})
	if subResp.Code != http.StatusCreated {
		t.Fatalf("create subtopic: %s", subResp.Body.String())
	}
	var sub struct {
		ID int `json:"id"`
	}
	_ = json.NewDecoder(subResp.Body).Decode(&sub)
	topicID, subtopicID := topic.ID, sub.ID

	now := db.UtcNowISO()
	res1, err := conn.Exec(`
		INSERT INTO problems (course_id, topic_id, subtopic_id, source_type, source_hash, title, raw_extracted_text, problem_markdown, ocr_status, difficulty_tier, estimated_minutes, review_mode, created_at, updated_at)
		VALUES (?, ?, ?, 'pdf_crop', 'test-hash-1', 'Pending Crop 1', 'Compute $\pi_1$.', '', 'pending', 'easy', 5, 'full', ?, ?)
	`, course.ID, topicID, subtopicID, now, now)
	if err != nil {
		t.Fatal(err)
	}
	p1ID, _ := res1.LastInsertId()

	res2, err := conn.Exec(`
		INSERT INTO problems (course_id, topic_id, subtopic_id, source_type, source_hash, title, raw_extracted_text, problem_markdown, ocr_status, difficulty_tier, estimated_minutes, review_mode, created_at, updated_at)
		VALUES (?, ?, ?, 'manual', 'test-hash-2', 'Sibling 2', 'Verify Bellman backup.', 'Verify Bellman backup.', 'done', 'medium', 10, 'full', ?, ?)
	`, course.ID, topicID, subtopicID, now, now)
	if err != nil {
		t.Fatal(err)
	}
	p2ID, _ := res2.LastInsertId()

	t0 := time.Now()
	wProb := doReq(h, http.MethodGet, fmt.Sprintf("/api/problems/%d?lazy_ocr=true", p1ID), nil)
	elapsed := time.Since(t0)
	if wProb.Code != 200 {
		t.Fatalf("GET /api/problems/%d failed: status=%d body=%s", p1ID, wProb.Code, wProb.Body.String())
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("GET /api/problems took too long: %v", elapsed)
	}

	var detail models.ProblemDetailOut
	if err := json.NewDecoder(wProb.Body).Decode(&detail); err != nil {
		t.Fatal(err)
	}
	if detail.OCRStatus != "pending" && detail.OCRStatus != "not_needed" {
		t.Fatalf("Expected immediate non-blocking ocr_status ('pending' or 'not_needed'), got %q", detail.OCRStatus)
	}
	if len(detail.SubtopicProblems) != 2 {
		t.Fatalf("Expected 2 subtopic_problems embedded in ProblemDetailOut, got %d", len(detail.SubtopicProblems))
	}
	if int64(detail.SubtopicProblems[0].ID) != p1ID || int64(detail.SubtopicProblems[1].ID) != p2ID {
		t.Fatalf("Unexpected subtopic_problems ordering: %+v", detail.SubtopicProblems)
	}

	// Wait briefly for the async OCR goroutine to finish before TempDir cleanup
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		var st string
		_ = conn.QueryRow("SELECT ocr_status FROM problems WHERE id = ?", p1ID).Scan(&st)
		if st != "pending" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestChunkedCourseUploadHTTP(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Load()
	cfg.DataDir = filepath.Join(tmp, "data")
	cfg.CourseDir = filepath.Join(tmp, "course-dir")
	cfg.SkillsDir = filepath.Join(tmp, "skills")

	conn, err := db.InitDB(filepath.Join(tmp, "chunk_upload.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	sympy := workers.NewWarmSymPyWorker(cfg.PythonExecutable(), cfg.WorkersDir())
	pdfHelper := workers.NewPDFHelper(cfg.PythonExecutable(), cfg.WorkersDir())
	h := NewServer(conn, cfg, sympy, pdfHelper, llm.NewRouter(cfg)).Handler()

	// 1. Init chunked upload
	wInit := doReq(h, http.MethodPost, "/api/uploads/course/init", map[string]any{
		"fields": map[string]string{
			"course_code":  "RL101",
			"course_title": "Reinforcement Learning",
		},
		"mode":  "files",
		"paths": []string{"notes.md"},
	})
	if wInit.Code != 200 {
		t.Fatalf("init failed: status=%d body=%s", wInit.Code, wInit.Body.String())
	}
	var initResp struct {
		UploadID string `json:"upload_id"`
	}
	_ = json.NewDecoder(wInit.Body).Decode(&initResp)
	if len(initResp.UploadID) != 32 {
		t.Fatalf("expected 32-char upload_id, got %q", initResp.UploadID)
	}

	// 2. Upload chunk 0, duplicate retry of chunk 0, and chunk 1
	sendChunk := func(idx int, data string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(
			http.MethodPost,
			fmt.Sprintf("/api/uploads/course/chunk?upload_id=%s&part=file_0&index=%d", initResp.UploadID, idx),
			bytes.NewBufferString(data),
		)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	if w0 := sendChunk(0, "# Intro\n"); w0.Code != 200 {
		t.Fatalf("chunk 0 failed: status=%d body=%s", w0.Code, w0.Body.String())
	}
	if wDup := sendChunk(0, "# Intro\n"); wDup.Code != 200 {
		t.Fatalf("duplicate chunk 0 retry failed: status=%d body=%s", wDup.Code, wDup.Body.String())
	}
	if w1 := sendChunk(1, "Bellman equations."); w1.Code != 200 {
		t.Fatalf("chunk 1 failed: status=%d body=%s", w1.Code, w1.Body.String())
	}

	// 3. Complete chunked upload
	wDone := doReq(h, http.MethodPost, "/api/uploads/course/complete", map[string]string{
		"upload_id": initResp.UploadID,
	})
	if wDone.Code != 200 {
		t.Fatalf("complete failed: status=%d body=%s", wDone.Code, wDone.Body.String())
	}
	var doneResp struct {
		JobID      string `json:"job_id"`
		CourseSlug string `json:"course_slug"`
		FileCount  int    `json:"file_count"`
	}
	_ = json.NewDecoder(wDone.Body).Decode(&doneResp)
	if doneResp.JobID == "" || doneResp.FileCount != 1 || doneResp.CourseSlug != "rl101" {
		t.Fatalf("unexpected complete response: %+v", doneResp)
	}
}

func TestStreamingGradingEndpointHTTP(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Load()
	cfg.DataDir = filepath.Join(tmp, "data")
	cfg.CourseDir = filepath.Join(tmp, "course-dir")
	cfg.SkillsDir = filepath.Join(tmp, "skills")

	conn, err := db.InitDB(filepath.Join(tmp, "stream_grade.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	sympy := workers.NewWarmSymPyWorker(cfg.PythonExecutable(), cfg.WorkersDir())
	pdfHelper := workers.NewPDFHelper(cfg.PythonExecutable(), cfg.WorkersDir())
	h := NewServer(conn, cfg, sympy, pdfHelper, llm.NewRouter(cfg)).Handler()

	_ = doReq(h, http.MethodPost, "/api/courses", models.CourseCreateRequest{Code: "SF2863", Title: "Systems Eng"})
	wDrill := doReq(h, http.MethodPost, "/api/problems/drills/generate", map[string]any{
		"course_slug": "sf2863", "difficulty_tier": "easy", "count": 1, "seed": 7,
	})
	var drills []map[string]any
	_ = json.NewDecoder(wDrill.Body).Decode(&drills)
	pid := int(drills[0]["id"].(float64))

	var finalAns string
	_ = conn.QueryRow("SELECT final_answer FROM reference_solutions WHERE problem_id = ? AND variant_id = 0", pid).Scan(&finalAns)

	wStream := doReq(h, http.MethodPost, "/api/grading/submit/stream", models.SubmitAnswerRequest{
		ProblemID: pid, UserAnswerText: finalAns, ActiveSeconds: 15,
	})
	if wStream.Code != 200 {
		t.Fatalf("stream grading failed: status=%d body=%s", wStream.Code, wStream.Body.String())
	}
	body := wStream.Body.String()
	if !strings.Contains(body, `"event":"stage"`) || !strings.Contains(body, `"event":"done"`) || !strings.Contains(body, `"is_correct":true`) {
		t.Fatalf("expected SSE stage + done event with is_correct:true, got: %s", body)
	}
}

func TestCreateCoursesWithoutCodes(t *testing.T) {
	root := t.TempDir()
	conn, err := db.InitDB(filepath.Join(root, "courses.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	h := NewServer(conn, &config.Settings{RootDir: root, DataDir: root}, nil, nil, nil).Handler()
	for _, slug := range []string{"real-analysis", "real-analysis-2", "real-analysis-3"} {
		w := doReq(h, "POST", "/api/courses", map[string]string{"title": "Real Analysis"})
		var course models.CourseSummary
		if err := json.Unmarshal(w.Body.Bytes(), &course); err != nil || w.Code != 200 || course.Code != "" || course.Slug != slug {
			t.Fatalf("course: %s (%v), expected %s", w.Body, err, slug)
		}
	}
	if w := doReq(h, "POST", "/api/courses", map[string]string{"title": " "}); w.Code != 400 {
		t.Fatalf("blank course accepted: %s", w.Body)
	}
}
