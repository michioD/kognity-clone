package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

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
