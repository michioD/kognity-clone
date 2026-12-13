package difficulty

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

type ColdStartDifficulty struct {
	DifficultyTier   string
	EstimatedMinutes int
	DifficultyScore  float64
	ExamPoints       *float64
	SubpartCount     int
	ReviewMode       string
}

var examPointsRe = regexp.MustCompile(`(?i)(?:\(|\[|\b)(\d+(?:\.\d+)?)\s*(?:p\b|pts?\b|points?\b|poäng\b)(?:\)|\])?`)
var subpartRe = regexp.MustCompile(`(?im)(?:^|\s)(?:\([a-h]\)|[a-h]\)|\([ivx]{1,4}\))`)
var latexTokenRe = regexp.MustCompile(`(\$\$|\$|\\[a-zA-Z]+|[_^]\{|[∑∫∏πλμγασδ≤≥≈≠])`)

var lowBloomVerbs = []string{
	"define", "state", "list", "identify", "convert", "encode", "decode",
	"compute", "calculate", "evaluate", "what is", "name",
}
var midBloomVerbs = []string{
	"determine", "find", "explain", "compare", "sketch", "draw",
	"apply", "update", "classify", "estimate",
}
var highBloomVerbs = []string{
	"derive", "prove", "show that", "design", "construct", "optimize",
	"formulate", "analyze", "generalize", "verify that", "demonstrate that",
}

func ScoreToTier(score float64, kcCount int) string {
	if score < 38.0 {
		return "easy"
	}
	if score < 68.0 || kcCount <= 1 {
		if score >= 38.0 {
			return "medium"
		}
		return "easy"
	}
	return "hard"
}

func TierToBaseElo(tier string) float64 {
	switch tier {
	case "easy":
		return 1350.0
	case "hard":
		return 1700.0
	default:
		return 1500.0
	}
}

func ComputeReviewMode(kcCount, estimatedMinutes int) string {
	if kcCount <= 1 && estimatedMinutes >= 15 {
		return "setup_only"
	}
	return "full"
}

func ScoreProblemColdStart(text string, hasFigure bool, kcCount int, courseTopicKeywords []string) ColdStartDifficulty {
	clean := strings.TrimSpace(text)
	lower := strings.ToLower(clean)

	var maxPts *float64
	for _, m := range examPointsRe.FindAllStringSubmatch(clean, -1) {
		if len(m) > 1 {
			if v, err := strconv.ParseFloat(m[1], 64); err == nil && v <= 50 {
				if maxPts == nil || v > *maxPts {
					cp := v
					maxPts = &cp
				}
			}
		}
	}

	subpartSet := make(map[string]struct{})
	for _, m := range subpartRe.FindAllString(clean, -1) {
		subpartSet[strings.ToLower(strings.TrimSpace(m))] = struct{}{}
	}
	subpartCount := len(subpartSet)
	if subpartCount < 1 {
		subpartCount = 1
	}

	containsAny := func(verbs []string) bool {
		for _, v := range verbs {
			if strings.Contains(lower, v) {
				return true
			}
		}
		return false
	}

	bloomScore := 16.0
	if containsAny(highBloomVerbs) {
		bloomScore = 34.0
	} else if containsAny(midBloomVerbs) {
		bloomScore = 19.0
	} else if containsAny(lowBloomVerbs) {
		bloomScore = 8.0
	}

	conceptHits := 0
	for _, kw := range courseTopicKeywords {
		if kw != "" && strings.Contains(lower, strings.ToLower(kw)) {
			conceptHits++
		}
	}
	if conceptHits > 4 {
		conceptHits = 4
	}
	effectiveKCSpan := kcCount
	if conceptHits > effectiveKCSpan {
		effectiveKCSpan = conceptHits
	}

	cScore := bloomScore
	if maxPts != nil {
		if *maxPts >= 8 {
			cScore += 36.0
		} else if *maxPts >= 4 {
			cScore += 20.0
		} else {
			cScore += 6.0
		}
	}
	if effectiveKCSpan > 1 {
		add := float64(effectiveKCSpan-1) * 12.0
		if add > 24.0 {
			add = 24.0
		}
		cScore += add
	}
	if hasFigure && effectiveKCSpan >= 2 {
		cScore += 6.0
	}
	cScore = math.Round(math.Max(5.0, math.Min(100.0, cScore))*100) / 100
	spanForTier := effectiveKCSpan
	if spanForTier < 1 {
		spanForTier = 1
	}
	tier := ScoreToTier(cScore, spanForTier)

	wordCount := len(strings.Fields(clean))
	latexHits := len(latexTokenRe.FindAllString(clean, -1))
	wordTerm := wordCount / 35
	if wordTerm > 12 {
		wordTerm = 12
	}
	latexTerm := latexHits / 4
	if latexTerm > 6 {
		latexTerm = 6
	}
	estMin := 4 + (subpartCount-1)*4 + wordTerm + latexTerm
	if hasFigure {
		estMin += 3
	}
	if maxPts != nil && *maxPts >= 8 && estMin < 15 {
		estMin = 15
	}
	if estMin < 3 {
		estMin = 3
	} else if estMin > 45 {
		estMin = 45
	}

	kcForMode := kcCount
	if kcForMode < 1 {
		kcForMode = 1
	}

	return ColdStartDifficulty{
		DifficultyTier:   tier,
		EstimatedMinutes: estMin,
		DifficultyScore:  cScore,
		ExamPoints:       maxPts,
		SubpartCount:     subpartCount,
		ReviewMode:       ComputeReviewMode(kcForMode, estMin),
	}
}

