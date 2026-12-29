package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const taskSolutionCorrectionInstruction = "\n\n### Исправление разметки формул\n\n" +
	"Предыдущий ответ не прошёл проверку разметки формул: %s.\n" +
	"Верни исправленный JSON целиком без служебных пояснений. " +
	"Оформляй формулы только в $...$ и $$...$$; квадратные скобки используй только внутри формул, " +
	"не используй \\(...\\), \\[...\\] и сырые окружения вне формул."

const taskSolutionJSONFallbackInstruction = "\n\nВерни только JSON без пояснений и без markdown-обёртки " +
	"с полями answer и solution."

// GenerateTaskSolution генерирует эталонное решение задания по активному
// шаблону из БД. Системная и пользовательская части рендерятся один раз,
// чтобы значения формы не интерпретировались как новые плейсхолдеры.
// Модель возвращает JSON с отдельными полями answer и solution: ответ
// вставляется в форму отдельно от текста решения.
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
	if len(in.Images) > 0 && !resolved.Model.SupportsImages {
		return nil, fmt.Errorf(
			"%w: включите признак «Поддерживает изображения» у модели %q и назначьте её операции %s",
			ErrImagesUnsupported, resolved.Model.ModelName, TemplateGenerateTaskSolution,
		)
	}
	template, err := s.repo.GetActiveTemplate(ctx, s.db, TemplateGenerateTaskSolution, in.Subject, in.AnswerKind)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, fmt.Errorf("%w: нет активного шаблона %s", ErrNotConfigured, TemplateGenerateTaskSolution)
		}
		return nil, err
	}

	values := taskSolutionPromptValues(in)
	userMessage := Message{Role: "user", Content: renderPrompt(template.UserPrompt, values)}
	for _, image := range in.Images {
		userMessage.Images = append(userMessage.Images, Image{
			Source: image.Source, MediaType: image.MediaType, Data: image.Data,
		})
	}
	messages := []Message{
		{Role: "system", Content: renderPrompt(template.SystemPrompt, values)},
		userMessage,
	}
	if correction := strings.TrimSpace(in.Correction); correction != "" {
		messages[1].Content = strings.TrimSpace(messages[1].Content) +
			fmt.Sprintf(taskSolutionCorrectionInstruction, correction)
	}
	payload := marshalMessages(messages)

	started := s.clock.Now()
	jsonMode := true
	fallbackTried := false
	var (
		lastResponse string
		lastResult   ChatResult
		lastErr      error
		answer       string
		solution     string
	)
	for {
		chat, callErr := s.client.Chat(ctx, chatParams(resolved), messages, jsonMode)
		if callErr != nil {
			var clientErr *ClientError
			if errors.As(callErr, &clientErr) && clientErr.UnsupportedJSON && !fallbackTried {
				fallbackTried = true
				jsonMode = false
				messages[0].Content += taskSolutionJSONFallbackInstruction
				continue
			}
			lastErr = callErr
			break
		}
		lastResult = chat
		lastResponse = chat.Content
		if strings.TrimSpace(chat.Content) == "" {
			lastErr = fmt.Errorf("%w: модель вернула пустой ответ", ErrInvalid)
			break
		}
		parsedAnswer, parsedSolution, parseErr := parseTaskSolutionResponse(chat.Content)
		if parseErr != nil {
			lastErr = parseErr
			break
		}
		answer, solution = parsedAnswer, parsedSolution
		break
	}

	latency := int(s.clock.Now().Sub(started).Milliseconds())
	status := RequestSuccess
	errorText := ""
	if lastErr != nil {
		status = RequestError
		errorText = lastErr.Error()
	}
	s.saveRequest(ctx, TemplateGenerateTaskSolution, resolved.Model, in.UserID, template, payload, lastResponse, status, errorText, lastResult, latency)

	if lastErr != nil {
		var clientErr *ClientError
		if errors.As(lastErr, &clientErr) {
			if clientErr.Timeout {
				return nil, fmt.Errorf("%w: провайдер не ответил за %s: %w", ErrTimeout, s.cfg.Timeout, lastErr)
			}
			return nil, fmt.Errorf("сгенерировать решение задания: %w", lastErr)
		}
		if errors.Is(lastErr, errInvalidResponse) {
			return nil, fmt.Errorf("%w: модель вернула некорректный ответ", ErrInvalid)
		}
		return nil, lastErr
	}

	return &GenerateTaskSolutionResult{
		Answer:          answer,
		Content:         solution,
		Model:           resolved.Model.ModelName,
		TemplateID:      template.ID,
		TemplateVersion: template.Version,
	}, nil
}

func parseTaskSolutionResponse(raw string) (string, string, error) {
	cleaned := stripCodeFence(raw)
	var parsed struct {
		Answer   json.RawMessage `json:"answer"`
		Solution json.RawMessage `json:"solution"`
	}
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		return "", "", fmt.Errorf("%w: некорректный JSON", errInvalidResponse)
	}
	answer := strings.TrimSpace(string(parsed.Answer))
	if answer == "" || answer == "null" {
		return "", "", fmt.Errorf("%w: не указан answer", errInvalidResponse)
	}
	var answerText string
	if err := json.Unmarshal(parsed.Answer, &answerText); err == nil {
		answer = strings.TrimSpace(answerText)
	}
	if answer == "" || answer == "null" {
		return "", "", fmt.Errorf("%w: не указан answer", errInvalidResponse)
	}
	var solution string
	if err := json.Unmarshal(parsed.Solution, &solution); err != nil {
		return "", "", fmt.Errorf("%w: некорректный solution", errInvalidResponse)
	}
	solution = strings.TrimSpace(solution)
	if solution == "" {
		return "", "", fmt.Errorf("%w: не указан solution", errInvalidResponse)
	}

	return answer, solution, nil
}

func taskSolutionPromptValues(in GenerateTaskSolutionInput) map[string]string {
	options := make([]string, 0, len(in.Options))
	for _, option := range in.Options {
		if option = strings.TrimSpace(redactPII(option)); option != "" {
			options = append(options, option)
		}
	}
	kimTitle := valueOrNotSpecified(in.KimTitle)

	return map[string]string{
		"track":           in.TrackTitle,
		"subject":         in.SubjectTitle,
		"exam_year":       in.ExamYear,
		"grade":           in.Grade,
		"topic_path":      in.TopicPath,
		"kim_number":      strconv.Itoa(in.KimNumber),
		"kim_title":       kimTitle,
		"kim_description": valueOrNotSpecified(in.KimDescription),
		"kim_part":        strconv.Itoa(in.KimPart),
		"kim_answer_type": in.KimAnswerType,
		"difficulty":      in.Difficulty,
		"statement":       redactPII(in.StatementMD),
		"attached_images": taskSolutionAttachedImages(in.Images),
		"options":         taskOptionsPrompt(options),
		"answer_display":  redactPII(in.AnswerDisplay),
		"answer_rules":    in.AnswerRules,
	}
}

func taskSolutionAttachedImages(images []GenerateTaskSolutionImage) string {
	if len(images) == 0 {
		return "Изображения не приложены"
	}
	parts := make([]string, 0, len(images))
	for index, image := range images {
		placement := strings.TrimSpace(image.Placement)
		if placement == "" {
			placement = "условие"
		}
		parts = append(parts, fmt.Sprintf("рисунок %d — %s", index+1, placement))
	}

	return strings.Join(parts, "; ")
}
