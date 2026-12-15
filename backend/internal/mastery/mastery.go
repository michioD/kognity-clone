package mastery

import (
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"

	"kognity-backend/internal/db"
	"kognity-backend/internal/models"
)

const FSRS6Decay = 0.2

var DifficultyWeights = map[string]float64{
	"easy":   1.0,
	"medium": 2.0,
	"hard":   4.0,
}

var TierStabilityMult = map[string]float64{
	"easy":   1.0,
	"medium": 1.45,
	"hard":   2.1,
}

func roundN(val float64, decimals int) float64 {
	p := math.Pow(10, float64(decimals))
	return math.Round(val*p) / p
}

// ComputeRetrievability computes FSRS-6 power-law retention R(t, S) = (1 + factor * t / S)^(-d).
func ComputeRetrievability(stabilityDays float64, lastReviewedAt string, now *time.Time, simulateDays float64) float64 {
	if lastReviewedAt == "" {
		return 0.0
	}
	dt, ok := db.ParseISO(lastReviewedAt)
	if !ok {
		return 0.0
	}
	cur := time.Now().UTC()
	if now != nil {
		cur = now.UTC()
	}
	elapsed := cur.Sub(dt).Seconds() / 86400.0
	if elapsed < 0 {
		elapsed = 0
	}
	if simulateDays > 0 {
		elapsed += simulateDays
	}
	s := math.Max(0.1, stabilityDays)
	factor := math.Pow(0.9, -1.0/FSRS6Decay) - 1.0
	r := math.Pow(1.0+factor*(elapsed/s), -FSRS6Decay)
	if r < 0 {
		r = 0
	} else if r > 1 {
		r = 1
	}
	return roundN(r, 4)
}

func MasteryColor(pctOrRatio float64) string {
	pct := pctOrRatio
	if pct <= 1.0 {
		pct *= 100.0
	}
	if pct >= 85.0 {
		return "emerald"
	}
	if pct >= 65.0 {
		return "amber"
	}
	return "crimson"
}

func EarnedCreditFromAttempts(attemptsToSolve int, solutionRevealed bool) float64 {
	if solutionRevealed || attemptsToSolve >= 9 {
		return 0.25
	}
	if attemptsToSolve >= 6 {
		return 0.50
	}
	if attemptsToSolve >= 3 {
		return 0.75
	}
	return 1.00
}

func CreditToFSRSRating(earnedCredit float64, isCorrect bool) int {
	if !isCorrect || earnedCredit <= 0.25 {
		return 1
	}
	if earnedCredit <= 0.75 {
		return 2
	}
	if earnedCredit < 1.0 {
		return 3
	}
	return 4
}

type FSRSState struct {
	Difficulty     float64
	Stability      float64
	Reps           int
	Lapses         int
	LastReviewedAt string
}

