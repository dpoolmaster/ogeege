package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/config"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
)

// TxManager выполняет функцию в транзакции.
type TxManager interface {
	WithTx(ctx context.Context, fn func(q db.Querier) error) error
}

// Service реализует сценарии AI-проверки и управления шаблонами.
type Service struct {
	repo   Repository
	db     db.Querier
	tx     TxManager
	clock  clock.Clock
	client *Client
	cfg    config.AIConfig
	logger *slog.Logger
}

// NewService создаёт сервис ai.
func NewService(repo Repository, database db.Querier, tx TxManager, clk clock.Clock, client *Client, cfg config.AIConfig, logger *slog.Logger) *Service {
	return &Service{repo: repo, db: database, tx: tx, clock: clk, client: client, cfg: cfg, logger: logger}
}

// Enabled сообщает, включён ли AI.
func (s *Service) Enabled() bool {
	return s.cfg.Enabled && s.client != nil
}

// resolveModel выбирает активную модель по цепочке «операция → роль → модель»
// на каждом обращении, поэтому изменения каталога действуют без перезапуска.
func (s *Service) resolveModel(ctx context.Context, operation string) (*ResolvedModel, error) {
	resolved, err := s.repo.ResolveModelForOperation(ctx, s.db, operation)
	if err != nil {
		if errors.Is(err, ErrNotConfigured) || errors.Is(err, ErrNotFound) {
			return nil, fmt.Errorf("%w: назначьте активную модель роли standard в разделе «Модели AI»", ErrNotConfigured)
		}
		return nil, err
	}

	return resolved, nil
}

func chatParams(resolved *ResolvedModel) ChatParams {
	return ChatParams{
		BaseURL:     resolved.Provider.BaseURL,
		APIKey:      resolved.APIKey,
		Model:       resolved.Model.ModelName,
		Temperature: resolved.Model.Temperature,
		MaxTokens:   resolved.Model.MaxTokens,
	}
}

// GenerateText отправляет готовый промпт в модель одним пользовательским
// сообщением и возвращает текст ответа.
//
// Системное сообщение не добавляется, схема структурированного ответа не
// используется. При отключённом AI, ненастроенном маршруте или исчерпанном
// дневном бюджете возвращается явная ошибка: администратор ожидает результат
// в интерфейсе.
func (s *Service) GenerateText(ctx context.Context, operation, prompt string, userID uuid.UUID) (*GenerateTextResult, error) {
	if !s.Enabled() {
		return nil, fmt.Errorf("%w: генерация недоступна", ErrDisabled)
	}
	if !ValidOperation(operation) {
		return nil, fmt.Errorf("%w: неизвестная операция AI %q", ErrInvalid, operation)
	}
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return nil, fmt.Errorf("%w: промпт пуст", ErrInvalid)
	}
	if s.overBudget(ctx) {
		return nil, fmt.Errorf("%w: попробуйте позже", ErrBudgetExhausted)
	}
	resolved, err := s.resolveModel(ctx, operation)
	if err != nil {
		return nil, err
	}

	messages := []Message{{Role: "user", Content: prompt}}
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
	if callErr == nil && strings.TrimSpace(chat.Content) == "" {
		// Провайдер иногда возвращает успешный ответ без текста: весь лимит
		// токенов уходит на рассуждение. Пустая строка выглядела бы как
		// рабочий результат, поэтому такой ответ считается ошибкой запроса.
		status = RequestError
		errorText = "модель вернула пустой ответ"
	}
	s.saveRequest(ctx, operation, resolved.Model, userID, nil, payload, chat.Content, status, errorText, chat, latency)
	if callErr != nil {
		var clientErr *ClientError
		if errors.As(callErr, &clientErr) && clientErr.Timeout {
			return nil, fmt.Errorf("%w: провайдер не ответил за %s: %w", ErrTimeout, s.cfg.Timeout, callErr)
		}
		return nil, fmt.Errorf("сгенерировать текст: %w", callErr)
	}

	content := strings.TrimSpace(chat.Content)
	if content == "" {
		return nil, fmt.Errorf("%w: модель вернула пустой ответ", ErrInvalid)
	}

	return &GenerateTextResult{Content: content, Model: resolved.Model.ModelName}, nil
}

