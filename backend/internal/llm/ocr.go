package llm

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kognity-backend/internal/config"
	"kognity-backend/internal/db"
)

const OCRPrompt = "Transcribe this STEM exercise screenshot into clean Markdown with KaTeX-compatible LaTeX " +
	"($...$ for inline math, $$...$$ for display math). Preserve exact numbering, sub-parts (a)(b)(c), " +
	"point values, and tables. Do NOT solve the problem. Output ONLY the transcribed problem statement."

func CheckLocalOCRHealth(conn *sql.DB, cfg *config.Settings) map[string]any {
	r := NewRouter(cfg)
	rc := r.GetRuntimeSettings(conn)
	provider := rc.OCRProvider
	ollamaURL := strings.TrimRight(rc.OllamaBaseURL, "/")
	model := rc.OCRModel
	openaiURL := strings.TrimRight(rc.OpenAICompatBaseURL, "/")
	baseURL := ollamaURL
	if provider == "openai_compat" && openaiURL != "" {
		baseURL = openaiURL
	}

	client := &http.Client{Timeout: 2500 * time.Millisecond}
	if provider == "openai_compat" && openaiURL != "" {
		resp, err := client.Get(openaiURL + "/v1/models")
		if err != nil {
			return map[string]any{"available": false, "provider": provider, "base_url": baseURL, "model": model, "error": err.Error()}
		}
		_ = resp.Body.Close()
		return map[string]any{"available": resp.StatusCode == 200, "provider": provider, "base_url": baseURL, "model": model}
	}

	resp, err := client.Get(ollamaURL + "/api/tags")
	if err != nil {
		return map[string]any{"available": false, "provider": provider, "base_url": baseURL, "model": model, "error": err.Error()}
	}
	defer resp.Body.Close()
	if resp.StatusCode == 200 {
		var body struct {
			Models []struct {
				Name string `json:"name"`
			} `json:"models"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&body)
		var installed []string
		hasModel := false
		for _, m := range body.Models {
			installed = append(installed, m.Name)
			if m.Name == model || strings.HasPrefix(m.Name, model+":") {
				hasModel = true
			}
		}
		return map[string]any{
			"available":        true,
			"model_installed":  hasModel,
			"provider":         provider,
			"base_url":         baseURL,
			"model":            model,
			"installed_models": installed,
		}
	}
	return map[string]any{"available": false, "provider": provider, "base_url": baseURL, "model": model}
}

func attachFigureEmbed(markdownText, cropRelPath string, hasFigure bool) string {
	clean := strings.TrimSpace(markdownText)
	if hasFigure && cropRelPath != "" {
		embed := fmt.Sprintf("![Exercise Figure](/api/uploads/%s)", cropRelPath)
		if !strings.Contains(clean, embed) {
			if clean == "" {
				return embed
			}
			return clean + "\n\n" + embed
		}
	}
	return clean
}

func ConvertProblemCropLocalOCR(ctx context.Context, conn *sql.DB, cfg *config.Settings, problemID int, force bool) (string, string, error) {
	var courseID int
	var title, cropRelPath, rawText, problemMD, ocrStatus sql.NullString
	var hasFigInt int
	err := conn.QueryRow(`
		SELECT course_id, title, crop_image_path, has_figure, raw_extracted_text, problem_markdown, ocr_status
		FROM problems WHERE id = ?
	`, problemID).Scan(&courseID, &title, &cropRelPath, &hasFigInt, &rawText, &problemMD, &ocrStatus)
	if err != nil {
		return "", "", fmt.Errorf("Problem %d not found", problemID)
	}

	if !force && (ocrStatus.String == "done" || ocrStatus.String == "not_needed") && strings.TrimSpace(problemMD.String) != "" {
		return problemMD.String, ocrStatus.String, nil
	}

	if !cropRelPath.Valid || strings.TrimSpace(cropRelPath.String) == "" {
		md := strings.TrimSpace(problemMD.String)
		if md == "" {
			md = strings.TrimSpace(rawText.String)
		}
		if md == "" {
			md = title.String
		}
		_, _ = conn.Exec("UPDATE problems SET problem_markdown = ?, ocr_status = 'not_needed' WHERE id = ?", md, problemID)
		return md, "not_needed", nil
	}

	imgAbs := filepath.Join(cfg.ResolvedUploadsDir(), cropRelPath.String)
	imgBytes, err := os.ReadFile(imgAbs)
	if err != nil {
		md := strings.TrimSpace(rawText.String)
		if md == "" {
			md = strings.TrimSpace(problemMD.String)
		}
		if md == "" {
			md = title.String
		}
		_, _ = conn.Exec("UPDATE problems SET problem_markdown = ?, ocr_status = 'fallback_text' WHERE id = ?", md, problemID)
		return md, "fallback_text", nil
	}

	r := NewRouter(cfg)
	rc := r.GetRuntimeSettings(conn)
	b64Img := base64.StdEncoding.EncodeToString(imgBytes)
	t0 := time.Now()
	client := &http.Client{Timeout: 45 * time.Second}
	var transcribed string

	if rc.OCRProvider == "openai_compat" && rc.OpenAICompatBaseURL != "" {
		payload, _ := json.Marshal(map[string]any{
			"model": rc.OCRModel,
			"messages": []map[string]any{{
				"role": "user",
				"content": []map[string]any{
					{"type": "text", "text": OCRPrompt},
					{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64," + b64Img}},
				},
			}},
			"max_tokens":  2048,
			"temperature": 0.0,
		})
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(rc.OpenAICompatBaseURL, "/")+"/v1/chat/completions", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		if rc.OpenAICompatAPIKey != "" {
			req.Header.Set("Authorization", "Bearer "+rc.OpenAICompatAPIKey)
		}
		if resp, rerr := client.Do(req); rerr == nil {
			defer resp.Body.Close()
			if resp.StatusCode == 200 {
				var res struct {
					Choices []struct {
						Message struct{ Content string } `json:"message"`
					} `json:"choices"`
				}
				if json.NewDecoder(resp.Body).Decode(&res) == nil && len(res.Choices) > 0 {
					transcribed = res.Choices[0].Message.Content
				}
			}
		}
	} else {
		payload, _ := json.Marshal(map[string]any{
			"model":   rc.OCRModel,
			"prompt":  OCRPrompt,
			"images":  []string{b64Img},
			"stream":  false,
			"options": map[string]any{"temperature": 0.0},
		})
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(rc.OllamaBaseURL, "/")+"/api/generate", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		if resp, rerr := client.Do(req); rerr == nil {
			defer resp.Body.Close()
			if resp.StatusCode == 200 {
				rb, _ := io.ReadAll(resp.Body)
				var res struct {
					Response string `json:"response"`
				}
				if json.Unmarshal(rb, &res) == nil {
					transcribed = res.Response
				}
			}
		}
	}

	latencyMs := int(time.Since(t0).Milliseconds())
	var finalMD, newStatus string
	if strings.TrimSpace(transcribed) != "" {
		finalMD = attachFigureEmbed(transcribed, cropRelPath.String, hasFigInt != 0)
		newStatus = "done"
		_, _ = conn.Exec(`
			INSERT INTO api_usage_ledger (
				task_type, model, tier, thinking_level, input_tokens, cached_input_tokens,
				output_tokens, thinking_tokens, cost_usd, course_id, problem_id, latency_ms, created_at
			) VALUES ('ocr', ?, 'local', 'none', 0, 0, ?, 0, 0.0, ?, ?, ?, ?)
		`, rc.OCRModel, len(strings.Fields(transcribed)), courseID, problemID, latencyMs, db.UtcNowISO())
	} else {
		fallback := strings.TrimSpace(rawText.String)
		if fallback == "" {
			fallback = fmt.Sprintf("*(Local OCR `%s` offline — view cropped image below)*", rc.OCRModel)
		}
		finalMD = attachFigureEmbed(fallback, cropRelPath.String, true)
		newStatus = "fallback_text"
	}

	_, _ = conn.Exec("UPDATE problems SET problem_markdown = ?, ocr_status = ?, updated_at = ? WHERE id = ?",
		finalMD, newStatus, db.UtcNowISO(), problemID)
	return finalMD, newStatus, nil
}