func UpdateFSRSState(
	difficulty, stability float64,
	reps, lapses int,
	lastReviewedAt string,
	rating int,
	difficultyTier string,
	creditFraction float64,
	now *time.Time,
) FSRSState {
	cur := time.Now().UTC()
	if now != nil {
		cur = now.UTC()
	}
	tierMult, ok := TierStabilityMult[difficultyTier]
	if !ok {
		tierMult = 1.0
	}
	frac := math.Max(0.05, math.Min(1.0, creditFraction))
	d := math.Max(1.0, math.Min(10.0, difficulty))
	s := math.Max(0.2, stability)
	r := 0.5
	if lastReviewedAt != "" {
		r = ComputeRetrievability(s, lastReviewedAt, &cur, 0.0)
	}

	var newD, newS float64
	newLapses := lapses
	newReps := reps

	if rating == 1 {
		newD = math.Min(10.0, d+0.85*frac)
		newS = math.Max(0.4, s*(0.35+0.65*(1.0-frac)))
		if frac >= 0.99 {
			newLapses++
			newReps++
		}
	} else {
		dDelta := 0.0
		switch rating {
		case 2:
			dDelta = 0.30
		case 3:
			dDelta = -0.15
		case 4:
			dDelta = -0.50
		}
		newD = math.Max(1.0, math.Min(10.0, 0.92*(d+dDelta*frac)+0.08*5.0))
		if reps == 0 && lastReviewedAt == "" {
			baseS := 3.5
			switch rating {
			case 2:
				baseS = 1.5
			case 3:
				baseS = 4.0
			case 4:
				baseS = 7.0
			}
			newS = math.Max(s, baseS*tierMult*frac)
		} else {
			ratingMult := 1.0
			switch rating {
			case 2:
				ratingMult = 0.85
			case 3:
				ratingMult = 1.05
			case 4:
				ratingMult = 1.35
			}
			diffFactor := math.Max(0.15, (11.0-newD)/6.0)
			rBonus := math.Exp(1.1 * (1.0 - r))
			gain := 1.0 + 0.55*diffFactor*math.Pow(s, -0.18)*rBonus*ratingMult*tierMult
			newS = math.Min(365.0, s*(1.0+(gain-1.0)*frac))
		}
		if frac >= 0.99 {
			newReps++
		}
	}

	return FSRSState{
		Difficulty:     roundN(newD, 4),
		Stability:      roundN(newS, 4),
		Reps:           newReps,
		Lapses:         newLapses,
		LastReviewedAt: cur.Format(time.RFC3339Nano),
	}
}

type ProblemMasteryRow struct {
	ID                 int
	TopicID            *int64
	SubtopicID         *int64
	DifficultyTier     string
	Conquered          bool
	EarnedCredit       float64
	FSRSStability      float64
	FSRSLastReviewedAt string
	ActiveSeconds      int
}

type SubtopicMasteryStats struct {
	MasteryPct      float64
	EasyConquered   int
	EasyTotal       int
	MediumConquered int
	MediumTotal     int
	HardConquered   int
	HardTotal       int
	TotalWeight     float64
	ActiveSeconds   int
}

func ComputeSubtopicMastery(rows []ProblemMasteryRow, simulateDays float64, now *time.Time) SubtopicMasteryStats {
	if len(rows) == 0 {
		return SubtopicMasteryStats{}
	}
	var totalW, weightedSum float64
	var stats SubtopicMasteryStats

	for _, row := range rows {
		tier := row.DifficultyTier
		w, ok := DifficultyWeights[tier]
		if !ok {
			tier = "medium"
			w = 2.0
		}
		totalW += w
		switch tier {
		case "easy":
			stats.EasyTotal++
		case "medium":
			stats.MediumTotal++
		case "hard":
			stats.HardTotal++
		}
		if row.Conquered {
			switch tier {
			case "easy":
				stats.EasyConquered++
			case "medium":
				stats.MediumConquered++
			case "hard":
				stats.HardConquered++
			}
			rp := ComputeRetrievability(row.FSRSStability, row.FSRSLastReviewedAt, now, simulateDays)
			weightedSum += w * (row.EarnedCredit * rp)
		}
	}

	rawPct := 0.0
	if totalW > 0 {
		rawPct = (weightedSum / totalW) * 100.0
	}

	ceiling := 0.0
	if stats.HardConquered > 0 {
		ceiling = 100.0
	} else if stats.MediumConquered > 0 {
		ceiling = 75.0
	} else if stats.EasyConquered > 0 {
		ceiling = 40.0
	}

	stats.MasteryPct = roundN(math.Min(ceiling, rawPct), 2)
	stats.TotalWeight = totalW
	return stats
}

