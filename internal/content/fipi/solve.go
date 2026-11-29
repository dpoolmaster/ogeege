package fipi

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Verdict — результат проверки ответа у источника.
type Verdict string

const (
	VerdictCorrect      Verdict = "correct"
	VerdictIncorrect    Verdict = "incorrect"
	VerdictUnverifiable Verdict = "unverifiable"
	VerdictUnknown      Verdict = "unknown"
)

// AnswerSource проверяет ответ у источника.
type AnswerSource interface {
	Verify(ctx context.Context, taskURL, answer string) (Verdict, error)
}

var statusDigit = regexp.MustCompile(`\b([123])\b`)

// SolveClient подтверждает ответ через solve.php источника.
type SolveClient struct {
	client *Client
}

// NewSolveClient создаёт клиент подтверждения ответа.
func NewSolveClient(client *Client) *SolveClient {
	return &SolveClient{client: client}
}

// Verify отправляет ответ в solve.php и читает вердикт источника.
func (s *SolveClient) Verify(ctx context.Context, taskURL, answer string) (Verdict, error) {
	solveURL, err := solveURLFor(taskURL)
	if err != nil {
		return VerdictUnknown, err
	}
	values, err := solveValues(taskURL)
	if err != nil {
		return VerdictUnknown, err
	}
	values.Set("answer", answer)

	body, err := s.client.PostForm(ctx, solveURL, values)
	if err != nil {
		return VerdictUnknown, fmt.Errorf("проверить ответ у источника: %w", err)
	}

	return parseVerdict(body), nil
}

func solveURLFor(taskURL string) (string, error) {
	parsed, err := url.Parse(taskURL)
	if err != nil {
		return "", fmt.Errorf("разобрать ссылку задания: %w", err)
	}
	parsed.Path = strings.Replace(parsed.Path, "task.html", "solve.php", 1)
	parsed.RawQuery = ""

	return parsed.String(), nil
}

func solveValues(taskURL string) (url.Values, error) {
	parsed, err := url.Parse(taskURL)
	if err != nil {
		return nil, fmt.Errorf("разобрать ссылку задания: %w", err)
	}
	values := parsed.Query()
	values.Set("search", "1")

	return values, nil
}

func parseVerdict(body []byte) Verdict {
	text := stripTags(string(body))
	match := statusDigit.FindStringSubmatch(text)
	if len(match) != 2 {
		return VerdictUnknown
	}
	switch match[1] {
	case "3":
		return VerdictCorrect
	case "2":
		return VerdictIncorrect
	case "1":
		return VerdictUnverifiable
	default:
		return VerdictUnknown
	}
}

func stripTags(value string) string {
	var builder strings.Builder
	inTag := false
	for _, r := range value {
		switch r {
		case '<':
			inTag = true
		case '>':
			inTag = false
		default:
			if !inTag {
				builder.WriteRune(r)
			}
		}
	}

	return builder.String()
}
