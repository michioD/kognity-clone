package api

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"kognity-backend/internal/config"
	"kognity-backend/internal/db"
	"kognity-backend/internal/llm"
	"kognity-backend/internal/workers"
)

func TestStudyImportFiftyPages(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Settings{RootDir: root, DataDir: t.TempDir(), CourseDir: t.TempDir()}
	python := cfg.PythonExecutable()
	if err := exec.Command(python, "-c", "import fitz").Run(); err != nil {
		t.Skip("PyMuPDF is required for native exercise cropping")
	}
	file := filepath.Join(t.TempDir(), "mixed.pdf")
	const generate = `
import fitz, sys
pdf = fitz.open()
outline = []
for i in range(50):
    p = pdf.new_page()
    title, prompt = [
        ('Linear algebra', f'Find the eigenvalues and eigenspaces of [[{i},1],[0,2]].'),
        ('Analysis', f'Prove or disprove uniform convergence of x^(n+{i}) on [0,1].'),
        ('Probability', f'Derive the variance of a sum of {i+1} independent Bernoulli(p) variables.'),
    ][i % 3]
    outline.append([1, title, i+1])
    p.insert_text((50, 55), title)
    if i % 2:
        p.insert_font(fontname='diamond', fontbuffer=fitz.Font('china-s').buffer)
        p.insert_text((50, 100), f'2.{i+1} ◆◆', fontname='diamond')
        p.insert_text((50, 150), prompt)
        p.insert_text((50, 165), '(a) (5 points) State the hypotheses.')
        p.insert_text((50, 205), '(b) (5 points) Justify the conclusion.')
    else:
        p.insert_text((50, 100), f'Practice Problem 2.{i+1} (solution page 51)\n{prompt}')
        p.insert_text((50, 170), 'Solution:\nThis text must not appear inside an exercise.')
pdf.set_toc(outline)
pdf.save(sys.argv[1])
`
	if out, err := exec.Command(python, "-c", generate, file).CombinedOutput(); err != nil {
		t.Fatalf("generate coursework fixture: %v %s", err, out)
	}
	pdf, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.InitDB(filepath.Join(cfg.DataDir, "study.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	worker := workers.NewPDFHelper(python, cfg.WorkersDir())
	defer worker.Close()
	// A textbook with labelled practice problems should take the local path even with an API key available.
	cfg.GeminiAPIKey = "fixture-key-never-sent"
	t.Setenv("GEMINI_MONTHLY_BUDGET_USD", "10")
	h := NewServer(conn, cfg, nil, worker, llm.NewRouter(cfg)).Handler()
	for _, name := range []string{"mixed.pdf", "renamed-copy.pdf"} {
		start := time.Now()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		_ = form.WriteField("course_title", "Mixed university exercises")
		if name != "mixed.pdf" {
			_ = form.WriteField("course_id", "1")
		}
		part, err := form.CreateFormFile("files", name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(pdf); err != nil {
			t.Fatal(err)
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/api/uploads/course", &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var job struct {
			ID string `json:"job_id"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &job); err != nil || w.Code != 200 {
			t.Fatalf("upload: %s (%v)", w.Body, err)
		}
		for {
			var status, message string
			if err := conn.QueryRow("SELECT status,message FROM background_jobs WHERE id=?", job.ID).Scan(&status, &message); err != nil {
				t.Fatal(err)
			}
			if status == "completed" {
				t.Logf("%s in %v: %s", name, time.Since(start).Round(time.Millisecond), message)
				break
			}
			if status == "failed" || time.Since(start) > 30*time.Second {
				t.Fatalf("job %s: %s (%s)", job.ID, status, message)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	var code, slug string
	if err := conn.QueryRow("SELECT code,slug FROM courses WHERE id=1").Scan(&code, &slug); err != nil || code != "" || slug != "mixed-university-exercises" {
		t.Fatalf("course with upload: code=%q slug=%q (%v)", code, slug, err)
	}
	var renderableTypst int
	if err := conn.QueryRow("SELECT count(*) FROM problem_typst WHERE trim(source)<>''").Scan(&renderableTypst); err != nil || renderableTypst != 0 {
		t.Fatalf("local imports created Typst fallbacks: %d (%v)", renderableTypst, err)
	}
	var exercises, topics, sourcePages, leakedSolutions, paidCalls, documents int
	if err := conn.QueryRow(`SELECT (SELECT count(*) FROM problems),(SELECT count(*) FROM topics),
		(SELECT count(DISTINCT source_page) FROM problems WHERE source_doc_id IS NOT NULL),
		(SELECT count(*) FROM problems WHERE problem_markdown LIKE '%must not appear%'),
		(SELECT count(*) FROM api_usage_ledger),(SELECT count(*) FROM course_documents)`).Scan(&exercises, &topics, &sourcePages, &leakedSolutions, &paidCalls, &documents); err != nil {
		t.Fatal(err)
	}
	if exercises != 50 || topics != 3 || sourcePages != 50 || leakedSolutions != 0 || paidCalls != 0 || documents != 1 {
		t.Fatalf("exercises=%d topics=%d source pages=%d leaked solutions=%d calls=%d documents=%d", exercises, topics, sourcePages, leakedSolutions, paidCalls, documents)
	}
	w := doReq(h, "GET", "/api/study/next", nil)
	var exercise studyExercise
	if err := json.Unmarshal(w.Body.Bytes(), &exercise); err != nil || w.Code != 200 || exercise.DocumentID == 0 || exercise.Page == 0 {
		t.Fatalf("study selection: %s (%v)", w.Body, err)
	}
}
