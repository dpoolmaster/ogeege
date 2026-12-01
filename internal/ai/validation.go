package ai

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
)

var errInvalidResponse = errors.New("ответ модели не соответствует схеме")

type modelResponse struct {
	Verdict         string           `json:"verdict"`
	AwardedPoints   float64          `json:"awarded_points"`
	Confidence      float64          `json:"confidence"`
	NeedsHuman      bool             `json:"needs_human"`
	Criteria        []CriterionScore `json:"criteria"`
	Comment         string           `json:"comment"`
	Recommendations string           `json:"recommendations"`
}

func parseModelResponse(raw string, maxPoints float64, criteria []RubricCriterion) (modelResponse, error) {
	cleaned := stripCodeFence(raw)
	var parsed modelResponse
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return modelResponse{}, fmt.Errorf("%w: некорректный JSON", errInvalidResponse)
	}

	switch parsed.Verdict {
	case "correct", "partial", "incorrect", "unclear":
	default:
		return modelResponse{}, fmt.Errorf("%w: неизвестный verdict %q", errInvalidResponse, parsed.Verdict)
	}
	if parsed.AwardedPoints < 0 || parsed.AwardedPoints > maxPoints {
		return modelResponse{}, fmt.Errorf("%w: балл вне диапазона", errInvalidResponse)
	}
	if parsed.Confidence < 0 || parsed.Confidence > 1 {
		return modelResponse{}, fmt.Errorf("%w: уверенность вне диапазона", errInvalidResponse)
	}
	if parsed.Verdict == "unclear" && !parsed.NeedsHuman {
		return modelResponse{}, fmt.Errorf("%w: unclear требует needs_human", errInvalidResponse)
	}

	maxByCode := make(map[string]float64, len(criteria))
	for _, criterion := range criteria {
		maxByCode[criterion.Code] = criterion.MaxPoints
	}
	sum := 0.0
	seen := make(map[string]struct{}, len(parsed.Criteria))
	for _, criterion := range parsed.Criteria {
		maxPointsForCode, ok := maxByCode[criterion.Code]
		if !ok {
			return modelResponse{}, fmt.Errorf("%w: неизвестный критерий %q", errInvalidResponse, criterion.Code)
		}
		if _, duplicate := seen[criterion.Code]; duplicate {
			return modelResponse{}, fmt.Errorf("%w: критерий %q повторяется", errInvalidResponse, criterion.Code)
		}
		seen[criterion.Code] = struct{}{}
		if criterion.Points < 0 || criterion.Points > maxPointsForCode {
			return modelResponse{}, fmt.Errorf("%w: балл критерия %q вне диапазона", errInvalidResponse, criterion.Code)
		}
		sum += criterion.Points
	}
	if math.Abs(sum-parsed.AwardedPoints) > 0.001 {
		return modelResponse{}, fmt.Errorf("%w: сумма критериев не равна итогу", errInvalidResponse)
	}

	return parsed, nil
}

func stripCodeFence(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "```") {
		return trimmed
	}
	trimmed = strings.TrimPrefix(trimmed, "```")
	if newline := strings.IndexByte(trimmed, '\n'); newline >= 0 {
		trimmed = trimmed[newline+1:]
	}
	trimmed = strings.TrimSuffix(strings.TrimSpace(trimmed), "```")

	return strings.TrimSpace(trimmed)
}

func renderPrompt(source string, values map[string]string) string {
	pairs := make([]string, 0, len(values)*2)
	for key, value := range values {
		pairs = append(pairs, "{{"+key+"}}", value)
	}

	return strings.NewReplacer(pairs...).Replace(source)
}

func criteriaPrompt(criteria []RubricCriterion) string {
	var builder strings.Builder
	for _, criterion := range criteria {
		fmt.Fprintf(&builder, "- %s (максимум %g): %s\n", criterion.Code, criterion.MaxPoints, criterion.Description)
	}

	return strings.TrimRight(builder.String(), "\n")
}

var (
	emailPattern = regexp.MustCompile(`[^\s@]+@[^\s@]+\.[A-Za-z]{2,}`)
	phonePattern = regexp.MustCompile(`\+?\d[\d\s\-()]{8,}\d`)
)

func redactPII(value string) string {
	value = emailPattern.ReplaceAllString(value, "[скрыто]")

	return phonePattern.ReplaceAllString(value, "[скрыто]")
}

type suggestedAnswer struct {
	Answer json.RawMessage `json:"answer"`
}

func parseSuggestedAnswer(raw string) (string, bool) {
	cleaned := stripCodeFence(raw)
	var parsed suggestedAnswer
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return "", false
	}
	answer := strings.TrimSpace(string(parsed.Answer))
	if answer == "" || answer == "null" {
		return "", false
	}
	var text string
	if err := json.Unmarshal(parsed.Answer, &text); err == nil {
		text = strings.TrimSpace(text)
		if text == "" {
			return "", false
		}

		return text, true
	}

	return answer, true
}
