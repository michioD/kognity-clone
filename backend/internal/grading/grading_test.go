package grading

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kognity-backend/internal/config"
	"kognity-backend/internal/db"
	"kognity-backend/internal/llm"
	"kognity-backend/internal/models"
	"kognity-backend/internal/workers"
)

type spyGenerator struct {
	calls          []llm.GenerateRequest
	failFirstSympy bool
	solutionCalls  int
}

func (s *spyGenerator) GetRuntimeSettings(_ *sql.DB) llm.RuntimeSettings {
	return llm.RuntimeSettings{
		SolutionModel:             "gemini-4-neon",
		SolutionThinkingLevel:     "medium",
		EscalateOnSympyFail:       true,
		SocraticHintModel:         "gemini-4-hydrogen",
		SocraticHintThinkingLevel: "high",
		GraderStandardModel:       "gemini-4-hydrogen",
		GraderHardModel:           "gemini-4-neon",
		MaxOutputTokens:           16384,
	}
}

func (s *spyGenerator) Generate(_ context.Context, _ *sql.DB, req llm.GenerateRequest) (llm.CallResult, error) {
	s.calls = append(s.calls, req)
	switch req.TaskType {
	case "agent2_solve", "agent2_retry_high":
		s.solutionCalls++
		bad := s.failFirstSympy && s.solutionCalls == 1
		symCode := "assert 2 + 2 == 4\nprint('VERIFIED: OK')"
		if bad {
			symCode = "assert 2 + 2 == 5"
		}
		payload := map[string]any{
			"solution_markdown":      "By Bellman expectation, $V(s)=4$.",
			"steps":                  []map[string]any{{"index": 1, "title": "Write Bellman backup", "content_markdown": "$V(s) = r + \\gamma V(s')$"}, {"index": 2, "title": "Solve", "content_markdown": "$V(s) = 4$"}},
			"final_answer":           "4",
			"acceptable_equivalents": []string{"4.0"},
			"rubric":                 []map[string]any{{"id": "m1", "description": "Bellman setup", "weight": 1.0, "is_setup": true}},
			"sympy_code":             symCode,
		}
		raw, _ := json.Marshal(payload)
		tl := req.ThinkingLevel
		if tl == "" {
			tl = "medium"
		}
		return llm.CallResult{
			Text: string(raw), ParsedJSON: payload, Model: "gemini-4-neon", Tier: "standard",
			ThinkingLevel: tl, InputTokens: 500, CachedInputTokens: 300, OutputTokens: 150,
			ThinkingTokens: 100, CostUSD: 0.002, PrefixHash: req.PrefixHash, LatencyMs: 40,
		}, nil
	case "agent1_grade":
		payload := map[string]any{
			"verdict":           "CONCEPTUAL_GAP",
			"score":             0.2,
			"is_correct":        false,
			"rubric_breakdown":  []map[string]any{{"milestone_id": "m1", "awarded": 0.2, "max_weight": 1.0, "note": "Dropped gamma"}},
			"error_location":    "Line 1",
			"feedback_markdown": "Missing discount factor.",
			"socratic_hint":     "How does gamma weight future rewards?",
			"failed_kc_ids":     []string{"bellman-optimality"},
		}
		raw, _ := json.Marshal(payload)
		return llm.CallResult{
			Text: string(raw), ParsedJSON: payload, Model: "gemini-4-hydrogen", Tier: "standard",
			ThinkingLevel: "medium", InputTokens: 600, CachedInputTokens: 300, OutputTokens: 120,
			ThinkingTokens: 80, CostUSD: 0.0004, PrefixHash: req.PrefixHash, LatencyMs: 30,
		}, nil
	default:
		return llm.CallResult{}, errors.New("unexpected task_type: " + req.TaskType)
	}
}

func (s *spyGenerator) StreamGenerate(_ context.Context, _ *sql.DB, req llm.GenerateRequest, onEvent func(llm.StreamEvent) error) error {
	s.calls = append(s.calls, req)
	if err := onEvent(llm.StreamEvent{Event: "delta", Text: "Think about how gamma discounts future value."}); err != nil {
		return err
	}
	return onEvent(llm.StreamEvent{
		Event:         "done",
		FullText:      "Think about how gamma discounts future value.",
		Model:         "gemini-4-hydrogen",
		ThinkingLevel: "high",
		CostUSD:       0.0001,
		LatencyMs:     25,
	})
}

