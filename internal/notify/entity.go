// Package notify реализует email-уведомления через outbox.
package notify

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Channel — канал доставки уведомления.
type Channel string

const (
	// ChannelEmail — доставка по электронной почте.
	ChannelEmail Channel = "email"
	// ChannelInApp — доставка во внутреннюю ленту пользователя.
	ChannelInApp Channel = "inapp"
)

// ErrInAppNotFound возвращается, когда уведомление недоступно пользователю.
var ErrInAppNotFound = errors.New("уведомление не найдено")

// Status — состояние письма в outbox.
type Status string

const (
	StatusPending Status = "pending"
	StatusSent    Status = "sent"
	StatusFailed  Status = "failed"
)

// MaxAttempts — предельное число попыток отправки.
const MaxAttempts = 5

// TemplateCodeVerification — код шаблона подтверждения email.
const TemplateCodeVerification = "email_verification"

// TemplateCodePasswordReset — код шаблона сброса пароля.
const TemplateCodePasswordReset = "password_reset"

// TemplateCodeLeadNotification — код шаблона уведомления о заявке.
const TemplateCodeLeadNotification = "lead_notification"

// TemplateCodeBackupFailure — код шаблона уведомления о сбое резервного копирования.
const TemplateCodeBackupFailure = "backup_failure"

// TemplateCodeParentInvite — код шаблона приглашения родителя.
const TemplateCodeParentInvite = "parent_invite"

// TemplateCodeWeeklyReport — код шаблона недельного отчёта.
const TemplateCodeWeeklyReport = "weekly_report"

// TemplateCodePaymentSucceeded — код шаблона успешной оплаты.
const TemplateCodePaymentSucceeded = "payment_succeeded"

// TemplateCodeSessionReminder — код шаблона напоминания о занятии.
const TemplateCodeSessionReminder = "session_reminder"

// TemplateCodeReviewResult — код шаблона готовности результата проверки.
const TemplateCodeReviewResult = "review_result"

// Message описывает письмо, которое нужно поставить в outbox.
type Message struct {
	UserID    uuid.UUID
	Channel   Channel
	Recipient string
	Template  string
	Payload   map[string]any
	DedupKey  string
}

// Template — версия шаблона письма.
type Template struct {
	ID      uuid.UUID
	Code    string
	Subject string
	BodyMD  string
	Channel Channel
	Version int
	Status  string
}

// InAppMessage описывает уведомление, которое нужно поставить в ленту.
type InAppMessage struct {
	UserID   uuid.UUID
	Template string
	Payload  map[string]any
	Link     string
	DedupKey string
}

// Validate проверяет обязательные поля и локальность ссылки.
func (m InAppMessage) Validate() error {
	if m.UserID == uuid.Nil {
		return errors.New("не задан получатель уведомления")
	}
	if strings.TrimSpace(m.Template) == "" {
		return errors.New("не задан шаблон уведомления")
	}
	if !IsLocalLink(m.Link) {
		return errors.New("ссылка уведомления должна вести на локальный путь")
	}

	return nil
}

// IsLocalLink сообщает, что ссылка ведёт на путь приложения, а не наружу.
func IsLocalLink(link string) bool {
	link = strings.TrimSpace(link)
	if link == "" {
		return true
	}

	return strings.HasPrefix(link, "/") && !strings.HasPrefix(link, "//")
}

// InAppNotification — сохранённое уведомление ленты.
type InAppNotification struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	Code      string
	Title     string
	Body      string
	Link      string
	DedupKey  string
	ReadAt    *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

// InAppCursor задаёт позицию курсора для ленты.
type InAppCursor struct {
	CreatedAt time.Time
	ID        uuid.UUID
}

// OutboxItem — сохранённое письмо.
type OutboxItem struct {
	ID          uuid.UUID
	UserID      uuid.UUID
	Channel     Channel
	Recipient   string
	Template    string
	Payload     map[string]any
	Status      Status
	Attempts    int
	ScheduledAt time.Time
	SentAt      *time.Time
	LastError   *string
	DedupKey    string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
