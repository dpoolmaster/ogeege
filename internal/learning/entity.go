// Package learning реализует учебную цель, диагностику, освоение, карту пробелов
// и недельный план подготовки ученика.
package learning

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// PlanStatus — статус версии учебного плана.
type PlanStatus string

const (
	PlanActive     PlanStatus = "active"
	PlanSuperseded PlanStatus = "superseded"
)

// ItemStatus — статус пункта плана.
type ItemStatus string

const (
	ItemPending ItemStatus = "pending"
	ItemDone    ItemStatus = "done"
)

// SessionStatus — статус учебной сессии.
type SessionStatus string

const (
	SessionInProgress SessionStatus = "in_progress"
	SessionCompleted  SessionStatus = "completed"
)

// SessionItemStatus — статус элемента сессии.
type SessionItemStatus string

const (
	SessionItemPending  SessionItemStatus = "pending"
	SessionItemAnswered SessionItemStatus = "answered"
)

// Phase — фаза недели плана.
type Phase string

const (
	PhaseDiagnostics Phase = "diagnostics"
	PhaseBase        Phase = "base"
	PhasePractice    Phase = "practice"
	PhaseReview      Phase = "review"
)

// ItemKind — вид работы пункта плана.
type ItemKind string

const (
	KindDiagnostic ItemKind = "diagnostic"
	KindTheory     ItemKind = "theory"
	KindPractice   ItemKind = "practice"
	KindReview     ItemKind = "review"
)

const (
	// SessionKindDiagnostic — диагностическая сессия.
	SessionKindDiagnostic = "diagnostic"
	// SessionKindPractice — сессия тематической практики.
	SessionKindPractice = "practice"
	// SessionKindReview — сессия работы над ошибками.
	SessionKindReview = "review"
	// SessionKindMock — пробник.
	SessionKindMock = "mock"
)

// AnswerStatus — состояние проверки ответа.
type AnswerStatus string

const (
	AnswerSubmitted AnswerStatus = "submitted"
	AnswerChecked   AnswerStatus = "checked"
	AnswerPending   AnswerStatus = "pending"
	AnswerInReview  AnswerStatus = "in_review"
	AnswerAIChecked AnswerStatus = "ai_checked"
	AnswerReviewed  AnswerStatus = "reviewed"
	AnswerLocked    AnswerStatus = "locked"
)

// CriterionAward — балл по критерию рубрики в ответе ученика.
type CriterionAward struct {
	Code   string  `json:"code"`
	Points float64 `json:"points"`
}

// ResultStatus — состояние результата сессии.
type ResultStatus string

const (
	ResultFinal         ResultStatus = "final"
	ResultPendingReview ResultStatus = "pending_review"
	ResultPartial       ResultStatus = "partial"
)

