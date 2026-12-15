package api

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"kognity-backend/internal/config"
	"kognity-backend/internal/db"
)

func TestExerciseTypstOmitsLegacyRawBlockAndLinksSourcePDF(t *testing.T) {
	root := t.TempDir()
	conn, err := db.InitDB(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Exec(`INSERT INTO courses (id,slug,title,created_at,updated_at) VALUES (1,'mdp','Markov decision processes','','');
		INSERT INTO course_documents (id,course_id,relative_path,abs_path,file_type,sha256,ingested_at)
		VALUES (1,1,'exams/April exam.pdf','/tmp/exam.pdf','pdf','fixture','');
		INSERT INTO problems(id,course_id,source_doc_id,source_page,title,raw_extracted_text,problem_markdown,source_hash,created_at,updated_at)
		VALUES (1,1,1,4,'Problem 2','Given v and w','Revised OCR text','fixture','','');`); err != nil {
		t.Fatal(err)
	}
	h := NewServer(conn, &config.Settings{RootDir: root, DataDir: root}, nil, nil, nil).Handler()
	endpoint := "/api/problems/1/typst"
	for _, source := range []string{"```\nGiven v and w\n```", "Consider $v in V$."} {
		if w := doReq(h, "PUT", endpoint, typstPayload{Source: source}); w.Code != 200 {
			t.Fatal(w.Body.String())
		}
		var statement struct {
			Source string       `json:"source"`
			PDF    *exercisePDF `json:"pdf"`
		}
		w := doReq(h, "GET", endpoint, nil)
		if err := json.Unmarshal(w.Body.Bytes(), &statement); err != nil || w.Code != 200 {
			t.Fatalf("statement: %s (%v)", w.Body, err)
		}
		if strings.HasPrefix(source, "```") {
			source = ""
		}
		if statement.Source != source || statement.PDF == nil || *statement.PDF != (exercisePDF{ID: 1, Name: "April exam.pdf", Page: 4}) {
			t.Fatalf("unexpected statement: %+v", statement)
		}
	}
}
