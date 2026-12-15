package llm

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"time"
)

var ErrGeminiBudget = errors.New("Gemini monthly budget would be exceeded")

func MonthlyBudgetUSD() float64 {
	if raw, ok := os.LookupEnv("GEMINI_MONTHLY_BUDGET_USD"); ok {
		if value, err := strconv.ParseFloat(raw, 64); err == nil && value >= 0 && !math.IsInf(value, 0) {
			return value
		}
		return 0
	}
	return 10
}

const monthlyUsage = `SELECT coalesce(sum(cost_usd),0) FROM api_usage_ledger
WHERE tier<>'local' AND strftime('%Y-%m',created_at)=?`

func MonthlyUsageUSD(conn *sql.DB) (float64, error) {
	var spend float64
	err := conn.QueryRow(monthlyUsage, time.Now().UTC().Format("2006-01")).Scan(&spend)
	return spend, err
}

// GeminiModelRates returns input and output USD per million tokens.
func GeminiModelRates(model string) ([2]float64, bool) {
	rates, ok := ModelPricingPerM[model]
	if raw := os.Getenv("GEMINI_MODEL_PRICES_JSON"); raw != "" {
		var overrides map[string][2]float64
		if json.Unmarshal([]byte(raw), &overrides) != nil {
			return [2]float64{}, false
		}
		if custom, found := overrides[model]; found {
			rates, ok = custom, true
		}
	}
	return rates, ok && rates[0] > 0 && rates[1] > 0
}

func reserveGemini(ctx context.Context, conn *sql.DB, req GenerateRequest, model, thinking, prompt string, maxOut int) (int64, error) {
	rates, ok := GeminiModelRates(model)
	if !ok {
		return 0, fmt.Errorf("Gemini pricing is unavailable for %s", model)
	}
	// Reserve at standard rates without a cache discount. The image and thinking
	// allowances are conservative estimates and usage metadata settles the row.
	input := len(prompt) + 4096 + 16384*len(req.ImagePaths)
	reserve := (float64(input)*rates[0]*1.25 + float64(maxOut+65536)*rates[1]) / 1e6
	limit := MonthlyBudgetUSD()
	if req.Slot == "bank" || req.Slot == "scorer" {
		limit -= min(1, limit*.1)
	}
	now := time.Now().UTC()
	var id int64
	err := conn.QueryRowContext(ctx, `INSERT INTO api_usage_ledger
		(task_type,model,tier,thinking_level,cost_usd,prefix_hash,course_id,problem_id,attempt_id,created_at,
		 input_tokens,cached_input_tokens,output_tokens,thinking_tokens,latency_ms)
		SELECT ?,?,'reserved',?,?,?,?,?,?,?,0,0,0,0,0 WHERE (`+monthlyUsage+`)+?<=? RETURNING id`,
		req.TaskType, model, thinking, reserve, req.PrefixHash, req.CourseID, req.ProblemID, req.AttemptID,
		now.Format(time.RFC3339Nano), now.Format("2006-01"), reserve, limit).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrGeminiBudget
	}
	if err != nil {
		return 0, fmt.Errorf("reserve Gemini budget: %w", err)
	}
	return id, nil
}

func (r *Router) runGemini(ctx context.Context, conn *sql.DB, cfg RuntimeSettings, req GenerateRequest,
	model, thinking, prompt string, maxOut int, onDelta func(string) error,
) (result CallResult, started bool, err error) {
	id, err := reserveGemini(ctx, conn, req, model, thinking, prompt, maxOut)
	if err != nil {
		return result, false, err
	}
	t0 := time.Now()
	result.Model, result.Tier, result.ThinkingLevel, result.PrefixHash = model, "standard", thinking, req.PrefixHash
	defer func() {
		result.LatencyMs = int(time.Since(t0).Milliseconds())
		var reject *geminiHTTPError
		if result.InputTokens > 0 && err == nil {
			rates, _ := GeminiModelRates(model)
			// Use full input price for Gemini 4, including cache writes whose token count is unavailable.
			result.CostUSD = (float64(result.InputTokens)*rates[0] + float64(result.OutputTokens+result.ThinkingTokens)*rates[1]) / 1e6
			if model == "gemini-4-neon" || model == "gemini-4-hydrogen" {
				result.CostUSD += float64(result.InputTokens) * rates[0] * .25 / 1e6
			}
		} else if errors.As(err, &reject) && (reject.StatusCode == 400 || reject.StatusCode == 401 || reject.StatusCode == 403 || reject.StatusCode == 404 || reject.StatusCode == 429) {
			result.Tier = "rejected"
		} else {
			// A failed transport or missing usage can leave a billable request in flight.
			return
		}
		_, updateErr := conn.Exec(`UPDATE api_usage_ledger SET tier=?,input_tokens=?,cached_input_tokens=?,
			output_tokens=?,thinking_tokens=?,cost_usd=?,latency_ms=? WHERE id=?`, result.Tier, result.InputTokens,
			result.CachedInputTokens, result.OutputTokens, result.ThinkingTokens, result.CostUSD, result.LatencyMs, id)
		if updateErr != nil && err == nil {
			err = fmt.Errorf("reconcile Gemini budget: %w", updateErr)
		}
	}()
	response, err := r.openGeminiSSE(ctx, cfg.GeminiAPIKey, model, prompt, req.ImagePaths, thinking, maxOut, req.ResponseMimeType)
	if err != nil {
		return result, false, err
	}
	defer response.Body.Close()
	result.Text, result.InputTokens, result.CachedInputTokens, result.OutputTokens, result.ThinkingTokens, err = readGeminiSSE(response.Body, onDelta)
	if err == nil && result.InputTokens == 0 && result.Text == "" {
		err = fmt.Errorf("Gemini returned no text or usage")
	}
	return result, true, err
}
