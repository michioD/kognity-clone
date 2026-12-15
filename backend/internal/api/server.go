package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"

	"kognity-backend/internal/config"
	"kognity-backend/internal/grading"
	"kognity-backend/internal/llm"
	"kognity-backend/internal/typstengine"
	"kognity-backend/internal/workers"
)

type Server struct {
	DB        *sql.DB
	ReadDB    *sql.DB
	Cfg       *config.Settings
	SymPy     *workers.WarmSymPyWorker
	PDFHelper *workers.PDFHelper
	Router    llm.Generator
	Typst     *typstengine.Renderer
	Mux       *http.ServeMux

	imports     sync.Map // Course IDs being indexed
	ocrMu       sync.Mutex
	ocrInFlight map[int]bool
}

func NewServer(db *sql.DB, cfg *config.Settings, sympy *workers.WarmSymPyWorker, pdfHelper *workers.PDFHelper, router llm.Generator) *Server {
	s := &Server{
		DB:          db,
		Cfg:         cfg,
		SymPy:       sympy,
		PDFHelper:   pdfHelper,
		Router:      router,
		Typst:       typstengine.NewRenderer(),
		Mux:         http.NewServeMux(),
		ocrInFlight: make(map[int]bool),
	}
	s.registerRoutes()
	return s
}

func (s *Server) readConn() *sql.DB {
	if s.ReadDB != nil {
		return s.ReadDB
	}
	return s.DB
}

func (s *Server) triggerOCRAsync(problemID int) {
	s.ocrMu.Lock()
	if s.ocrInFlight[problemID] {
		s.ocrMu.Unlock()
		return
	}
	s.ocrInFlight[problemID] = true
	s.ocrMu.Unlock()

	go func() {
		defer func() {
			s.ocrMu.Lock()
			delete(s.ocrInFlight, problemID)
			s.ocrMu.Unlock()
		}()
		_, _, _ = llm.ConvertProblemCropLocalOCR(context.Background(), s.DB, s.Cfg, problemID, false)
	}()
}

func (s *Server) triggerSolveAsync(problemID, variantID int) {
	if s.Router == nil {
		return
	}
	rt := s.Router.GetRuntimeSettings(s.readConn())
	if rt.GeminiAPIKey == "" && rt.OpenAICompatBaseURL == "" {
		return
	}
	go func() {
		_, _, _ = grading.EnsureAgent2Ready(context.Background(), s.DB, s.Cfg, s.SymPy, problemID, variantID, s.Router)
	}()
}

func (s *Server) Handler() http.Handler {
	return corsMiddleware(s.Mux)
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "*")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, map[string]string{"detail": detail})
}

func queryFloat(r *http.Request, key string, def, minV, maxV float64) float64 {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return def
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return def
	}
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func queryInt(r *http.Request, key string, def, minV, maxV int) int {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func queryBool(r *http.Request, key string, def bool) bool {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return def
	}
	return raw == "true" || raw == "1" || raw == "yes"
}

