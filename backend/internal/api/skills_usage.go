package api

import (
	"database/sql"
	"encoding/json"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"kognity-backend/internal/db"
	"kognity-backend/internal/llm"
	"kognity-backend/internal/models"
)

var builtinSkills = map[string]bool{
	"socratic-tutor.md":      true,
	"agent2-blind-solver.md": true,
	"agent1-grader.md":       true,
	"diagram-transcriber.md": true,
	"variant-mutator.md":     true,
}

var safeSkillRe = regexp.MustCompile(`[^a-zA-Z0-9._-]`)

func safeSkillFilename(name string) (string, bool) {
	clean := safeSkillRe.ReplaceAllString(strings.TrimSpace(name), "")
	clean = filepath.Base(clean)
	if clean == "" || clean == "." || clean == ".." {
		return "", false
	}
	if !strings.HasSuffix(clean, ".md") {
		clean += ".md"
	}
	return clean, true
}

func (s *Server) handleListSkills(w http.ResponseWriter, _ *http.Request) {
	_ = s.Cfg.EnsureDirs()
	entries, _ := os.ReadDir(s.Cfg.ResolvedSkillsDir())
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)
	out := make([]models.SkillOut, 0, len(files))
	for _, fname := range files {
		b, err := os.ReadFile(filepath.Join(s.Cfg.ResolvedSkillsDir(), fname))
		if err != nil {
			continue
		}
		out = append(out, models.SkillOut{
			Name:     strings.TrimSuffix(fname, ".md"),
			Filename: fname,
			Content:  string(b),
			Builtin:  builtinSkills[fname],
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleUpsertSkill(w http.ResponseWriter, r *http.Request) {
	_ = s.Cfg.EnsureDirs()
	fname, ok := safeSkillFilename(r.PathValue("filename"))
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid skill filename")
		return
	}
	var req models.SkillUpsert
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if err := os.WriteFile(filepath.Join(s.Cfg.ResolvedSkillsDir(), fname), []byte(req.Content), 0o644); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, models.SkillOut{
		Name:     strings.TrimSuffix(fname, ".md"),
		Filename: fname,
		Content:  req.Content,
		Builtin:  builtinSkills[fname],
	})
}

func (s *Server) handleDeleteSkill(w http.ResponseWriter, r *http.Request) {
	fname, ok := safeSkillFilename(r.PathValue("filename"))
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid skill filename")
		return
	}
	if builtinSkills[fname] {
		writeError(w, http.StatusBadRequest, "Cannot delete built-in skill; edit it instead.")
		return
	}
	path := filepath.Join(s.Cfg.ResolvedSkillsDir(), fname)
	if err := os.Remove(path); err != nil {
		if os.IsNotExist(err) {
			writeError(w, http.StatusNotFound, "Skill not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": fname})
}

func (s *Server) handleSocraticHistory(w http.ResponseWriter, r *http.Request) {
	cid, err := strconv.Atoi(r.PathValue("course_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid course_id")
		return
	}
	rows, err := s.readConn().Query(`
		SELECT id, course_id, subtopic_id, problem_id, role, content_markdown,
		       citations_json, flagged_kc_slugs_json, cost_usd, created_at
		FROM socratic_messages WHERE course_id = ? ORDER BY id ASC LIMIT 60
	`, cid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, courseID int
		var subID, probID sql.NullInt64
		var role, md, citJSON, fkJSON, createdAt string
		var cost float64
		if rows.Scan(&id, &courseID, &subID, &probID, &role, &md, &citJSON, &fkJSON, &cost, &createdAt) == nil {
			var cit, fk []any
			_ = json.Unmarshal([]byte(citJSON), &cit)
			_ = json.Unmarshal([]byte(fkJSON), &fk)
			var sPtr, pPtr *int64
			if subID.Valid {
				v := subID.Int64
				sPtr = &v
			}
			if probID.Valid {
				v := probID.Int64
				pPtr = &v
			}
			out = append(out, map[string]any{
				"id": id, "course_id": courseID, "subtopic_id": sPtr, "problem_id": pPtr,
				"role": role, "content_markdown": md, "citations": cit, "flagged_kc_slugs": fk,
				"cost_usd": cost, "created_at": createdAt,
			})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleUsageSummary(w http.ResponseWriter, _ *http.Request) {
	monthly, err := llm.MonthlyUsageUSD(s.readConn())
	if err != nil {
		writeError(w, 500, "Could not calculate monthly API expenditure")
		return
	}
	budget := llm.MonthlyBudgetUSD()
	rows, err := s.readConn().Query(`
		SELECT id, task_type, model, tier, thinking_level, input_tokens, cached_input_tokens,
		       output_tokens, thinking_tokens, cost_usd, latency_ms, created_at
		FROM api_usage_ledger ORDER BY id DESC
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	var totalCost, estSavings float64
	var totalIn, totalCached, totalOut, totalThink, totalCalls int
	byModel := make(map[string]map[string]any)
	byTask := make(map[string]map[string]any)
	recent := []map[string]any{}

	for rows.Next() {
		var id, inTok, cachedTok, outTok, thinkTok, latency int
		var taskType, model, tier, tLevel, createdAt string
		var cost float64
		if rows.Scan(&id, &taskType, &model, &tier, &tLevel, &inTok, &cachedTok, &outTok, &thinkTok, &cost, &latency, &createdAt) != nil {
			continue
		}
		totalCalls++
		totalCost += cost
		totalIn += inTok
		totalCached += cachedTok
		totalOut += outTok
		totalThink += thinkTok

		rates, ok := llm.GeminiModelRates(model)
		if !ok {
			rates = [2]float64{0.30, 1.80}
		}
		if tier != "local" {
			estSavings += (float64(cachedTok) / 1_000_000.0) * (rates[0] * 0.95)
			if tier == "flex" || tier == "batch" {
				estSavings += cost
			}
		}

		m, mok := byModel[model]
		if !mok {
			m = map[string]any{"model": model, "calls": 0, "input_tokens": 0, "cached_input_tokens": 0, "output_tokens": 0, "cost_usd": 0.0}
			byModel[model] = m
		}
		m["calls"] = m["calls"].(int) + 1
		m["input_tokens"] = m["input_tokens"].(int) + inTok
		m["cached_input_tokens"] = m["cached_input_tokens"].(int) + cachedTok
		m["output_tokens"] = m["output_tokens"].(int) + outTok
		m["cost_usd"] = math.Round((m["cost_usd"].(float64)+cost)*1e6) / 1e6

		t, tok := byTask[taskType]
		if !tok {
			t = map[string]any{"task_type": taskType, "calls": 0, "cost_usd": 0.0}
			byTask[taskType] = t
		}
		t["calls"] = t["calls"].(int) + 1
		t["cost_usd"] = math.Round((t["cost_usd"].(float64)+cost)*1e6) / 1e6

		if len(recent) < 40 {
			recent = append(recent, map[string]any{
				"id": id, "task_type": taskType, "model": model, "tier": tier, "thinking_level": tLevel,
				"input_tokens": inTok, "cached_input_tokens": cachedTok, "output_tokens": outTok,
				"thinking_tokens": thinkTok, "cost_usd": cost, "latency_ms": latency, "created_at": createdAt,
			})
		}
	}

	hitRate := 0.0
	if totalIn > 0 {
		hitRate = math.Round((float64(totalCached)/float64(totalIn))*10000) / 10000
	}

	modelList := make([]map[string]any, 0, len(byModel))
	for _, v := range byModel {
		modelList = append(modelList, v)
	}
	sort.Slice(modelList, func(i, j int) bool {
		return modelList[i]["cost_usd"].(float64) > modelList[j]["cost_usd"].(float64)
	})
	taskList := make([]map[string]any, 0, len(byTask))
	for _, v := range byTask {
		taskList = append(taskList, v)
	}
	sort.Slice(taskList, func(i, j int) bool {
		return taskList[i]["cost_usd"].(float64) > taskList[j]["cost_usd"].(float64)
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"total_cost_usd":                     math.Round(totalCost*1e6) / 1e6,
		"monthly_budget_usd":                 budget,
		"monthly_estimated_and_reserved_usd": monthly,
		"monthly_remaining_usd":              max(0, budget-monthly),
		"total_calls":                        totalCalls,
		"total_input_tokens":                 totalIn,
		"total_cached_input_tokens":          totalCached,
		"total_output_tokens":                totalOut,
		"total_thinking_tokens":              totalThink,
		"cache_hit_rate":                     hitRate,
		"estimated_savings_usd":              math.Round(estSavings*1e6) / 1e6,
		"by_model":                           modelList,
		"by_task":                            taskList,
		"recent_calls":                       recent,
	})
}

func (s *Server) currentSettingsOut() models.ModelSettingsOut {
	rc := s.Router.GetRuntimeSettings(s.DB)
	return models.ModelSettingsOut{
		OCRProvider:               rc.OCRProvider,
		OllamaBaseURL:             rc.OllamaBaseURL,
		OCRModel:                  rc.OCRModel,
		OpenAICompatBaseURL:       rc.OpenAICompatBaseURL,
		SolutionModel:             rc.SolutionModel,
		SolutionThinkingLevel:     rc.SolutionThinkingLevel,
		EscalateOnSympyFail:       rc.EscalateOnSympyFail,
		SocraticHintModel:         rc.SocraticHintModel,
		SocraticHintThinkingLevel: rc.SocraticHintThinkingLevel,
		GraderStandardModel:       rc.GraderStandardModel,
		GraderHardModel:           rc.GraderHardModel,
		TranscriberModel:          rc.TranscriberModel,
		ScorerModel:               rc.ScorerModel,
		ScorerFallbackModel:       rc.ScorerFallbackModel,
		ScorerTier:                rc.ScorerTier,
		MaxOutputTokens:           rc.MaxOutputTokens,
		GeminiAPIKeySet:           rc.GeminiAPIKey != "",
		CourseDir:                 s.Cfg.ResolvedCourseDir(),
	}
}

func (s *Server) handleGetSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.currentSettingsOut())
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req models.ModelSettingsUpdate
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	updates := map[string]string{}
	setStr := func(k string, v *string) {
		if v != nil {
			updates[k] = *v
		}
	}
	setStr("ocr_provider", req.OCRProvider)
	setStr("ollama_base_url", req.OllamaBaseURL)
	setStr("ocr_model", req.OCRModel)
	setStr("openai_compat_base_url", req.OpenAICompatBaseURL)
	setStr("openai_compat_api_key", req.OpenAICompatAPIKey)
	setStr("solution_model", req.SolutionModel)
	setStr("solution_thinking_level", req.SolutionThinkingLevel)
	setStr("socratic_hint_model", req.SocraticHintModel)
	setStr("socratic_hint_thinking_level", req.SocraticHintThinkingLevel)
	setStr("grader_standard_model", req.GraderStandardModel)
	setStr("grader_hard_model", req.GraderHardModel)
	setStr("transcriber_model", req.TranscriberModel)
	setStr("scorer_model", req.ScorerModel)
	setStr("scorer_fallback_model", req.ScorerFallbackModel)
	setStr("scorer_tier", req.ScorerTier)
	setStr("gemini_api_key", req.GeminiAPIKey)
	if req.EscalateOnSympyFail != nil {
		if *req.EscalateOnSympyFail {
			updates["escalate_on_sympy_fail"] = "true"
		} else {
			updates["escalate_on_sympy_fail"] = "false"
		}
	}
	if req.MaxOutputTokens != nil {
		v := *req.MaxOutputTokens
		if v < 256 {
			v = 256
		}
		if v > 16384 {
			v = 16384
		}
		updates["max_output_tokens"] = strconv.Itoa(v)
	}

	nowISO := db.UtcNowISO()
	for k, v := range updates {
		_, _ = s.DB.Exec(`
			INSERT INTO app_settings (key, value, updated_at) VALUES (?, ?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
		`, k, v, nowISO)
	}
	writeJSON(w, http.StatusOK, s.currentSettingsOut())
}
