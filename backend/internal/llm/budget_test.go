package llm

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"kognity-backend/internal/config"
	"kognity-backend/internal/db"
)

type geminiTransport func(*http.Request) (*http.Response, error)

func (f geminiTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestGeminiBudgetEnforcesAndReconciles(t *testing.T) {
	t.Setenv("GEMINI_MONTHLY_BUDGET_USD", "0.15")
	conn, err := db.InitDB(filepath.Join(t.TempDir(), "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// Production installations created by the original schema have no token defaults.
	if _, err := conn.Exec(`ALTER TABLE api_usage_ledger RENAME TO fresh_usage_ledger;
		CREATE TABLE api_usage_ledger (
		id INTEGER PRIMARY KEY, task_type TEXT NOT NULL, model TEXT NOT NULL, tier TEXT NOT NULL,
		thinking_level TEXT NOT NULL, input_tokens INTEGER NOT NULL, cached_input_tokens INTEGER NOT NULL,
		output_tokens INTEGER NOT NULL, thinking_tokens INTEGER NOT NULL, cost_usd REAL NOT NULL, prefix_hash TEXT NOT NULL,
		course_id INTEGER, problem_id INTEGER, attempt_id INTEGER, latency_ms INTEGER NOT NULL, created_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var accepted atomic.Int32
	for range 2 {
		wg.Go(func() {
			_, err := reserveGemini(context.Background(), conn, GenerateRequest{}, "gemini-3.1-flash-lite", "low", "problem", 1024)
			if err == nil {
				accepted.Add(1)
			} else if !errors.Is(err, ErrGeminiBudget) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if accepted.Load() != 1 {
		t.Fatalf("concurrent reservations accepted: %d", accepted.Load())
	}

	router := NewRouter(&config.Settings{GeminiAPIKey: "fixture", MaxOutputTokens: 1024})
	var calls atomic.Int32
	router.sseClient.Transport = geminiTransport(func(_ *http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(
			"data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"answer\"}]}}],\"usageMetadata\":{\"promptTokenCount\":40,\"candidatesTokenCount\":10,\"thoughtsTokenCount\":20}}\n"))}, nil
	})
	req := GenerateRequest{Slot: "bank", TaskType: "bank", MaxOutputTokens: 1024}
	if _, err := router.Generate(context.Background(), conn, req); !errors.Is(err, ErrGeminiBudget) || calls.Load() != 0 {
		t.Fatalf("exhausted budget sent %d requests: %v", calls.Load(), err)
	}
	t.Setenv("GEMINI_MONTHLY_BUDGET_USD", "0.25")
	result, err := router.Generate(context.Background(), conn, req)
	if err != nil || calls.Load() != 1 || result.CostUSD <= 0 || result.ThinkingTokens != 20 {
		t.Fatalf("reconciliation: %+v %v", result, err)
	}
	if err := router.StreamGenerate(context.Background(), conn, req, func(StreamEvent) error { return nil }); err != nil || calls.Load() != 2 {
		t.Fatalf("stream reconciliation: %v calls=%d", err, calls.Load())
	}
	if spend, err := MonthlyUsageUSD(conn); err != nil || spend >= .15 || spend < .09 {
		t.Fatalf("reserved plus settled spend: %v %v", spend, err)
	}
}
