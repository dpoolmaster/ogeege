package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"oge-ege/internal/shared/db"
)

// Repository описывает хранилище outbox, in-app ленты и шаблонов.
type Repository interface {
	InsertOutbox(ctx context.Context, q db.Querier, item *OutboxItem) error
	GetActiveTemplate(ctx context.Context, q db.Querier, code string, channel Channel) (*Template, error)
	FetchDue(ctx context.Context, q db.Querier, now time.Time, limit int) ([]OutboxItem, error)
	MarkSent(ctx context.Context, q db.Querier, id uuid.UUID, now time.Time, attempts int) error
	Reschedule(ctx context.Context, q db.Querier, id uuid.UUID, attempts int, scheduledAt time.Time, lastError string) error
	MarkFailed(ctx context.Context, q db.Querier, id uuid.UUID, attempts int, lastError string) error
	GetOutbox(ctx context.Context, q db.Querier, id uuid.UUID) (*OutboxItem, error)
	EraseRecipient(ctx context.Context, q db.Querier, userID uuid.UUID, recipient string) error

	CountPendingOutbox(ctx context.Context, q db.Querier) (int, error)
	InsertInApp(ctx context.Context, q db.Querier, item *InAppNotification) error
	ListInApp(ctx context.Context, q db.Querier, userID uuid.UUID, cursor *InAppCursor, limit int) ([]InAppNotification, error)
	CountUnreadInApp(ctx context.Context, q db.Querier, userID uuid.UUID) (int, error)
	MarkInAppRead(ctx context.Context, q db.Querier, userID, id uuid.UUID, now time.Time) error
	MarkAllInAppRead(ctx context.Context, q db.Querier, userID uuid.UUID, now time.Time) (int, error)
	DeleteInAppByUser(ctx context.Context, q db.Querier, userID uuid.UUID) error
}

const insertOutboxQuery = `
INSERT INTO notify.outbox (
    id,
    user_id,
    channel,
    recipient,
    template,
    payload_json,
    status,
    attempts,
    scheduled_at,
    dedup_key
) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8, $9, $10)
ON CONFLICT DO NOTHING
`

const getActiveTemplateQuery = `
SELECT
    id,
    code,
    subject,
    body_md,
    channel,
    version,
    status
FROM notify.templates
WHERE code = $1 AND channel = $2 AND status = 'active'
ORDER BY version DESC
LIMIT 1
`

const fetchDueQuery = `
SELECT
    id,
    user_id,
    channel,
    recipient,
    template,
    payload_json,
    status,
    attempts,
    scheduled_at,
    sent_at,
    last_error,
    dedup_key,
    created_at,
    updated_at
FROM notify.outbox
WHERE status = 'pending' AND scheduled_at <= $1 AND attempts < $2
ORDER BY scheduled_at, created_at
LIMIT $3
FOR UPDATE SKIP LOCKED
`

const markSentQuery = `
UPDATE notify.outbox
SET status = 'sent', attempts = $2, sent_at = $3, last_error = NULL, updated_at = now()
WHERE id = $1
`

const rescheduleQuery = `
UPDATE notify.outbox
SET status = 'pending', attempts = $2, scheduled_at = $3, last_error = $4, updated_at = now()
WHERE id = $1
`

const markFailedQuery = `
UPDATE notify.outbox
SET status = 'failed', attempts = $2, last_error = $3, updated_at = now()
WHERE id = $1
`

const getOutboxQuery = `
SELECT
    id,
    user_id,
    channel,
    recipient,
    template,
    payload_json,
    status,
    attempts,
    scheduled_at,
    sent_at,
    last_error,
    dedup_key,
    created_at,
    updated_at
FROM notify.outbox
WHERE id = $1
`

const eraseRecipientQuery = `
UPDATE notify.outbox
SET recipient = $2, payload_json = '{}'::jsonb, dedup_key = NULL, updated_at = now()
WHERE user_id = $1
`

const countPendingOutboxQuery = `
SELECT count(*)::int
FROM notify.outbox
WHERE status = 'pending'
`

const insertInAppQuery = `
INSERT INTO notify.inapp (
    id,
    user_id,
    code,
    title,
    body,
    link,
    dedup_key,
    created_at,
    updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8)
ON CONFLICT (dedup_key) WHERE dedup_key IS NOT NULL DO NOTHING
`

const listInAppQuery = `
SELECT
    id,
    user_id,
    code,
    title,
    body,
    link,
    COALESCE(dedup_key, ''),
    read_at,
    created_at,
    updated_at
FROM notify.inapp
WHERE user_id = $1
  AND ($2::timestamptz IS NULL OR (created_at, id) < ($2::timestamptz, $3::uuid))
ORDER BY created_at DESC, id DESC
LIMIT $4
`

const countUnreadInAppQuery = `
SELECT count(*)::int
FROM notify.inapp
WHERE user_id = $1 AND read_at IS NULL
`

