package llm

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"kognity-backend/internal/config"
	"kognity-backend/internal/db"
)

const HardMaxOutputTokens = 16384

var ModelPricingPerM = map[string][2]float64{
	"gemini-3.8-flash":       {0.15, 0.60},
	"gemini-3-flash-preview": {0.15, 0.60},
	"gemini-3.1-flash-lite":  {0.075, 0.30},
	"gemini-4-hydrogen":      {0.30, 1.80},
	"gemini-4-neon":          {1.25, 10.00},
	"gemini-2.5-flash":       {0.15, 0.60},
	"gemini-2.5-pro":         {1.25, 10.00},
	"glm-ocr":                {0.0, 0.0},
}

var defaultGeminiFallbacks = []string{
	"gemini-3-flash-preview",
	"gemini-3.1-flash-lite",
}

type RuntimeSettings struct {
	GeminiAPIKey              string
	OCRProvider               string
	OllamaBaseURL             string
	OCRModel                  string
	OpenAICompatBaseURL       string
	OpenAICompatAPIKey        string
	SolutionModel             string
	SolutionThinkingLevel     string
	EscalateOnSympyFail       bool
	SocraticHintModel         string
	SocraticHintThinkingLevel string
	GraderStandardModel       string
	GraderHardModel           string
	TranscriberModel          string
	ScorerModel               string
	ScorerFallbackModel       string
	ScorerTier                string
	MaxOutputTokens           int
}

type GenerateRequest struct {
	TaskType         string
	Slot             string
	ThinkingLevel    string
	StaticPrefix     string
	PrefixHash       string
	VariablePrompt   string
	ImagePaths       []string
	ResponseMimeType string
	MaxOutputTokens  int
	Tier             string
	CourseID         *int
	ProblemID        *int
	AttemptID        *int
}

type CallResult struct {
	Text              string
	ParsedJSON        map[string]any
	Model             string
	Tier              string
	ThinkingLevel     string
	InputTokens       int
	CachedInputTokens int
	OutputTokens      int
	ThinkingTokens    int
	CostUSD           float64
	PrefixHash        string
	LatencyMs         int
}

type StreamEvent struct {
	Event         string  `json:"event"`
	Text          string  `json:"text,omitempty"`
	FullText      string  `json:"full_text,omitempty"`
	Model         string  `json:"model,omitempty"`
	ThinkingLevel string  `json:"thinking_level,omitempty"`
	CostUSD       float64 `json:"cost_usd,omitempty"`
	LatencyMs     int     `json:"latency_ms,omitempty"`
	Error         string  `json:"error,omitempty"`
}

type Generator interface {
	GetRuntimeSettings(conn *sql.DB) RuntimeSettings
	Generate(ctx context.Context, conn *sql.DB, req GenerateRequest) (CallResult, error)
	StreamGenerate(ctx context.Context, conn *sql.DB, req GenerateRequest, onEvent func(StreamEvent) error) error
}

func EstimateCostUSD(model string, inputTok, cachedTok, outTok, thinkTok int, tier string) float64 {
	if tier == "local" {
		return 0.0
	}
	rates, ok := ModelPricingPerM[model]
	if !ok {
		rates = [2]float64{0.30, 1.80}
	}
	uncached := inputTok - cachedTok
	if uncached < 0 {
		uncached = 0
	}
	inCost := (float64(uncached)/1_000_000.0)*rates[0] + (float64(cachedTok)/1_000_000.0)*(rates[0]*0.05)
	outCost := (float64(outTok+thinkTok) / 1_000_000.0) * rates[1]
	total := inCost + outCost
	if tier == "flex" || tier == "batch" {
		total *= 0.5
	}
	return math.Round(total*1e8) / 1e8
}

// BuildCachedPrefix enforces a strictly deterministic byte-identical prefix FIRST for Gemini 4 implicit context caching.
func BuildCachedPrefix(skillMarkdown, courseNotation string, retrievedPassages []string) (string, string) {
	normSkill := strings.TrimSpace(skillMarkdown)
	normNot := strings.TrimSpace(courseNotation)
	var validPassages []string
	for _, p := range retrievedPassages {
		if tp := strings.TrimSpace(p); tp != "" {
			validPassages = append(validPassages, tp)
		}
	}
	passagesBlock := "(No retrieved passages)"
	if len(validPassages) > 0 {
		passagesBlock = strings.Join(validPassages, "\n\n---\n\n")
	}
	prefix := "=== SYSTEM SKILL INSTRUCTIONS ===\n" +
		normSkill + "\n\n" +
		"=== COURSE NOTATION & FORMULA SHEET ===\n" +
		normNot + "\n\n" +
		"=== RETRIEVED COURSE PASSAGES ===\n" +
		passagesBlock + "\n" +
		"=== END STATIC CONTEXT ==="

	sum := sha256.Sum256([]byte(prefix))
	return prefix, hex.EncodeToString(sum[:])
}

