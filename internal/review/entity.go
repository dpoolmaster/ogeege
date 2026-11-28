// Package review реализует очередь ручной проверки развёрнутых ответов,
// решения методиста, апелляции и контроль срока реакции.
package review

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Kind — вид постановки работы в очередь.
type Kind string

const (
	KindLowConfidence Kind = "low_confidence"
	KindUnclear       Kind = "unclear"
	KindBudget        Kind = "budget"
	KindAIUnavailable Kind = "ai_unavailable"
	KindNoReference   Kind = "no_reference"
	KindAudit         Kind = "audit"
	KindAppeal        Kind = "appeal"
)

// Status — состояние работы в очереди.
type Status string

const (
	StatusPending  Status = "pending"
	StatusAssigned Status = "assigned"
	StatusInReview Status = "in_review"
	StatusDecided  Status = "decided"
	StatusExpired  Status = "expired"
	StatusReturned Status = "returned"
)

// Приоритеты видов постановки.
const (
	PriorityAppeal     = 100
	PriorityNeedsHuman = 50
	PriorityAudit      = 10
)

// Ошибки модуля review.
var (
	ErrNotFound  = errors.New("работа не найдена")
	ErrConflict  = errors.New("конфликт состояния работы")
	ErrForbidden = errors.New("доступ запрещён")
	ErrInvalid   = errors.New("некорректные данные")
)

// QueueItem — работа в очереди ручной проверки.
type QueueItem struct {
	ID         uuid.UUID
	Kind       Kind
	RefID      uuid.UUID
	Priority   int
	Status     Status
	AssigneeID *uuid.UUID
	Snapshot   json.RawMessage
	AIDraft    json.RawMessage
	MaxPoints  float64
	SLAAt      *time.Time
	AssignedAt *time.Time
	DecidedAt  *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Decision — решение методиста.
type Decision struct {
	ID            uuid.UUID
	QueueID       uuid.UUID
	ReviewerID    uuid.UUID
	AwardedPoints float64
	Comment       string
	ChangedFromAI bool
	AIPoints      *float64
	CreatedAt     time.Time
}

// Appeal — апелляция ученика на балл.
type Appeal struct {
	ID        uuid.UUID
	AnswerID  uuid.UUID
	UserID    uuid.UUID
	Comment   string
	Status    string
	CreatedAt time.Time
	DecidedAt *time.Time
}

// EnqueueInput — данные постановки работы в очередь.
type EnqueueInput struct {
	Kind      Kind
	RefID     uuid.UUID
	Snapshot  json.RawMessage
	AIDraft   json.RawMessage
	MaxPoints float64
}

// AppealInput — данные апелляции ученика.
type AppealInput struct {
	AnswerID  uuid.UUID
	UserID    uuid.UUID
	Comment   string
	Snapshot  json.RawMessage
	MaxPoints float64
}

// DecideInput — данные решения методиста.
type DecideInput struct {
	QueueID       uuid.UUID
	ReviewerID    uuid.UUID
	AwardedPoints float64
	Comment       string
}

// ListFilter — фильтр очереди.
type ListFilter struct {
	Status     *Status
	Kind       *Kind
	AssigneeID *uuid.UUID
	Overdue    bool
	Limit      int
}