// CheckExtended проверяет развёрнутый ответ и возвращает черновик или признак ручной проверки.
func (s *Service) CheckExtended(ctx context.Context, in ExtendedCheckInput) (*ExtendedCheckResult, error) {
	result := &ExtendedCheckResult{MaxPoints: in.MaxPoints}
	if !s.Enabled() {
		return degraded(result, DegradeDisabled), nil
	}
	if strings.TrimSpace(in.ReferenceSolutionMD) == "" || len(in.Criteria) == 0 {
		return degraded(result, DegradeNoReference), nil
	}
	if s.overBudget(ctx) {
		return degraded(result, DegradeBudget), nil
	}
	resolved, err := s.resolveModel(ctx, TemplateCheckExtended)
	if err != nil {
		if errors.Is(err, ErrNotConfigured) {
			return degraded(result, DegradeDisabled), nil
		}
		return nil, err
	}
	result.Model = resolved.Model.ModelName
	if existing, err := s.repo.GetReviewByAnswer(ctx, s.db, in.AnswerID); err == nil {
		return reviewResult(existing), nil
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	template, err := s.repo.GetActiveTemplate(ctx, s.db, TemplateCheckExtended, in.Subject, in.AnswerKind)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return degraded(result, DegradeTemplate), nil
		}
		return nil, err
	}
	result.TemplateID = &template.ID
	result.TemplateVersion = template.Version

	messages := checkMessages(*template, in)
	parsed, chat, requestID, reason := s.runJSON(ctx, TemplateCheckExtended, resolved, in.UserID, *template, messages, in.MaxPoints, in.Criteria)
	if reason != "" {
		return degraded(result, reason), nil
	}

	review := &Review{
		AnswerID:        in.AnswerID,
		RequestID:       requestID,
		TemplateID:      &template.ID,
		TemplateVersion: template.Version,
		Model:           resolved.Model.ModelName,
		Verdict:         parsed.Verdict,
		AwardedPoints:   parsed.AwardedPoints,
		MaxPoints:       in.MaxPoints,
		Confidence:      parsed.Confidence,
		NeedsHuman:      parsed.NeedsHuman,
		Criteria:        parsed.Criteria,
		Comment:         parsed.Comment,
		Recommendations: parsed.Recommendations,
		RawResponse:     chat.Content,
		CreatedAt:       s.clock.Now(),
	}
	review.ID, err = ids.New()
	if err != nil {
		return nil, err
	}
	if err := s.repo.CreateReview(ctx, s.db, review); err != nil {
		if errors.Is(err, ErrConflict) {
			existing, getErr := s.repo.GetReviewByAnswer(ctx, s.db, in.AnswerID)
			if getErr != nil {
				return nil, getErr
			}
			return reviewResult(existing), nil
		}
		return nil, err
	}

	return reviewResult(review), nil
}

// ExplainError формирует объяснение ошибки; при деградации возвращает пустую строку.
func (s *Service) ExplainError(ctx context.Context, in ExplainInput) (string, error) {
	return s.optionalText(ctx, TemplateExplainError, in.UserID, in.Subject, "", map[string]string{
		"statement":      in.StatementMD,
		"answer":         in.Answer,
		"correct_answer": in.CorrectAnswer,
	})
}

// SessionSummary формирует разбор сессии; при деградации возвращает пустую строку.
func (s *Service) SessionSummary(ctx context.Context, in SummaryInput) (string, error) {
	return s.optionalText(ctx, TemplateSessionSummary, in.UserID, in.Subject, "", map[string]string{
		"primary_score": fmt.Sprintf("%g", in.PrimaryScore),
		"max_score":     fmt.Sprintf("%g", in.MaxScore),
		"weak_topics":   strings.Join(in.WeakTopics, ", "),
		"strong_topics": strings.Join(in.StrongTopics, ", "),
	})
}