var fencedJSONRe = regexp.MustCompile("(?i)```(?:json)?\\s*([\\s\\S]*?)```")

func ParseJSONResponse(rawText string) map[string]any {
	text := strings.TrimSpace(rawText)
	if text == "" {
		return map[string]any{}
	}
	if m := fencedJSONRe.FindStringSubmatch(text); len(m) > 1 {
		text = strings.TrimSpace(m[1])
	}
	var out map[string]any
	if json.Unmarshal([]byte(text), &out) == nil && out != nil {
		return out
	}
	start := strings.IndexByte(text, '{')
	end := strings.LastIndexByte(text, '}')
	if start >= 0 && end > start {
		if json.Unmarshal([]byte(text[start:end+1]), &out) == nil && out != nil {
			return out
		}
	}
	return map[string]any{"raw_text": rawText}
}

type Router struct {
	cfg           *config.Settings
	httpClient    *http.Client
	sseClient     *http.Client
	cooldownMu    sync.Mutex
	cooldownUntil map[string]time.Time
}

func NewRouter(cfg *config.Settings) *Router {
	baseDialer := (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport := &http.Transport{
		DialContext:           baseDialer,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		MaxIdleConns:          32,
		IdleConnTimeout:       90 * time.Second,
	}
	sseTransport := &http.Transport{
		DialContext:           baseDialer,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		MaxIdleConns:          32,
		IdleConnTimeout:       90 * time.Second,
	}
	return &Router{
		cfg:           cfg,
		httpClient:    &http.Client{Transport: transport},
		sseClient:     &http.Client{Transport: sseTransport},
		cooldownUntil: make(map[string]time.Time),
	}
}

func (r *Router) isCoolingDown(model string) bool {
	r.cooldownMu.Lock()
	defer r.cooldownMu.Unlock()
	until, ok := r.cooldownUntil[model]
	if !ok {
		return false
	}
	if time.Now().After(until) {
		delete(r.cooldownUntil, model)
		return false
	}
	return true
}

func (r *Router) markCooldown(model string, d time.Duration) {
	r.cooldownMu.Lock()
	r.cooldownUntil[model] = time.Now().Add(d)
	r.cooldownMu.Unlock()
}

type geminiHTTPError struct {
	StatusCode int
	Body       string
}

func (e *geminiHTTPError) Error() string {
	b := e.Body
	if len(b) > 300 {
		b = b[:300]
	}
	return fmt.Sprintf("gemini HTTP %d: %s", e.StatusCode, b)
}

func (r *Router) candidateModels(primary, fallback string) []string {
	var all []string
	seen := map[string]bool{}
	add := func(m string) {
		m = strings.TrimSpace(m)
		if m != "" && !seen[m] {
			seen[m] = true
			all = append(all, m)
		}
	}
	add(primary)
	add(fallback)
	for _, m := range defaultGeminiFallbacks {
		add(m)
	}
	var ready, cooling []string
	for _, m := range all {
		if r.isCoolingDown(m) {
			cooling = append(cooling, m)
		} else {
			ready = append(ready, m)
		}
	}
	if len(ready) == 0 {
		return all
	}
	return append(ready, cooling...)
}

func attemptTimeoutFor(taskType, thinkingLevel string) time.Duration {
	if taskType == "bank" {
		return 75 * time.Second
	}
	if strings.EqualFold(thinkingLevel, "high") {
		return 120 * time.Second
	}
	return 60 * time.Second
}

func cooldownForErr(err error) time.Duration {
	var he *geminiHTTPError
	if errors.As(err, &he) {
		switch he.StatusCode {
		case http.StatusTooManyRequests, http.StatusNotFound:
			return 15 * time.Minute
		case http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusGatewayTimeout:
			return 60 * time.Second
		default:
			return 0
		}
	}
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
		return 15 * time.Minute
	}
	return 2 * time.Minute
}

