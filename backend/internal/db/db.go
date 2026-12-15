package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

const SchemaSQL = `
CREATE TABLE IF NOT EXISTS courses (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    slug TEXT NOT NULL UNIQUE,
    code TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    source_folder TEXT NOT NULL DEFAULT '',
    notation_sheet TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS topics (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    course_id INTEGER NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    slug TEXT NOT NULL,
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    order_index INTEGER NOT NULL DEFAULT 0,
    UNIQUE(course_id, slug)
);

CREATE TABLE IF NOT EXISTS subtopics (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    course_id INTEGER NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    topic_id INTEGER NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
    slug TEXT NOT NULL,
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    order_index INTEGER NOT NULL DEFAULT 0,
    formula_notes TEXT NOT NULL DEFAULT '',
    active_seconds INTEGER NOT NULL DEFAULT 0,
    UNIQUE(course_id, slug)
);

CREATE TABLE IF NOT EXISTS knowledge_components (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    course_id INTEGER NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    slug TEXT NOT NULL,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    notation TEXT NOT NULL DEFAULT '',
    mastery_score REAL NOT NULL DEFAULT 0.0,
    UNIQUE(course_id, slug)
);

CREATE TABLE IF NOT EXISTS kc_prereqs (
    kc_id INTEGER NOT NULL REFERENCES knowledge_components(id) ON DELETE CASCADE,
    prereq_kc_id INTEGER NOT NULL REFERENCES knowledge_components(id) ON DELETE CASCADE,
    PRIMARY KEY(kc_id, prereq_kc_id)
);

CREATE TABLE IF NOT EXISTS course_documents (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    course_id INTEGER NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    relative_path TEXT NOT NULL,
    abs_path TEXT NOT NULL,
    file_type TEXT NOT NULL,
    sha256 TEXT NOT NULL,
    page_count INTEGER NOT NULL DEFAULT 0,
    size_bytes INTEGER NOT NULL DEFAULT 0,
    toc_json TEXT NOT NULL DEFAULT '[]',
    ingested_at TEXT NOT NULL,
    UNIQUE(course_id, relative_path)
);

CREATE TABLE IF NOT EXISTS course_passages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    course_id INTEGER NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    doc_id INTEGER NOT NULL REFERENCES course_documents(id) ON DELETE CASCADE,
    source_file TEXT NOT NULL,
    page_number INTEGER NOT NULL DEFAULT 1,
    start_sec REAL,
    end_sec REAL,
    chunk_index INTEGER NOT NULL DEFAULT 0,
    content TEXT NOT NULL
);

CREATE VIRTUAL TABLE IF NOT EXISTS course_passages_fts USING fts5(
    content,
    source_file,
    course_id UNINDEXED,
    doc_id UNINDEXED,
    page_number UNINDEXED,
    start_sec UNINDEXED,
    passage_id UNINDEXED,
    tokenize='porter unicode61'
);

CREATE TABLE IF NOT EXISTS problems (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    course_id INTEGER NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    topic_id INTEGER REFERENCES topics(id) ON DELETE SET NULL,
    subtopic_id INTEGER REFERENCES subtopics(id) ON DELETE SET NULL,
    source_type TEXT NOT NULL DEFAULT 'pdf_crop',
    source_doc_id INTEGER REFERENCES course_documents(id) ON DELETE SET NULL,
    source_page INTEGER,
    title TEXT NOT NULL,
    crop_image_path TEXT,
    has_figure INTEGER NOT NULL DEFAULT 0,
    raw_extracted_text TEXT NOT NULL DEFAULT '',
    problem_markdown TEXT NOT NULL DEFAULT '',
    ocr_status TEXT NOT NULL DEFAULT 'pending',
    chapter_notation TEXT NOT NULL DEFAULT '',
    difficulty_tier TEXT NOT NULL DEFAULT 'medium' CHECK(difficulty_tier IN ('easy','medium','hard')),
    estimated_minutes INTEGER NOT NULL DEFAULT 10,
    review_mode TEXT NOT NULL DEFAULT 'full' CHECK(review_mode IN ('full','setup_only')),
    difficulty_score REAL NOT NULL DEFAULT 50.0,
    difficulty_elo REAL NOT NULL DEFAULT 1500.0,
    difficulty_calibrated INTEGER NOT NULL DEFAULT 0,
    exam_points REAL,
    subpart_count INTEGER NOT NULL DEFAULT 1,
    deterministic_answer_json TEXT,
    drill_family TEXT,
    source_hash TEXT NOT NULL,
    earned_credit REAL NOT NULL DEFAULT 0.0,
    fsrs_difficulty REAL NOT NULL DEFAULT 5.0,
    fsrs_stability REAL NOT NULL DEFAULT 1.0,
    fsrs_last_reviewed_at TEXT,
    fsrs_reps INTEGER NOT NULL DEFAULT 0,
    fsrs_lapses INTEGER NOT NULL DEFAULT 0,
    failed_attempts_current INTEGER NOT NULL DEFAULT 0,
    hints_used_current INTEGER NOT NULL DEFAULT 0,
    steps_revealed_current INTEGER NOT NULL DEFAULT 0,
    solution_revealed INTEGER NOT NULL DEFAULT 0,
    active_variant_index INTEGER NOT NULL DEFAULT 0,
    variant_clean_solves INTEGER NOT NULL DEFAULT 0,
    conquered INTEGER NOT NULL DEFAULT 0,
    conquered_at TEXT,
    retest_due_at TEXT,
    active_seconds INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE(course_id, source_hash)
);

CREATE TABLE IF NOT EXISTS bank_scans (
 course_id INTEGER REFERENCES courses(id) ON DELETE CASCADE,
 hash TEXT NOT NULL, PRIMARY KEY(course_id,hash)
);
CREATE TABLE IF NOT EXISTS bank_review (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 course_id INTEGER REFERENCES courses(id) ON DELETE CASCADE,
 doc_id INTEGER REFERENCES course_documents(id) ON DELETE CASCADE,
 hash TEXT NOT NULL, payload TEXT NOT NULL, UNIQUE(course_id,hash)
);
CREATE TABLE IF NOT EXISTS problem_typst (
    problem_id INTEGER PRIMARY KEY REFERENCES problems(id) ON DELETE CASCADE,
    source TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS problem_kcs (
    problem_id INTEGER NOT NULL REFERENCES problems(id) ON DELETE CASCADE,
    kc_id INTEGER NOT NULL REFERENCES knowledge_components(id) ON DELETE CASCADE,
    role TEXT NOT NULL DEFAULT 'primary' CHECK(role IN ('primary','prerequisite')),
    PRIMARY KEY(problem_id, kc_id)
);

CREATE TABLE IF NOT EXISTS problem_variants (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    problem_id INTEGER NOT NULL REFERENCES problems(id) ON DELETE CASCADE,
    variant_index INTEGER NOT NULL,
    title TEXT NOT NULL,
    problem_markdown TEXT NOT NULL,
    chapter_notation TEXT NOT NULL DEFAULT '',
    deterministic_answer_json TEXT,
    generation_source TEXT NOT NULL DEFAULT 'deterministic',
    last_used_at TEXT NOT NULL,
    created_at TEXT NOT NULL,
    UNIQUE(problem_id, variant_index)
);

CREATE TABLE IF NOT EXISTS problem_readings (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    problem_id INTEGER NOT NULL REFERENCES problems(id) ON DELETE CASCADE,
    doc_id INTEGER NOT NULL REFERENCES course_documents(id) ON DELETE CASCADE,
    label TEXT NOT NULL,
    reading_type TEXT NOT NULL DEFAULT 'pdf_slice' CHECK(reading_type IN ('pdf_slice','slides','media','note')),
    start_page INTEGER,
    end_page INTEGER,
    start_sec REAL,
    end_sec REAL
);

CREATE TABLE IF NOT EXISTS reference_solutions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    problem_id INTEGER NOT NULL REFERENCES problems(id) ON DELETE CASCADE,
    variant_id INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'PENDING',
    model_used TEXT NOT NULL DEFAULT '',
    thinking_level TEXT NOT NULL DEFAULT 'medium',
    escalated INTEGER NOT NULL DEFAULT 0,
    escalation_reason TEXT,
    solution_markdown TEXT NOT NULL DEFAULT '',
    steps_json TEXT NOT NULL DEFAULT '[]',
    final_answer TEXT NOT NULL DEFAULT '',
    acceptable_equivalents_json TEXT NOT NULL DEFAULT '[]',
    rubric_json TEXT NOT NULL DEFAULT '[]',
    sympy_code TEXT NOT NULL DEFAULT '',
    sympy_verified INTEGER NOT NULL DEFAULT 0,
    sympy_stdout TEXT NOT NULL DEFAULT '',
    sympy_error TEXT NOT NULL DEFAULT '',
    prefix_hash TEXT NOT NULL DEFAULT '',
    total_cost_usd REAL NOT NULL DEFAULT 0.0,
    latency_ms INTEGER NOT NULL DEFAULT 0,
    completed_at TEXT,
    created_at TEXT NOT NULL,
    UNIQUE(problem_id, variant_id)
);

CREATE TABLE IF NOT EXISTS attempts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    problem_id INTEGER NOT NULL REFERENCES problems(id) ON DELETE CASCADE,
    variant_id INTEGER NOT NULL DEFAULT 0,
    course_id INTEGER NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    subtopic_id INTEGER REFERENCES subtopics(id) ON DELETE SET NULL,
    attempt_number INTEGER NOT NULL DEFAULT 1,
    review_mode TEXT NOT NULL DEFAULT 'full',
    submission_mode TEXT NOT NULL DEFAULT 'worded',
    user_answer_text TEXT NOT NULL DEFAULT '',
    uploaded_image_path TEXT,
    transcription_markdown TEXT,
    transcription_confirmed INTEGER NOT NULL DEFAULT 0,
    transcription_meta_json TEXT NOT NULL DEFAULT '{}',
    active_seconds INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'graded',
    verdict TEXT,
    score REAL NOT NULL DEFAULT 0.0,
    is_correct INTEGER NOT NULL DEFAULT 0,
    rubric_breakdown_json TEXT NOT NULL DEFAULT '[]',
    error_location TEXT,
    feedback_markdown TEXT NOT NULL DEFAULT '',
    socratic_hint TEXT,
    failed_kc_ids_json TEXT NOT NULL DEFAULT '[]',
    grader_model TEXT NOT NULL DEFAULT 'deterministic',
    agent2_completed_at TEXT,
    agent1_started_at TEXT,
    agent1_completed_at TEXT,
    pipeline_trace_json TEXT NOT NULL DEFAULT '[]',
    total_cost_usd REAL NOT NULL DEFAULT 0.0,
    latency_ms INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS study_exams (
    course_id INTEGER PRIMARY KEY REFERENCES courses(id) ON DELETE CASCADE,
    exam_date TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS quick_attempts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    question_id TEXT NOT NULL,
    request_id TEXT NOT NULL UNIQUE,
    choice INTEGER NOT NULL CHECK(choice BETWEEN 0 AND 3),
    is_correct INTEGER NOT NULL CHECK(is_correct IN (0,1)),
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS study_assessments (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    problem_id INTEGER NOT NULL REFERENCES problems(id) ON DELETE CASCADE,
    request_id TEXT NOT NULL UNIQUE,
    outcome TEXT NOT NULL CHECK(outcome IN ('solved','partial','stuck','assisted','unsure')),
    work TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_study_assessments_problem ON study_assessments(problem_id, id);

CREATE TABLE IF NOT EXISTS mastery_rollups (
    entity_type TEXT NOT NULL CHECK(entity_type IN ('course','topic','subtopic')),
    entity_id INTEGER NOT NULL,
    mastery_pct REAL NOT NULL DEFAULT 0.0,
    easy_conquered INTEGER NOT NULL DEFAULT 0,
    easy_total INTEGER NOT NULL DEFAULT 0,
    medium_conquered INTEGER NOT NULL DEFAULT 0,
    medium_total INTEGER NOT NULL DEFAULT 0,
    hard_conquered INTEGER NOT NULL DEFAULT 0,
    hard_total INTEGER NOT NULL DEFAULT 0,
    active_seconds INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL,
    PRIMARY KEY(entity_type, entity_id)
);

CREATE TABLE IF NOT EXISTS background_jobs (
    id TEXT PRIMARY KEY,
    job_type TEXT NOT NULL,
    status TEXT NOT NULL,
    progress REAL NOT NULL DEFAULT 0.0,
    message TEXT NOT NULL DEFAULT '',
    result_json TEXT NOT NULL DEFAULT '{}',
    error TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS api_usage_ledger (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    task_type TEXT NOT NULL,
    model TEXT NOT NULL,
    tier TEXT NOT NULL DEFAULT 'standard',
    thinking_level TEXT NOT NULL DEFAULT 'none',
    input_tokens INTEGER NOT NULL DEFAULT 0,
    cached_input_tokens INTEGER NOT NULL DEFAULT 0,
    output_tokens INTEGER NOT NULL DEFAULT 0,
    thinking_tokens INTEGER NOT NULL DEFAULT 0,
    cost_usd REAL NOT NULL DEFAULT 0.0,
    prefix_hash TEXT NOT NULL DEFAULT '',
    course_id INTEGER,
    problem_id INTEGER,
    attempt_id INTEGER,
    latency_ms INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS socratic_messages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    course_id INTEGER NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    subtopic_id INTEGER REFERENCES subtopics(id) ON DELETE SET NULL,
    problem_id INTEGER REFERENCES problems(id) ON DELETE SET NULL,
    role TEXT NOT NULL,
    content_markdown TEXT NOT NULL,
    citations_json TEXT NOT NULL DEFAULT '[]',
    flagged_kc_slugs_json TEXT NOT NULL DEFAULT '[]',
    cost_usd REAL NOT NULL DEFAULT 0.0,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS app_settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_problems_course_subtopic_tier ON problems(course_id, subtopic_id, difficulty_tier);
CREATE INDEX IF NOT EXISTS idx_problem_kcs_kc ON problem_kcs(kc_id);
CREATE INDEX IF NOT EXISTS idx_problem_kcs_problem ON problem_kcs(problem_id);
CREATE INDEX IF NOT EXISTS idx_attempts_problem ON attempts(problem_id);
CREATE INDEX IF NOT EXISTS idx_rollups_entity ON mastery_rollups(entity_type, entity_id);
CREATE INDEX IF NOT EXISTS idx_documents_course_hash ON course_documents(course_id, sha256);
CREATE INDEX IF NOT EXISTS idx_passages_course_doc ON course_passages(course_id, doc_id);
`

