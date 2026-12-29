package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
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
		fopCode, number, parseErr := parseTaskKimAnswer(chat.Content)
		if parseErr == nil {
			s.saveRequest(
				ctx, TemplateDetermineTaskKim, resolved.Model, in.UserID, template, payload,
				chat.Content, RequestSuccess, "", chat, int(s.clock.Now().Sub(started).Milliseconds()),
			)
			return &DetermineTaskKimResult{
				FopCode:         fopCode,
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
		"track":            in.TrackTitle,
		"subject":          in.Subject,
		"exam_year":        fmt.Sprintf("%d", in.ExamYear),
		"kim_answer_type":  in.KimAnswerType,
		"statement":        redactPII(in.StatementMD),
		"options":          taskOptionsPrompt(options),
		"answer":           redactPII(in.AnswerDisplay),
		"reference":        redactPII(in.ReferenceSolutionMD),
		"section_code":     in.SectionCode,
		"section_title":    in.SectionTitle,
		"topic_code":       in.TopicCode,
		"topic_title":      in.TopicTitle,
		"candidate_kims":   taskKimNumbersPrompt(kimNumbersFromBranches(in.Branches)),
		"kim_descriptions": taskKimDescriptionsPrompt(in),
		"branches":         taskKimBranchesPrompt(in.Branches),
	}
}

func kimNumbersFromBranches(branches []DetermineTaskKimBranch) []int {
	seen := make(map[int]struct{})
	numbers := make([]int, 0)
	for _, branch := range branches {
		for _, number := range branch.KimNumbers {
			if _, ok := seen[number]; ok {
				continue
			}
			seen[number] = struct{}{}
			numbers = append(numbers, number)
		}
	}
	sort.Ints(numbers)

	return numbers
}

func taskKimNumbersPrompt(numbers []int) string {
	if len(numbers) == 0 {
		return "нет"
	}
	parts := make([]string, 0, len(numbers))
	for _, number := range numbers {
		parts = append(parts, fmt.Sprintf("%d", number))
	}

	return strings.Join(parts, ", ")
}

func taskKimDescriptionsPrompt(in DetermineTaskKimInput) string {
	numbers := kimNumbersFromBranches(in.Branches)
	if len(numbers) == 0 {
		return "нет"
	}

	var builder strings.Builder
	for _, number := range numbers {
		fmt.Fprintf(&builder, "- %d — %s\n", number, valueOrNotSpecified(in.KimDescriptions[number]))
	}

	return strings.TrimRight(builder.String(), "\n")
}

func taskKimBranchesPrompt(branches []DetermineTaskKimBranch) string {
	if len(branches) == 0 {
		return "нет"
	}

	var builder strings.Builder
	for index, branch := range branches {
		if index > 0 {
			builder.WriteString("\n\n")
		}
		fmt.Fprintf(&builder, "Ветка %s (КИМ: %s)\n", branch.ContentCode, taskKimNumbersPrompt(branch.KimNumbers))
		for _, node := range branch.Nodes {
			text := strings.TrimSpace(redactPII(node.Text))
			if text == "" {
				continue
			}
			builder.WriteString(strings.Repeat("  ", node.Depth))
			builder.WriteString("- ")
			builder.WriteString(text)
			builder.WriteByte('\n')
		}
	}

	return strings.TrimRight(builder.String(), "\n")
}

func parseTaskKimAnswer(raw string) (string, int, error) {
	cleaned := stripCodeFence(raw)
	var parsed struct {
		FopCode   string          `json:"fop_code"`
		KimNumber json.RawMessage `json:"kim_number"`
	}
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return "", 0, fmt.Errorf("%w: некорректный JSON", errInvalidResponse)
	}
	fopCode := strings.TrimSpace(parsed.FopCode)
	if fopCode == "" {
		return "", 0, fmt.Errorf("%w: не указан fop_code", errInvalidResponse)
	}
	number, err := parseTaskKimNumberRaw(parsed.KimNumber)
	if err != nil {
		return "", 0, err
	}

	return fopCode, number, nil
}

func parseTaskKimNumberRaw(raw json.RawMessage) (int, error) {
	value := strings.TrimSpace(string(raw))
	if value == "" || value == "null" {
		return 0, fmt.Errorf("%w: не указан kim_number", errInvalidResponse)
	}

	var number int
	if err := json.Unmarshal(raw, &number); err != nil {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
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