const upsertRollupSQL = `
INSERT INTO mastery_rollups (
    entity_type, entity_id, mastery_pct, easy_conquered, easy_total,
    medium_conquered, medium_total, hard_conquered, hard_total, active_seconds, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(entity_type, entity_id) DO UPDATE SET
    mastery_pct = excluded.mastery_pct,
    easy_conquered = excluded.easy_conquered,
    easy_total = excluded.easy_total,
    medium_conquered = excluded.medium_conquered,
    medium_total = excluded.medium_total,
    hard_conquered = excluded.hard_conquered,
    hard_total = excluded.hard_total,
    active_seconds = excluded.active_seconds,
    updated_at = excluded.updated_at
`

func RecomputeCourseRollups(conn *sql.DB, courseID int, simulateDays float64) error {
	nowDt := time.Now().UTC()
	nowISO := nowDt.Format(time.RFC3339Nano)

	type subInfo struct {
		id, topicID, activeSec int
	}
	var subtopics []subInfo
	rowsS, err := conn.Query("SELECT id, topic_id, active_seconds FROM subtopics WHERE course_id = ?", courseID)
	if err != nil {
		return err
	}
	for rowsS.Next() {
		var s subInfo
		if err := rowsS.Scan(&s.id, &s.topicID, &s.activeSec); err == nil {
			subtopics = append(subtopics, s)
		}
	}
	_ = rowsS.Close()

	var topicIDs []int
	rowsT, err := conn.Query("SELECT id FROM topics WHERE course_id = ?", courseID)
	if err != nil {
		return err
	}
	for rowsT.Next() {
		var tid int
		if err := rowsT.Scan(&tid); err == nil {
			topicIDs = append(topicIDs, tid)
		}
	}
	_ = rowsT.Close()

	probsBySub := make(map[int][]ProblemMasteryRow)
	rowsP, err := conn.Query(`
		SELECT id, topic_id, subtopic_id, difficulty_tier, conquered, earned_credit,
		       fsrs_stability, COALESCE(fsrs_last_reviewed_at,''), active_seconds
		FROM problems WHERE course_id = ?
	`, courseID)
	if err != nil {
		return err
	}
	for rowsP.Next() {
		var p ProblemMasteryRow
		var topID, subID sql.NullInt64
		var conq int
		if err := rowsP.Scan(&p.ID, &topID, &subID, &p.DifficultyTier, &conq, &p.EarnedCredit, &p.FSRSStability, &p.FSRSLastReviewedAt, &p.ActiveSeconds); err == nil {
			p.Conquered = conq != 0
			if topID.Valid {
				v := topID.Int64
				p.TopicID = &v
			}
			if subID.Valid {
				v := subID.Int64
				p.SubtopicID = &v
				probsBySub[int(v)] = append(probsBySub[int(v)], p)
			}
		}
	}
	_ = rowsP.Close()

	subsByTopic := make(map[int][]SubtopicMasteryStats)
	for _, st := range subtopics {
		stProbs := probsBySub[st.id]
		stats := ComputeSubtopicMastery(stProbs, simulateDays, &nowDt)
		probSecSum := 0
		for _, p := range stProbs {
			probSecSum += p.ActiveSeconds
		}
		stActive := st.activeSec
		if probSecSum > stActive {
			stActive = probSecSum
		}
		stats.ActiveSeconds = stActive
		subsByTopic[st.topicID] = append(subsByTopic[st.topicID], stats)

		if _, err := conn.Exec(
			upsertRollupSQL,
			"subtopic", st.id, stats.MasteryPct,
			stats.EasyConquered, stats.EasyTotal,
			stats.MediumConquered, stats.MediumTotal,
			stats.HardConquered, stats.HardTotal,
			stActive, nowISO,
		); err != nil {
			return err
		}
	}

	var courseW, courseWSum float64
	var ecT, etT, mcT, mtT, hcT, htT, actT int
	for _, tid := range topicIDs {
		children := subsByTopic[tid]
		var tW, tWSum float64
		var ec, et, mc, mt, hc, ht, act int
		for _, ch := range children {
			tW += ch.TotalWeight
			tWSum += ch.MasteryPct * ch.TotalWeight
			ec += ch.EasyConquered
			et += ch.EasyTotal
			mc += ch.MediumConquered
			mt += ch.MediumTotal
			hc += ch.HardConquered
			ht += ch.HardTotal
			act += ch.ActiveSeconds
		}
		tPct := 0.0
		if tW > 0 {
			tPct = roundN(tWSum/tW, 2)
		}
		courseW += tW
		courseWSum += tPct * tW
		ecT += ec
		etT += et
		mcT += mc
		mtT += mt
		hcT += hc
		htT += ht
		actT += act

		if _, err := conn.Exec(upsertRollupSQL, "topic", tid, tPct, ec, et, mc, mt, hc, ht, act, nowISO); err != nil {
			return err
		}
	}

	coursePct := 0.0
	if courseW > 0 {
		coursePct = roundN(courseWSum/courseW, 2)
	}
	_, err = conn.Exec(upsertRollupSQL, "course", courseID, coursePct, ecT, etT, mcT, mtT, hcT, htT, actT, nowISO)
	return err
}

