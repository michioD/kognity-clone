package models

import (
	"bytes"
	"encoding/json"
)

// BlindSolverInput strictly forbids ANY user submission, photo, transcription, or attempt history.
type BlindSolverInput struct {
	ProblemID            int      `json:"problem_id"`
	VariantID            int      `json:"variant_id"`
	ProblemMarkdown      string   `json:"problem_markdown"`
	FigureImageIfPresent *string  `json:"figure_image_if_present,omitempty"`
	DifficultyTier       string   `json:"difficulty_tier"`
	KCTags               []string `json:"kc_tags"`
	ChapterNotation      string   `json:"chapter_notation"`
	FTS5CoursePassages   []string `json:"fts5_course_passages"`
}

func DecodeStrictBlindInput(raw []byte) (BlindSolverInput, error) {
	var out BlindSolverInput
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return out, err
	}
	return out, nil
}

type CourseCreateRequest struct {
	Code          string `json:"code"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	NotationSheet string `json:"notation_sheet"`
}

type CourseUpdateRequest struct {
	ExamDate *string `json:"exam_date"`
	Code  *string `json:"code"`
	Title *string `json:"title"`
}

type ProblemListItem struct {
	ID                    int     `json:"id"`
	CourseID              int     `json:"course_id"`
	TopicID               *int64  `json:"topic_id"`
	SubtopicID            *int64  `json:"subtopic_id"`
	Title                 string  `json:"title"`
	SourceType            string  `json:"source_type"`
	DifficultyTier        string  `json:"difficulty_tier"`
	EstimatedMinutes      int     `json:"estimated_minutes"`
	ReviewMode            string  `json:"review_mode"`
	Conquered             bool    `json:"conquered"`
	EarnedCredit          float64 `json:"earned_credit"`
	Retrievability        float64 `json:"retrievability"`
	LiveMastery           float64 `json:"live_mastery"`
	DueForVariantReset    bool    `json:"due_for_variant_reset"`
	StatusLabel           string  `json:"status_label"`
	FailedAttemptsCurrent int     `json:"failed_attempts_current"`
	ActiveSeconds         int     `json:"active_seconds"`
	HasFigure             bool    `json:"has_figure"`
	ReferenceStatus       string  `json:"reference_status"`
}

type SubtopicSummary struct {
	ID              int               `json:"id"`
	CourseID        int               `json:"course_id"`
	TopicID         int               `json:"topic_id"`
	Slug            string            `json:"slug"`
	Title           string            `json:"title"`
	Description     string            `json:"description"`
	OrderIndex      int               `json:"order_index"`
	FormulaNotes    string            `json:"formula_notes"`
	MasteryPct      float64           `json:"mastery_pct"`
	StrengthColor   string            `json:"strength_color"`
	HoursSpent      float64           `json:"hours_spent"`
	ActiveSeconds   int               `json:"active_seconds"`
	EasyConquered   int               `json:"easy_conquered"`
	EasyTotal       int               `json:"easy_total"`
	MediumConquered int               `json:"medium_conquered"`
	MediumTotal     int               `json:"medium_total"`
	HardConquered   int               `json:"hard_conquered"`
	HardTotal       int               `json:"hard_total"`
	Problems        []ProblemListItem `json:"problems"`
	TotalWeight     float64           `json:"-"`
}

type TopicAccordionItem struct {
	ID              int               `json:"id"`
	CourseID        int               `json:"course_id"`
	Slug            string            `json:"slug"`
	Title           string            `json:"title"`
	Description     string            `json:"description"`
	OrderIndex      int               `json:"order_index"`
	MasteryPct      float64           `json:"mastery_pct"`
	StrengthColor   string            `json:"strength_color"`
	HoursSpent      float64           `json:"hours_spent"`
	EasyConquered   int               `json:"easy_conquered"`
	EasyTotal       int               `json:"easy_total"`
	MediumConquered int               `json:"medium_conquered"`
	MediumTotal     int               `json:"medium_total"`
	HardConquered   int               `json:"hard_conquered"`
	HardTotal       int               `json:"hard_total"`
	Subtopics       []SubtopicSummary `json:"subtopics"`
}

type CourseSummary struct {
	ExamDate            string  `json:"exam_date"`
	ID                  int     `json:"id"`
	Slug                string  `json:"slug"`
	Code                string  `json:"code"`
	Title               string  `json:"title"`
	Description         string  `json:"description"`
	SourceFolder        string  `json:"source_folder"`
	MasteryPct          float64 `json:"mastery_pct"`
	QuickPracticePoints float64 `json:"quick_practice_points"`
	StrengthColor       string  `json:"strength_color"`
	HoursSpent          float64 `json:"hours_spent"`
	FileCount           int     `json:"file_count"`
	ProblemCount        int     `json:"problem_count"`
	EasyConquered       int     `json:"easy_conquered"`
	EasyTotal           int     `json:"easy_total"`
	MediumConquered     int     `json:"medium_conquered"`
	MediumTotal         int     `json:"medium_total"`
	HardConquered       int     `json:"hard_conquered"`
	HardTotal           int     `json:"hard_total"`
}

type CourseDocumentOut struct {
	SHA256       string           `json:"sha256"`
	ID           int              `json:"id"`
	CourseID     int              `json:"course_id"`
	RelativePath string           `json:"relative_path"`
	FileType     string           `json:"file_type"`
	PageCount    int              `json:"page_count"`
	SizeBytes    int64            `json:"size_bytes"`
	TOC          []map[string]any `json:"toc"`
	IngestedAt   string           `json:"ingested_at"`
}

type CourseAccordionDetail struct {
	CourseSummary
	NotationSheet string               `json:"notation_sheet"`
	Topics        []TopicAccordionItem `json:"topics"`
	Documents     []CourseDocumentOut  `json:"documents"`
}

type KeyWordKC struct {
	KCID         int     `json:"kc_id"`
	Slug         string  `json:"slug"`
	Name         string  `json:"name"`
	Description  string  `json:"description"`
	Notation     string  `json:"notation"`
	Role         string  `json:"role"`
	MasteryScore float64 `json:"mastery_score"`
}

type AssignedReadingOut struct {
	ID          int      `json:"id"`
	DocID       int      `json:"doc_id"`
	Label       string   `json:"label"`
	ReadingType string   `json:"reading_type"`
	StartPage   *int64   `json:"start_page"`
	EndPage     *int64   `json:"end_page"`
	StartSec    *float64 `json:"start_sec"`
	EndSec      *float64 `json:"end_sec"`
	SourceFile  string   `json:"source_file"`
	URL         string   `json:"url"`
}

type ProblemDetailOut struct {
	ID                       int                  `json:"id"`
	CourseID                 int                  `json:"course_id"`
	CourseCode               string               `json:"course_code"`
	CourseTitle              string               `json:"course_title"`
	TopicID                  *int64               `json:"topic_id"`
	TopicTitle               *string              `json:"topic_title"`
	SubtopicID               *int64               `json:"subtopic_id"`
	SubtopicTitle            *string              `json:"subtopic_title"`
	SourceType               string               `json:"source_type"`
	Title                    string               `json:"title"`
	CropImageURL             *string              `json:"crop_image_url"`
	HasFigure                bool                 `json:"has_figure"`
	ProblemMarkdown          string               `json:"problem_markdown"`
	OCRStatus                string               `json:"ocr_status"`
	ChapterNotation          string               `json:"chapter_notation"`
	DifficultyTier           string               `json:"difficulty_tier"`
	EstimatedMinutes         int                  `json:"estimated_minutes"`
	ReviewMode               string               `json:"review_mode"`
	DifficultyElo            float64              `json:"difficulty_elo"`
	ExamPoints               *float64             `json:"exam_points"`
	HasDeterministicGrader   bool                 `json:"has_deterministic_grader"`
	EarnedCredit             float64              `json:"earned_credit"`
	Retrievability           float64              `json:"retrievability"`
	LiveMastery              float64              `json:"live_mastery"`
	Conquered                bool                 `json:"conquered"`
	FailedAttemptsCurrent    int                  `json:"failed_attempts_current"`
	HintsUsedCurrent         int                  `json:"hints_used_current"`
	StepsRevealedCurrent     int                  `json:"steps_revealed_current"`
	SolutionRevealed         bool                 `json:"solution_revealed"`
	HintGateUnlocked         bool                 `json:"hint_gate_unlocked"`
	HintTiersUnlocked        int                  `json:"hint_tiers_unlocked"`
	ActiveVariantIndex       int                  `json:"active_variant_index"`
	VariantBanner            *string              `json:"variant_banner"`
	ActiveSeconds            int                  `json:"active_seconds"`
	ReferenceStatus          string               `json:"reference_status"`
	ReferenceSympyVerified   bool                 `json:"reference_sympy_verified"`
	KeyWords                 []KeyWordKC          `json:"key_words"`
	AssignedReadings         []AssignedReadingOut `json:"assigned_readings"`
	PrevProblemID            *int64               `json:"prev_problem_id"`
	NextProblemID            *int64               `json:"next_problem_id"`
	SubtopicProblems         []ProblemListItem    `json:"subtopic_problems"`
	RevealedSteps            []map[string]any     `json:"revealed_steps"`
}

type ManualProblemCreate struct {
	CourseID         int      `json:"course_id"`
	SubtopicID       *int64   `json:"subtopic_id"`
	Title            string   `json:"title"`
	ProblemMarkdown  string   `json:"problem_markdown"`
	ChapterNotation  string   `json:"chapter_notation"`
	DifficultyTier   *string  `json:"difficulty_tier"`
	EstimatedMinutes *int     `json:"estimated_minutes"`
	KCSlugs          []string `json:"kc_slugs"`
	CanonicalAnswer  *string  `json:"canonical_answer"`
}

type ManualCropCreate struct {
	DocID      int     `json:"doc_id"`
	PageNumber int     `json:"page_number"`
	X0         float64 `json:"x0"`
	Y0         float64 `json:"y0"`
	X1         float64 `json:"x1"`
	Y1         float64 `json:"y1"`
	SubtopicID *int64  `json:"subtopic_id"`
	Title      *string `json:"title"`
	RunOCRNow  *bool   `json:"run_ocr_now"`
}

type DrillGenerateRequest struct {
	CourseSlug     string  `json:"course_slug"`
	SubtopicSlug   *string `json:"subtopic_slug"`
	DifficultyTier string  `json:"difficulty_tier"`
	Count          int     `json:"count"`
	Seed           *int64  `json:"seed"`
}

type ReferenceSolutionOut struct {
	ID                    int              `json:"id"`
	ProblemID             int              `json:"problem_id"`
	VariantID             int              `json:"variant_id"`
	Status                string           `json:"status"`
	ModelUsed             string           `json:"model_used"`
	ThinkingLevel         string           `json:"thinking_level"`
	Escalated             bool             `json:"escalated"`
	EscalationReason      *string          `json:"escalation_reason"`
	SolutionMarkdown      string           `json:"solution_markdown"`
	Steps                 []map[string]any `json:"steps"`
	FinalAnswer           string           `json:"final_answer"`
	AcceptableEquivalents []string         `json:"acceptable_equivalents"`
	Rubric                []map[string]any `json:"rubric"`
	SympyCode             string           `json:"sympy_code"`
	SympyVerified         bool             `json:"sympy_verified"`
	SympyStdout           string           `json:"sympy_stdout"`
	SympyError            string           `json:"sympy_error"`
	TotalCostUSD          float64          `json:"total_cost_usd"`
	LatencyMs             int              `json:"latency_ms"`
	CompletedAt           *string          `json:"completed_at"`
}

type SubmitAnswerRequest struct {
	ProblemID      int    `json:"problem_id"`
	UserAnswerText string `json:"user_answer_text"`
	ActiveSeconds  int    `json:"active_seconds"`
}

type ConfirmTranscriptionRequest struct {
	TranscriptionMarkdown string `json:"transcription_markdown"`
	ActiveSeconds         int    `json:"active_seconds"`
}

type AttemptOut struct {
	ID                     int                   `json:"id"`
	ProblemID              int                   `json:"problem_id"`
	VariantID              int                   `json:"variant_id"`
	CourseID               int                   `json:"course_id"`
	SubtopicID             *int64                `json:"subtopic_id"`
	AttemptNumber          int                   `json:"attempt_number"`
	ReviewMode             string                `json:"review_mode"`
	SubmissionMode         string                `json:"submission_mode"`
	UserAnswerText         string                `json:"user_answer_text"`
	UploadedImageURL       *string               `json:"uploaded_image_url"`
	TranscriptionMarkdown  *string               `json:"transcription_markdown"`
	TranscriptionConfirmed bool                  `json:"transcription_confirmed"`
	ActiveSeconds          int                   `json:"active_seconds"`
	Status                 string                `json:"status"`
	Verdict                *string               `json:"verdict"`
	Score                  float64               `json:"score"`
	IsCorrect              bool                  `json:"is_correct"`
	RubricBreakdown        []map[string]any      `json:"rubric_breakdown"`
	ErrorLocation          *string               `json:"error_location"`
	FeedbackMarkdown       string                `json:"feedback_markdown"`
	SocraticHint           *string               `json:"socratic_hint"`
	FailedKCIDs            []string              `json:"failed_kc_ids"`
	GraderModel            string                `json:"grader_model"`
	Agent2CompletedAt      *string               `json:"agent2_completed_at"`
	Agent1StartedAt        *string               `json:"agent1_started_at"`
	Agent1CompletedAt      *string               `json:"agent1_completed_at"`
	PipelineTrace          []map[string]any      `json:"pipeline_trace"`
	TotalCostUSD           float64               `json:"total_cost_usd"`
	LatencyMs              int                   `json:"latency_ms"`
	CreatedAt              string                `json:"created_at"`
	HintGateUnlocked       bool                  `json:"hint_gate_unlocked"`
	HintTiersUnlocked      int                   `json:"hint_tiers_unlocked"`
	ReferenceSolution      *ReferenceSolutionOut `json:"reference_solution"`
}

type HintRequest struct {
	UserQuestion string `json:"user_question"`
}

type SocraticChatRequest struct {
	CourseID   int    `json:"course_id"`
	SubtopicID *int64 `json:"subtopic_id"`
	ProblemID  *int64 `json:"problem_id"`
	Message    string `json:"message"`
	ActivePage *int   `json:"active_page"`
}

type SkillOut struct {
	Name     string `json:"name"`
	Filename string `json:"filename"`
	Content  string `json:"content"`
	Builtin  bool   `json:"builtin"`
}

type SkillUpsert struct {
	Content string `json:"content"`
}

type ModelSettingsOut struct {
	OCRProvider               string `json:"ocr_provider"`
	OllamaBaseURL             string `json:"ollama_base_url"`
	OCRModel                  string `json:"ocr_model"`
	OpenAICompatBaseURL       string `json:"openai_compat_base_url"`
	SolutionModel             string `json:"solution_model"`
	SolutionThinkingLevel     string `json:"solution_thinking_level"`
	EscalateOnSympyFail       bool   `json:"escalate_on_sympy_fail"`
	SocraticHintModel         string `json:"socratic_hint_model"`
	SocraticHintThinkingLevel string `json:"socratic_hint_thinking_level"`
	GraderStandardModel       string `json:"grader_standard_model"`
	GraderHardModel           string `json:"grader_hard_model"`
	TranscriberModel          string `json:"transcriber_model"`
	ScorerModel               string `json:"scorer_model"`
	ScorerFallbackModel       string `json:"scorer_fallback_model"`
	ScorerTier                string `json:"scorer_tier"`
	MaxOutputTokens           int    `json:"max_output_tokens"`
	GeminiAPIKeySet           bool   `json:"gemini_api_key_set"`
	CourseDir                 string `json:"course_dir"`
}

type ModelSettingsUpdate struct {
	OCRProvider               *string `json:"ocr_provider"`
	OllamaBaseURL             *string `json:"ollama_base_url"`
	OCRModel                  *string `json:"ocr_model"`
	OpenAICompatBaseURL       *string `json:"openai_compat_base_url"`
	OpenAICompatAPIKey        *string `json:"openai_compat_api_key"`
	SolutionModel             *string `json:"solution_model"`
	SolutionThinkingLevel     *string `json:"solution_thinking_level"`
	EscalateOnSympyFail       *bool   `json:"escalate_on_sympy_fail"`
	SocraticHintModel         *string `json:"socratic_hint_model"`
	SocraticHintThinkingLevel *string `json:"socratic_hint_thinking_level"`
	GraderStandardModel       *string `json:"grader_standard_model"`
	GraderHardModel           *string `json:"grader_hard_model"`
	TranscriberModel          *string `json:"transcriber_model"`
	ScorerModel               *string `json:"scorer_model"`
	ScorerFallbackModel       *string `json:"scorer_fallback_model"`
	ScorerTier                *string `json:"scorer_tier"`
	MaxOutputTokens           *int    `json:"max_output_tokens"`
	GeminiAPIKey              *string `json:"gemini_api_key"`
}