func UtcNowISO() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func ParseISO(raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05.999999",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func OpenDB(dbPath string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, err
	}
	dsn := fmt.Sprintf(
		"file:%s?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=mmap_size(268435456)&_pragma=cache_size(-64000)&_pragma=temp_store(MEMORY)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(10000)",
		dbPath,
	)
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// Single writer/reader connection eliminates SQLITE_BUSY under goroutine contention while preserving sub-ms speed
	conn.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA synchronous=NORMAL;",
		"PRAGMA mmap_size=268435456;",
		"PRAGMA cache_size=-64000;",
		"PRAGMA temp_store=MEMORY;",
		"PRAGMA foreign_keys=ON;",
		"PRAGMA busy_timeout=10000;",
	}
	for _, p := range pragmas {
		if _, err := conn.Exec(p); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}
	return conn, nil
}

func OpenReadDB(dbPath string) (*sql.DB, error) {
	dsn := fmt.Sprintf(
		"file:%s?_pragma=query_only(ON)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=mmap_size(268435456)&_pragma=cache_size(-64000)&_pragma=temp_store(MEMORY)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(10000)",
		dbPath,
	)
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(4)
	for _, p := range []string{
		"PRAGMA query_only=ON;",
		"PRAGMA journal_mode=WAL;",
		"PRAGMA busy_timeout=10000;",
	} {
		if _, err := conn.Exec(p); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}
	return conn, nil
}

func ensureColumn(conn *sql.DB, table, column, colType string) error {
	rows, err := conn.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk) == nil && name == column {
			return nil
		}
	}
	_, err = conn.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column, colType))
	return err
}

func InitDB(dbPath string) (*sql.DB, error) {
	conn, err := OpenDB(dbPath)
	if err != nil {
		return nil, err
	}
	if _, err := conn.Exec(SchemaSQL); err != nil {
		_ = conn.Close()
		return nil, err
	}
	// Migrate legacy Python-created tables (api_usage_ledger used exercise_id instead of problem_id)
	if err := ensureColumn(conn, "api_usage_ledger", "problem_id", "INTEGER"); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}
