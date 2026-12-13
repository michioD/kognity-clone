package mastery

import (
	"path/filepath"
	"testing"
	"time"

	"kognity-backend/internal/db"
)

func TestEarnedCreditAndTierCeilings(t *testing.T) {
	cases := []struct {
		att      int
		revealed bool
		want     float64
	}{
		{1, false, 1.00},
		{2, false, 1.00},
		{3, false, 0.75},
		{5, false, 0.75},
		{6, false, 0.50},
		{8, false, 0.50},
		{9, false, 0.25},
		{1, true, 0.25},
	}
	for _, tc := range cases {
		if got := EarnedCreditFromAttempts(tc.att, tc.revealed); got != tc.want {
			t.Fatalf("att=%d rev=%v: got %.2f, want %.2f", tc.att, tc.revealed, got, tc.want)
		}
	}

	nowISO := time.Now().UTC().Format(time.RFC3339Nano)
	var manyEasy []ProblemMasteryRow
	for i := 0; i < 10; i++ {
		manyEasy = append(manyEasy, ProblemMasteryRow{DifficultyTier: "easy", Conquered: true, EarnedCredit: 1.0, FSRSStability: 10.0, FSRSLastReviewedAt: nowISO})
	}
	manyEasy = append(manyEasy, ProblemMasteryRow{DifficultyTier: "medium", Conquered: false})
	if st := ComputeSubtopicMastery(manyEasy, 0, nil); st.MasteryPct > 40.0 {
		t.Fatalf("Easy-only solved must cap at 40%%, got %.2f", st.MasteryPct)
	}

	var easyMed []ProblemMasteryRow
	for i := 0; i < 10; i++ {
		easyMed = append(easyMed, ProblemMasteryRow{DifficultyTier: "medium", Conquered: true, EarnedCredit: 1.0, FSRSStability: 10.0, FSRSLastReviewedAt: nowISO})
	}
	easyMed = append(easyMed, ProblemMasteryRow{DifficultyTier: "hard", Conquered: false})
	if st := ComputeSubtopicMastery(easyMed, 0, nil); st.MasteryPct != 75.0 {
		t.Fatalf("Easy+Medium solved without Hard must cap at 75%%, got %.2f", st.MasteryPct)
	}

	allSolved := []ProblemMasteryRow{
		{DifficultyTier: "easy", Conquered: true, EarnedCredit: 1.0, FSRSStability: 10.0, FSRSLastReviewedAt: nowISO},
		{DifficultyTier: "medium", Conquered: true, EarnedCredit: 1.0, FSRSStability: 10.0, FSRSLastReviewedAt: nowISO},
		{DifficultyTier: "hard", Conquered: true, EarnedCredit: 1.0, FSRSStability: 10.0, FSRSLastReviewedAt: nowISO},
	}
	if st := ComputeSubtopicMastery(allSolved, 0, nil); st.MasteryPct != 100.0 {
		t.Fatalf("All solved expected 100%%, got %.2f", st.MasteryPct)
	}
}

func TestFIREPropagationFromHardToEasy(t *testing.T) {
	conn, err := db.InitDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	now := db.UtcNowISO()
	_, _ = conn.Exec("INSERT INTO courses (slug, code, title, created_at, updated_at) VALUES ('sf2863','SF2863','SE',?,?)", now, now)
	_, _ = conn.Exec("INSERT INTO topics (course_id, slug, title) VALUES (1,'t1','T1')")
	_, _ = conn.Exec("INSERT INTO subtopics (course_id, topic_id, slug, title) VALUES (1,1,'s1','1.1')")
	_, _ = conn.Exec("INSERT INTO knowledge_components (course_id, slug, name) VALUES (1,'mm1','MM1')")

	_, _ = conn.Exec("INSERT INTO problems (id, course_id, topic_id, subtopic_id, title, problem_markdown, difficulty_tier, source_hash, created_at, updated_at) VALUES (1, 1, 1, 1, 'Prob 1', 'Solve', 'easy', 'h_1', ?, ?)", now, now)
	_, _ = conn.Exec("INSERT INTO problems (id, course_id, topic_id, subtopic_id, title, problem_markdown, difficulty_tier, source_hash, created_at, updated_at) VALUES (2, 1, 1, 1, 'Prob 2', 'Solve', 'hard', 'h_2', ?, ?)", now, now)
	_, _ = conn.Exec("INSERT INTO problem_kcs (problem_id, kc_id, role) VALUES (1, 1, 'primary'), (2, 1, 'primary')")

	out, err := ApplyProblemReviewAndFIRE(conn, 2, true, 1.0, 600, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.FirePropagatedIDs) == 0 || out.FirePropagatedIDs[0] != 1 {
		t.Fatalf("Expected FIRe propagation to problem 1, got %+v", out.FirePropagatedIDs)
	}

	var conq int
	var stab float64
	if err := conn.QueryRow("SELECT conquered, fsrs_stability FROM problems WHERE id = 1").Scan(&conq, &stab); err != nil {
		t.Fatal(err)
	}
	if conq != 1 || stab <= 1.0 {
		t.Fatalf("Expected sibling problem conquered with increased stability, got conq=%d stab=%.2f", conq, stab)
	}

	t0 := time.Now()
	rollups, err := GetCourseRollupsFast(conn, 0.0)
	dtMs := float64(time.Since(t0).Microseconds()) / 1000.0
	if err != nil || len(rollups) != 1 {
		t.Fatalf("GetCourseRollupsFast failed: err=%v len=%d", err, len(rollups))
	}
	if dtMs > 20.0 {
		t.Fatalf("Expected fast rollup read, took %.2fms", dtMs)
	}
}
