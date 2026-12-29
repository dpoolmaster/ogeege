// Package ai реализует единый клиент AI-провайдера, версионируемые шаблоны
// промптов, валидацию структурированного ответа, журнал и суточную статистику.
package ai

import (
	"encoding/json"
	"errors"
	"fmt"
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

// Коды операций AI и шаблонов промптов.
const (
	TemplateCheckExtended              = "check_extended_answer"
	TemplateExplainError               = "explain_error"
	TemplateSessionSummary             = "session_summary"
	TemplatePlanComment                = "plan_comment"
	TemplateForecastComment            = "forecast_comment"
	TemplateSuggestAnswer              = "suggest_short_answer"
	TemplateGenerateTheory             = "generate_theory"
	TemplateGenerateSubtopics          = "generate_subtopics"
	TemplateGenerateIllustration       = "generate_illustration"
	TemplateDetermineTaskTopic         = "determine_task_topic"
	TemplateDetermineTaskTopicBranch   = "determine_task_topic_branch"
	TemplateDetermineTaskTopicSubtopic = "determine_task_topic_subtopic"
	TemplateDetermineTaskKim           = "determine_task_kim"
	TemplateGenerateTaskSolution       = "generate_task_solution"
)

// Operations возвращает фиксированный список операций AI в порядке объявления.
func Operations() []string {
	return []string{
		TemplateCheckExtended,
		TemplateExplainError,
		TemplateSessionSummary,
		TemplatePlanComment,
		TemplateForecastComment,
		TemplateSuggestAnswer,
		TemplateGenerateTheory,
		TemplateGenerateSubtopics,
		TemplateGenerateIllustration,
		TemplateDetermineTaskTopic,
		TemplateDetermineTaskTopicBranch,
		TemplateDetermineTaskTopicSubtopic,
		TemplateDetermineTaskKim,
		TemplateGenerateTaskSolution,
	}
}

// ValidOperation сообщает, входит ли код в фиксированный список операций.
func ValidOperation(operation string) bool {
	for _, item := range Operations() {
		if item == operation {
			return true
		}
	}

	return false
}

// Status — статус провайдера или модели каталога.
type Status string

const (
	StatusActive   Status = "active"
	StatusDisabled Status = "disabled"
)

// Valid сообщает, известен ли статус каталога.
func (s Status) Valid() bool {
	return s == StatusActive || s == StatusDisabled
}

// RouteRole — роль маршрутизации операций к моделям.
type RouteRole string

const (
	RoleStandard RouteRole = "standard"
	RoleComplex  RouteRole = "complex"
	RoleImage    RouteRole = "image"
)

// Valid сообщает, известна ли роль маршрута.
func (r RouteRole) Valid() bool {
	return r == RoleStandard || r == RoleComplex || r == RoleImage
}

// RouteRoles возвращает три роли маршрутов в порядке объявления.
func RouteRoles() []RouteRole {
	return []RouteRole{RoleStandard, RoleComplex, RoleImage}
}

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
	// ErrNotConfigured сообщает, что для роли standard нет активной модели.
	ErrNotConfigured = errors.New("AI не настроен")
	// ErrImagesUnsupported сообщает, что модель не поддерживает изображения.
	ErrImagesUnsupported = errors.New("модель не поддерживает изображения")
)

// ValidationError возвращает ошибку проверки поля ввода.
type ValidationError struct {
	Field   string
	Message string
}