// ForecastComment формирует необязательный комментарий к прогнозу балла.
// При отключённом AI, исчерпанном бюджете, ошибке провайдера или отсутствии
// активного шаблона возвращает пустую строку без ошибки.
func (s *Service) ForecastComment(ctx context.Context, in ForecastCommentInput) (string, error) {
	forecast := fmt.Sprintf(
		"первичный балл %.1f из %.0f, интервал %.1f–%.1f",
		in.ExpectedPrimary, in.MaxPrimary, in.IntervalLow, in.IntervalHigh,
	)
	if in.TestScore != nil {
		forecast += fmt.Sprintf(", тестовый балл %d", *in.TestScore)
	}
	if in.Grade != nil {
		forecast += fmt.Sprintf(", оценка %d", *in.Grade)
	}
	if in.LowConfidence {
		forecast += ", прогноз недостоверен"
	}
	if len(in.PriorityTopics) > 0 {
		forecast += "; приоритетные темы: " + strings.Join(in.PriorityTopics, ", ")
	}

	return s.optionalText(ctx, TemplateForecastComment, in.UserID, in.Subject, "", map[string]string{
		"forecast": forecast,
	})
}

func (s *Service) optionalText(ctx context.Context, code string, userID uuid.UUID, subject, answerKind string, values map[string]string) (string, error) {
	if !s.Enabled() || s.overBudget(ctx) {
		return "", nil
	}
	resolved, err := s.resolveModel(ctx, code)
	if err != nil {
		if errors.Is(err, ErrNotConfigured) {
			return "", nil
		}
		return "", err
	}
	for key, value := range values {
		values[key] = redactPII(value)
	}
	template, err := s.repo.GetActiveTemplate(ctx, s.db, code, subject, answerKind)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return "", nil
		}
		return "", err
	}
	messages := []Message{
		{Role: "system", Content: renderPrompt(template.SystemPrompt, values)},
		{Role: "user", Content: renderPrompt(template.UserPrompt, values)},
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
	s.saveRequest(ctx, code, resolved.Model, userID, template, payload, chat.Content, status, errorText, chat, latency)
	if callErr != nil {
		s.logger.Warn("AI-объяснение недоступно", "code", code, "error", callErr)
		return "", nil
	}

	return strings.TrimSpace(chat.Content), nil
}

// ListTemplates возвращает шаблоны с версиями.
func (s *Service) ListTemplates(ctx context.Context, filter TemplateFilter) ([]Template, error) {
	return s.repo.ListTemplates(ctx, s.db, filter)
}

// GetTemplate возвращает шаблон по идентификатору.
func (s *Service) GetTemplate(ctx context.Context, id uuid.UUID) (*Template, error) {
	return s.repo.GetTemplate(ctx, s.db, id)
}

// CreateTemplateVersion создаёт черновик новой версии шаблона.
func (s *Service) CreateTemplateVersion(ctx context.Context, in TemplateInput) (*Template, error) {
	code := strings.TrimSpace(in.Code)
	if code == "" {
		return nil, fmt.Errorf("%w: код шаблона обязателен", ErrInvalid)
	}
	if strings.TrimSpace(in.SystemPrompt) == "" || strings.TrimSpace(in.UserPrompt) == "" {
		return nil, fmt.Errorf("%w: системная и пользовательская части промпта обязательны", ErrInvalid)
	}
	schema := in.ResponseSchema
	if len(schema) > 0 && !json.Valid(schema) {
		return nil, fmt.Errorf("%w: схема ответа должна быть корректным JSON", ErrInvalid)
	}
	if len(schema) == 0 {
		schema = json.RawMessage(`{}`)
	}

	latest, err := s.repo.LatestTemplateVersion(ctx, s.db, code)
	if err != nil {
		return nil, err
	}
	id, err := ids.New()
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	template := &Template{
		ID:             id,
		Code:           code,
		Subject:        strings.TrimSpace(in.Subject),
		AnswerKind:     strings.TrimSpace(in.AnswerKind),
		Version:        latest + 1,
		SystemPrompt:   in.SystemPrompt,
		UserPrompt:     in.UserPrompt,
		ResponseSchema: schema,
		Status:         TemplateDraft,
		CreatedBy:      in.CreatedBy,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.repo.CreateTemplate(ctx, s.db, template); err != nil {
		return nil, err
	}

	return template, nil
}

// ActivateTemplate делает версию единственной активной для кода.
func (s *Service) ActivateTemplate(ctx context.Context, id uuid.UUID) (*Template, error) {
	template, err := s.repo.GetTemplate(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		if err := s.repo.ArchiveActiveTemplates(ctx, q, template.Code, now); err != nil {
			return err
		}
		return s.repo.SetTemplateStatus(ctx, q, template.ID, TemplateActive, now)
	}); err != nil {
		return nil, err
	}
	template.Status = TemplateActive
	template.UpdatedAt = now

	return template, nil
}