func UpdateEstimatedMinutesEMA(prevMinutes, activeSeconds int) int {
	if activeSeconds < 15 || activeSeconds > 7200 {
		return prevMinutes
	}
	actualMin := math.Max(1.0, float64(activeSeconds)/60.0)
	prev := prevMinutes
	if prev < 1 {
		prev = 1
	}
	updated := int(math.Round(0.6*actualMin + 0.4*float64(prev)))
	if updated < 2 {
		return 2
	}
	if updated > 90 {
		return 90
	}
	return updated
}

// RecalibrateConceptualDifficulty strictly isolates stopwatch duration from difficulty_tier.
func RecalibrateConceptualDifficulty(
	currentTier string,
	currentElo, currentScore float64,
	kcCount, rubricMilestoneCount int,
	verdict string,
	attemptScore float64,
	hintsUsed int,
) (float64, float64, string) {
	if verdict == "EXECUTION_SLIP" {
		return math.Round(currentElo*100) / 100, math.Round(currentScore*100) / 100, currentTier
	}

	learnerElo := 1500.0
	expectedPass := 1.0 / (1.0 + math.Pow(10.0, (currentElo-learnerElo)/400.0))
	actual := 0.0
	if verdict != "CONCEPTUAL_GAP" {
		actual = math.Max(0.0, math.Min(1.0, attemptScore-0.15*float64(hintsUsed)))
	}
	newElo := currentElo + 32.0*(expectedPass-actual)

	milestoneScore := currentScore
	if rubricMilestoneCount > 0 {
		if rubricMilestoneCount <= 2 {
			milestoneScore = 32.0
		} else if rubricMilestoneCount <= 4 {
			milestoneScore = 55.0
		} else {
			milestoneScore = 80.0
		}
	}

	kcScore := 28.0
	if kcCount == 2 {
		kcScore = 55.0
	} else if kcCount >= 3 {
		kcScore = 82.0
	}

	eloScore := math.Max(5.0, math.Min(98.0, 50.0+(newElo-1500.0)/8.0))
	blended := math.Round((0.45*currentScore+0.25*eloScore+0.15*milestoneScore+0.15*kcScore)*100) / 100
	blended = math.Max(5.0, math.Min(100.0, blended))

	newTier := ScoreToTier(blended, kcCount)
	if kcCount <= 1 && newTier == "hard" {
		if currentTier != "easy" {
			newTier = "medium"
		} else {
			newTier = "easy"
		}
	}
	return math.Round(newElo*100) / 100, blended, newTier
}
