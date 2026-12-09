package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"oge-ege/internal/shared/db"
)

// Repository описывает доступ к таблицам схемы review.
type Repository interface {
	InsertQueue(ctx context.Context, q db.Querier, item *QueueItem) (bool, error)
	GetQueue(ctx context.Context, q db.Querier, id uuid.UUID) (*QueueItem, error)
	GetQueueForUpdate(ctx context.Context, q db.Querier, id uuid.UUID) (*QueueItem, error)
	ListQueue(ctx context.Context, q db.Querier, filter ListFilter) ([]QueueItem, error)
	CountPending(ctx context.Context, q db.Querier) (int, error)
	ListByRef(ctx context.Context, q db.Querier, refID uuid.UUID) ([]QueueItem, error)
	Assign(ctx context.Context, q db.Querier, id, reviewerID uuid.UUID, now time.Time) (*QueueItem, error)
	MarkReturned(ctx context.Context, q db.Querier, id, reviewerID uuid.UUID, now time.Time) (*QueueItem, error)
	MarkDecided(ctx context.Context, q db.Querier, id uuid.UUID, now time.Time) error
	MarkExpired(ctx context.Context, q db.Querier, now time.Time) (int, error)

	InsertDecision(ctx context.Context, q db.Querier, decision *Decision) (bool, error)
	GetDecision(ctx context.Context, q db.Querier, queueID uuid.UUID) (*Decision, error)

	InsertAppeal(ctx context.Context, q db.Querier, appeal *Appeal) error
	GetActiveAppeal(ctx context.Context, q db.Querier, answerID uuid.UUID) (*Appeal, error)
	MarkAppealDecided(ctx context.Context, q db.Querier, id uuid.UUID, now time.Time) error
}

// PgRepository реализует Repository поверх PostgreSQL.
type PgRepository struct{}

// NewPgRepository создаёт репозиторий review.
func NewPgRepository() *PgRepository {
	return &PgRepository{}
}

const queueColumns = `
    id,
    kind,
    ref_id,
    priority,
    status,
    assignee_id,
    snapshot,
    ai_draft,
    max_points::float8,
    sla_at,
    assigned_at,
    decided_at,
    created_at,
    updated_at
`

const insertQueueQuery = `
INSERT INTO review.queue (
    id, kind, ref_id, priority, status, assignee_id, snapshot, ai_draft, max_points,
    sla_at, assigned_at, decided_at, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7::jsonb, $8::jsonb, $9, $10, $11, $12, $13, $13
)
ON CONFLICT (kind, ref_id) DO NOTHING
`

// InsertQueue ставит работу в очередь; повтор не создаёт дубликат.
func (r *PgRepository) InsertQueue(ctx context.Context, q db.Querier, item *QueueItem) (bool, error) {
	tag, err := q.Exec(ctx, insertQueueQuery,
		item.ID, string(item.Kind), item.RefID, item.Priority, string(item.Status), item.AssigneeID,
		nullableJSON(item.Snapshot), nullableJSON(item.AIDraft), item.MaxPoints, item.SLAAt,
		item.AssignedAt, item.DecidedAt, item.CreatedAt,
	)
	if err != nil {
		return false, wrapWriteError("поставить работу в очередь", err)
	}

	return tag.RowsAffected() > 0, nil
}

const getQueueQuery = `
SELECT ` + queueColumns + `
FROM review.queue
WHERE id = $1
`

const getQueueForUpdateQuery = `
SELECT ` + queueColumns + `
FROM review.queue
WHERE id = $1
FOR UPDATE
`

// GetQueue возвращает работу по идентификатору.
func (r *PgRepository) GetQueue(ctx context.Context, q db.Querier, id uuid.UUID) (*QueueItem, error) {
	return scanQueue(q.QueryRow(ctx, getQueueQuery, id))
}

// GetQueueForUpdate возвращает работу и блокирует её до конца транзакции.
func (r *PgRepository) GetQueueForUpdate(ctx context.Context, q db.Querier, id uuid.UUID) (*QueueItem, error) {
	return scanQueue(q.QueryRow(ctx, getQueueForUpdateQuery, id))
}

const listQueueQuery = `
SELECT ` + queueColumns + `
FROM review.queue
WHERE ($1::text IS NULL OR status = $1)
  AND ($2::text IS NULL OR kind = $2)
  AND ($3::uuid IS NULL OR assignee_id = $3)
  AND (NOT $4::boolean OR (sla_at IS NOT NULL AND sla_at < now() AND status <> 'decided'))
ORDER BY priority DESC, created_at
LIMIT $5
`

