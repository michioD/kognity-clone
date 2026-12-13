package grading

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"kognity-backend/internal/difficulty"
	"kognity-backend/internal/llm"
)

var courseAnchors = map[string][][2]string{
	"el2805": {
		{"easy", "Compute discounted return G_0 for (1, 0, 2, 4) with gamma = 0.5."},
		{"medium", "Run two sweeps of Value Iteration on a 3-state stochastic MDP."},
		{"hard", "Prove Bellman optimality T* is a gamma-contraction and derive Policy Gradient Theorem."},
	},
	"sf2863": {
		{"easy", "Compute rho, L, and W_q for an M/M/1 queue with lambda=3, mu=5."},
		{"medium", "Solve traffic equations for a 3-node open Jackson network."},
		{"hard", "Formulate two-echelon METRIC spare parts optimization and prove EBO convexity."},
	},
	"id1200": {
		{"easy", "Compute SJF average waiting time for 3 processes."},
		{"medium", "Compute TLB Effective Access Time with page fault handling."},
		{"hard", "Prove Banker's algorithm safety invariant and trace multi-resource allocation."},
	},
	"computer-hardware": {
		{"easy", "Encode RV32I R-type 'add x5, x6, x7' into 32-bit hex."},
		{"medium", "Trace forwarding and load-use stall cycles in a 5-stage pipeline."},
		{"hard", "Design 4-way set-associative L1 cache + TLB lookup datapath and derive AMAT."},
	},
}

const scorerSystem = "You are a calibrated university STEM difficulty ranker. Score conceptual difficulty ('easy'|'medium'|'hard') " +
	"independently of expected procedural clock time ('estimated_minutes'). Return ONLY valid JSON:\n" +
	`{"scores": [{"problem_id": 123, "difficulty_tier": "easy|medium|hard", "estimated_minutes": 10, "difficulty_score": 0-100}]}`

