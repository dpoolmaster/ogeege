// Package billing реализует тарифы, подписки, платежи и права доступа.
package billing

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/content"
	"oge-ege/internal/notify"
	"oge-ege/internal/profile"
	"oge-ege/internal/shared/db"
)

// Коды возможностей. Возможность — это данные тарифа, а не ветвление по предмету.
const (
	FeatureUnlimitedTrials = "unlimited_trials"
	FeaturePracticeCheck   = "practice_check"
	FeatureFullPlan        = "full_plan"
	FeatureExtendedReview  = "extended_review"
	FeatureForecast        = "forecast"
	FeatureAIExplanation   = "ai_explanation"
)

// FreePlanCode — код бесплатного тарифа.
const FreePlanCode = "free"

// PlanStatus — состояние тарифа.
type PlanStatus string

const (
	PlanDraft     PlanStatus = "draft"
	PlanPublished PlanStatus = "published"
	PlanArchived  PlanStatus = "archived"
)

// Period — период действия тарифа.
type Period string

const (
	PeriodNone  Period = "none"
	PeriodMonth Period = "month"
	PeriodYear  Period = "year"
)

// SubscriptionStatus — состояние подписки.
type SubscriptionStatus string

const (
	SubscriptionActive   SubscriptionStatus = "active"
	SubscriptionCanceled SubscriptionStatus = "canceled"
)

// OrderStatus — состояние заказа.
type OrderStatus string

const (
	OrderPending  OrderStatus = "pending"
	OrderPaid     OrderStatus = "paid"
	OrderCanceled OrderStatus = "canceled"
)

// PaymentStatus — состояние платежа.
type PaymentStatus string

const (
	PaymentPending   PaymentStatus = "pending"
	PaymentSucceeded PaymentStatus = "succeeded"
	PaymentCanceled  PaymentStatus = "canceled"
)

// WebhookStatus — состояние события провайдера.
type WebhookStatus string

const (
	WebhookReceived  WebhookStatus = "received"
	WebhookProcessed WebhookStatus = "processed"
	WebhookFailed    WebhookStatus = "failed"
)

// ProviderYooKassa — код провайдера платежей.
const ProviderYooKassa = "yookassa"

// ProviderOffline — код офлайн-провайдера платежей.
const ProviderOffline = "offline"