const markInAppReadQuery = `
UPDATE notify.inapp
SET read_at = COALESCE(read_at, $3), updated_at = now()
WHERE id = $1 AND user_id = $2
RETURNING id
`

const markAllInAppReadQuery = `
UPDATE notify.inapp
SET read_at = $2, updated_at = now()
WHERE user_id = $1 AND read_at IS NULL
`

const deleteInAppByUserQuery = `DELETE FROM notify.inapp WHERE user_id = $1`

// PgRepository работает с PostgreSQL.
type PgRepository struct{}

// NewPgRepository создаёт репозиторий notify.
func NewPgRepository() *PgRepository {
	return &PgRepository{}
}

// InsertOutbox сохраняет письмо; дубликат по dedup_key игнорируется.
func (r *PgRepository) InsertOutbox(ctx context.Context, q db.Querier, item *OutboxItem) error {
	payload, err := json.Marshal(item.Payload)
	if err != nil {
		return fmt.Errorf("сериализовать payload письма: %w", err)
	}

	var userID *uuid.UUID
	if item.UserID != uuid.Nil {
		userID = &item.UserID
	}

	var dedupKey *string
	if item.DedupKey != "" {
		dedupKey = &item.DedupKey
	}

	if _, err := q.Exec(ctx, insertOutboxQuery,
		item.ID,
		userID,
		string(item.Channel),
		item.Recipient,
		item.Template,
		string(payload),
		string(item.Status),
		item.Attempts,
		item.ScheduledAt,
		dedupKey,
	); err != nil {
		return fmt.Errorf("сохранить письмо в outbox: %w", err)
	}

	return nil
}

// GetActiveTemplate возвращает активную версию шаблона по коду и каналу.
func (r *PgRepository) GetActiveTemplate(ctx context.Context, q db.Querier, code string, channel Channel) (*Template, error) {
	var template Template
	err := q.QueryRow(ctx, getActiveTemplateQuery, code, string(channel)).Scan(
		&template.ID,
		&template.Code,
		&template.Subject,
		&template.BodyMD,
		&template.Channel,
		&template.Version,
		&template.Status,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("активный шаблон %q для канала %q не найден", code, channel)
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать шаблон %q: %w", code, err)
	}

	return &template, nil
}

