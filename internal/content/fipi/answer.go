package fipi

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"oge-ege/internal/content"
)

// AnswerSuggester предлагает кандидата ответа через AI-контур.
// Флаг degraded означает, что AI недоступен или исчерпал бюджет.
type AnswerSuggester interface {
	SuggestShortAnswer(ctx context.Context, statementMD string) (answer string, degraded bool, err error)
}

// AnswerResult — результат определения ответа.
type AnswerResult struct {
	Answer        string
	Verified      bool
	NeedsReview   bool
	Extended      bool
	Reason        string
	AIAttempts    int
	SolveAttempts int
	Pause         bool
	PauseReason   string
}

// Strategy определяет ответ задания по типу ответа.
type Strategy struct {
	source      AnswerSource
	ai          AnswerSuggester
	maxAttempts int
}

// NewStrategy создаёт стратегию определения ответа.
func NewStrategy(source AnswerSource, ai AnswerSuggester, maxAttempts int) *Strategy {
	if maxAttempts <= 0 {
		maxAttempts = 3
	}

	return &Strategy{source: source, ai: ai, maxAttempts: maxAttempts}
}

// Determine определяет ответ задания части 1 или помечает часть 2.
func (s *Strategy) Determine(ctx context.Context, item content.ImportQueueItem) (AnswerResult, error) {
	answerType := strings.TrimSpace(item.AnswerType)
	if answerType == "" {
		if len(item.Options) > 0 {
			answerType = "choice"
		} else {
			answerType = "short"
		}
	}

	switch answerType {
	case string(content.AnswerTypeExtended):
		return AnswerResult{Extended: true}, nil
	case "choice":
		return s.determineChoice(ctx, item)
	case string(content.AnswerTypeShort):
		return s.determineShort(ctx, item)
	default:
		return AnswerResult{NeedsReview: true, Reason: fmt.Sprintf("неизвестный тип ответа %q", answerType)}, nil
	}
}

func (s *Strategy) determineChoice(ctx context.Context, item content.ImportQueueItem) (AnswerResult, error) {
	if len(item.Options) < 2 {
		return AnswerResult{NeedsReview: true, Reason: "у задания с выбором меньше двух вариантов"}, nil
	}

	result := AnswerResult{}
	var correct []string
	for _, option := range item.Options {
		label := strings.TrimSpace(option.Label)
		if label == "" {
			continue
		}
		verdict, err := s.source.Verify(ctx, item.SourceURL, label)
		if err != nil {
			return result, err
		}
		result.SolveAttempts++
		switch verdict {
		case VerdictCorrect:
			correct = append(correct, label)
		case VerdictUnverifiable, VerdictUnknown:
			return AnswerResult{
				NeedsReview:   true,
				Reason:        "источник не подтвердил вариант ответа",
				SolveAttempts: result.SolveAttempts,
			}, nil
		}
	}

	switch len(correct) {
	case 1:
		result.Answer = correct[0]
		result.Verified = true
		return result, nil
	case 0:
		result.NeedsReview = true
		result.Reason = "источник не подтвердил ни один вариант"
		return result, nil
	default:
		result.NeedsReview = true
		result.Reason = "источник подтвердил несколько вариантов"
		return result, nil
	}
}

func (s *Strategy) determineShort(ctx context.Context, item content.ImportQueueItem) (AnswerResult, error) {
	if s.ai == nil {
		return AnswerResult{NeedsReview: true, Reason: "AI-контур недоступен"}, nil
	}

	result := AnswerResult{}
	for attempt := 0; attempt < s.maxAttempts; attempt++ {
		candidate, degraded, err := s.ai.SuggestShortAnswer(ctx, item.StatementMD)
		if err != nil {
			return result, err
		}
		if degraded {
			result.Pause = true
			result.PauseReason = "AI-контур недоступен или исчерпан дневной бюджет"
			return result, nil
		}
		result.AIAttempts++
		candidate = NormalizeAnswer(candidate)
		if candidate == "" {
			result.NeedsReview = true
			result.Reason = "AI не предложил корректный ответ"
			return result, nil
		}

		verdict, err := s.source.Verify(ctx, item.SourceURL, candidate)
		if err != nil {
			return result, err
		}
		result.SolveAttempts++
		switch verdict {
		case VerdictCorrect:
			result.Answer = candidate
			result.Verified = true
			return result, nil
		case VerdictUnverifiable:
			result.NeedsReview = true
			result.Reason = "источник не может проверить ответ"
			return result, nil
		}
	}

	result.NeedsReview = true
	result.Reason = "ответ не подтверждён источником"

	return result, nil
}

var numericComma = regexp.MustCompile(`(\d),(\d)`)

// NormalizeAnswer приводит ответ к единому формату.
func NormalizeAnswer(value string) string {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, "\u00a0", " ")
	value = strings.Join(strings.Fields(value), " ")
	value = numericComma.ReplaceAllString(value, "$1.$2")

	return value
}
