package api

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"kognity-backend/internal/config"
	"kognity-backend/internal/db"
	"kognity-backend/internal/drills"
)

func TestQuickPracticeLocksAnswersAndRevisitsMissedSkill(t *testing.T) {
	for _, q := range quickBank {
		choices := map[string]bool{}
		for _, choice := range q.Choices {
			if choices[choice] || choice == "" {
				t.Fatalf("duplicate or empty choice on %s", q.ID)
			}
			choices[choice] = true
		}
	}
	root := t.TempDir()
	conn, err := db.InitDB(filepath.Join(root, "quick.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	h := NewServer(conn, &config.Settings{RootDir: root, DataDir: root}, nil, nil, nil).Handler()
	w := doReq(h, "GET", "/api/study/quick?course=is1200", nil)
	if strings.Contains(w.Body.String(), `"correct`) || strings.Contains(w.Body.String(), `"explanation"`) {
		t.Fatal("the question exposed its answer key")
	}
	var public drills.QuickQuestion
	if err := json.Unmarshal(w.Body.Bytes(), &public); err != nil || w.Code != 200 {
		t.Fatalf("question: %s (%v)", w.Body, err)
	}
	first := quickByID[public.ID]
	if first.Course != "is1200" {
		t.Fatal("ignored course filter")
	}
	q := first
	for i := 0; i < 3; i++ {
		choice := q.Correct
		if i == 0 {
			choice = (choice + 1) % len(q.Choices)
		}
		body := map[string]any{"id": q.ID, "request_id": fmt.Sprintf("00000000-0000-0000-0000-%012d", i), "choice": choice, "course": "is1200"}
		r := doReq(h, "POST", "/api/study/quick", body)
		var answer struct {
			Correct     bool                 `json:"correct"`
			Explanation string               `json:"explanation"`
			Next        drills.QuickQuestion `json:"next"`
		}
		if err := json.Unmarshal(r.Body.Bytes(), &answer); err != nil || r.Code != 200 || answer.Correct != (i != 0) || answer.Explanation == "" {
			t.Fatalf("answer: %s (%v)", r.Body, err)
		}
		if i == 0 {
			retry := doReq(h, "POST", "/api/study/quick", body)
			if retry.Code != 200 || retry.Body.String() != r.Body.String() {
				t.Fatalf("answer retry: %s", retry.Body)
			}
			body["choice"] = q.Correct
			if changed := doReq(h, "POST", "/api/study/quick", body); changed.Code != 409 {
				t.Fatalf("changed a committed answer: %s", changed.Body)
			}
		}
		q = quickByID[answer.Next.ID]
		if q.Course != "is1200" || i < 2 && q.Skill == first.Skill {
			t.Fatalf("expected interleaved questions, got %s", q.ID)
		}
	}
	if q.Skill != first.Skill || q.ID == first.ID {
		t.Fatalf("expected a fresh question on the missed skill, got %s", q.ID)
	}
	var quick, mastery, apiCalls int
	if err := conn.QueryRow(`SELECT (SELECT count(*) FROM quick_attempts),
		(SELECT count(*) FROM study_assessments), (SELECT count(*) FROM api_usage_ledger)`).Scan(&quick, &mastery, &apiCalls); err != nil || quick != 3 || mastery != 0 || apiCalls != 0 {
		t.Fatalf("quick=%d mastery=%d API=%d: %v", quick, mastery, apiCalls, err)
	}
}

func TestQuickPracticeAddsCappedCourseMastery(t *testing.T) {
	root := t.TempDir()
	conn, err := db.InitDB(filepath.Join(root, "quick-credit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Exec(`INSERT INTO courses(id,code,slug,title,created_at,updated_at) VALUES
		(1,'IS1200','is1200','Computer Hardware','',''),(2,'EL2805','el2805','Reinforcement Learning','','')`); err != nil {
		t.Fatal(err)
	}
	h := NewServer(conn, &config.Settings{RootDir: root, DataDir: root}, nil, nil, nil).Handler()
	insert := func(id, attempt string, correct int) {
		t.Helper()
		if _, err := conn.Exec(`INSERT INTO quick_attempts(question_id,request_id,choice,is_correct,created_at)
			VALUES(?,?,0,?,?)`, id, attempt, correct, db.UtcNowISO()); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want float64) {
		t.Helper()
		for _, suffix := range []string{"", "?simulate_days=3"} {
			w := doReq(h, "GET", "/api/courses"+suffix, nil)
			var result []struct {
				Mastery float64 `json:"mastery_pct"`
				Quick   float64 `json:"quick_practice_points"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != 200 || len(result) != 2 || result[0].Mastery != want || result[0].Quick != want || result[1].Mastery != 0 {
				t.Fatalf("expected %.2f Quick Practice points: %s (%v)", want, w.Body, err)
			}
		}
		w := doReq(h, "GET", "/api/courses/1", nil)
		var detail struct {
			Mastery float64 `json:"mastery_pct"`
			Quick   float64 `json:"quick_practice_points"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &detail); err != nil || w.Code != 200 || detail.Mastery != want || detail.Quick != want {
			t.Fatalf("course view: %s (%v)", w.Body, err)
		}
	}
	insert("hex-place-value-0", "wrong-first", 0)
	insert("hex-place-value-0", "same-card-after-feedback", 1)
	check(0)
	insert("hex-place-value-1", "new-correct", 1)
	check(.63)
	insert("hex-place-value-1", "repeat-correct", 1)
	check(.63)
	for _, q := range quickBank {
		if q.Course == "is1200" {
			insert(q.ID, q.ID, 1)
		}
	}
	check(5)
}
