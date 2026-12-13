package coursesync

import (
	"os"
	"path/filepath"
	"testing"

	"kognity-backend/internal/config"
	"kognity-backend/internal/db"
	"kognity-backend/internal/workers"
)

func TestIdempotentCourseSyncAndFTS5(t *testing.T) {
	tmp := t.TempDir()
	courseDir := filepath.Join(tmp, "course-dir")
	elDir := filepath.Join(courseDir, "el2805-rl")
	_ = os.MkdirAll(elDir, 0o755)
	_ = os.WriteFile(filepath.Join(elDir, "notes.md"), []byte("# Bellman Optimality\nValue iteration converges by contraction mapping theorem."), 0o644)

	cfg := config.Load()
	cfg.DataDir = filepath.Join(tmp, "data")
	cfg.CourseDir = courseDir
	conn, err := db.InitDB(filepath.Join(tmp, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	pdfHelper := workers.NewPDFHelper(cfg.PythonExecutable(), cfg.WorkersDir())
	s1, err := SyncCoursesFromDir(conn, cfg, pdfHelper, courseDir, false)
	if err != nil {
		t.Fatal(err)
	}
	if s1.CoursesSynced != 4 || s1.DrillsSeeded != 13 || s1.FilesAdded != 1 {
		t.Fatalf("Unexpected first sync stats: %+v", s1)
	}

	// Second sync must be strictly idempotent
	s2, err := SyncCoursesFromDir(conn, cfg, pdfHelper, courseDir, false)
	if err != nil {
		t.Fatal(err)
	}
	if s2.DrillsSeeded != 0 || s2.FilesAdded != 0 || s2.FilesSkipped != 1 {
		t.Fatalf("Second sync was not idempotent: %+v", s2)
	}

	var cid int
	if err := conn.QueryRow("SELECT id FROM courses WHERE slug = 'el2805'").Scan(&cid); err != nil {
		t.Fatal(err)
	}
	hits := SearchCoursePassagesFTS5(conn, cid, "contraction mapping Bellman", 3)
	if len(hits) == 0 {
		t.Fatal("Expected FTS5 search to return matching passage")
	}
}