func (r *Router) GetRuntimeSettings(conn *sql.DB) RuntimeSettings {
	overrides := make(map[string]string)
	rows, err := conn.Query("SELECT key, value FROM app_settings")
	if err == nil {
		for rows.Next() {
			var k, v string
			if rows.Scan(&k, &v) == nil && v != "" {
				overrides[k] = v
			}
		}
		_ = rows.Close()
	}

	strOr := func(k, def string) string {
		if v, ok := overrides[k]; ok && v != "" {
			return v
		}
		return def
	}
	maxOut := r.cfg.MaxOutputTokens
	if v, ok := overrides["max_output_tokens"]; ok {
		var parsed int
		if _, err := fmt.Sscanf(v, "%d", &parsed); err == nil {
			maxOut = parsed
		}
	}
	if maxOut < 256 {
		maxOut = 256
	}
	if maxOut > HardMaxOutputTokens {
		maxOut = HardMaxOutputTokens
	}
	esc := r.cfg.EscalateOnSympyFail
	if v, ok := overrides["escalate_on_sympy_fail"]; ok {
		lv := strings.ToLower(v)
		esc = lv == "true" || lv == "1" || lv == "yes"
	}

	return RuntimeSettings{
		GeminiAPIKey:              strOr("gemini_api_key", r.cfg.GeminiAPIKey),
		OCRProvider:               strOr("ocr_provider", r.cfg.OCRProvider),
		OllamaBaseURL:             strOr("ollama_base_url", r.cfg.OllamaBaseURL),
		OCRModel:                  strOr("ocr_model", r.cfg.OCRModel),
		OpenAICompatBaseURL:       strOr("openai_compat_base_url", r.cfg.OpenAICompatBaseURL),
		OpenAICompatAPIKey:        strOr("openai_compat_api_key", r.cfg.OpenAICompatAPIKey),
		SolutionModel:             strOr("solution_model", r.cfg.SolutionModel),
		SolutionThinkingLevel:     strOr("solution_thinking_level", r.cfg.SolutionThinkingLevel),
		EscalateOnSympyFail:       esc,
		SocraticHintModel:         strOr("socratic_hint_model", r.cfg.SocraticHintModel),
		SocraticHintThinkingLevel: strOr("socratic_hint_thinking_level", r.cfg.SocraticHintThinkingLevel),
		GraderStandardModel:       strOr("grader_standard_model", r.cfg.GraderStandardModel),
		GraderHardModel:           strOr("grader_hard_model", r.cfg.GraderHardModel),
		TranscriberModel:          strOr("transcriber_model", r.cfg.TranscriberModel),
		ScorerModel:               strOr("scorer_model", r.cfg.ScorerModel),
		ScorerFallbackModel:       strOr("scorer_fallback_model", r.cfg.ScorerFallbackModel),
		ScorerTier:                strOr("scorer_tier", r.cfg.ScorerTier),
		MaxOutputTokens:           maxOut,
	}
}

func resolveSlot(cfg RuntimeSettings, slot, thinkingOverride, tierOverride string) (primary, fallback, effThinking, effTier string) {
	pick := func(a, b string) string {
		if a != "" {
			return a
		}
		return b
	}
	switch slot {
	case "solution":
		return cfg.SolutionModel, "", pick(thinkingOverride, pick(cfg.SolutionThinkingLevel, "medium")), pick(tierOverride, "standard")
	case "socratic_hint":
		return cfg.SocraticHintModel, "", pick(thinkingOverride, pick(cfg.SocraticHintThinkingLevel, "high")), pick(tierOverride, "standard")
	case "grader_hard":
		return cfg.GraderHardModel, "", pick(thinkingOverride, "medium"), pick(tierOverride, "standard")
	case "grader_standard":
		return cfg.GraderStandardModel, "", pick(thinkingOverride, "medium"), pick(tierOverride, "standard")
	case "transcriber":
		return cfg.TranscriberModel, "", pick(thinkingOverride, "low"), pick(tierOverride, "standard")
	default:
		return cfg.ScorerModel, cfg.ScorerFallbackModel, pick(thinkingOverride, "medium"), pick(tierOverride, pick(cfg.ScorerTier, "flex"))
	}
}