func (s *Server) registerRoutes() {
	s.Mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":     "ok",
			"version":    "2.0.0-go",
			"course_dir": s.Cfg.ResolvedCourseDir(),
			"data_dir":   s.Cfg.ResolvedDataDir(),
		})
	})

	// Static uploads
	_ = s.Cfg.EnsureDirs()
	s.Mux.Handle("/api/uploads/", http.StripPrefix("/api/uploads/", http.FileServer(http.Dir(s.Cfg.ResolvedUploadsDir()))))

	s.Mux.HandleFunc("GET /api/study/next", s.handleStudyNext)
	s.Mux.HandleFunc("GET /api/study/quick", s.handleQuickQuestion)
	s.Mux.HandleFunc("POST /api/study/quick", s.handleQuickAnswer)
	s.Mux.HandleFunc("POST /api/study/{problem_id}/assessment", s.handleStudyAssessment)

	// Courses
	s.Mux.HandleFunc("GET /api/courses", s.handleListCourses)
	s.Mux.HandleFunc("POST /api/courses", s.handleCreateCourse)
	s.Mux.HandleFunc("GET /api/courses/{course_id_or_slug}", s.handleGetCourseAccordion)
	s.Mux.HandleFunc("PATCH /api/courses/{course_id_or_slug}", s.handleUpdateCourse)
	s.Mux.HandleFunc("DELETE /api/courses/{course_id_or_slug}", s.handleDeleteCourse)

	s.Mux.HandleFunc("POST /api/courses/{course_id_or_slug}/topics", s.handleCreateTopic)
	s.Mux.HandleFunc("POST /api/topics/{topic_id}/subtopics", s.handleCreateSubtopic)

	s.Mux.HandleFunc("GET /api/subtopics/{subtopic_id}/daily", s.handleDailyProgress)

	s.Mux.HandleFunc("GET /api/problems/{problem_id}/typst", s.handleProblemTypst)
	s.Mux.HandleFunc("PUT /api/problems/{problem_id}/typst", s.handleProblemTypst)
	s.Mux.HandleFunc("GET /api/subtopics/{subtopic_id}/reference", s.handleReferenceTypst)
	s.Mux.HandleFunc("PUT /api/subtopics/{subtopic_id}/reference", s.handleReferenceTypst)
	s.Mux.HandleFunc("POST /api/typst/render", s.handleRenderTypst)

	s.Mux.HandleFunc("GET /api/courses/{course}/review", s.review)
	s.Mux.HandleFunc("POST /api/courses/{course}/review/{id}", s.review)
	// Problems
	s.Mux.HandleFunc("GET /api/problems/{problem_id}", s.handleGetProblem)
	s.Mux.HandleFunc("POST /api/problems/{problem_id}/prefetch", s.handlePrefetchProblem)
	s.Mux.HandleFunc("POST /api/problems/{problem_id}/variant", s.handleVariantProblem)
	s.Mux.HandleFunc("POST /api/problems/{problem_id}/reveal", s.handleRevealProblem)
	s.Mux.HandleFunc("POST /api/problems/manual", s.handleCreateManualProblem)
	s.Mux.HandleFunc("POST /api/problems/crop", s.handleCreateManualCrop)
	s.Mux.HandleFunc("POST /api/problems/drills/generate", s.handleGenerateDrills)
	s.Mux.HandleFunc("POST /api/problems/ocr/convert-bank", s.handleConvertBankOCR)
	s.Mux.HandleFunc("POST /api/problems/calibrate-batch", s.handleCalibrateBatch)

	// Grading
	s.Mux.HandleFunc("POST /api/grading/submit", s.handleSubmitAnswer)
	s.Mux.HandleFunc("POST /api/grading/submit/stream", s.handleSubmitAnswerStream)
	s.Mux.HandleFunc("POST /api/grading/photo/transcribe", s.handlePhotoTranscribe)
	s.Mux.HandleFunc("POST /api/grading/photo/{attempt_id}/confirm", s.handlePhotoConfirm)
	s.Mux.HandleFunc("GET /api/grading/attempts", s.handleListAttempts)

	// Hints
	s.Mux.HandleFunc("POST /api/hints/{problem_id}/socratic", s.handleStreamSocraticHint)
	s.Mux.HandleFunc("POST /api/hints/{problem_id}/reveal-step", s.handleRevealStep)
	s.Mux.HandleFunc("POST /api/hints/lecture/stream", s.handleStreamLectureChat)

	// Remediation
	s.Mux.HandleFunc("GET /api/remediation/{problem_id}", s.handleGetRemediation)
	s.Mux.HandleFunc("POST /api/remediation/{problem_id}/generate-micro-drills", s.handleGenerateMicroDrills)

	// Materials
	s.Mux.HandleFunc("GET /api/materials/{doc_id}/slice", s.handleGetPDFSlice)
	s.Mux.HandleFunc("GET /api/materials/{doc_id}/page/{page_number}", s.handleGetPDFPagePNG)
	s.Mux.HandleFunc("GET /api/materials/{doc_id}/media", s.handleStreamMedia)

	// Uploads & Jobs
	s.Mux.HandleFunc("POST /api/uploads/course", s.handleUploadCourse)
	s.Mux.HandleFunc("POST /api/uploads/course/init", s.handleInitChunkedUpload)
	s.Mux.HandleFunc("POST /api/uploads/course/chunk", s.handleChunkedUploadPart)
	s.Mux.HandleFunc("POST /api/uploads/course/complete", s.handleCompleteChunkedUpload)
	s.Mux.HandleFunc("GET /api/uploads/jobs/{job_id}", s.handleGetJobStatus)
	s.Mux.HandleFunc("GET /api/uploads/jobs/{job_id}/stream", s.handleStreamJobProgress)

	// Sync & Topics
	s.Mux.HandleFunc("POST /api/sync/resync", s.handleResync)
	s.Mux.HandleFunc("GET /api/sync/ocr-health", s.handleOCRHealth)
	s.Mux.HandleFunc("GET /api/topics", s.handleListTopics)
	s.Mux.HandleFunc("GET /api/topics/{subtopic_id}/kcs", s.handleListSubtopicKCs)

	// Skills & Usage
	s.Mux.HandleFunc("GET /api/skills", s.handleListSkills)
	s.Mux.HandleFunc("PUT /api/skills/{filename}", s.handleUpsertSkill)
	s.Mux.HandleFunc("DELETE /api/skills/{filename}", s.handleDeleteSkill)
	s.Mux.HandleFunc("GET /api/skills/socratic/history/{course_id}", s.handleSocraticHistory)
	s.Mux.HandleFunc("GET /api/usage/summary", s.handleUsageSummary)
	s.Mux.HandleFunc("GET /api/usage/settings", s.handleGetSettings)
	s.Mux.HandleFunc("PUT /api/usage/settings", s.handleUpdateSettings)
}
