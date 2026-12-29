package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// DetermineTaskTopic определяет тему задания по активному шаблону из БД.
// Ошибки отключённого AI, бюджета, отсутствия модели или шаблона возвращаются
// явно: методист ожидает результат действия в интерфейсе.
func (s *Service) DetermineTaskTopic(ctx context.Context, in DetermineTaskTopicInput) (*DetermineTaskTopicResult, error) {
	return s.determineTaskTopicByOperation(ctx, TemplateDetermineTaskTopic, in)
}

// DetermineTaskTopicBranch выбирает крупную тему рубрикатора — первый шаг
// определения темы по данным формы задания без номера КИМ.
func (s *Service) DetermineTaskTopicBranch(ctx context.Context, in DetermineTaskTopicInput) (*DetermineTaskTopicResult, error) {
	return s.determineTaskTopicByOperation(ctx, TemplateDetermineTaskTopicBranch, in)
}

// DetermineTaskTopicSubtopic выбирает подтему внутри выбранной крупной темы —
// второй шаг определения темы по данным формы задания без номера КИМ.
func (s *Service) DetermineTaskTopicSubtopic(ctx context.Context, in DetermineTaskTopicInput) (*DetermineTaskTopicResult, error) {
	return s.determineTaskTopicByOperation(ctx, TemplateDetermineTaskTopicSubtopic, in)
}

func (s *Service) determineTaskTopicByOperation(ctx context.Context, operation string, in DetermineTaskTopicInput) (*DetermineTaskTopicResult, error) {
	if !s.Enabled() {
		return nil, fmt.Errorf("%w: определение темы недоступно", ErrDisabled)
	}
	if s.overBudget(ctx) {
		return nil, fmt.Errorf("%w: попробуйте позже", ErrBudgetExhausted)
	}
	resolved, err := s.resolveModel(ctx, operation)
	if err != nil {
		return nil, err
	}
	template, err := s.repo.GetActiveTemplate(ctx, s.db, operation, in.Subject, in.AnswerKind)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, fmt.Errorf("%w: нет активного шаблона %s", ErrNotConfigured, operation)
		}
		return nil, err
	}

	values := taskTopicPromptValues(in)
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
		code, parseErr := parseTaskTopicCode(chat.Content)
		if parseErr == nil {
			s.saveRequest(
				ctx, operation, resolved.Model, in.UserID, template, payload,
				chat.Content, RequestSuccess, "", chat, int(s.clock.Now().Sub(started).Milliseconds()),
			)
			return &DetermineTaskTopicResult{
				TopicCode:       code,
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
		ctx, operation, resolved.Model, in.UserID, template, payload,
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
		return nil, fmt.Errorf("определить тему задания: %w", lastErr)
	}
	if errors.Is(lastErr, errInvalidResponse) {
		return nil, fmt.Errorf("%w: модель вернула некорректный код темы", ErrInvalid)
	}

	return nil, fmt.Errorf("определить тему задания: %w", lastErr)
}

func taskTopicPromptValues(in DetermineTaskTopicInput) map[string]string {
	options := make([]string, 0, len(in.Options))
	for _, option := range in.Options {
		if option = strings.TrimSpace(redactPII(option)); option != "" {
			options = append(options, option)
		}
	}
	candidates := make([]TaskTopicCandidate, 0, len(in.Candidates))
	for _, candidate := range in.Candidates {
		candidate.Code = strings.TrimSpace(candidate.Code)
		candidate.Title = strings.TrimSpace(candidate.Title)
		candidate.ParentContext = strings.TrimSpace(candidate.ParentContext)
		candidates = append(candidates, candidate)
	}

	return map[string]string{
		"track":           in.TrackTitle,
		"subject":         in.Subject,
		"exam_year":       fmt.Sprintf("%d", in.ExamYear),
		"kim_number":      fmt.Sprintf("%d", in.KimNumber),
		"kim_answer_type": in.KimAnswerType,
		"kim_description": valueOrNotSpecified(in.KimDescription),
		"statement":       redactPII(in.StatementMD),
		"options":         taskOptionsPrompt(options),
		"answer":          redactPII(in.AnswerDisplay),
		"reference":       redactPII(in.ReferenceSolutionMD),
		"difficulty":      in.Difficulty,
		"source":          redactPII(in.Source),
		"section_code":    in.SectionCode,
		"section_title":   in.SectionTitle,
		"candidates":      taskTopicCandidatesPrompt(candidates),
	}
}

func valueOrNotSpecified(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "не указано"
	}

	return value
}

func taskOptionsPrompt(options []string) string {
	if len(options) == 0 {
		return "нет"
	}

	var builder strings.Builder
	for index, option := range options {
		fmt.Fprintf(&builder, "%d. %s\n", index+1, option)
	}

	return strings.TrimRight(builder.String(), "\n")
}

func taskTopicCandidatesPrompt(candidates []TaskTopicCandidate) string {
	if len(candidates) == 0 {
		return "нет"
	}

	var builder strings.Builder
	for _, candidate := range candidates {
		fmt.Fprintf(&builder, "- %s — %s", candidate.Code, candidate.Title)
		if candidate.ParentContext != "" {
			fmt.Fprintf(&builder, " (родительский контекст: %s)", candidate.ParentContext)
		}
		builder.WriteByte('\n')
	}

	return strings.TrimRight(builder.String(), "\n")
}

func parseTaskTopicCode(raw string) (string, error) {
	cleaned := stripCodeFence(raw)
	var parsed struct {
		TopicCode json.RawMessage `json:"topic_code"`
	}
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return "", fmt.Errorf("%w: некорректный JSON", errInvalidResponse)
	}
	value := strings.TrimSpace(string(parsed.TopicCode))
	if value == "" || value == "null" {
		return "", fmt.Errorf("%w: не указан topic_code", errInvalidResponse)
	}

	var code string
	if err := json.Unmarshal(parsed.TopicCode, &code); err == nil {
		code = strings.TrimSpace(code)
	} else {
		// Модель может вернуть числовой код раздела без кавычек: "topic_code": 2.
		decoder := json.NewDecoder(strings.NewReader(value))
		decoder.UseNumber()
		var number json.Number
		if err := decoder.Decode(&number); err != nil {
			return "", fmt.Errorf("%w: некорректный тип topic_code", errInvalidResponse)
		}
		code = number.String()
	}
	if code == "" {
		return "", fmt.Errorf("%w: не указан topic_code", errInvalidResponse)
	}

	return code, nil
}
