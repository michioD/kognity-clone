package llm

import (
	"context"
	"net/http"
	"testing"
	"time"

	"kognity-backend/internal/config"
)

func TestRouterCandidateFallbackAndCooldown(t *testing.T) {
	r := NewRouter(config.Load())

	cands := r.candidateModels("gemini-4-hydrogen", "")
	if len(cands) < 3 || cands[0] != "gemini-4-hydrogen" || cands[1] != "gemini-3-flash-preview" {
		t.Fatalf("unexpected candidate order: %v", cands)
	}

	// Mark hanging primary model on cooldown -> working fallback moves first
	r.markCooldown("gemini-4-hydrogen", 5*time.Minute)
	cands2 := r.candidateModels("gemini-4-hydrogen", "")
	if cands2[0] != "gemini-3-flash-preview" {
		t.Fatalf("expected cooling-down primary to move after ready fallback, got %v", cands2)
	}

	if d := cooldownForErr(context.DeadlineExceeded); d != 15*time.Minute {
		t.Fatalf("expected 15m cooldown for timeout, got %v", d)
	}
	if d := cooldownForErr(&geminiHTTPError{StatusCode: http.StatusTooManyRequests}); d != 15*time.Minute {
		t.Fatalf("expected 15m cooldown for 429, got %v", d)
	}
	if d := cooldownForErr(&geminiHTTPError{StatusCode: http.StatusServiceUnavailable}); d != 60*time.Second {
		t.Fatalf("expected 60s cooldown for 503, got %v", d)
	}
	if d := cooldownForErr(&geminiHTTPError{StatusCode: http.StatusUnauthorized}); d != 0 {
		t.Fatalf("expected 0 cooldown for 401, got %v", d)
	}
}