// Plan — тариф трека.
type Plan struct {
	ID           uuid.UUID
	Code         string
	Title        string
	ExamID       *uuid.UUID
	Period       Period
	PriceKopecks int64
	Features     []string
	Limits       map[string]int
	Status       PlanStatus
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// HasFeature сообщает, входит ли возможность в тариф.
func (p Plan) HasFeature(feature string) bool {
	for _, item := range p.Features {
		if item == feature {
			return true
		}
	}

	return false
}

// Limit возвращает лимит возможности; 0 означает отсутствие лимита в данных.
func (p Plan) Limit(feature string) int {
	if p.Limits == nil {
		return 0
	}

	return p.Limits[feature]
}

// Subscription — подписка пользователя на трек.
type Subscription struct {
	ID               uuid.UUID
	UserID           *uuid.UUID
	PlanID           uuid.UUID
	ExamID           uuid.UUID
	Status           SubscriptionStatus
	StartedAt        time.Time
	CurrentPeriodEnd time.Time
	AutoRenew        bool
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// ActiveAt сообщает, действует ли подписка в указанный момент.
func (s Subscription) ActiveAt(now time.Time) bool {
	return s.Status == SubscriptionActive && s.CurrentPeriodEnd.After(now)
}

// Order — заказ на тариф.
type Order struct {
	ID             uuid.UUID
	UserID         *uuid.UUID
	PlanID         uuid.UUID
	AmountKopecks  int64
	Status         OrderStatus
	IdempotencyKey string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Payment — платёж по заказу.
type Payment struct {
	ID                  uuid.UUID
	OrderID             uuid.UUID
	Provider            string
	ProviderPaymentID   string
	Status              PaymentStatus
	AmountKopecks       int64
	Currency            string
	IdempotencyKey      string
	PaidAt              *time.Time
	RawJSON             []byte
	ReceiptRegistration string
	ReceiptEmail        string
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// WebhookEvent — сохранённое уведомление провайдера.
type WebhookEvent struct {
	ID          uuid.UUID
	Provider    string
	EventID     string
	PayloadJSON []byte
	Status      WebhookStatus
	ProcessedAt *time.Time
	Error       string
	CreatedAt   time.Time
}

// Refund — возврат по платежу.
type Refund struct {
	ID            uuid.UUID
	PaymentID     uuid.UUID
	AmountKopecks int64
	Reason        string
	AuthorID      *uuid.UUID
	CreatedAt     time.Time
}

// Usage — суточный счётчик использования возможности.
type Usage struct {
	UserID  uuid.UUID
	Date    time.Time
	Feature string
	Count   int
}

// EntitlementView описывает права пользователя на трек.
type EntitlementView struct {
	Features       []string
	Limits         map[string]int
	Subscription   *Subscription
	PeriodEnd      *time.Time
	BillingEnabled bool
}

// PlanView описывает тариф для экрана покупки.
type PlanView struct {
	Plan
	Current bool
}

// SubscriptionView описывает подписку для истории.
type SubscriptionView struct {
	Subscription
	PlanTitle string
}

// PaymentView описывает платёж для истории.
type PaymentView struct {
	Payment
	PlanTitle string
	OrderID   uuid.UUID
}

// ConfirmationView описывает заказ и платёж для экрана подтверждения оплаты.
type ConfirmationView struct {
	Order     Order
	Payment   *Payment
	PlanTitle string
}

// AuditActor — автор административного действия.
type AuditActor struct {
	ID   uuid.UUID
	Role string
	IP   string
}

// AuditRecorder записывает административный аудит.
type AuditRecorder interface {
	RecordAudit(ctx context.Context, actor AuditActor, action, entity string, entityID *uuid.UUID, before, after any) error
}

// AccountProvider возвращает учётную запись из auth.
type AccountProvider interface {
	GetUser(ctx context.Context, id uuid.UUID) (*auth.User, error)
}

// ProfileProvider возвращает профиль и учебную цель из profile.
type ProfileProvider interface {
	GetProfile(ctx context.Context, userID uuid.UUID) (*profile.Profile, error)
	GetCurrentGoal(ctx context.Context, userID uuid.UUID) (*profile.StudyGoal, error)
}

// Notifier ставит письмо в outbox notify.
type Notifier interface {
	Enqueue(ctx context.Context, q db.Querier, msg notify.Message) error
}

// ContentProvider предоставляет треки из content.
type ContentProvider interface {
	GetExam(ctx context.Context, id uuid.UUID) (*content.Exam, error)
	GetExamByCode(ctx context.Context, code string) (*content.Exam, error)
}

// ExtendedReviewUnlocker разблокирует ответы части 2 после активации подписки.
type ExtendedReviewUnlocker interface {
	UnlockExtendedReview(ctx context.Context, userID, examID uuid.UUID) (int, error)
}

// OfflinePaymentController управляет состоянием платежа в офлайн-провайдере.
// Интерфейс объявляет потребитель, реализацию предоставляет пакет offline.
type OfflinePaymentController interface {
	MarkPaid(paymentID string, amountKopecks int64) error
	MarkCanceled(paymentID string) error
}

// Ошибки модуля billing.
var (
	ErrNotFound            = errors.New("запись не найдена")
	ErrForbidden           = errors.New("доступ запрещён")
	ErrConflict            = errors.New("конфликт данных")
	ErrBillingDisabled     = errors.New("платежи отключены")
	ErrPlanUnavailable     = errors.New("тариф недоступен")
	ErrIdempotencyReuse    = errors.New("ключ идемпотентности использован с другими данными")
	ErrLimitExceeded       = errors.New("суточный лимит исчерпан")
	ErrPaymentNotPaid      = errors.New("платёж не оплачен")
	ErrAmountMismatch      = errors.New("сумма не совпадает")
	ErrProviderUnavailable = errors.New("провайдер платежей недоступен")
	ErrUnknownEvent        = errors.New("неизвестный заказ в уведомлении")
)