// Plan — версия учебного плана.
type Plan struct {
	ID              uuid.UUID
	UserID          uuid.UUID
	ExamID          uuid.UUID
	ExamDate        time.Time
	TargetScore     int
	WeeklyMinutes   int
	Status          PlanStatus
	Version         int
	LastReplannedAt *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// Week — неделя плана.
type Week struct {
	ID        uuid.UUID
	PlanID    uuid.UUID
	WeekStart time.Time
	Phase     Phase
	Goals     json.RawMessage
}

// PlanItem — пункт плана.
type PlanItem struct {
	ID          uuid.UUID
	WeekID      uuid.UUID
	DayOfWeek   int
	Kind        ItemKind
	TopicID     *uuid.UUID
	KimNumberID *uuid.UUID
	TaskCount   int
	Status      ItemStatus
}

// Session — учебная сессия.
type Session struct {
	ID           uuid.UUID
	UserID       uuid.UUID
	ExamID       uuid.UUID
	ExamYearID   *uuid.UUID
	Kind         string
	VariantID    *uuid.UUID
	Status       SessionStatus
	StartedAt    time.Time
	DeadlineAt   *time.Time
	FinishedAt   *time.Time
	ScorePrimary *float64
	PlanItemID   *uuid.UUID
	CreatedAt    time.Time
}

// SessionItem — задание внутри сессии.
type SessionItem struct {
	ID           uuid.UUID
	SessionID    uuid.UUID
	Position     int
	TaskID       uuid.UUID
	TaskSnapshot json.RawMessage
	MaxPoints    float64
	Status       SessionItemStatus
}

// Answer — сохранённый ответ на элемент сессии.
type Answer struct {
	ID               uuid.UUID
	SessionItemID    uuid.UUID
	RawAnswer        string
	NormalizedAnswer string
	Status           AnswerStatus
	IsCorrect        *bool
	AwardedPoints    float64
	CheckKind        string
	CheckedAt        *time.Time
	Criteria         []CriterionAward
	ReviewComment    string
	Recommendations  string
	ReviewedAt       *time.Time
	CreatedAt        time.Time
}

// PendingExtendedAnswer объединяет ответ, элемент сессии и сессию для проверки части 2.
type PendingExtendedAnswer struct {
	Answer  Answer
	Item    SessionItem
	Session Session
}

// TopicMastery — освоение темы.
type TopicMastery struct {
	UserID          uuid.UUID
	TopicID         uuid.UUID
	Mastery         float64
	Attempts        int
	Correct         int
	IntervalDays    int
	Ease            float64
	LastPracticedAt *time.Time
	NextReviewAt    *time.Time
}

// KimMastery — освоение номера КИМ.
type KimMastery struct {
	UserID          uuid.UUID
	KimNumberID     uuid.UUID
	Mastery         float64
	Attempts        int
	Correct         int
	LastPracticedAt *time.Time
}

// SessionSummary — краткая запись сессии ученика для административного инспектора.
type SessionSummary struct {
	ID           uuid.UUID
	Kind         string
	Status       SessionStatus
	StartedAt    time.Time
	FinishedAt   *time.Time
	ScorePrimary *float64
	CreatedAt    time.Time
}

// TrialHistoryRow — строка выборки завершённых пробников.
type TrialHistoryRow struct {
	SessionID    uuid.UUID
	ExamID       uuid.UUID
	FinishedAt   time.Time
	PrimaryScore float64
	MaxScore     float64
	TestScore    *int
	Grade        *int
	ResultStatus string
}

// SessionResult — сохранённый результат сессии.
type SessionResult struct {
	SessionID     uuid.UUID
	PrimaryScore  float64
	MaxScore      float64
	TestScore     *int
	Grade         *int
	Status        ResultStatus
	ScaleSnapshot json.RawMessage
	Breakdown     json.RawMessage
}

// ScaleSnapshot — снимок применённой записи шкалы перевода.
type ScaleSnapshot struct {
	ExamYearID   uuid.UUID  `json:"exam_year_id"`
	PrimaryScore int        `json:"primary_score"`
	TestScore    int        `json:"test_score"`
	Grade        *int       `json:"grade,omitempty"`
	MinThreshold *int       `json:"min_threshold,omitempty"`
	Rows         []ScaleRow `json:"rows,omitempty"`
}

// ScaleRow — строка шкалы перевода, сохранённая на момент завершения сессии.
type ScaleRow struct {
	PrimaryScore int  `json:"primary_score"`
	TestScore    int  `json:"test_score"`
	Grade        *int `json:"grade,omitempty"`
}

// TaskSnapshot — неизменяемый снимок задания на момент старта сессии.
type TaskSnapshot struct {
	TaskID              uuid.UUID                 `json:"task_id"`
	Version             int                       `json:"version"`
	StatementMD         string                    `json:"statement_md"`
	AnswerSpec          json.RawMessage           `json:"answer_spec"`
	AnswerDisplay       string                    `json:"answer_display"`
	Difficulty          string                    `json:"difficulty"`
	KimNumberID         uuid.UUID                 `json:"kim_number_id"`
	TopicID             *uuid.UUID                `json:"topic_id,omitempty"`
	MaxPoints           float64                   `json:"max_points"`
	ReferenceSolutionMD string                    `json:"reference_solution_md,omitempty"`
	Rubric              []RubricCriterionSnapshot `json:"rubric,omitempty"`
	AutoCheckable       bool                      `json:"auto_checkable"`
	Attachments         []AttachmentSnapshot      `json:"attachments"`
	Options             []OptionSnapshot          `json:"options,omitempty"`
}

// RubricCriterionSnapshot — критерий рубрики в снимке задания.
type RubricCriterionSnapshot struct {
	Code        string  `json:"code"`
	Description string  `json:"description"`
	MaxPoints   float64 `json:"max_points"`
}

// OptionSnapshot — вариант ответа в снимке задания.
type OptionSnapshot struct {
	ID        uuid.UUID `json:"id"`
	Position  int       `json:"position"`
	ContentMD string    `json:"content_md"`
}

// AttachmentSnapshot — вложение задания в снимке.
type AttachmentSnapshot struct {
	Kind string `json:"kind"`
	URL  string `json:"url"`
	Alt  string `json:"alt"`
}

// Ошибки модуля learning.
var (
	ErrNotFound              = errors.New("данные не найдены")
	ErrConflict              = errors.New("конфликт данных")
	ErrForbidden             = errors.New("доступ запрещён")
	ErrNoGoal                = errors.New("учебная цель не задана")
	ErrExamPassed            = errors.New("дата экзамена уже прошла")
	ErrExamUnavailable       = errors.New("трек не найден или не опубликован")
	ErrInvalidExamDate       = errors.New("дата экзамена должна быть в будущем")
	ErrInvalidTargetScore    = errors.New("целевой балл должен быть от 0 до 100")
	ErrInvalidWeeklyMinutes  = errors.New("недельное время должно быть от 1 до 10080 минут")
	ErrInvalidExamCode       = errors.New("выберите учебный трек")
	ErrInsufficientContent   = errors.New("недостаточно опубликованных заданий для диагностики")
	ErrNoShortNumbers        = errors.New("в учебном году нет номеров с коротким ответом")
	ErrSessionCompleted      = errors.New("сессия уже завершена")
	ErrUnsupportedKind       = errors.New("вид сессии пока не поддерживается")
	ErrContentUnavailable    = errors.New("нет доступных заданий для сессии")
	ErrNoReviewTasks         = errors.New("нет заданий для повторения")
	ErrNoPlan                = errors.New("учебный план не найден")
	ErrInvalidSessionKind    = errors.New("поддерживается только диагностическая сессия")
	ErrResultNotReady        = errors.New("результат ещё не готов")
	ErrTrialUnavailable      = errors.New("пробник недоступен")
	ErrTrialExpired          = errors.New("время пробника истекло")
	ErrScaleUnavailable      = errors.New("шкала перевода недоступна")
	ErrAppealWindowClosed    = errors.New("срок апелляции истёк")
	ErrAppealExists          = errors.New("активная апелляция уже подана")
	ErrAnswerNotReviewed     = errors.New("ответ ещё не проверен")
	ErrInvalidCriteria       = errors.New("некорректная разбивка по критериям")
	ErrTrialLimitExceeded    = errors.New("бесплатный пробник уже использован")
	ErrPracticeLimitExceeded = errors.New("суточный лимит проверки практики исчерпан")
	ErrNotTheoryItem         = errors.New("пункт плана не является теорией")
)

// ValidationError описывает ошибку проверки поля.
type ValidationError struct {
	Field   string
	Message string
}

// Error возвращает текст ошибки.
func (e *ValidationError) Error() string {
	if e.Field == "" {
		return e.Message
	}

	return e.Field + ": " + e.Message
}

func invalid(field, message string) error {
	return &ValidationError{Field: field, Message: message}
}
