package mastery

import (
	"database/sql"
	"strings"

	"kognity-backend/internal/drills"
	"kognity-backend/internal/models"
)

const quickPointsPerAnswer = 0.625
const maxQuickMasteryPoints = 5.0

var quickQuestions = func() map[string]drills.QuickQuestion {
	questions := map[string]drills.QuickQuestion{}
	for _, q := range drills.QuickQuestions() {
		questions[q.ID] = q
	}
	return questions
}()

func QuickPracticeCredits(conn *sql.DB) (map[string]float64, error) {
	// Later answers may follow feedback on the same question.
	rows, err := conn.Query(`SELECT a.question_id FROM quick_attempts a
		JOIN (SELECT min(id) AS id FROM quick_attempts GROUP BY question_id) first ON first.id=a.id
		WHERE a.is_correct=1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bySkill := map[string]int{}
	credits := map[string]float64{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		q, ok := quickQuestions[id]
		if ok && bySkill[q.Skill] < 2 {
			bySkill[q.Skill]++
			credits[q.Course] = min(maxQuickMasteryPoints, credits[q.Course]+quickPointsPerAnswer)
		}
	}
	return credits, rows.Err()
}

func WithQuickPracticeCredit(course models.CourseSummary, credits map[string]float64) models.CourseSummary {
	code := strings.ToLower(strings.TrimSpace(course.Code))
	if points := credits[code]; points > 0 {
		course.QuickPracticePoints = points
	} else {
		switch course.Slug {
		case "is1200", "computer-hardware":
			course.QuickPracticePoints = credits["is1200"]
		case "el2805", "reinforcement-learning":
			course.QuickPracticePoints = credits["el2805"]
		}
	}
	course.QuickPracticePoints = roundN(min(course.QuickPracticePoints, 100-course.MasteryPct), 2)
	course.MasteryPct = roundN(course.MasteryPct+course.QuickPracticePoints, 2)
	course.StrengthColor = MasteryColor(course.MasteryPct / 100)
	return course
}
