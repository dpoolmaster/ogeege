package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// DetermineTaskKim выбирает номер КИМ из кандидатов по связям ФОП с помощью
// активного шаблона из БД. Ранжирование кандидатов не применяется: выбор
// делает модель, а сервер проверяет только принадлежность ответа списку.
func (s *Service) DetermineTaskKim(ctx context.Context, in DetermineTaskKimInput) (*DetermineTaskKimResult, error) {
	if !s.Enabled() {
		return nil, fmt.Errorf("%w: определение КИМ недоступно", ErrDisabled)
	}
	if s.overBudget(ctx) {
		return nil, fmt.Errorf("%w: попробуйте позже", ErrBudgetExhausted)
	}
	resolved, err := s.resolveModel(ctx, TemplateDetermineTaskKim)
	if err != nil {
		return nil, err
	}
	template, err := s.repo.GetActiveTemplate(ctx, s.db, TemplateDetermineTaskKim, in.Subject, "")
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, fmt.Errorf("%w: нет активного шаблона %s", ErrNotConfigured, TemplateDetermineTaskKim)
		}
		return nil, err
	}

	values := taskKimPromptValues(in)
	messages := []Message{
		{Role: "system", Content: renderPrompt(template.SystemPrompt, values)},
		{Role: "user", Content: renderPrompt(template.UserPrompt, values)},
	}
	payload := marshalMessages(messages)
	started := s.clock.Now()
	jsonMode := true
	fallbackTried := false
	var (
		lastResponse string
		lastResult   ChatResult
		lastErr      error
	)
	for {
		chat, callErr := s.client.Chat(ctx, chatParams(resolved), messages, jsonMode)
		if callErr != nil {
			var clientErr *ClientError
			if errors.As(callErr, &clientErr) && clientErr.UnsupportedJSON && !fallbackTried {
				fallbackTried = true
				jsonMode = false
				messages[0].Content += "\n\nВерни только JSON без пояснений и без markdown."
				continue
			}
			lastErr = callErr
			break
		}
		lastResult = chat
		lastResponse = chat.Content
		number, parseErr := parseTaskKimNumber(chat.Content)
		if parseErr == nil {
			s.saveRequest(
				ctx, TemplateDetermineTaskKim, resolved.Model, in.UserID, template, payload,
				chat.Content, RequestSuccess, "", chat, int(s.clock.Now().Sub(started).Milliseconds()),
			)
			return &DetermineTaskKimResult{
				KimNumber:       number,
				Model:           resolved.Model.ModelName,
				TemplateID:      template.ID,
				TemplateVersion: template.Version,
			}, nil
		}
		lastErr = parseErr
		break
	}

	latency := int(s.clock.Now().Sub(started).Milliseconds())
	errorText := "неизвестная ошибка"
	if lastErr != nil {
		errorText = lastErr.Error()
	}
	s.saveRequest(
		ctx, TemplateDetermineTaskKim, resolved.Model, in.UserID, template, payload,
		lastResponse, RequestError, errorText, lastResult, latency,
	)
	if lastErr == nil {
		return nil, fmt.Errorf("%w: модель вернула пустой ответ", ErrInvalid)
	}
	var clientErr *ClientError
	if errors.As(lastErr, &clientErr) {
		if clientErr.Timeout {
			return nil, fmt.Errorf("%w: провайдер не ответил за %s: %w", ErrTimeout, s.cfg.Timeout, lastErr)
		}
		return nil, fmt.Errorf("определить номер КИМ: %w", lastErr)
	}
	if errors.Is(lastErr, errInvalidResponse) {
		return nil, fmt.Errorf("%w: модель вернула некорректный номер КИМ", ErrInvalid)
	}

	return nil, fmt.Errorf("определить номер КИМ: %w", lastErr)
}

func taskKimPromptValues(in DetermineTaskKimInput) map[string]string {
	options := make([]string, 0, len(in.Options))
	for _, option := range in.Options {
		if option = strings.TrimSpace(redactPII(option)); option != "" {
			options = append(options, option)
		}
	}

	return map[string]string{
		"track":         in.TrackTitle,
		"subject":       in.Subject,
		"exam_year":     fmt.Sprintf("%d", in.ExamYear),
		"statement":     redactPII(in.StatementMD),
		"options":       taskOptionsPrompt(options),
		"answer":        redactPII(in.AnswerDisplay),
		"reference":     redactPII(in.ReferenceSolutionMD),
		"section_code":  in.SectionCode,
		"section_title": in.SectionTitle,
		"topic_code":    in.TopicCode,
		"topic_title":   in.TopicTitle,
		"candidates":    taskKimCandidatesPrompt(in.CandidateKimNumbers),
	}
}

func taskKimCandidatesPrompt(numbers []int) string {
	if len(numbers) == 0 {
		return "нет"
	}

	var builder strings.Builder
	for _, number := range numbers {
		fmt.Fprintf(&builder, "- КИМ %d\n", number)
	}

	return strings.TrimRight(builder.String(), "\n")
}

func parseTaskKimNumber(raw string) (int, error) {
	cleaned := stripCodeFence(raw)
	var parsed struct {
		KimNumber json.RawMessage `json:"kim_number"`
	}
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return 0, fmt.Errorf("%w: некорректный JSON", errInvalidResponse)
	}
	value := strings.TrimSpace(string(parsed.KimNumber))
	if value == "" || value == "null" {
		return 0, fmt.Errorf("%w: не указан kim_number", errInvalidResponse)
	}

	var number int
	if err := json.Unmarshal(parsed.KimNumber, &number); err != nil {
		var text string
		if err := json.Unmarshal(parsed.KimNumber, &text); err != nil {
			return 0, fmt.Errorf("%w: некорректный тип kim_number", errInvalidResponse)
		}
		text = strings.TrimSpace(text)
		if text == "" {
			return 0, fmt.Errorf("%w: не указан kim_number", errInvalidResponse)
		}
		number, err = strconv.Atoi(text)
		if err != nil {
			return 0, fmt.Errorf("%w: некорректный номер КИМ", errInvalidResponse)
		}
	}
	if number <= 0 {
		return 0, fmt.Errorf("%w: некорректный номер КИМ", errInvalidResponse)
	}

	return number, nil
}
