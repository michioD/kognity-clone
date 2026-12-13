package api

import (
	"net/http"
	"strconv"
	"strings"

	"kognity-backend/internal/grading"
)

func (s *Server) handleGetRemediation(w http.ResponseWriter, r *http.Request) {
	pid, err := strconv.Atoi(r.PathValue("problem_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid problem_id")
		return
	}
	limit := queryInt(r, "limit", 8, 1, 30)
	var failedKCs []string
	if raw := strings.TrimSpace(r.URL.Query().Get("failed_kc_ids")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if tp := strings.TrimSpace(part); tp != "" {
				failedKCs = append(failedKCs, tp)
			}
		}
	}
	res, err := grading.GetRelatedEasyProblems(s.DB, pid, failedKCs, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleGenerateMicroDrills(w http.ResponseWriter, r *http.Request) {
	pid, err := strconv.Atoi(r.PathValue("problem_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid problem_id")
		return
	}
	kcSlug := strings.TrimSpace(r.URL.Query().Get("kc_slug"))
	created, err := grading.GenerateMicroDrillsStage3(r.Context(), s.DB, pid, kcSlug, s.Router)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if created == nil {
		created = []map[string]any{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"created": created, "count": len(created)})
}
