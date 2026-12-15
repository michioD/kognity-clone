package db

import (
	"path/filepath"
	"testing"
)

func TestInitDBMigratesLegacyApiUsageLedger(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := OpenDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate legacy Python-created api_usage_ledger with exercise_id instead of problem_id
	_, err = raw.Exec(`
		CREATE TABLE api_usage_ledger (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			task_type VARCHAR(64) NOT NULL,
			model VARCHAR(128) NOT NULL,
			tier VARCHAR(32) NOT NULL,
			thinking_level VARCHAR(32) NOT NULL,
			input_tokens INTEGER NOT NULL,
			cached_input_tokens INTEGER NOT NULL,
			output_tokens INTEGER NOT NULL,
			thinking_tokens INTEGER NOT NULL,
			cost_usd FLOAT NOT NULL,
			prefix_hash VARCHAR(64) NOT NULL,
			course_id INTEGER,
			exercise_id INTEGER,
			attempt_id INTEGER,
			latency_ms INTEGER NOT NULL,
			created_at DATETIME NOT NULL
		)
	`)
	if err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()

	conn, err := InitDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	if _, err := conn.Exec(`
		INSERT INTO api_usage_ledger (
			task_type, model, tier, thinking_level, input_tokens, cached_input_tokens,
			output_tokens, thinking_tokens, cost_usd, prefix_hash,
			course_id, problem_id, attempt_id, latency_ms, created_at
		) VALUES ('bank', 'gemini-3-flash-preview', 'standard', 'low', 100, 0, 50, 0, 0.0001, 'abc', 1, NULL, NULL, 500, ?)
	`, UtcNowISO()); err != nil {
		t.Fatalf("expected insert into migrated api_usage_ledger to succeed: %v", err)
	}
}
