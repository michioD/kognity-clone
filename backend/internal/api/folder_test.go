package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kognity-backend/internal/config"
	"kognity-backend/internal/db"
	"kognity-backend/internal/llm"
	"kognity-backend/internal/workers"
)

func TestFolderAndArchive(t *testing.T) {
	cfg := &config.Settings{DataDir: t.TempDir(), SkillsDir: t.TempDir(), CourseDir: t.TempDir()}
	conn, e := db.InitDB(filepath.Join(cfg.DataDir, "test.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer conn.Close()
	h := NewServer(conn, cfg, nil, workers.NewPDFHelper("python3", cfg.WorkersDir()), llm.NewRouter(cfg)).Handler()
	upload := func(paths string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		m := multipart.NewWriter(&buf)
		m.WriteField("course_code", "ABC")
		m.WriteField("paths", paths)
		for _, v := range []string{"left", "right"} {
			f, _ := m.CreateFormFile("files", "sheet.txt")
			f.Write([]byte(v))
		}
		z, _ := m.CreateFormFile("files", "more.zip")
		archive := zip.NewWriter(z)
		entry, _ := archive.Create("nested/info.txt")
		entry.Write([]byte("inside"))
		archive.Close()
		m.Close()
		req := httptest.NewRequest("POST", "/api/uploads/course", &buf)
		req.Header.Set("Content-Type", m.FormDataContentType())
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	if w := upload(`["../sheet.txt","sheet.txt","more.zip"]`); w.Code != 400 {
		t.Fatal(w.Body.String())
	}
	w := upload(`["book/a/sheet.txt","book/b/sheet.txt","book/b/more.zip"]`)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	var job struct {
		ID string `json:"job_id"`
	}
	json.Unmarshal(w.Body.Bytes(), &job)
	var status string
	for i := 0; i < 200; i++ {
		conn.QueryRow("SELECT status FROM background_jobs WHERE id=?", job.ID).Scan(&status)
		if status == "completed" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if status != "completed" {
		t.Fatal(status)
	}
	for name, want := range map[string]string{"book/a/sheet.txt": "left", "book/b/sheet.txt": "right", "book/b/more/nested/info.txt": "inside"} {
		var path string
		if e = conn.QueryRow("SELECT abs_path FROM course_documents WHERE relative_path=?", name).Scan(&path); e != nil {
			t.Fatal(name, e)
		}
		data, e := os.ReadFile(path)
		if e != nil || string(data) != want {
			t.Fatal(name, e)
		}
	}
}
