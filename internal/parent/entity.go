// Package parent реализует привязку родителя к ученику: приглашение, приём
// приглашения, просмотр прогресса ребёнка, недельный отчёт и отзыв доступа.
package parent

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/progress"
)

// LinkStatus — состояние привязки родителя.
type LinkStatus string

const (
	LinkActive  LinkStatus = "active"
	LinkRevoked LinkStatus = "revoked"
)

// InviteStatus — состояние приглашения.
type InviteStatus string

const (
	InviteActive   InviteStatus = "active"
	InviteConsumed InviteStatus = "consumed"
	InviteExpired  InviteStatus = "expired"
	InviteReplaced InviteStatus = "replaced"
)

// InviteTTL — срок действия приглашения.
const InviteTTL = 7 * 24 * time.Hour

// Link — привязка родителя к ученику.
type Link struct {
	ID            uuid.UUID
	ParentUserID  uuid.UUID
	StudentUserID uuid.UUID
	Status        LinkStatus
	ConfirmedAt   *time.Time
	RevokedAt     *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Invite — одноразовое приглашение родителя. Хранится только хеш токена.
type Invite struct {
	ID            uuid.UUID
	StudentUserID uuid.UUID
	Email         string
	TokenHash     []byte
	Status        InviteStatus
	ExpiresAt     time.Time
	ConsumedAt    *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// ReportSettings — настройки недельных отчётов родителя по привязке.
type ReportSettings struct {
	ID           uuid.UUID
	LinkID       uuid.UUID
	ParentUserID uuid.UUID
	WeeklyEmail  bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// WeeklyReport — сохранённый недельный отчёт родителю.
type WeeklyReport struct {
	ID            uuid.UUID
	ParentUserID  uuid.UUID
	StudentUserID uuid.UUID
	WeekStart     time.Time
	Report        json.RawMessage
	CreatedAt     time.Time
}

// parentWeeklyReport — состав отчёта родителю. Не содержит ответов и условий.
type parentWeeklyReport struct {
	WeekStart     string                 `json:"week_start"`
	Tasks         int                    `json:"tasks"`
	Correct       int                    `json:"correct"`
	Seconds       int                    `json:"seconds"`
	Sessions      int                    `json:"sessions"`
	ChangedTopics []string               `json:"changed_topics"`
	Mocks         []progress.MockSummary `json:"mocks"`
	Forecast      progress.ForecastView  `json:"forecast"`
}

// ChildSummary — карточка ребёнка в кабинете родителя.
type ChildSummary struct {
	LinkID        uuid.UUID `json:"link_id"`
	StudentUserID uuid.UUID `json:"student_user_id"`
	StudentName   string    `json:"student_name"`
}

// ChildProgress — безопасный состав прогресса ребёнка: только агрегаты,
// освоение, пробники, статистика и прогноз. Ответы и условия заданий сюда не
// входят по построению.
type ChildProgress struct {
	LinkID        uuid.UUID              `json:"link_id"`
	StudentUserID uuid.UUID              `json:"student_user_id"`
	StudentName   string                 `json:"student_name"`
	HasData       bool                   `json:"has_data"`
	Today         progress.PeriodStats   `json:"today"`
	Week          progress.PeriodStats   `json:"week"`
	Topics        []progress.TopicRow    `json:"topics"`
	Mocks         []progress.MockSummary `json:"mocks"`
	Plan          *progress.PlanSummary  `json:"plan,omitempty"`
	Forecast      progress.ForecastView  `json:"forecast"`
}

// Ошибки модуля parent.
var (
	ErrNotFound      = errors.New("данные не найдены")
	ErrForbidden     = errors.New("доступ запрещён")
	ErrInvalidEmail  = errors.New("некорректный email")
	ErrInviteExpired = errors.New("приглашение истекло")
	ErrInviteUsed    = errors.New("приглашение уже использовано")
	ErrEmailMismatch = errors.New("email не совпадает с приглашением")
	ErrNoData        = errors.New("нет данных для отчёта")
)