type ReviewOutcome struct {
	ProblemID         int     `json:"problem_id"`
	EarnedCredit      float64 `json:"earned_credit"`
	NewStability      float64 `json:"new_stability"`
	FirePropagatedIDs []int   `json:"fire_propagated_ids"`
}

func ApplyProblemReviewAndFIRE(conn *sql.DB, problemID int, isCorrect bool, score float64, activeSeconds int, now *time.Time) (ReviewOutcome, error) {
	curDt := time.Now().UTC()
	if now != nil {
		curDt = now.UTC()
	}
	var courseID int
	var subID sql.NullInt64
	var tier, fsrsLast, conqueredAt sql.NullString
	var earnedCredit, fsrsDiff, fsrsStab float64
	var fsrsReps, fsrsLapses, failedCurr, solRev, conq, cleanSolves int

	err := conn.QueryRow(`
		SELECT course_id, subtopic_id, difficulty_tier, earned_credit, fsrs_difficulty, fsrs_stability,
		       fsrs_reps, fsrs_lapses, fsrs_last_reviewed_at, failed_attempts_current, solution_revealed,
		       conquered, conquered_at, variant_clean_solves
		FROM problems WHERE id = ?
	`, problemID).Scan(
		&courseID, &subID, &tier, &earnedCredit, &fsrsDiff, &fsrsStab,
		&fsrsReps, &fsrsLapses, &fsrsLast, &failedCurr, &solRev,
		&conq, &conqueredAt, &cleanSolves,
	)
	if err != nil {
		return ReviewOutcome{}, err
	}

	tStr := tier.String
	var rating int
	var retestDue sql.NullString

	if isCorrect {
		attemptsToSolve := failedCurr + 1
		newCredit := EarnedCreditFromAttempts(attemptsToSolve, solRev != 0)
		if conq != 0 && earnedCredit > 0 && solRev == 0 && failedCurr == 0 && earnedCredit > newCredit {
			newCredit = earnedCredit
		}
		earnedCredit = newCredit
		rating = CreditToFSRSRating(earnedCredit, true)
		if earnedCredit <= 0.50 {
			days := 1.5
			if earnedCredit <= 0.25 {
				days = 1.0
			}
			retestDue = sql.NullString{String: curDt.Add(time.Duration(days*24) * time.Hour).Format(time.RFC3339Nano), Valid: true}
		}
	} else {
		rating = 1
		retestDue = sql.NullString{String: curDt.Add(24 * time.Hour).Format(time.RFC3339Nano), Valid: true}
	}

	fsrsNext := UpdateFSRSState(fsrsDiff, fsrsStab, fsrsReps, fsrsLapses, fsrsLast.String, rating, tStr, 1.0, &curDt)

	newConq := 0
	if isCorrect || conq != 0 {
		newConq = 1
	}
	newConqAt := conqueredAt
	if !newConqAt.Valid && isCorrect {
		newConqAt = sql.NullString{String: curDt.Format(time.RFC3339Nano), Valid: true}
	}
	newFailedCurr := failedCurr + 1
	newCleanSolves := 0
	if isCorrect {
		newFailedCurr = 0
		if failedCurr == 0 && solRev == 0 {
			newCleanSolves = cleanSolves + 1
		} else {
			newCleanSolves = cleanSolves
		}
	}
	if activeSeconds < 0 {
		activeSeconds = 0
	}

	_, err = conn.Exec(`
		UPDATE problems SET
			earned_credit = ?, fsrs_difficulty = ?, fsrs_stability = ?,
			fsrs_reps = ?, fsrs_lapses = ?, fsrs_last_reviewed_at = ?,
			failed_attempts_current = ?, conquered = ?, conquered_at = ?,
			retest_due_at = ?, variant_clean_solves = ?,
			active_seconds = active_seconds + ?, updated_at = ?
		WHERE id = ?
	`,
		earnedCredit, fsrsNext.Difficulty, fsrsNext.Stability,
		fsrsNext.Reps, fsrsNext.Lapses, fsrsNext.LastReviewedAt,
		newFailedCurr, newConq, newConqAt, retestDue, newCleanSolves,
		activeSeconds, curDt.Format(time.RFC3339Nano), problemID,
	)
	if err != nil {
		return ReviewOutcome{}, err
	}

	if subID.Valid && activeSeconds > 0 {
		_, _ = conn.Exec("UPDATE subtopics SET active_seconds = active_seconds + ? WHERE id = ?", activeSeconds, subID.Int64)
	}

	var kcIDs []int
	kcRows, err := conn.Query("SELECT kc_id FROM problem_kcs WHERE problem_id = ?", problemID)
	if err == nil {
		for kcRows.Next() {
			var kid int
			if kcRows.Scan(&kid) == nil {
				kcIDs = append(kcIDs, kid)
			}
		}
		_ = kcRows.Close()
	}

	var fireUpdated []int
	if isCorrect && tStr == "hard" && earnedCredit >= 0.75 && len(kcIDs) > 0 {
		ph := make([]string, len(kcIDs))
		args := make([]any, 0, len(kcIDs)+2)
		for i, kid := range kcIDs {
			ph[i] = "?"
			args = append(args, kid)
		}
		args = append(args, courseID, problemID)
		q := fmt.Sprintf(`
			SELECT DISTINCT p.id, p.difficulty_tier, p.fsrs_difficulty, p.fsrs_stability,
			       p.fsrs_reps, p.fsrs_lapses, COALESCE(p.fsrs_last_reviewed_at,''),
			       p.earned_credit, p.conquered
			FROM problems p
			JOIN problem_kcs pk ON pk.problem_id = p.id
			WHERE pk.kc_id IN (%s)
			  AND p.course_id = ?
			  AND p.id != ?
			  AND p.difficulty_tier IN ('easy', 'medium')
		`, strings.Join(ph, ","))

		type sibRow struct {
			id                 int
			tier, lastRev      string
			diff, stab, credit float64
			reps, lapses, conq int
		}
		var sibs []sibRow
		sr, err := conn.Query(q, args...)
		if err == nil {
			for sr.Next() {
				var s sibRow
				if sr.Scan(&s.id, &s.tier, &s.diff, &s.stab, &s.reps, &s.lapses, &s.lastRev, &s.credit, &s.conq) == nil {
					sibs = append(sibs, s)
				}
			}
			_ = sr.Close()
		}

		fireRating := rating
		if fireRating < 3 {
			fireRating = 3
		}
		nowISO := curDt.Format(time.RFC3339Nano)
		for _, sib := range sibs {
			st := UpdateFSRSState(sib.diff, sib.stab, sib.reps, sib.lapses, sib.lastRev, fireRating, sib.tier, 0.45, &curDt)
			sibCredit := math.Max(sib.credit, 0.75)
			_, _ = conn.Exec(`
				UPDATE problems SET
					fsrs_difficulty = ?, fsrs_stability = ?, fsrs_last_reviewed_at = ?,
					earned_credit = ?, conquered = 1, conquered_at = COALESCE(conquered_at, ?)
				WHERE id = ?
			`, st.Difficulty, st.Stability, st.LastReviewedAt, sibCredit, nowISO, sib.id)
			fireUpdated = append(fireUpdated, sib.id)
		}
	}

	for _, kid := range kcIDs {
		pRows, err := conn.Query(`
			SELECT p.conquered, p.earned_credit, p.fsrs_stability, COALESCE(p.fsrs_last_reviewed_at,'')
			FROM problems p
			JOIN problem_kcs pk ON pk.problem_id = p.id
			WHERE pk.kc_id = ?
		`, kid)
		if err != nil {
			continue
		}
		var vals []float64
		for pRows.Next() {
			var c int
			var ec, st float64
			var lr string
			if pRows.Scan(&c, &ec, &st, &lr) == nil {
				if c != 0 {
					vals = append(vals, ec*ComputeRetrievability(st, lr, &curDt, 0.0))
				} else {
					vals = append(vals, 0.0)
				}
			}
		}
		_ = pRows.Close()
		if len(vals) > 0 {
			sum := 0.0
			for _, v := range vals {
				sum += v
			}
			avg := roundN(sum/float64(len(vals)), 4)
			_, _ = conn.Exec("UPDATE knowledge_components SET mastery_score = ? WHERE id = ?", avg, kid)
		}
	}

	if err := RecomputeCourseRollups(conn, courseID, 0.0); err != nil {
		return ReviewOutcome{}, err
	}

	return ReviewOutcome{
		ProblemID:         problemID,
		EarnedCredit:      earnedCredit,
		NewStability:      fsrsNext.Stability,
		FirePropagatedIDs: fireUpdated,
	}, nil
}