// FetchDue блокирует и возвращает пачку писем к отправке.
func (r *PgRepository) FetchDue(ctx context.Context, q db.Querier, now time.Time, limit int) ([]OutboxItem, error) {
	rows, err := q.Query(ctx, fetchDueQuery, now, MaxAttempts, limit)
	if err != nil {
		return nil, fmt.Errorf("выбрать письма из outbox: %w", err)
	}
	defer rows.Close()

	var items []OutboxItem
	for rows.Next() {
		item, err := scanOutbox(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать письма из outbox: %w", err)
	}

	return items, nil
}

// MarkSent помечает письмо отправленным.
func (r *PgRepository) MarkSent(ctx context.Context, q db.Querier, id uuid.UUID, now time.Time, attempts int) error {
	if _, err := q.Exec(ctx, markSentQuery, id, attempts, now); err != nil {
		return fmt.Errorf("пометить письмо отправленным: %w", err)
	}

	return nil
}

// Reschedule переносит повторную попытку.
func (r *PgRepository) Reschedule(ctx context.Context, q db.Querier, id uuid.UUID, attempts int, scheduledAt time.Time, lastError string) error {
	if _, err := q.Exec(ctx, rescheduleQuery, id, attempts, scheduledAt, lastError); err != nil {
		return fmt.Errorf("перенести повторную отправку: %w", err)
	}

	return nil
}

// MarkFailed помечает письмо окончательно неуспешным.
func (r *PgRepository) MarkFailed(ctx context.Context, q db.Querier, id uuid.UUID, attempts int, lastError string) error {
	if _, err := q.Exec(ctx, markFailedQuery, id, attempts, lastError); err != nil {
		return fmt.Errorf("пометить письмо неуспешным: %w", err)
	}

	return nil
}

// GetOutbox возвращает письмо по идентификатору.
func (r *PgRepository) GetOutbox(ctx context.Context, q db.Querier, id uuid.UUID) (*OutboxItem, error) {
	row := q.QueryRow(ctx, getOutboxQuery, id)
	item, err := scanOutbox(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("письмо %s не найдено", id)
	}
	if err != nil {
		return nil, err
	}

	return &item, nil
}

// EraseRecipient заменяет прямые идентификаторы писем пользователя.
func (r *PgRepository) EraseRecipient(ctx context.Context, q db.Querier, userID uuid.UUID, recipient string) error {
	if _, err := q.Exec(ctx, eraseRecipientQuery, userID, recipient); err != nil {
		return fmt.Errorf("обезличить письма пользователя: %w", err)
	}

	return nil
}

// CountPendingOutbox считает письма, ожидающие отправки.
func (r *PgRepository) CountPendingOutbox(ctx context.Context, q db.Querier) (int, error) {
	var count int
	if err := q.QueryRow(ctx, countPendingOutboxQuery).Scan(&count); err != nil {
		return 0, fmt.Errorf("посчитать письма в outbox: %w", err)
	}

	return count, nil
}

// InsertInApp сохраняет уведомление в ленте; дубликат по dedup_key игнорируется.
func (r *PgRepository) InsertInApp(ctx context.Context, q db.Querier, item *InAppNotification) error {
	var dedupKey *string
	if item.DedupKey != "" {
		dedupKey = &item.DedupKey
	}

	if _, err := q.Exec(ctx, insertInAppQuery,
		item.ID,
		item.UserID,
		item.Code,
		item.Title,
		item.Body,
		item.Link,
		dedupKey,
		item.CreatedAt,
	); err != nil {
		return fmt.Errorf("сохранить in-app уведомление: %w", err)
	}

	return nil
}

// ListInApp возвращает ленту пользователя в обратном хронологическом порядке.
func (r *PgRepository) ListInApp(ctx context.Context, q db.Querier, userID uuid.UUID, cursor *InAppCursor, limit int) ([]InAppNotification, error) {
	var cursorAt *time.Time
	var cursorID uuid.UUID
	if cursor != nil {
		cursorAt = &cursor.CreatedAt
		cursorID = cursor.ID
	}

	rows, err := q.Query(ctx, listInAppQuery, userID, cursorAt, cursorID, limit)
	if err != nil {
		return nil, fmt.Errorf("выбрать in-app уведомления: %w", err)
	}
	defer rows.Close()

	var items []InAppNotification
	for rows.Next() {
		var item InAppNotification
		if err := rows.Scan(
			&item.ID,
			&item.UserID,
			&item.Code,
			&item.Title,
			&item.Body,
			&item.Link,
			&item.DedupKey,
			&item.ReadAt,
			&item.CreatedAt,
			&item.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("прочитать in-app уведомление: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать in-app уведомления: %w", err)
	}

	return items, nil
}

// CountUnreadInApp считает непрочитанные уведомления пользователя.
func (r *PgRepository) CountUnreadInApp(ctx context.Context, q db.Querier, userID uuid.UUID) (int, error) {
	var count int
	if err := q.QueryRow(ctx, countUnreadInAppQuery, userID).Scan(&count); err != nil {
		return 0, fmt.Errorf("посчитать непрочитанные уведомления: %w", err)
	}

	return count, nil
}

// MarkInAppRead идемпотентно отмечает одно уведомление прочитанным.
func (r *PgRepository) MarkInAppRead(ctx context.Context, q db.Querier, userID, id uuid.UUID, now time.Time) error {
	var found uuid.UUID
	err := q.QueryRow(ctx, markInAppReadQuery, id, userID, now).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInAppNotFound
	}
	if err != nil {
		return fmt.Errorf("отметить уведомление прочитанным: %w", err)
	}

	return nil
}

// MarkAllInAppRead отмечает все непрочитанные уведомления пользователя.
func (r *PgRepository) MarkAllInAppRead(ctx context.Context, q db.Querier, userID uuid.UUID, now time.Time) (int, error) {
	tag, err := q.Exec(ctx, markAllInAppReadQuery, userID, now)
	if err != nil {
		return 0, fmt.Errorf("отметить все уведомления прочитанными: %w", err)
	}

	return int(tag.RowsAffected()), nil
}

// DeleteInAppByUser удаляет ленту пользователя при обезличивании.
func (r *PgRepository) DeleteInAppByUser(ctx context.Context, q db.Querier, userID uuid.UUID) error {
	if _, err := q.Exec(ctx, deleteInAppByUserQuery, userID); err != nil {
		return fmt.Errorf("удалить in-app уведомления пользователя: %w", err)
	}

	return nil
}

type outboxScanner interface {
	Scan(dest ...any) error
}

func scanOutbox(row outboxScanner) (OutboxItem, error) {
	var (
		item     OutboxItem
		payload  []byte
		userID   *uuid.UUID
		dedupKey *string
	)

	err := row.Scan(
		&item.ID,
		&userID,
		&item.Channel,
		&item.Recipient,
		&item.Template,
		&payload,
		&item.Status,
		&item.Attempts,
		&item.ScheduledAt,
		&item.SentAt,
		&item.LastError,
		&dedupKey,
		&item.CreatedAt,
		&item.UpdatedAt,
	)
	if err != nil {
		return OutboxItem{}, err
	}

	if userID != nil {
		item.UserID = *userID
	}
	if dedupKey != nil {
		item.DedupKey = *dedupKey
	}
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &item.Payload); err != nil {
			return OutboxItem{}, fmt.Errorf("разобрать payload письма: %w", err)
		}
	}

	return item, nil
}