// ListQueue возвращает очередь с фильтрами.
func (r *PgRepository) ListQueue(ctx context.Context, q db.Querier, filter ListFilter) ([]QueueItem, error) {
	var status, kind *string
	if filter.Status != nil {
		value := string(*filter.Status)
		status = &value
	}
	if filter.Kind != nil {
		value := string(*filter.Kind)
		kind = &value
	}
	rows, err := q.Query(ctx, listQueueQuery, status, kind, filter.AssigneeID, filter.Overdue, normalizeLimit(filter.Limit))
	if err != nil {
		return nil, fmt.Errorf("выбрать очередь проверки: %w", err)
	}
	defer rows.Close()

	return collectQueue(rows)
}

const countPendingQuery = `
SELECT count(*)::int
FROM review.queue
WHERE status = 'pending'
`

const listByRefQuery = `
SELECT ` + queueColumns + `
FROM review.queue
WHERE ref_id = $1
ORDER BY created_at
`

// CountPending считает работы, ожидающие ручной проверки.
func (r *PgRepository) CountPending(ctx context.Context, q db.Querier) (int, error) {
	var count int
	if err := q.QueryRow(ctx, countPendingQuery).Scan(&count); err != nil {
		return 0, fmt.Errorf("посчитать очередь проверки: %w", err)
	}

	return count, nil
}

// ListByRef возвращает работы по ответу.
func (r *PgRepository) ListByRef(ctx context.Context, q db.Querier, refID uuid.UUID) ([]QueueItem, error) {
	rows, err := q.Query(ctx, listByRefQuery, refID)
	if err != nil {
		return nil, fmt.Errorf("выбрать работы по ответу: %w", err)
	}
	defer rows.Close()

	return collectQueue(rows)
}

const assignQuery = `
UPDATE review.queue
SET status = CASE WHEN status IN ('returned', 'in_review') THEN 'in_review' ELSE 'assigned' END,
    assignee_id = $2,
    assigned_at = COALESCE(assigned_at, $3),
    updated_at = $3
WHERE id = $1
  AND (
      (status IN ('pending', 'expired') AND assignee_id IS NULL)
      OR status = 'returned'
      OR (status IN ('assigned', 'in_review') AND assignee_id = $2)
  )
RETURNING ` + queueColumns + `
`

// Assign закрепляет работу за методистом без повторной выдачи.
func (r *PgRepository) Assign(ctx context.Context, q db.Querier, id, reviewerID uuid.UUID, now time.Time) (*QueueItem, error) {
	return scanQueue(q.QueryRow(ctx, assignQuery, id, reviewerID, now))
}

const markReturnedQuery = `
UPDATE review.queue
SET status = 'returned', updated_at = $3
WHERE id = $1 AND assignee_id = $2 AND status IN ('assigned', 'in_review')
RETURNING ` + queueColumns + `
`

// MarkReturned возвращает работу на повторную проверку.
func (r *PgRepository) MarkReturned(ctx context.Context, q db.Querier, id, reviewerID uuid.UUID, now time.Time) (*QueueItem, error) {
	return scanQueue(q.QueryRow(ctx, markReturnedQuery, id, reviewerID, now))
}

const markDecidedQuery = `
UPDATE review.queue
SET status = 'decided', decided_at = $2, updated_at = $2
WHERE id = $1
`

// MarkDecided помечает работу решённой.
func (r *PgRepository) MarkDecided(ctx context.Context, q db.Querier, id uuid.UUID, now time.Time) error {
	if _, err := q.Exec(ctx, markDecidedQuery, id, now); err != nil {
		return fmt.Errorf("пометить работу решённой: %w", err)
	}

	return nil
}

const markExpiredQuery = `
UPDATE review.queue
SET status = 'expired', updated_at = $1
WHERE status IN ('pending', 'assigned', 'in_review', 'returned')
  AND sla_at IS NOT NULL
  AND sla_at < $1
`

// MarkExpired помечает просроченные работы.
func (r *PgRepository) MarkExpired(ctx context.Context, q db.Querier, now time.Time) (int, error) {
	tag, err := q.Exec(ctx, markExpiredQuery, now)
	if err != nil {
		return 0, fmt.Errorf("пометить просроченные работы: %w", err)
	}

	return int(tag.RowsAffected()), nil
}

const insertDecisionQuery = `
INSERT INTO review.decisions (
    id, queue_id, reviewer_id, awarded_points, comment, changed_from_ai, ai_points, created_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (queue_id) DO NOTHING
`

