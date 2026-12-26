package ai

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const taskSolutionCorrectionInstruction = "\n\n### Исправление разметки формул\n\n" +
	"Предыдущий ответ не прошёл проверку разметки формул: %s.\n" +
	"Верни исправленное решение целиком без служебных пояснений. " +
	"Оформляй формулы только в $...$ и $$...$$; квадратные скобки используй только внутри формул, " +
	"не используй \\(...\\), \\[...\\] и сырые окружения вне формул."

// GenerateTaskSolution генерирует эталонное решение задания по активному
// шаблону из БД. Системная и пользовательская части рендерятся один раз,
// чтобы значения формы не интерпретировались как новые плейсхолдеры.
func (s *Service) GenerateTaskSolution(ctx context.Context, in GenerateTaskSolutionInput) (*GenerateTaskSolutionResult, error) {
	if !s.Enabled() {
		return nil, fmt.Errorf("%w: генерация решения недоступна", ErrDisabled)
	}
	if s.overBudget(ctx) {
		return nil, fmt.Errorf("%w: попробуйте позже", ErrBudgetExhausted)
	}
	resolved, err := s.resolveModel(ctx, TemplateGenerateTaskSolution)
	if err != nil {
		return nil, err
	}
	template, err := s.repo.GetActiveTemplate(ctx, s.db, TemplateGenerateTaskSolution, in.Subject, in.AnswerKind)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, fmt.Errorf("%w: нет активного шаблона %s", ErrNotConfigured, TemplateGenerateTaskSolution)
		}
		return nil, err
	}

	values := taskSolutionPromptValues(in)
	messages := []Message{
		{Role: "system", Content: renderPrompt(template.SystemPrompt, values)},
		{Role: "user", Content: renderPrompt(template.UserPrompt, values)},
	}
	if correction := strings.TrimSpace(in.Correction); correction != "" {
		messages[1].Content = strings.TrimSpace(messages[1].Content) +
			fmt.Sprintf(taskSolutionCorrectionInstruction, correction)
	}
	payload := marshalMessages(messages)

	started := s.clock.Now()
	chat, callErr := s.client.Chat(ctx, chatParams(resolved), messages, false)
	latency := int(s.clock.Now().Sub(started).Milliseconds())
	status := RequestSuccess
	errorText := ""
	if callErr != nil {
		status = RequestError
		errorText = callErr.Error()
	}
	content := strings.TrimSpace(chat.Content)
	if callErr == nil && content == "" {
		status = RequestError
		errorText = "модель вернула пустой ответ"
	}
	s.saveRequest(ctx, TemplateGenerateTaskSolution, resolved.Model, in.UserID, template, payload, chat.Content, status, errorText, chat, latency)

	if callErr != nil {
		var clientErr *ClientError
		if errors.As(callErr, &clientErr) && clientErr.Timeout {
			return nil, fmt.Errorf("%w: провайдер не ответил за %s: %w", ErrTimeout, s.cfg.Timeout, callErr)
		}
		return nil, fmt.Errorf("сгенерировать решение задания: %w", callErr)
	}
	if content == "" {
		return nil, fmt.Errorf("%w: модель вернула пустой ответ", ErrInvalid)
	}

	return &GenerateTaskSolutionResult{
		Content:         content,
		Model:           resolved.Model.ModelName,
		TemplateID:      template.ID,
		TemplateVersion: template.Version,
	}, nil
}

func taskSolutionPromptValues(in GenerateTaskSolutionInput) map[string]string {
	options := make([]string, 0, len(in.Options))
	for _, option := range in.Options {
		if option = strings.TrimSpace(redactPII(option)); option != "" {
			options = append(options, option)
		}
	}
	kimTitle := strings.TrimSpace(in.KimTitle)
	if kimTitle == "" {
		kimTitle = "не указано"
	}

	return map[string]string{
		"track":           in.TrackTitle,
		"subject":         in.SubjectTitle,
		"exam_year":       in.ExamYear,
		"grade":           in.Grade,
		"topic_path":      in.TopicPath,
		"kim_number":      strconv.Itoa(in.KimNumber),
		"kim_title":       kimTitle,
		"kim_part":        strconv.Itoa(in.KimPart),
		"kim_answer_type": in.KimAnswerType,
		"difficulty":      in.Difficulty,
		"statement":       redactPII(in.StatementMD),
		"options":         taskOptionsPrompt(options),
		"answer_display":  redactPII(in.AnswerDisplay),
		"answer_rules":    in.AnswerRules,
	}
}
