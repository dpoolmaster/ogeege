// Package ai реализует единый клиент AI-провайдера, версионируемые шаблоны
// промптов, валидацию структурированного ответа, журнал и суточную статистику.
package ai

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// TemplateStatus — статус версии шаблона промпта.
type TemplateStatus string

const (
	TemplateActive   TemplateStatus = "active"
	TemplateDraft    TemplateStatus = "draft"
	TemplateArchived TemplateStatus = "archived"
)

// RequestStatus — статус обращения к провайдеру.
type RequestStatus string

const (
	RequestSuccess RequestStatus = "success"
	RequestError   RequestStatus = "error"
)

// Valid сообщает, известен ли статус обращения.
func (s RequestStatus) Valid() bool {
	return s == RequestSuccess || s == RequestError
}

// Коды шаблонов промптов.
const (
	TemplateCheckExtended   = "check_extended_answer"
	TemplateExplainError    = "explain_error"
	TemplateSessionSummary  = "session_summary"
	TemplatePlanComment     = "plan_comment"
	TemplateForecastComment = "forecast_comment"
	TemplateSuggestAnswer   = "suggest_short_answer"
)

// KindGenerateText — вид запроса журнала для генерации текста по готовому промпту.
const KindGenerateText = "generate_text"

// DegradeReason — причина деградации без автоматической проверки.
type DegradeReason string

const (
	DegradeDisabled    DegradeReason = "disabled"
	DegradeBudget      DegradeReason = "budget"
	DegradeProvider    DegradeReason = "provider"
	DegradeNoReference DegradeReason = "no_reference"
	DegradeTemplate    DegradeReason = "template"
	DegradeInvalid     DegradeReason = "invalid_response"
)

// Ошибки модуля ai.
var (
	ErrNotFound = errors.New("данные не найдены")
	ErrConflict = errors.New("конфликт данных")
	ErrInvalid  = errors.New("некорректные данные")
	// ErrDisabled сообщает, что AI-контур отключён конфигурацией.
	ErrDisabled = errors.New("AI отключён")
	// ErrBudgetExhausted сообщает, что дневной лимит стоимости исчерпан.
	ErrBudgetExhausted = errors.New("дневной лимит стоимости AI исчерпан")
	// ErrTimeout сообщает, что провайдер не ответил за отведённое время.
	ErrTimeout = errors.New("истёк таймаут AI")
)

// Template — версия шаблона промпта.
type Template struct {
	ID             uuid.UUID
	Code           string
	Subject        string
	AnswerKind     string
	Version        int
	SystemPrompt   string
	UserPrompt     string
	ResponseSchema json.RawMessage
	Status         TemplateStatus
	CreatedBy      *uuid.UUID
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Request — запись журнала обращения к AI-провайдеру.
type Request struct {
	ID              uuid.UUID
	Kind            string
	UserID          *uuid.UUID
	TemplateID      *uuid.UUID
	TemplateVersion int
	Model           string
	Payload         json.RawMessage
	Response        string
	Status          RequestStatus
	ErrorText       string
	TokensIn        int
	TokensOut       int
	Cost            float64
	LatencyMS       int
	CreatedAt       time.Time
}

// CriterionScore — балл по критерию рубрики.
type CriterionScore struct {
	Code   string  `json:"code"`
	Points float64 `json:"points"`
}

// Review — черновик проверки развёрнутого ответа.
type Review struct {
	ID              uuid.UUID
	AnswerID        uuid.UUID
	RequestID       *uuid.UUID
	TemplateID      *uuid.UUID
	TemplateVersion int
	Model           string
	Verdict         string
	AwardedPoints   float64
	MaxPoints       float64
	Confidence      float64
	NeedsHuman      bool
	Criteria        []CriterionScore
	Comment         string
	Recommendations string
	RawResponse     string
	CreatedAt       time.Time
}

// UsageDaily — суточная агрегированная статистика.
type UsageDaily struct {
	Day       time.Time
	Requests  int
	TokensIn  int
	TokensOut int
	Cost      float64
	Errors    int
}

// RubricCriterion — критерий рубрики, передаваемый модели.
type RubricCriterion struct {
	Code        string
	Description string
	MaxPoints   float64
}

// ExtendedCheckInput — данные для проверки развёрнутого ответа.
type ExtendedCheckInput struct {
	UserID              uuid.UUID
	AnswerID            uuid.UUID
	Subject             string
	AnswerKind          string
	StatementMD         string
	ReferenceSolutionMD string
	Answer              string
	MaxPoints           float64
	Criteria            []RubricCriterion
}

// ExtendedCheckResult — результат проверки развёрнутого ответа.
type ExtendedCheckResult struct {
	ReviewID        uuid.UUID
	Verdict         string
	AwardedPoints   float64
	MaxPoints       float64
	Confidence      float64
	NeedsHuman      bool
	Criteria        []CriterionScore
	Comment         string
	Recommendations string
	TemplateID      *uuid.UUID
	TemplateVersion int
	Model           string
	Degraded        bool
	DegradeReason   DegradeReason
}

// ExplainInput — данные для объяснения ошибки.
type ExplainInput struct {
	UserID        uuid.UUID
	Subject       string
	StatementMD   string
	Answer        string
	CorrectAnswer string
}

// SummaryInput — данные для разбора сессии.
type SummaryInput struct {
	UserID       uuid.UUID
	Subject      string
	PrimaryScore float64
	MaxScore     float64
	WeakTopics   []string
	StrongTopics []string
}

// ForecastCommentInput — числа прогноза и приоритетные темы для комментария.
// Идентификатор ученика нужен только для журнала и не попадает в промпт.
type ForecastCommentInput struct {
	UserID          uuid.UUID
	Subject         string
	ExpectedPrimary float64
	MaxPrimary      float64
	TestScore       *int
	Grade           *int
	IntervalLow     float64
	IntervalHigh    float64
	LowConfidence   bool
	PriorityTopics  []string
}

// TemplateInput — данные новой версии шаблона.
type TemplateInput struct {
	Code           string
	Subject        string
	AnswerKind     string
	SystemPrompt   string
	UserPrompt     string
	ResponseSchema json.RawMessage
	CreatedBy      *uuid.UUID
}

// RequestFilter — фильтр журнала обращений к AI-провайдеру.
type RequestFilter struct {
	Page     int
	PageSize int
	Kind     string
	Status   *RequestStatus
	From     *time.Time
	To       *time.Time
}

// UsageFilter — диапазон суточной статистики.
type UsageFilter struct {
	From time.Time
	To   time.Time
}

// TemplateFilter — фильтр списка шаблонов.
type TemplateFilter struct {
	Code   string
	Status *TemplateStatus
	Limit  int
}

// TestTemplateInput — данные тестового запуска шаблона.
type TestTemplateInput struct {
	StatementMD         string
	ReferenceSolutionMD string
	Answer              string
	MaxPoints           float64
	Criteria            []RubricCriterion
}

// GenerateTextResult — результат генерации текста по готовому промпту.
type GenerateTextResult struct {
	Content string
	Model   string
}