func CalibrateUnscoredBankBatch(ctx context.Context, conn *sql.DB, courseID *int, chunkSize int, router llm.Generator) (map[string]any, error) {
	if chunkSize <= 0 {
		chunkSize = 25
	}
	type cRow struct {
		id                       int
		slug, code, notation     string
	}
	var courses []cRow
	var rows *sql.Rows
	var err error
	if courseID != nil {
		rows, err = conn.Query("SELECT id, slug, code, notation_sheet FROM courses WHERE id = ?", *courseID)
	} else {
		rows, err = conn.Query("SELECT id, slug, code, notation_sheet FROM courses ORDER BY id ASC")
	}
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c cRow
		if rows.Scan(&c.id, &c.slug, &c.code, &c.notation) == nil {
			courses = append(courses, c)
		}
	}
	_ = rows.Close()

	calibrated, chunks := 0, 0
	totalCost := 0.0
	errorsList := []string{}

	for _, c := range courses {
		type pItem struct {
			id, kcCount, hasFig, subpartCnt, estMin int
			title, md, raw, tier                    string
			diffScore                               float64
			examPts                                 *float64
		}
		var eligible []pItem
		pRows, err := conn.Query(`
			SELECT p.id, p.title, p.problem_markdown, p.raw_extracted_text, p.has_figure,
			       p.exam_points, p.subpart_count, p.difficulty_tier, p.estimated_minutes, p.difficulty_score,
			       (SELECT COUNT(*) FROM problem_kcs pk WHERE pk.problem_id = p.id) AS kc_count
			FROM problems p
			WHERE p.course_id = ? AND p.difficulty_calibrated = 0
			ORDER BY p.id ASC
		`, c.id)
		if err == nil {
			for pRows.Next() {
				var it pItem
				var ep sql.NullFloat64
				if pRows.Scan(&it.id, &it.title, &it.md, &it.raw, &it.hasFig, &ep, &it.subpartCnt, &it.tier, &it.estMin, &it.diffScore, &it.kcCount) == nil {
					if ep.Valid {
						v := ep.Float64
						it.examPts = &v
					}
					txt := strings.TrimSpace(it.md)
					if txt == "" {
						txt = strings.TrimSpace(it.raw)
					}
					if txt != "" {
						eligible = append(eligible, it)
					}
				}
			}
			_ = pRows.Close()
		}
		if len(eligible) == 0 {
			continue
		}

		anchors, ok := courseAnchors[c.slug]
		if !ok {
			anchors = courseAnchors["el2805"]
		}
		var anchorLines []string
		for _, a := range anchors {
			anchorLines = append(anchorLines, fmt.Sprintf("- [%s] %s", a[0], a[1]))
		}
		prefix, prefixHash := llm.BuildCachedPrefix(scorerSystem, c.notation+"\n\nFIXED ANCHOR PROBLEMS:\n"+strings.Join(anchorLines, "\n"), nil)

		for start := 0; start < len(eligible); start += chunkSize {
			end := start + chunkSize
			if end > len(eligible) {
				end = len(eligible)
			}
			batch := eligible[start:end]
			byID := make(map[int]pItem)
			var payload []map[string]any
			for _, p := range batch {
				byID[p.id] = p
				txt := strings.TrimSpace(p.md)
				if txt == "" {
					txt = strings.TrimSpace(p.raw)
				}
				if len(txt) > 1200 {
					txt = txt[:1200]
				}
				payload = append(payload, map[string]any{
					"problem_id":    p.id,
					"title":         p.title,
					"kc_count":      p.kcCount,
					"has_figure":    p.hasFig != 0,
					"exam_points":   p.examPts,
					"subpart_count": p.subpartCnt,
					"text":          txt,
				})
			}
			pBytes, _ := json.Marshal(payload)
			cid := c.id
			res, err := router.Generate(ctx, conn, llm.GenerateRequest{
				TaskType:         "scorer_batch",
				Slot:             "scorer",
				ThinkingLevel:    "medium",
				StaticPrefix:     prefix,
				PrefixHash:       prefixHash,
				VariablePrompt:   fmt.Sprintf("Calibrate these %d problems for %s:\n%s", len(batch), c.code, string(pBytes)),
				ResponseMimeType: "application/json",
				MaxOutputTokens:  4096,
				CourseID:         &cid,
			})
			if err != nil {
				errorsList = append(errorsList, fmt.Sprintf("%s chunk %d: %v", c.code, start, err))
				continue
			}
			chunks++
			totalCost += res.CostUSD

			if rawScores, ok := res.ParsedJSON["scores"].([]any); ok {
				for _, rs := range rawScores {
					item, ok := rs.(map[string]any)
					if !ok {
						continue
					}
					pidFloat, _ := item["problem_id"].(float64)
					pid := int(pidFloat)
					orig, exists := byID[pid]
					if !exists {
						continue
					}
					tier, _ := item["difficulty_tier"].(string)
					if tier != "easy" && tier != "medium" && tier != "hard" {
						tier = orig.tier
					}
					if orig.kcCount <= 1 && tier == "hard" {
						tier = "medium"
					}
					estMin := orig.estMin
					if em, ok := item["estimated_minutes"].(float64); ok && em > 0 {
						estMin = int(em)
					}
					if estMin < 2 {
						estMin = 2
					} else if estMin > 60 {
						estMin = 60
					}
					sc := orig.diffScore
					if sv, ok := item["difficulty_score"].(float64); ok && sv > 0 {
						sc = sv
					}
					sc = math.Round(math.Max(5.0, math.Min(100.0, sc))*100) / 100
					kcForMode := orig.kcCount
					if kcForMode < 1 {
						kcForMode = 1
					}
					rmode := difficulty.ComputeReviewMode(kcForMode, estMin)
					_, _ = conn.Exec(`
						UPDATE problems SET difficulty_tier=?, estimated_minutes=?, review_mode=?, difficulty_score=?, difficulty_elo=?, difficulty_calibrated=1
						WHERE id=?
					`, tier, estMin, rmode, sc, difficulty.TierToBaseElo(tier), pid)
					calibrated++
				}
			}
		}
	}

	return map[string]any{
		"calibrated_count": calibrated,
		"chunks_processed": chunks,
		"total_cost_usd":   math.Round(totalCost*1e6) / 1e6,
		"errors":           errorsList,
	}, nil
}
