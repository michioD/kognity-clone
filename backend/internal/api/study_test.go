package api

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"kognity-backend/internal/config"
	"kognity-backend/internal/db"
)

func TestStudySelectionAndPersistence(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "study.db")
	cfg := &config.Settings{RootDir: root, DataDir: root}
	conn, err := db.InitDB(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.Exec(`INSERT INTO courses(id,slug,title,created_at,updated_at) VALUES (1,'linear','Linear algebra','',''),(2,'analysis','Analysis','','');
		INSERT INTO topics(id,course_id,slug,title) VALUES (1,1,'basis','Bases'),(2,2,'limits','Limits');
		INSERT INTO subtopics(id,course_id,topic_id,slug,title) VALUES (1,1,1,'span','Span'),(2,2,2,'sequences','Sequences');
		INSERT INTO problems(id,course_id,topic_id,subtopic_id,title,problem_markdown,source_hash,created_at,updated_at)
		VALUES (1,1,1,1,'Span','Find a basis','one','',''),(2,2,2,2,'Limit','Prove convergence','two','','');`); err != nil {
		t.Fatal(err)
	}
	var h http.Handler = NewServer(conn, cfg, nil, nil, nil).Handler()
	next := func(skip string) studyExercise {
		t.Helper()
		w := doReq(h, "GET", "/api/study/next"+skip, nil)
		var p studyExercise
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || w.Code != 200 {
			t.Fatalf("selection: %s (%v)", w.Body, err)
		}
		return p
	}
	if p := next(""); p.ID != 1 || p.TopicProgress.Assessed != 0 {
		t.Fatalf("initial selection: %+v", p)
	}
	w := doReq(h, "PATCH", "/api/courses/2", map[string]string{"exam_date": time.Now().AddDate(0, 0, 2).Format(time.DateOnly)})
	if w.Code != 200 || next("").ID != 2 {
		t.Fatalf("exam did not affect selection: %s", w.Body)
	}
	for _, a := range []struct{ id, token, outcome string }{
		{"2", "9306f22e-9dcf-48d0-8d85-deb863196916", "solved"},
		{"2", "9306f22e-9dcf-48d0-8d85-deb863196916", "solved"},
		{"1", "835625fe-6cb2-44d1-b668-d71890b95b8e", "unsure"},
	} {
		w := doReq(h, "POST", "/api/study/"+a.id+"/assessment", map[string]string{"request_id": a.token, "outcome": a.outcome, "work": "on paper"})
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
	}
	var records int
	if err := conn.QueryRow("SELECT count(*) FROM study_assessments").Scan(&records); err != nil || records != 2 {
		t.Fatalf("assessment retry: %d %v", records, err)
	}
	older := time.Now().Add(-4 * 24 * time.Hour).UTC().Format(time.RFC3339Nano)
	if _, err := conn.Exec("UPDATE study_assessments SET created_at=? WHERE problem_id=2", older); err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	conn, err = db.InitDB(path)
	if err != nil {
		t.Fatal(err)
	}
	h = NewServer(conn, cfg, nil, nil, nil).Handler()
	if p := next(""); p.ID != 2 || p.Reason != "Revision due" || p.TopicProgress.Mastery != 100 || p.TopicProgress.Strength >= 100 {
		t.Fatalf("persisted evidence and delayed revision: %+v", p)
	}
	if p := next("?skip=2"); p.ID != 1 || p.TopicProgress.Assessed != 0 {
		t.Fatalf("uncertain work must leave proficiency unassessed: %+v", p)
	}
}
