package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"kognity-backend/internal/db"
	"kognity-backend/internal/mastery"
)

type studyProgress struct {
	Strength  float64 `json:"strength"`
	Mastery   float64 `json:"mastery"`
	Assessed  int     `json:"assessed"`
	Exercises int     `json:"exercises"`
}

type studyExercise struct {
	ID               int           `json:"id"`
	CourseID         int           `json:"course_id"`
	Course           string        `json:"course"`
	Topic            string        `json:"topic"`
	Subtopic         string        `json:"subtopic"`
	Title            string        `json:"title"`
	Statement        string        `json:"statement"`
	Crop             string        `json:"crop"`
	Source           string        `json:"source"`
	DocumentID       int           `json:"document_id"`
	Page             int           `json:"page"`
	Difficulty       string        `json:"difficulty"`
	Reason           string        `json:"reason"`
	TopicProgress    studyProgress `json:"topic_progress"`
	SubtopicProgress studyProgress `json:"subtopic_progress"`

	topicID, subtopicID, observations, successes int
	outcome, reviewedAt, examDate                string
	independentOutcome, independentAt            string
}

// A self-report is retained as self-report. An uncertain or assisted outcome can
// schedule a review, but cannot create evidence of independent success.
const studyCandidates = `
WITH evidence AS (
  SELECT problem_id, id, created_at, outcome FROM study_assessments
  UNION ALL
  SELECT a.problem_id, -a.id, a.created_at, CASE WHEN a.is_correct THEN 'solved' ELSE 'stuck' END
  FROM attempts a JOIN problems p ON p.id=a.problem_id
  WHERE a.status='graded' AND a.grader_model='deterministic' AND a.variant_id=0
    AND p.source_type='drill' AND p.solution_revealed=0 AND p.hints_used_current=0 AND p.steps_revealed_current=0
), ranked AS (
  SELECT *, row_number() OVER (PARTITION BY problem_id ORDER BY julianday(created_at) DESC,id DESC) AS recency,
     sum(outcome IN ('solved','partial','stuck')) OVER (PARTITION BY problem_id) AS observations,
     sum(outcome='solved') OVER (PARTITION BY problem_id) AS successes,
     first_value(outcome) OVER independent AS independent_outcome,
     first_value(created_at) OVER independent AS independent_at
  FROM evidence WINDOW independent AS (PARTITION BY problem_id
    ORDER BY (outcome IN ('solved','partial','stuck')) DESC,julianday(created_at) DESC,id DESC)
)
SELECT p.id,p.course_id,c.title,coalesce(t.title,''),coalesce(s.title,''),p.title,
       coalesce(nullif(p.problem_markdown,''),p.raw_extracted_text),coalesce(p.crop_image_path,''),
       coalesce(d.relative_path,''),CASE WHEN d.file_type='pdf' THEN d.id ELSE 0 END,coalesce(p.source_page,0),
       p.difficulty_tier,coalesce(t.id,0),coalesce(s.id,0),coalesce(e.observations,0),coalesce(e.successes,0),
       coalesce(e.outcome,''),coalesce(e.created_at,''),coalesce(x.exam_date,''),coalesce(e.independent_outcome,''),coalesce(e.independent_at,'')
FROM problems p JOIN courses c ON c.id=p.course_id
LEFT JOIN topics t ON t.id=p.topic_id LEFT JOIN subtopics s ON s.id=p.subtopic_id
LEFT JOIN course_documents d ON d.id=p.source_doc_id
LEFT JOIN ranked e ON e.problem_id=p.id AND e.recency=1
LEFT JOIN study_exams x ON x.course_id=c.id
WHERE trim(p.problem_markdown)<>'' OR trim(p.raw_extracted_text)<>'' OR coalesce(p.crop_image_path,'')<>''`

func (p studyExercise) priority(now time.Time) (float64, string) {
	score, reason := 40.0, "New exercise"
	if p.Difficulty == "easy" {
		score += 5
	} else if p.Difficulty == "hard" {
		score -= 5
	}
	if last, ok := db.ParseISO(p.reviewedAt); ok {
		interval := 1.0
		if p.outcome == "solved" {
			interval = math.Pow(2, float64(min(max(p.successes, 1), 4)))
		}
		days := now.Sub(last).Hours() / 24
		score, reason = math.Min(15, days/interval*15), "Extra practice"
		if days >= interval {
			score, reason = 65+math.Min(15, (days-interval)*2), "Revision due"
		}
	}
	if exam, err := time.Parse(time.DateOnly, p.examDate); err == nil {
		today, _ := time.Parse(time.DateOnly, now.Format(time.DateOnly))
		days := exam.Sub(today).Hours() / 24
		if days >= 0 && days <= 28 {
			score += 30 - days
			if reason == "New exercise" {
				reason = "Exam preparation"
			}
		}
	}
	return score, reason
}

