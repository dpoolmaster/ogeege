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
	parsed, err := url.Parse(taskURL)
	if err != nil {
		return VerdictUnknown, fmt.Errorf("разобрать ссылку задания: %w", err)
	}
	query := parsed.Query()
	guid := query.Get("guid")
	if guid == "" {
		return VerdictUnknown, fmt.Errorf("в ссылке задания нет идентификатора источника")
	}
	proj := query.Get("proj")
	token, err := s.client.CSRFToken(ctx, proj)
	if err != nil {
		return VerdictUnknown, fmt.Errorf("получить токен формы источника: %w", err)
	}

	values := url.Values{}
	values.Set("guid", guid)
	values.Set("answer", answer)
	values.Set("chkcode", "")
	values.Set("ajax", "1")
	values.Set("proj", proj)
	values.Set("csrftoken", token)

	body, err := s.client.PostForm(ctx, solveURLFor(taskURL), values)
	if err != nil {
		return VerdictUnknown, fmt.Errorf("проверить ответ у источника: %w", err)
	}
	verdict := parseVerdict(body)
	if verdict == VerdictUnknown {
		s.client.InvalidateCSRFToken()
	}

	return verdict, nil
}

func solveURLFor(taskURL string) string {
	parsed, err := url.Parse(taskURL)
	if err != nil {
		return taskURL
	}
	switch {
	case strings.Contains(parsed.Path, "questions.php"):
		parsed.Path = strings.Replace(parsed.Path, "questions.php", "solve.php", 1)
	case strings.Contains(parsed.Path, "task.html"):
		parsed.Path = strings.Replace(parsed.Path, "task.html", "solve.php", 1)
	default:
		parsed.Path = "/bank/solve.php"
	}
	parsed.RawQuery = ""

	return parsed.String()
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