func (r *Router) logUsage(
	conn *sql.DB,
	taskType, model, tier, thinkingLevel string,
	inTok, cachedTok, outTok, thinkTok int,
	costUSD float64,
	prefixHash string,
	courseID, problemID, attemptID *int,
	latencyMs int,
) {
	if _, err := conn.Exec(`
		INSERT INTO api_usage_ledger (
			task_type, model, tier, thinking_level, input_tokens, cached_input_tokens,
			output_tokens, thinking_tokens, cost_usd, prefix_hash,
			course_id, problem_id, attempt_id, latency_ms, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, taskType, model, tier, thinkingLevel, inTok, cachedTok, outTok, thinkTok, costUSD, prefixHash,
		courseID, problemID, attemptID, latencyMs, db.UtcNowISO()); err != nil {
		log.Printf("[llm] usage log error: %v", err)
	}
}

func mimeFromExt(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	default:
		return "image/png"
	}
}

func buildGeminiParts(prompt string, imagePaths []string) []map[string]any {
	parts := []map[string]any{{"text": prompt}}
	for _, p := range imagePaths {
		if p == "" {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		parts = append(parts, map[string]any{
			"inlineData": map[string]any{
				"mimeType": mimeFromExt(p),
				"data":     base64.StdEncoding.EncodeToString(b),
			},
		})
	}
	return parts
}

func buildGeminiPayload(prompt string, imagePaths []string, thinkingLevel string, maxOut int, responseMime string, includeThinking bool) map[string]any {
	genCfg := map[string]any{
		"maxOutputTokens": min(maxOut, HardMaxOutputTokens),
	}
	if responseMime != "" {
		genCfg["responseMimeType"] = responseMime
	}
	if includeThinking && thinkingLevel != "" && thinkingLevel != "none" {
		genCfg["thinkingConfig"] = map[string]any{
			"thinkingLevel": strings.ToUpper(thinkingLevel),
		}
	}
	return map[string]any{
		"contents": []map[string]any{
			{
				"role":  "user",
				"parts": buildGeminiParts(prompt, imagePaths),
			},
		},
		"generationConfig": genCfg,
	}
}

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
	UsageMetadata struct {
		PromptTokenCount        int `json:"promptTokenCount"`
		CachedContentTokenCount int `json:"cachedContentTokenCount"`
		CandidatesTokenCount    int `json:"candidatesTokenCount"`
		ThoughtsTokenCount      int `json:"thoughtsTokenCount"`
	} `json:"usageMetadata"`
}

func extractGeminiText(g geminiResponse) string {
	if len(g.Candidates) == 0 {
		return ""
	}
	var sb strings.Builder
	for _, p := range g.Candidates[0].Content.Parts {
		sb.WriteString(p.Text)
	}
	return sb.String()
}

func (r *Router) openGeminiSSE(ctx context.Context, apiKey, model, prompt string, imagePaths []string, thinkingLevel string, maxOut int, responseMime string) (*http.Response, error) {
	url := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:streamGenerateContent?alt=sse", model)
	doReq := func(includeThinking bool) (*http.Response, error) {
		body, _ := json.Marshal(buildGeminiPayload(prompt, imagePaths, thinkingLevel, maxOut, responseMime, includeThinking))
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-goog-api-key", apiKey)
		return r.sseClient.Do(req)
	}
	resp, err := doReq(true)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusBadRequest && thinkingLevel != "" && thinkingLevel != "none" {
		_ = resp.Body.Close()
		resp2, err2 := doReq(false)
		if err2 != nil {
			return nil, err2
		}
		resp = resp2
	}
	if resp.StatusCode >= 400 {
		rb, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return nil, &geminiHTTPError{StatusCode: resp.StatusCode, Body: string(rb)}
	}
	return resp, nil
}

func readGeminiSSE(body io.Reader, onDelta func(string) error) (string, int, int, int, int, error) {
	var fullText strings.Builder
	var inTok, cachedTok, outTok, thinkTok int
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		chunkRaw := strings.TrimSpace(strings.TrimPrefix(line, "data: "))
		if chunkRaw == "" || chunkRaw == "[DONE]" {
			continue
		}
		var chunk geminiResponse
		if json.Unmarshal([]byte(chunkRaw), &chunk) != nil {
			continue
		}
		if delta := extractGeminiText(chunk); delta != "" {
			fullText.WriteString(delta)
			if onDelta != nil {
				if err := onDelta(delta); err != nil {
					return fullText.String(), inTok, cachedTok, outTok, thinkTok, err
				}
			}
		}
		u := chunk.UsageMetadata
		if u.PromptTokenCount > 0 {
			inTok = u.PromptTokenCount
		}
		if u.CachedContentTokenCount > 0 {
			cachedTok = u.CachedContentTokenCount
		}
		if u.CandidatesTokenCount > 0 {
			outTok = u.CandidatesTokenCount
		}
		if u.ThoughtsTokenCount > 0 {
			thinkTok = u.ThoughtsTokenCount
		}
	}
	if err := scanner.Err(); err != nil {
		return fullText.String(), inTok, cachedTok, outTok, thinkTok, err
	}
	return fullText.String(), inTok, cachedTok, outTok, thinkTok, nil
}

func (r *Router) callGemini(ctx context.Context, apiKey, model, prompt string, imagePaths []string, thinkingLevel string, maxOut int, responseMime string) (string, int, int, int, int, error) {
	resp, err := r.openGeminiSSE(ctx, apiKey, model, prompt, imagePaths, thinkingLevel, maxOut, responseMime)
	if err != nil {
		return "", 0, 0, 0, 0, err
	}
	defer resp.Body.Close()
	return readGeminiSSE(resp.Body, nil)
}

func (r *Router) callOpenAICompat(ctx context.Context, baseURL, apiKey, model, prompt string, imagePaths []string, maxOut int) (string, int, int, error) {
	parts := []map[string]any{{"type": "text", "text": prompt}}
	for _, p := range imagePaths {
		if b, err := os.ReadFile(p); err == nil {
			parts = append(parts, map[string]any{
				"type":      "image_url",
				"image_url": map[string]any{"url": fmt.Sprintf("data:%s;base64,%s", mimeFromExt(p), base64.StdEncoding.EncodeToString(b))},
			})
		}
	}
	payload, _ := json.Marshal(map[string]any{
		"model":      model,
		"messages":   []map[string]any{{"role": "user", "content": parts}},
		"max_tokens": min(maxOut, HardMaxOutputTokens),
	})
	endpoint := strings.TrimRight(baseURL, "/") + "/v1/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", 0, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := r.httpClient.Do(req)
	if err != nil {
		return "", 0, 0, err
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return "", 0, 0, fmt.Errorf("openai compat HTTP %d: %s", resp.StatusCode, string(rb))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(rb, &out); err != nil {
		return "", 0, 0, err
	}
	txt := ""
	if len(out.Choices) > 0 {
		txt = out.Choices[0].Message.Content
	}
	return txt, out.Usage.PromptTokens, out.Usage.CompletionTokens, nil
}

func (r *Router) Generate(ctx context.Context, conn *sql.DB, req GenerateRequest) (CallResult, error) {
	cfg := r.GetRuntimeSettings(conn)
	maxOut := req.MaxOutputTokens
	if maxOut <= 0 {
		maxOut = 8192
	}
	maxOut = min(maxOut, min(cfg.MaxOutputTokens, HardMaxOutputTokens))
	primaryModel, fallbackModel, effThinking, effTier := resolveSlot(cfg, req.Slot, req.ThinkingLevel, req.Tier)
	fullPrompt := req.StaticPrefix + "\n\n=== CURRENT TASK ===\n" + req.VariablePrompt

	t0 := time.Now()
	usedModel := primaryModel
	var textOut string
	var inTok, cachedTok, outTok, thinkTok int

	if cfg.GeminiAPIKey != "" {
		candidates := r.candidateModels(primaryModel, fallbackModel)
		perAttempt := attemptTimeoutFor(req.TaskType, effThinking)
		var lastErr error
		for _, candidate := range candidates {
			if ctx.Err() != nil {
				lastErr = ctx.Err()
				break
			}
			attemptCtx, cancel := context.WithTimeout(ctx, perAttempt)
			textOut, inTok, cachedTok, outTok, thinkTok, lastErr = r.callGemini(
				attemptCtx, cfg.GeminiAPIKey, candidate, fullPrompt, req.ImagePaths, effThinking, maxOut, req.ResponseMimeType,
			)
			cancel()
			if lastErr == nil {
				usedModel = candidate
				break
			}
			if cd := cooldownForErr(lastErr); cd > 0 {
				log.Printf("[llm] model %s failed (%v); cooling down %v and failing over", candidate, lastErr, cd)
				r.markCooldown(candidate, cd)
			} else {
				log.Printf("[llm] model %s failed (%v)", candidate, lastErr)
			}
			// Don't fail over on invalid API key (401/403)
			var he *geminiHTTPError
			if errors.As(lastErr, &he) && (he.StatusCode == http.StatusUnauthorized || he.StatusCode == http.StatusForbidden) {
				break
			}
		}
		if lastErr != nil {
			return CallResult{}, fmt.Errorf("Gemini call failed (%s): %w", primaryModel, lastErr)
		}
	} else if cfg.OpenAICompatBaseURL != "" {
		effTier = "local"
		var err error
		textOut, inTok, outTok, err = r.callOpenAICompat(
			ctx, cfg.OpenAICompatBaseURL, cfg.OpenAICompatAPIKey, primaryModel, fullPrompt, req.ImagePaths, maxOut,
		)
		if err != nil {
			return CallResult{}, err
		}
	} else {
		return CallResult{}, fmt.Errorf("No GEMINI_API_KEY (or OPENAI_COMPAT_BASE_URL) configured. Add your key in .env or Settings.")
	}

	latencyMs := int(time.Since(t0).Milliseconds())
	costUSD := EstimateCostUSD(usedModel, inTok, cachedTok, outTok, thinkTok, effTier)
	r.logUsage(conn, req.TaskType, usedModel, effTier, effThinking, inTok, cachedTok, outTok, thinkTok,
		costUSD, req.PrefixHash, req.CourseID, req.ProblemID, req.AttemptID, latencyMs)

	var parsed map[string]any
	if req.ResponseMimeType == "application/json" {
		parsed = ParseJSONResponse(textOut)
	}
	return CallResult{
		Text:              textOut,
		ParsedJSON:        parsed,
		Model:             usedModel,
		Tier:              effTier,
		ThinkingLevel:     effThinking,
		InputTokens:       inTok,
		CachedInputTokens: cachedTok,
		OutputTokens:      outTok,
		ThinkingTokens:    thinkTok,
		CostUSD:           costUSD,
		PrefixHash:        req.PrefixHash,
		LatencyMs:         latencyMs,
	}, nil
}

func (r *Router) StreamGenerate(ctx context.Context, conn *sql.DB, req GenerateRequest, onEvent func(StreamEvent) error) error {
	cfg := r.GetRuntimeSettings(conn)
	maxOut := req.MaxOutputTokens
	if maxOut <= 0 {
		maxOut = 4096
	}
	maxOut = min(maxOut, min(cfg.MaxOutputTokens, HardMaxOutputTokens))
	model, _, effThinking, effTier := resolveSlot(cfg, req.Slot, req.ThinkingLevel, "standard")
	fullPrompt := req.StaticPrefix + "\n\n=== CURRENT TASK ===\n" + req.VariablePrompt

	if cfg.GeminiAPIKey == "" {
		return fmt.Errorf("No GEMINI_API_KEY configured for streaming.")
	}

	t0 := time.Now()
	perAttempt := attemptTimeoutFor(req.TaskType, effThinking)
	var resp *http.Response
	var usedModel string
	var lastErr error
	var cancelAttempt context.CancelFunc = func() {}
	for _, candidate := range r.candidateModels(model, "") {
		if ctx.Err() != nil {
			lastErr = ctx.Err()
			break
		}
		cancelAttempt()
		attemptCtx, cancel := context.WithTimeout(ctx, perAttempt)
		cancelAttempt = cancel
		rResp, err := r.openGeminiSSE(attemptCtx, cfg.GeminiAPIKey, candidate, fullPrompt, req.ImagePaths, effThinking, maxOut, req.ResponseMimeType)
		if err != nil {
			lastErr = err
			if cd := cooldownForErr(err); cd > 0 {
				r.markCooldown(candidate, cd)
			}
			var he *geminiHTTPError
			if errors.As(err, &he) && (he.StatusCode == http.StatusUnauthorized || he.StatusCode == http.StatusForbidden) {
				break
			}
			continue
		}
		resp = rResp
		usedModel = candidate
		lastErr = nil
		break
	}
	defer cancelAttempt()
	if lastErr != nil || resp == nil {
		return fmt.Errorf("gemini stream failed (%s): %w", model, lastErr)
	}
	model = usedModel
	defer resp.Body.Close()

	fullText, inTok, cachedTok, outTok, thinkTok, err := readGeminiSSE(resp.Body, func(delta string) error {
		return onEvent(StreamEvent{Event: "delta", Text: delta})
	})
	if err != nil {
		return err
	}

	latencyMs := int(time.Since(t0).Milliseconds())
	costUSD := EstimateCostUSD(model, inTok, cachedTok, outTok, thinkTok, effTier)
	r.logUsage(conn, req.TaskType, model, effTier, effThinking, inTok, cachedTok, outTok, thinkTok,
		costUSD, req.PrefixHash, req.CourseID, req.ProblemID, req.AttemptID, latencyMs)

	return onEvent(StreamEvent{
		Event:         "done",
		FullText:      fullText,
		Model:         model,
		ThinkingLevel: effThinking,
		CostUSD:       costUSD,
		LatencyMs:     latencyMs,
	})
}