func GetCourseRollupsFast(conn *sql.DB, simulateDays float64) ([]models.CourseSummary, error) {
	quickCredits, err := QuickPracticeCredits(conn)
	if err != nil {
		return nil, err
	}
	if simulateDays == 0.0 {
		rows, err := conn.Query(`
			SELECT c.id, c.slug, c.code, c.title, c.description, c.source_folder,
			       coalesce((SELECT exam_date FROM study_exams WHERE course_id=c.id),''),
			       COALESCE(mr.mastery_pct, 0.0) AS mastery_pct,
			       COALESCE(mr.easy_conquered, 0) AS easy_conquered,
			       COALESCE(mr.easy_total, 0) AS easy_total,
			       COALESCE(mr.medium_conquered, 0) AS medium_conquered,
			       COALESCE(mr.medium_total, 0) AS medium_total,
			       COALESCE(mr.hard_conquered, 0) AS hard_conquered,
			       COALESCE(mr.hard_total, 0) AS hard_total,
			       COALESCE(mr.active_seconds, 0) AS active_seconds,
			       (SELECT COUNT(*) FROM course_documents cd WHERE cd.course_id = c.id) AS file_count,
			       (SELECT COUNT(*) FROM problems p WHERE p.course_id = c.id) AS problem_count
			FROM courses c
			LEFT JOIN mastery_rollups mr
			  ON mr.entity_type = 'course' AND mr.entity_id = c.id
			ORDER BY c.id ASC
		`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := make([]models.CourseSummary, 0)
		for rows.Next() {
			var cs models.CourseSummary
			var act int
			if err := rows.Scan(
				&cs.ID, &cs.Slug, &cs.Code, &cs.Title, &cs.Description, &cs.SourceFolder, &cs.ExamDate,
				&cs.MasteryPct, &cs.EasyConquered, &cs.EasyTotal,
				&cs.MediumConquered, &cs.MediumTotal, &cs.HardConquered, &cs.HardTotal,
				&act, &cs.FileCount, &cs.ProblemCount,
			); err != nil {
				return nil, err
			}
			cs.HoursSpent = roundN(float64(act)/3600.0, 2)
			out = append(out, WithQuickPracticeCredit(cs, quickCredits))
		}
		return out, nil
	}

	// Simulate decay in memory without mutating persisted rollups
	rows, err := conn.Query(`
		SELECT c.id, c.slug, c.code, c.title, c.description, c.source_folder,
		       coalesce((SELECT exam_date FROM study_exams WHERE course_id=c.id),''),
		       (SELECT COUNT(*) FROM course_documents cd WHERE cd.course_id = c.id) AS file_count,
		       (SELECT COUNT(*) FROM problems p WHERE p.course_id = c.id) AS problem_count
		FROM courses c ORDER BY c.id ASC
	`)
	if err != nil {
		return nil, err
	}
	var out []models.CourseSummary
	for rows.Next() {
		var cs models.CourseSummary
		if err := rows.Scan(&cs.ID, &cs.Slug, &cs.Code, &cs.Title, &cs.Description, &cs.SourceFolder, &cs.ExamDate, &cs.FileCount, &cs.ProblemCount); err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, cs)
	}
	_ = rows.Close()

	nowDt := time.Now().UTC()
	for i := range out {
		cid := out[i].ID
		subs, _ := conn.Query("SELECT id, topic_id, active_seconds FROM subtopics WHERE course_id = ?", cid)
		type sRow struct{ id, tid, act int }
		var sList []sRow
		for subs.Next() {
			var s sRow
			if subs.Scan(&s.id, &s.tid, &s.act) == nil {
				sList = append(sList, s)
			}
		}
		_ = subs.Close()

		pRows, _ := conn.Query(`
			SELECT id, subtopic_id, difficulty_tier, conquered, earned_credit,
			       fsrs_stability, COALESCE(fsrs_last_reviewed_at,''), active_seconds
			FROM problems WHERE course_id = ?
		`, cid)
		pBySub := make(map[int][]ProblemMasteryRow)
		for pRows.Next() {
			var pm ProblemMasteryRow
			var subID sql.NullInt64
			var c int
			if pRows.Scan(&pm.ID, &subID, &pm.DifficultyTier, &c, &pm.EarnedCredit, &pm.FSRSStability, &pm.FSRSLastReviewedAt, &pm.ActiveSeconds) == nil {
				pm.Conquered = c != 0
				if subID.Valid {
					pBySub[int(subID.Int64)] = append(pBySub[int(subID.Int64)], pm)
				}
			}
		}
		_ = pRows.Close()

		var totW, totWSum float64
		var actSum int
		for _, s := range sList {
			st := ComputeSubtopicMastery(pBySub[s.id], simulateDays, &nowDt)
			totW += st.TotalWeight
			totWSum += st.MasteryPct * st.TotalWeight
			out[i].EasyConquered += st.EasyConquered
			out[i].EasyTotal += st.EasyTotal
			out[i].MediumConquered += st.MediumConquered
			out[i].MediumTotal += st.MediumTotal
			out[i].HardConquered += st.HardConquered
			out[i].HardTotal += st.HardTotal
			pSec := 0
			for _, p := range pBySub[s.id] {
				pSec += p.ActiveSeconds
			}
			if pSec > s.act {
				actSum += pSec
			} else {
				actSum += s.act
			}
		}
		pct := 0.0
		if totW > 0 {
			pct = roundN(totWSum/totW, 2)
		}
		out[i].MasteryPct = pct
		out[i].HoursSpent = roundN(float64(actSum)/3600.0, 2)
		out[i] = WithQuickPracticeCredit(out[i], quickCredits)
	}
	return out, nil
}