// InsertDecision сохраняет решение; повтор не создаёт дубликат.
func (r *PgRepository) InsertDecision(ctx context.Context, q db.Querier, decision *Decision) (bool, error) {
	tag, err := q.Exec(ctx, insertDecisionQuery,
		decision.ID, decision.QueueID, decision.ReviewerID, decision.AwardedPoints, decision.Comment,
		decision.ChangedFromAI, decision.AIPoints, decision.CreatedAt,
	)
	if err != nil {
		return false, wrapWriteError("сохранить решение", err)
	}

	return tag.RowsAffected() > 0, nil
}

const decisionColumns = `
    id,
    queue_id,
    reviewer_id,
    awarded_points::float8,
    comment,
    changed_from_ai,
    ai_points::float8,
    created_at
`

const getDecisionQuery = `
SELECT ` + decisionColumns + `
FROM review.decisions
WHERE queue_id = $1
`

// GetDecision возвращает решение по работе.
func (r *PgRepository) GetDecision(ctx context.Context, q db.Querier, queueID uuid.UUID) (*Decision, error) {
	var decision Decision
	err := q.QueryRow(ctx, getDecisionQuery, queueID).Scan(
		&decision.ID, &decision.QueueID, &decision.ReviewerID, &decision.AwardedPoints,
		&decision.Comment, &decision.ChangedFromAI, &decision.AIPoints, &decision.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать решение: %w", err)
	}

	return &decision, nil
}

const insertAppealQuery = `
INSERT INTO review.appeals (id, answer_id, user_id, comment, status, created_at)
VALUES ($1, $2, $3, $4, 'pending', $5)
`

// InsertAppeal сохраняет апелляцию.
func (r *PgRepository) InsertAppeal(ctx context.Context, q db.Querier, appeal *Appeal) error {
	if _, err := q.Exec(ctx, insertAppealQuery, appeal.ID, appeal.AnswerID, appeal.UserID, appeal.Comment, appeal.CreatedAt); err != nil {
		return wrapWriteError("сохранить апелляцию", err)
	}

	return nil
}

const getActiveAppealQuery = `
SELECT id, answer_id, user_id, comment, status, created_at, decided_at
FROM review.appeals
WHERE answer_id = $1 AND status = 'pending'
`

// GetActiveAppeal возвращает активную апелляцию по ответу.
func (r *PgRepository) GetActiveAppeal(ctx context.Context, q db.Querier, answerID uuid.UUID) (*Appeal, error) {
	var appeal Appeal
	err := q.QueryRow(ctx, getActiveAppealQuery, answerID).Scan(
		&appeal.ID, &appeal.AnswerID, &appeal.UserID, &appeal.Comment, &appeal.Status,
		&appeal.CreatedAt, &appeal.DecidedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать апелляцию: %w", err)
	}

	return &appeal, nil
}

const markAppealDecidedQuery = `
UPDATE review.appeals
SET status = 'decided', decided_at = $2
WHERE id = $1
`

// MarkAppealDecided помечает апелляцию решённой.
func (r *PgRepository) MarkAppealDecided(ctx context.Context, q db.Querier, id uuid.UUID, now time.Time) error {
	if _, err := q.Exec(ctx, markAppealDecidedQuery, id, now); err != nil {
		return fmt.Errorf("пометить апелляцию решённой: %w", err)
	}

	return nil
}

func collectQueue(rows pgx.Rows) ([]QueueItem, error) {
	var items []QueueItem
	for rows.Next() {
		item, err := scanQueue(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать очередь проверки: %w", err)
	}

	return items, nil
}

func scanQueue(row rowScanner) (*QueueItem, error) {
	var (
		item     QueueItem
		snapshot []byte
		aiDraft  []byte
	)
	err := row.Scan(
		&item.ID, &item.Kind, &item.RefID, &item.Priority, &item.Status, &item.AssigneeID,
		&snapshot, &aiDraft, &item.MaxPoints, &item.SLAAt, &item.AssignedAt, &item.DecidedAt,
		&item.CreatedAt, &item.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать работу очереди: %w", err)
	}
	item.Snapshot = snapshot
	item.AIDraft = aiDraft

	return &item, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func nullableJSON(value json.RawMessage) []byte {
	if len(value) == 0 {
		return []byte(`{}`)
	}

	return value
}

func normalizeLimit(limit int) int {
	if limit <= 0 {
		return 100
	}
	if limit > 500 {
		return 500
	}

	return limit
}

func wrapWriteError(action string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return fmt.Errorf("%s: %w", action, ErrConflict)
	}

	return fmt.Errorf("%s: %w", action, err)
}