// TestTemplate выполняет тестовый запуск выбранной версии без изменения действующего шаблона.
func (s *Service) TestTemplate(ctx context.Context, id uuid.UUID, in TestTemplateInput) (*ExtendedCheckResult, error) {
	if !s.Enabled() {
		return nil, errors.New("AI выключен: тестовый запуск недоступен")
	}
	template, err := s.repo.GetTemplate(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	resolved, err := s.resolveModel(ctx, TemplateCheckExtended)
	if err != nil {
		return nil, err
	}
	messages := checkMessages(*template, ExtendedCheckInput{
		StatementMD:         in.StatementMD,
		ReferenceSolutionMD: in.ReferenceSolutionMD,
		Answer:              in.Answer,
		MaxPoints:           in.MaxPoints,
		Criteria:            in.Criteria,
	})
	parsed, _, _, reason := s.runJSON(ctx, TemplateCheckExtended, resolved, uuid.Nil, *template, messages, in.MaxPoints, in.Criteria)
	if reason != "" {
		return nil, fmt.Errorf("тестовый запуск не удался: %s", reason)
	}

	return &ExtendedCheckResult{
		Verdict:         parsed.Verdict,
		AwardedPoints:   parsed.AwardedPoints,
		MaxPoints:       in.MaxPoints,
		Confidence:      parsed.Confidence,
		NeedsHuman:      parsed.NeedsHuman,
		Criteria:        parsed.Criteria,
		Comment:         parsed.Comment,
		Recommendations: parsed.Recommendations,
		TemplateID:      &template.ID,
		TemplateVersion: template.Version,
		Model:           resolved.Model.ModelName,
	}, nil
}

// Usage возвращает суточную статистику.
func (s *Service) Usage(ctx context.Context) (*UsageDaily, error) {
	return s.repo.GetUsage(ctx, s.db, dayOf(s.clock.Now()))
}

func (s *Service) runJSON(ctx context.Context, kind string, resolved *ResolvedModel, userID uuid.UUID, template Template, messages []Message, maxPoints float64, criteria []RubricCriterion) (modelResponse, ChatResult, *uuid.UUID, DegradeReason) {
	started := s.clock.Now()
	jsonMode := true
	fallbackTried := false
	var (
		lastResponse string
		lastResult   ChatResult
		lastErr      error
	)
	const attempts = 3

	for attempt := 0; attempt < attempts; attempt++ {
		chat, err := s.client.Chat(ctx, chatParams(resolved), messages, jsonMode)
		if err != nil {
			var clientErr *ClientError
			if errors.As(err, &clientErr) && clientErr.UnsupportedJSON && !fallbackTried {
				fallbackTried = true
				jsonMode = false
				messages[0].Content += "\n\nВерни только JSON без пояснений и без markdown."
				continue
			}
			lastErr = err
			break
		}
		lastResult = chat
		lastResponse = chat.Content

		parsed, parseErr := parseModelResponse(chat.Content, maxPoints, criteria)
		if parseErr == nil {
			payload := marshalMessages(messages)
			requestID := s.saveRequest(ctx, kind, resolved.Model, userID, &template, payload, chat.Content, RequestSuccess, "", chat, int(s.clock.Now().Sub(started).Milliseconds()))
			return parsed, chat, requestID, ""
		}
		lastErr = parseErr
		if attempt+1 < attempts {
			continue
		}
	}

	payload := marshalMessages(messages)
	errorText := "неизвестная ошибка"
	reason := DegradeInvalid
	if lastErr != nil {
		errorText = lastErr.Error()
		var clientErr *ClientError
		if errors.As(lastErr, &clientErr) {
			reason = DegradeProvider
		}
	}
	s.saveRequest(ctx, kind, resolved.Model, userID, &template, payload, lastResponse, RequestError, errorText, lastResult, int(s.clock.Now().Sub(started).Milliseconds()))

	return modelResponse{}, lastResult, nil, reason
}

func (s *Service) saveRequest(ctx context.Context, kind string, model Model, userID uuid.UUID, template *Template, payload []byte, response string, status RequestStatus, errorText string, chat ChatResult, latency int) *uuid.UUID {
	id, err := ids.New()
	if err != nil {
		s.logger.Error("не удалось создать идентификатор запроса AI", "error", err)
		return nil
	}
	var user *uuid.UUID
	if userID != uuid.Nil {
		user = &userID
	}
	var templateID *uuid.UUID
	version := 0
	if template != nil {
		templateID = &template.ID
		version = template.Version
	}
	cost := float64(chat.TokensIn+chat.TokensOut) / 1000 * model.CostPer1KTokens
	request := &Request{
		ID:              id,
		Kind:            kind,
		UserID:          user,
		TemplateID:      templateID,
		TemplateVersion: version,
		Model:           model.ModelName,
		Payload:         payload,
		Response:        response,
		Status:          status,
		ErrorText:       errorText,
		TokensIn:        chat.TokensIn,
		TokensOut:       chat.TokensOut,
		Cost:            cost,
		LatencyMS:       latency,
		CreatedAt:       s.clock.Now(),
	}
	if err := s.repo.CreateRequest(ctx, s.db, request); err != nil {
		s.logger.Error("не удалось записать журнал AI", "error", err, "kind", kind)
	}
	if err := s.repo.UpsertUsage(ctx, s.db, dayOf(s.clock.Now()), chat.TokensIn, chat.TokensOut, cost, status == RequestError); err != nil {
		s.logger.Error("не удалось обновить суточную статистику AI", "error", err)
	}

	return &id
}

func (s *Service) overBudget(ctx context.Context) bool {
	if s.cfg.DailyBudget <= 0 {
		return false
	}
	usage, err := s.repo.GetUsage(ctx, s.db, dayOf(s.clock.Now()))
	if err != nil {
		s.logger.Warn("не удалось прочитать суточную статистику AI", "error", err)
		return false
	}

	return usage.Cost >= s.cfg.DailyBudget
}

func checkMessages(template Template, in ExtendedCheckInput) []Message {
	values := map[string]string{
		"statement":   redactPII(in.StatementMD),
		"answer":      redactPII(in.Answer),
		"reference":   redactPII(in.ReferenceSolutionMD),
		"criteria":    criteriaPrompt(in.Criteria),
		"max_points":  fmt.Sprintf("%g", in.MaxPoints),
		"subject":     in.Subject,
		"answer_kind": in.AnswerKind,
	}

	return []Message{
		{Role: "system", Content: renderPrompt(template.SystemPrompt, values)},
		{Role: "user", Content: renderPrompt(template.UserPrompt, values)},
	}
}

func degraded(result *ExtendedCheckResult, reason DegradeReason) *ExtendedCheckResult {
	result.NeedsHuman = true
	result.Degraded = true
	result.DegradeReason = reason

	return result
}

func reviewResult(review *Review) *ExtendedCheckResult {
	return &ExtendedCheckResult{
		ReviewID:        review.ID,
		Verdict:         review.Verdict,
		AwardedPoints:   review.AwardedPoints,
		MaxPoints:       review.MaxPoints,
		Confidence:      review.Confidence,
		NeedsHuman:      review.NeedsHuman,
		Criteria:        review.Criteria,
		Comment:         review.Comment,
		Recommendations: review.Recommendations,
		TemplateID:      review.TemplateID,
		TemplateVersion: review.TemplateVersion,
		Model:           review.Model,
	}
}

type journalMessage struct {
	Role    string         `json:"role"`
	Content string         `json:"content"`
	Images  []journalImage `json:"images,omitempty"`
}

type journalImage struct {
	Source    string `json:"source,omitempty"`
	MediaType string `json:"media_type"`
	Size      int    `json:"size"`
}

// marshalMessages сериализует сообщения для журнала AI: base64-содержимое
// изображений заменяется метаданными (источник, тип, размер).
func marshalMessages(messages []Message) []byte {
	sanitized := make([]journalMessage, 0, len(messages))
	for _, message := range messages {
		entry := journalMessage{Role: message.Role, Content: message.Content}
		for _, image := range message.Images {
			entry.Images = append(entry.Images, journalImage{
				Source:    image.Source,
				MediaType: strings.ToLower(strings.TrimSpace(image.MediaType)),
				Size:      len(image.Data),
			})
		}
		sanitized = append(sanitized, entry)
	}
	payload, err := json.Marshal(sanitized)
	if err != nil {
		return []byte(`[]`)
	}

	return payload
}

func dayOf(now time.Time) time.Time {
	utc := now.UTC()

	return time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
}

// OverBudget сообщает, исчерпан ли дневной бюджет AI-контура.
func (s *Service) OverBudget(ctx context.Context) bool {
	return s.overBudget(ctx)
}

// SuggestShortAnswer предлагает кандидата ответа задания части 1.
// Второй результат — признак деградации (AI выключен, бюджет исчерпан или
// провайдер недоступен): в этом случае конвейер ставится на паузу.
func (s *Service) SuggestShortAnswer(ctx context.Context, statementMD string) (string, bool, error) {
	if !s.Enabled() {
		return "", true, nil
	}
	if s.overBudget(ctx) {
		return "", true, nil
	}
	resolved, err := s.resolveModel(ctx, TemplateSuggestAnswer)
	if err != nil {
		if errors.Is(err, ErrNotConfigured) {
			return "", true, nil
		}
		return "", false, err
	}
	template, err := s.repo.GetActiveTemplate(ctx, s.db, TemplateSuggestAnswer, "", "short")
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return "", true, nil
		}
		return "", false, err
	}

	values := map[string]string{"statement": redactPII(statementMD)}
	messages := []Message{
		{Role: "system", Content: renderPrompt(template.SystemPrompt, values)},
		{Role: "user", Content: renderPrompt(template.UserPrompt, values)},
	}
	payload := marshalMessages(messages)
	started := s.clock.Now()
	const attempts = 3
	jsonMode := true
	fallbackTried := false
	var (
		lastResponse string
		lastResult   ChatResult
		lastErr      error
	)
	for attempt := 0; attempt < attempts; attempt++ {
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
		answer, ok := parseSuggestedAnswer(chat.Content)
		if ok {
			s.saveRequest(ctx, TemplateSuggestAnswer, resolved.Model, uuid.Nil, template, payload, chat.Content, RequestSuccess, "", chat, int(s.clock.Now().Sub(started).Milliseconds()))
			return answer, false, nil
		}
		lastErr = errInvalidResponse
	}

	errorText := "неизвестная ошибка"
	if lastErr != nil {
		errorText = lastErr.Error()
	}
	s.saveRequest(ctx, TemplateSuggestAnswer, resolved.Model, uuid.Nil, template, payload, lastResponse, RequestError, errorText, lastResult, int(s.clock.Now().Sub(started).Milliseconds()))
	s.logger.Warn("AI не предложил ответ", "error", lastErr)

	// Некорректный ответ модели — не повод останавливать работу: элемент уйдёт
	// методисту. Пауза нужна только при недоступности провайдера.
	if errors.Is(lastErr, errInvalidResponse) {
		return "", false, nil
	}

	return "", true, nil
}

// ListRequests возвращает страницу журнала обращений к AI.
func (s *Service) ListRequests(ctx context.Context, filter RequestFilter) ([]Request, error) {
	return s.repo.ListRequests(ctx, s.db, filter)
}

// CountRequests возвращает число записей журнала обращений к AI по фильтру.
func (s *Service) CountRequests(ctx context.Context, filter RequestFilter) (int, error) {
	return s.repo.CountRequests(ctx, s.db, filter)
}

// UsageHistory возвращает суточную статистику за диапазон дней.
func (s *Service) UsageHistory(ctx context.Context, filter UsageFilter) ([]UsageDaily, error) {
	return s.repo.ListUsage(ctx, s.db, filter)
}

// UsageTotal возвращает суммарную стоимость AI за период.
func (s *Service) UsageTotal(ctx context.Context, from, to time.Time) (float64, error) {
	rows, err := s.UsageHistory(ctx, UsageFilter{From: from, To: to})
	if err != nil {
		return 0, err
	}

	total := 0.0
	for _, row := range rows {
		total += row.Cost
	}

	return total, nil
}