// Error возвращает текст ошибки.
func (e *ValidationError) Error() string {
	if e.Field == "" {
		return e.Message
	}

	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

// Is сохраняет совместимость с errors.Is(err, ErrInvalid).
func (e *ValidationError) Is(target error) bool {
	return target == ErrInvalid
}

func invalidField(field, message string) error {
	return &ValidationError{Field: field, Message: message}
}

// RelatedObject описывает связанные данные, мешающие изменению каталога.
type RelatedObject struct {
	Kind string
	Name string
	ID   uuid.UUID
}

// DeleteConflictError сообщает, что запись каталога используется связанными данными.
type DeleteConflictError struct {
	Message string
	Related []RelatedObject
}

// Error возвращает текст ошибки.
func (e *DeleteConflictError) Error() string {
	return e.Message
}

// Is сохраняет совместимость с errors.Is(err, ErrConflict).
func (e *DeleteConflictError) Is(target error) bool {
	return target == ErrConflict
}

// Provider — провайдер OpenAI-совместимого endpoint. Ключ хранится только
// внутри модуля ai и не попадает в это представление.
type Provider struct {
	ID        uuid.UUID
	Name      string
	BaseURL   string
	HasAPIKey bool
	Status    Status
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Model — модель AI-провайдера.
type Model struct {
	ID              uuid.UUID
	ProviderID      uuid.UUID
	DisplayName     string
	ModelName       string
	Temperature     float64
	MaxTokens       int
	CostPer1KTokens float64
	SupportsImages  bool
	Status          Status
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// ModelRoute — назначение модели роли маршрута.
type ModelRoute struct {
	Role    RouteRole
	ModelID *uuid.UUID
}

// OperationRoute — роль маршрута операции AI.
type OperationRoute struct {
	Operation string
	Role      RouteRole
}

// ResolvedModel — выбранная модель и провайдер для вызова AI.
// APIKey не сериализуется и используется только при обращении к провайдеру.
type ResolvedModel struct {
	Role     RouteRole
	Model    Model
	Provider Provider
	APIKey   string
}

// ProviderInput — данные создания или изменения провайдера.
// При изменении пустой APIKey сохраняет прежний ключ.
type ProviderInput struct {
	Name    string
	BaseURL string
	APIKey  string
}

// ModelInput — данные создания или изменения модели.
type ModelInput struct {
	ProviderID      uuid.UUID
	DisplayName     string
	ModelName       string
	Temperature     float64
	MaxTokens       int
	CostPer1KTokens float64
	SupportsImages  bool
}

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

// TaskTopicCandidate — подтема, которую модель может предложить в качестве темы задания.
type TaskTopicCandidate struct {
	Code          string
	Title         string
	ParentContext string
}

// DetermineTaskTopicInput — данные задания и каталог кандидатов для определения темы.
type DetermineTaskTopicInput struct {
	UserID              uuid.UUID
	Subject             string
	AnswerKind          string
	TrackTitle          string
	ExamYear            int
	KimNumber           int
	KimAnswerType       string
	KimDescription      string
	StatementMD         string
	Options             []string
	AnswerDisplay       string
	ReferenceSolutionMD string
	Difficulty          string
	Source              string
	SectionCode         string
	SectionTitle        string
	Candidates          []TaskTopicCandidate
}

// DetermineTaskTopicResult — результат определения темы задания.
type DetermineTaskTopicResult struct {
	TopicCode       string
	Model           string
	TemplateID      uuid.UUID
	TemplateVersion int
}

// DetermineTaskKimBranchNode — узел ветки ФОП для выбора КИМ моделью.
type DetermineTaskKimBranchNode struct {
	Depth int
	Text  string
}

// DetermineTaskKimBranch — ветка ФОП от целевого элемента и номера КИМ,
// в которые эта ветка входит.
type DetermineTaskKimBranch struct {
	ContentCode string
	KimNumbers  []int
	Nodes       []DetermineTaskKimBranchNode
}

// DetermineTaskKimInput — данные задания и ветки ФОП с кандидатами КИМ.
type DetermineTaskKimInput struct {
	UserID              uuid.UUID
	Subject             string
	TrackTitle          string
	ExamYear            int
	KimAnswerType       string
	StatementMD         string
	Options             []string
	AnswerDisplay       string
	ReferenceSolutionMD string
	SectionCode         string
	SectionTitle        string
	TopicCode           string
	TopicTitle          string
	Branches            []DetermineTaskKimBranch
	KimDescriptions     map[int]string
}

// DetermineTaskKimResult — выбранные моделью ветка ФОП и номер КИМ.
type DetermineTaskKimResult struct {
	FopCode         string
	KimNumber       int
	Model           string
	TemplateID      uuid.UUID
	TemplateVersion int
}

// GenerateTaskSolutionImage — изображение условия или варианта ответа,
// прикладываемое к генерации эталонного решения. Номер рисунка определяется
// порядком в срезе (с 1).
type GenerateTaskSolutionImage struct {
	Placement string
	Source    string
	MediaType string
	Data      []byte
}

// GenerateTaskSolutionInput — человекочитаемые данные задания для генерации
// эталонного решения по активному шаблону из БД.
type GenerateTaskSolutionInput struct {
	UserID         uuid.UUID
	Subject        string
	AnswerKind     string
	TrackTitle     string
	SubjectTitle   string
	ExamYear       string
	Grade          string
	TopicPath      string
	KimNumber      int
	KimTitle       string
	KimDescription string
	KimPart        int
	KimAnswerType  string
	Difficulty     string
	StatementMD    string
	Options        []string
	Images         []GenerateTaskSolutionImage
	AnswerDisplay  string
	AnswerRules    string
	Correction     string
}

// GenerateTaskSolutionResult — результат генерации эталонного решения.
type GenerateTaskSolutionResult struct {
	Answer          string
	Content         string
	Model           string
	TemplateID      uuid.UUID
	TemplateVersion int
}