func (p *studyProgress) add(exercise studyExercise, now time.Time) {
	p.Exercises++
	if exercise.observations == 0 {
		return
	}
	p.Assessed++
	if exercise.successes > 0 {
		p.Mastery += 100 * float64(exercise.successes) / float64(exercise.observations)
	}
	stability := math.Pow(2, float64(min(max(exercise.successes, 1), 4)))
	credit := map[string]float64{"solved": 1, "partial": .5}[exercise.independentOutcome]
	p.Strength += 100 * credit * mastery.ComputeRetrievability(stability, exercise.independentAt, &now, 0)
}

func (s *Server) handleStudyNext(w http.ResponseWriter, r *http.Request) {
	rows, err := s.readConn().QueryContext(r.Context(), studyCandidates)
	if err != nil {
		writeError(w, 500, "Could not load exercises")
		return
	}
	defer rows.Close()
	var selected *studyExercise
	best := math.Inf(-1)
	now := time.Now()
	skip, _ := strconv.Atoi(r.URL.Query().Get("skip"))
	only, _ := strconv.Atoi(r.URL.Query().Get("exercise"))
	topics, subtopics := map[int]studyProgress{}, map[int]studyProgress{}
	for rows.Next() {
		var p studyExercise
		if err := rows.Scan(&p.ID, &p.CourseID, &p.Course, &p.Topic, &p.Subtopic, &p.Title, &p.Statement, &p.Crop,
			&p.Source, &p.DocumentID, &p.Page, &p.Difficulty, &p.topicID, &p.subtopicID, &p.observations,
			&p.successes, &p.outcome, &p.reviewedAt, &p.examDate, &p.independentOutcome, &p.independentAt); err != nil {
			writeError(w, 500, "Could not read exercise")
			return
		}
		topic, subtopic := topics[p.topicID], subtopics[p.subtopicID]
		topic.add(p, now)
		subtopic.add(p, now)
		topics[p.topicID], subtopics[p.subtopicID] = topic, subtopic
		priority, reason := p.priority(now)
		if (only == 0 || p.ID == only) && p.ID != skip && (priority > best || priority == best && p.ID < selected.ID) {
			p.Reason = reason
			selected, best = &p, priority
		}
	}
	if rows.Err() != nil {
		writeError(w, 500, "Could not finish selecting an exercise")
		return
	}
	if selected != nil {
		selected.TopicProgress, selected.SubtopicProgress = topics[selected.topicID], subtopics[selected.subtopicID]
		for _, progress := range []*studyProgress{&selected.TopicProgress, &selected.SubtopicProgress} {
			if progress.Assessed > 0 {
				progress.Strength /= float64(progress.Assessed)
				progress.Mastery /= float64(progress.Assessed)
			}
		}
	}
	writeJSON(w, 200, selected)
}

func (s *Server) handleStudyAssessment(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("problem_id"))
	var req struct {
		RequestID string `json:"request_id"`
		Outcome   string `json:"outcome"`
		Work      string `json:"work"`
	}
	if err != nil || id < 1 || json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&req) != nil || len(req.RequestID) != 36 {
		writeError(w, 400, "Invalid assessment")
		return
	}
	switch req.Outcome {
	case "solved", "partial", "stuck", "assisted", "unsure":
	default:
		writeError(w, 400, "Choose an assessment outcome")
		return
	}
	result, err := s.DB.ExecContext(r.Context(), `INSERT INTO study_assessments(problem_id,request_id,outcome,work,created_at)
		SELECT id,?,?,?,? FROM problems WHERE id=? ON CONFLICT(request_id) DO NOTHING`, req.RequestID, req.Outcome, strings.TrimSpace(req.Work), db.UtcNowISO(), id)
	if err != nil {
		writeError(w, 500, "Could not save your assessment")
		return
	}
	if n, _ := result.RowsAffected(); n == 0 {
		var priorProblem int
		var priorOutcome, priorWork string
		err = s.readConn().QueryRowContext(r.Context(), "SELECT problem_id,outcome,work FROM study_assessments WHERE request_id=?", req.RequestID).Scan(&priorProblem, &priorOutcome, &priorWork)
		if errors.Is(err, sql.ErrNoRows) || err == nil && priorProblem != id {
			writeError(w, 404, "Exercise not found for this assessment")
			return
		}
		if err != nil {
			writeError(w, 500, "Could not confirm your assessment")
			return
		}
		if priorOutcome != req.Outcome || priorWork != strings.TrimSpace(req.Work) {
			writeError(w, 409, "An assessment was already saved for this submission")
			return
		}
	}
	var reference string
	_ = s.readConn().QueryRowContext(r.Context(), `SELECT coalesce(nullif(solution_markdown,''),final_answer)
		FROM reference_solutions WHERE problem_id=? AND variant_id=0 AND status='READY'`, id).Scan(&reference)
	writeJSON(w, 200, map[string]string{"reference": reference})
}
