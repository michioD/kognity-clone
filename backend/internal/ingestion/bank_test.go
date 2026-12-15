package ingestion

import (
	"context"
	"database/sql"
	"kognity-backend/internal/config"
	"kognity-backend/internal/db"
	"kognity-backend/internal/llm"
	"path/filepath"
	"testing"
)

type editor struct{ llm.Generator }

func (editor) GetRuntimeSettings(*sql.DB) llm.RuntimeSettings {
	return llm.RuntimeSettings{GeminiAPIKey: "test"}
}
func (editor) Generate(context.Context, *sql.DB, llm.GenerateRequest) (llm.CallResult, error) {
	q := Candidate{Page: 1, Text: "Integrate x", Typst: "Integrate $x$", Reference: "Power rule", Title: "Q1", Tier: "easy", Confidence: .99, Existing: 1}
	r := q
	r.Title = "Q2"
	r.Text = "Integrate y"
	r.Confidence = .5
	r.NewSubtopic = "Power rule"
	r.BeforeSubtopic = 1
	return llm.CallResult{ParsedJSON: map[string]any{"questions": []Candidate{q, q, r}}}, nil
}
func TestEditorPlacement(t *testing.T) {
	conn, e := db.InitDB(filepath.Join(t.TempDir(), "test.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer conn.Close()
	_, e = conn.Exec(`INSERT INTO courses(slug,code,title,created_at,updated_at) VALUES('math','M','Math','','');
 INSERT INTO topics(course_id,slug,title) VALUES(1,'int','Integration');
 INSERT INTO subtopics(course_id,topic_id,slug,title) VALUES(1,1,'basics','Basics');
 INSERT INTO course_documents(course_id,relative_path,abs_path,file_type,sha256,page_count,size_bytes,ingested_at) VALUES(1,'a.txt','a.txt','txt','abc',1,5,'');`)
	if e != nil {
		t.Fatal(e)
	}
	for _, want := range []int{2, 0} {
		n, e := scanBank(conn, &config.Settings{}, nil, editor{}, 1, 1, 1, "math", "a.txt", false, nil)
		if e != nil || n != want {
			t.Fatal(n, e)
		}
	}
	var id int
	if e = conn.QueryRow("SELECT id FROM bank_review").Scan(&id); e != nil {
		t.Fatal(e)
	}
	if Resolve(conn, 2, id, "new") == nil {
		t.Fatal("cross-course resolution")
	}
	if e = Resolve(conn, 1, id, "new"); e != nil {
		t.Fatal(e)
	}
	if Resolve(conn, 1, id, "new") == nil {
		t.Fatal("double placement")
	}
	var titles string
	e = conn.QueryRow("SELECT group_concat(title) FROM (SELECT p.title FROM problems p JOIN problem_typst t ON t.problem_id=p.id JOIN subtopics s ON s.id=p.subtopic_id WHERE s.formula_notes!='' ORDER BY s.order_index)").Scan(&titles)
	if e != nil || titles != "Q2,Q1" {
		t.Fatal(titles, e)
	}
}