func newTestEnv(t *testing.T) (*sql.DB, *config.Settings, *workers.WarmSymPyWorker) {
	t.Helper()
	tmp := t.TempDir()
	cfg := config.Load()
	cfg.DataDir = filepath.Join(tmp, "data")
	cfg.CourseDir = filepath.Join(tmp, "course-dir")
	cfg.SkillsDir = filepath.Join(tmp, "skills")
	_ = cfg.EnsureDirs()

	conn, err := db.InitDB(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	sympy := workers.NewWarmSymPyWorker(cfg.PythonExecutable(), cfg.WorkersDir())
	if err := sympy.Start(); err != nil {
		t.Fatalf("WarmSymPyWorker required for tests: %v", err)
	}
	t.Cleanup(func() { sympy.Stop() })
	return conn, cfg, sympy
}

func TestBlindSolverInputForbidsUnknownFields(t *testing.T) {
	badJSON := []byte(`{"problem_id":1,"problem_markdown":"Solve x","user_answer":"SECRET"}`)
	if _, err := models.DecodeStrictBlindInput(badJSON); err == nil {
		t.Fatal("Expected strict JSON decoder to reject unknown user_answer field")
	}
}

func TestAgent1BlockedUntilAgent2Ready(t *testing.T) {
	conn, cfg, _ := newTestEnv(t)
	now := db.UtcNowISO()
	_, _ = conn.Exec("INSERT INTO courses (slug, code, title, created_at, updated_at) VALUES ('el2805','EL2805','RL',?,?)", now, now)
	_, _ = conn.Exec("INSERT INTO problems (course_id, title, problem_markdown, ocr_status, difficulty_tier, source_hash, created_at, updated_at) VALUES (1, 'Bellman', 'Derive V(s).', 'not_needed', 'medium', 'h1', ?, ?)", now, now)

	prob, err := loadProblemContext(conn, 1)
	if err != nil {
		t.Fatal(err)
	}
	spy := &spyGenerator{}

	if _, _, err := GradeWithAgent1(context.Background(), conn, cfg, prob, nil, "ans", "full", "", nil, spy); !errors.Is(err, ErrReferenceNotReady) {
		t.Fatalf("Expected ErrReferenceNotReady for nil ref, got %v", err)
	}

	pending := &ReferenceRow{ID: 1, ProblemID: 1, Status: "PENDING"}
	if _, _, err := GradeWithAgent1(context.Background(), conn, cfg, prob, pending, "ans", "full", "", nil, spy); !errors.Is(err, ErrReferenceNotReady) {
		t.Fatalf("Expected ErrReferenceNotReady for PENDING ref, got %v", err)
	}
}

func TestAgent2IsolationAndSymPyFailRetryHigh(t *testing.T) {
	conn, cfg, sympy := newTestEnv(t)
	now := db.UtcNowISO()
	_, _ = conn.Exec("INSERT INTO courses (slug, code, title, notation_sheet, created_at, updated_at) VALUES ('el2805','EL2805','RL','gamma in (0,1)',?,?)", now, now)
	_, _ = conn.Exec("INSERT INTO topics (course_id, slug, title) VALUES (1,'t1','T1')")
	_, _ = conn.Exec("INSERT INTO subtopics (course_id, topic_id, slug, title) VALUES (1,1,'s1','1.1')")
	_, _ = conn.Exec("INSERT INTO knowledge_components (course_id, slug, name) VALUES (1,'bellman-optimality','Bellman')")
	_, _ = conn.Exec("INSERT INTO problems (course_id, topic_id, subtopic_id, title, problem_markdown, ocr_status, difficulty_tier, source_hash, created_at, updated_at) VALUES (1, 1, 1, 'Bellman Proof', 'Derive Bellman contraction.', 'not_needed', 'medium', 'h2', ?, ?)", now, now)
	_, _ = conn.Exec("INSERT INTO problem_kcs (problem_id, kc_id, role) VALUES (1, 1, 'primary')")

	spy := &spyGenerator{failFirstSympy: true}
	canary := "CANARY_STUDENT_WORK_777"
	att, err := SubmitTextAttempt(context.Background(), conn, cfg, sympy, 1, "My proof:\n"+canary+"\nV(s)=99", 90, spy)
	if err != nil {
		t.Fatal(err)
	}

	// Call 0: Agent 2 medium (SymPy fails) -> Call 1: Agent 2 high (SymPy passes) -> Call 2: Agent 1
	if len(spy.calls) != 3 {
		t.Fatalf("Expected 3 LLM calls, got %d", len(spy.calls))
	}
	if spy.calls[0].Slot != "solution" || spy.calls[1].Slot != "solution" || spy.calls[1].ThinkingLevel != "high" || spy.calls[2].TaskType != "agent1_grade" {
		t.Fatalf("Unexpected call sequence: %+v", spy.calls)
	}
	for i := 0; i < 2; i++ {
		if strings.Contains(spy.calls[i].StaticPrefix+spy.calls[i].VariablePrompt, canary) {
			t.Fatalf("Canary leaked into Agent 2 call %d", i)
		}
	}
	if !strings.Contains(spy.calls[2].VariablePrompt, canary) || !strings.Contains(spy.calls[2].VariablePrompt, "By Bellman expectation") {
		t.Fatalf("Expected Agent 1 to receive both student canary and Agent 2 solution")
	}
	if att.ReferenceSolution == nil || att.ReferenceSolution.Status != "READY" || !att.ReferenceSolution.Escalated || !att.ReferenceSolution.SympyVerified {
		t.Fatalf("Expected escalated SymPy-verified READY reference solution, got %+v", att.ReferenceSolution)
	}
}

func TestPatchOverride25MinStopwatchOn1KCEasy(t *testing.T) {
	conn, cfg, sympy := newTestEnv(t)
	now := db.UtcNowISO()
	_, _ = conn.Exec("INSERT INTO courses (slug, code, title, created_at, updated_at) VALUES ('sf2863','SF2863','SE',?,?)", now, now)
	_, _ = conn.Exec("INSERT INTO topics (course_id, slug, title) VALUES (1,'t1','T1')")
	_, _ = conn.Exec("INSERT INTO subtopics (course_id, topic_id, slug, title) VALUES (1,1,'s1','1.1')")
	_, _ = conn.Exec("INSERT INTO knowledge_components (course_id, slug, name) VALUES (1,'dtmc','DTMC')")

	detJSON := `{"grader_type":"numeric","canonical":"0.5000","numeric_value":0.5,"tolerance":0.01}`
	_, _ = conn.Exec(`
		INSERT INTO problems (
			id, course_id, topic_id, subtopic_id, source_type, title, problem_markdown,
			ocr_status, difficulty_tier, estimated_minutes, review_mode, difficulty_score,
			deterministic_answer_json, source_hash, created_at, updated_at
		) VALUES (1, 1, 1, 1, 'drill', 'Long Arithmetic 1-KC Easy', 'Compute pi_0.', 'not_needed', 'easy', 5, 'full', 24.0, ?, 'patch_easy_1', ?, ?)
	`, detJSON, now, now)
	_, _ = conn.Exec("INSERT INTO problem_kcs (problem_id, kc_id, role) VALUES (1, 1, 'primary')")
	_, _ = conn.Exec(`
		INSERT INTO reference_solutions (
			problem_id, variant_id, status, model_used, thinking_level, solution_markdown,
			steps_json, final_answer, rubric_json, sympy_verified, completed_at, created_at
		) VALUES (1, 0, 'READY', 'deterministic-generator', 'none', 'pi0 = 0.5', '[]', '0.5000', '[{"id":"m1","weight":1.0,"is_setup":true}]', 1, ?, ?)
	`, now, now)
	_, _ = conn.Exec("INSERT INTO problems (id, course_id, topic_id, subtopic_id, source_type, title, problem_markdown, ocr_status, difficulty_tier, estimated_minutes, source_hash, created_at, updated_at) VALUES (2, 1, 1, 1, 'drill', 'Medium Unsolved', 'Harder.', 'not_needed', 'medium', 10, 'patch_med_2', ?, ?)", now, now)

	att, err := SubmitTextAttempt(context.Background(), conn, cfg, sympy, 1, "0.5000", 1500, llm.NewRouter(cfg))
	if err != nil {
		t.Fatal(err)
	}
	if !att.IsCorrect {
		t.Fatal("Expected deterministic answer to be graded correct")
	}

	var estMin int
	var tier, rmode string
	if err := conn.QueryRow("SELECT estimated_minutes, difficulty_tier, review_mode FROM problems WHERE id = 1").Scan(&estMin, &tier, &rmode); err != nil {
		t.Fatal(err)
	}
	if estMin != 17 || tier != "easy" || rmode != "setup_only" {
		t.Fatalf("Patch Override failed: estMin=%d (want 17), tier=%s (want easy), rmode=%s (want setup_only)", estMin, tier, rmode)
	}

	var subMastery float64
	_ = conn.QueryRow("SELECT mastery_pct FROM mastery_rollups WHERE entity_type='subtopic' AND entity_id=1").Scan(&subMastery)
	if subMastery > 40.0 {
		t.Fatalf("Expected subtopic mastery <= 40%% easy-only ceiling, got %.2f", subMastery)
	}
}

func TestHintGateQMatrixAndVariantsAndSymPySafety(t *testing.T) {
	conn, cfg, sympy := newTestEnv(t)
	now := db.UtcNowISO()

	// 1. Warm SymPy worker speed, AST security, timeout + auto-restart recovery
	r1 := sympy.VerifyScript("import sympy as sp\nx = sp.Symbol('x')\nassert sp.simplify(x**2 - 1 - (x-1)*(x+1)) == 0\nprint('VERIFIED: OK')", 5*time.Second)
	if !r1.Passed || r1.LatencyMs > 500 {
		t.Fatalf("Expected fast SymPy verification pass, got %+v", r1)
	}
	rSec := sympy.VerifyScript("import os\nos.system('echo PWNED')", 2*time.Second)
	if rSec.Passed || !strings.Contains(rSec.Error, "Security violation") {
		t.Fatalf("Expected AST security block, got %+v", rSec)
	}
	rTO := sympy.VerifyScript("while True:\n    pass", 300*time.Millisecond)
	if rTO.Passed || !rTO.TimedOut {
		t.Fatalf("Expected timeout, got %+v", rTO)
	}
	rAfter := sympy.VerifyScript("assert 3*3 == 9\nprint('VERIFIED: OK')", 2*time.Second)
	if !rAfter.Passed {
		t.Fatalf("Expected SymPy worker auto-restart recovery after timeout, got %+v", rAfter)
	}

	// 2. 3-Attempt Hint Gate + Q-Matrix Remediation + Variants
	_, _ = conn.Exec("INSERT INTO courses (slug, code, title, created_at, updated_at) VALUES ('sf2863','SF2863','SE',?,?)", now, now)
	_, _ = conn.Exec("INSERT INTO topics (course_id, slug, title) VALUES (1,'t1','T1')")
	_, _ = conn.Exec("INSERT INTO subtopics (course_id, topic_id, slug, title) VALUES (1,1,'s1','1.1')")
	_, _ = conn.Exec("INSERT INTO knowledge_components (id, course_id, slug, name, mastery_score) VALUES (1, 1, 'mm1', 'M/M/1', 0.2), (2, 1, 'dtmc', 'DTMC', 0.8)")
	_, _ = conn.Exec("INSERT INTO problems (id, course_id, topic_id, subtopic_id, title, problem_markdown, difficulty_tier, drill_family, failed_attempts_current, source_hash, created_at, updated_at) VALUES (1, 1, 1, 1, 'Hard Queue', 'Hard', 'hard', 'sf2863_mm1', 2, 'q_h1', ?, ?)", now, now)
	_, _ = conn.Exec("INSERT INTO problems (id, course_id, topic_id, subtopic_id, title, problem_markdown, difficulty_tier, source_hash, created_at, updated_at) VALUES (2, 1, 1, 1, 'Pure Easy MM1', 'Easy1', 'easy', 'q_e1', ?, ?)", now, now)
	_, _ = conn.Exec("INSERT INTO problems (id, course_id, topic_id, subtopic_id, title, problem_markdown, difficulty_tier, source_hash, created_at, updated_at) VALUES (3, 1, 1, 1, 'Easy DTMC', 'Easy2', 'easy', 'q_e2', ?, ?)", now, now)
	_, _ = conn.Exec("INSERT INTO problem_kcs (problem_id, kc_id, role) VALUES (1,1,'primary'), (1,2,'prerequisite'), (2,1,'primary'), (3,2,'primary')")
	_, _ = conn.Exec("INSERT INTO reference_solutions (problem_id, variant_id, status, steps_json, final_answer, created_at) VALUES (1, 0, 'READY', '[{\"index\":1,\"title\":\"Step 1\",\"content_markdown\":\"Write L=rho/(1-rho)\"}]', '3.0', ?)", now)

	// At 2 failures, gate is locked
	if _, err := RevealNextDiscreteStep(conn, 1); !errors.Is(err, ErrHintGateLocked) {
		t.Fatalf("Expected hint gate locked at 2 failures, got %v", err)
	}
	// Bump to 3 failures -> unlocked!
	_, _ = conn.Exec("UPDATE problems SET failed_attempts_current = 3 WHERE id = 1")
	spy := &spyGenerator{}
	gotDone := false
	if err := StreamSocraticHint(context.Background(), conn, 1, "", spy, func(ev llm.StreamEvent) error {
		if ev.Event == "done" {
			gotDone = true
		}
		return nil
	}); err != nil || !gotDone {
		t.Fatalf("Expected Socratic hint stream to unlock at 3 failures, err=%v done=%v", err, gotDone)
	}

	// Q-matrix Stage 2 failed_kc_ids filter
	rem, err := GetRelatedEasyProblems(conn, 1, []string{"mm1"}, 5)
	if err != nil {
		t.Fatal(err)
	}
	items := rem["items"].([]RemediationItem)
	if len(items) != 1 || items[0].ProblemID != 2 {
		t.Fatalf("Expected Stage 2 filter on 'mm1' to return only Problem 2, got %+v", items)
	}

	// Deterministic drill variants capped at 3 then LRU cycle
	for i := 0; i < 4; i++ {
		vr, err := ActivateOrGenerateVariant(context.Background(), conn, cfg, 1, true, 0.0, spy)
		if err != nil || vr.VariantID == 0 {
			t.Fatalf("Variant %d failed: err=%v vr=%+v", i, err, vr)
		}
	}
	var varCount int
	_ = conn.QueryRow("SELECT COUNT(*) FROM problem_variants WHERE problem_id = 1").Scan(&varCount)
	if varCount != 3 {
		t.Fatalf("Expected max 3 cached variants, got %d", varCount)
	}
}

func TestMultiPartDeterministicGradeAndStream(t *testing.T) {
	conn, cfg, sympy := newTestEnv(t)
	now := db.UtcNowISO()
	_, _ = conn.Exec("INSERT INTO courses (slug, code, title, created_at, updated_at) VALUES ('arch','ARCH','Arch',?,?)", now, now)
	_, _ = conn.Exec("INSERT INTO topics (course_id, slug, title) VALUES (1,'t1','T1')")
	_, _ = conn.Exec("INSERT INTO subtopics (course_id, topic_id, slug, title) VALUES (1,1,'s1','1.1')")
	_, _ = conn.Exec("INSERT INTO problems (id, course_id, topic_id, subtopic_id, source_type, title, problem_markdown, ocr_status, difficulty_tier, source_hash, created_at, updated_at) VALUES (1, 1, 1, 1, 'pdf_crop', 'Binary to Hex', 'Convert 3 binary values.', 'done', 'easy', 'mp_1', ?, ?)", now, now)
	_, _ = conn.Exec(`
		INSERT INTO reference_solutions (
			problem_id, variant_id, status, model_used, thinking_level, solution_markdown,
			steps_json, final_answer, acceptable_equivalents_json, rubric_json, sympy_verified, completed_at, created_at
		) VALUES (1, 0, 'READY', 'gemini-3-flash-preview', 'low', '(a) 0x2D (b) 0xF0 (c) 0xA5C3', '[]', '(a) 0x2D, (b) 0xF0, (c) 0xA5C3', '[]', '[]', 1, ?, ?)
	`, now, now)

	var stages []string
	att, err := SubmitTextAttemptStream(
		context.Background(), conn, cfg, sympy, 1,
		"0x2d\n\n0xF0\n\n0xA5C3", 12, &spyGenerator{},
		func(s string) { stages = append(stages, s) },
		func(d string) {},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !att.IsCorrect || att.GraderModel != "deterministic" {
		t.Fatalf("Expected multi-part deterministic pass, got isCorrect=%v model=%s verdict=%v", att.IsCorrect, att.GraderModel, att.Verdict)
	}
	if len(stages) == 0 || stages[0] != "agent2" {
		t.Fatalf("Expected stage emission starting with agent2, got %v", stages)
	}
}
