package maintenance

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"oge-ege/internal/shared/db"
)

// Repository описывает хранилище настроек и запусков резервного копирования.
type Repository interface {
	GetSettings(ctx context.Context, q db.Querier, kind BackupKind) (*BackupSettings, error)
	UpdateSettings(ctx context.Context, q db.Querier, settings *BackupSettings) error

	InsertRun(ctx context.Context, q db.Querier, run *BackupRun) error
	GetRun(ctx context.Context, q db.Querier, id uuid.UUID) (*BackupRun, error)
	ListRuns(ctx context.Context, q db.Querier, kind BackupKind, cursor *uuid.UUID, limit int) ([]BackupRun, error)
	ClaimPendingRun(ctx context.Context, q db.Querier, startedAt time.Time) (*BackupRun, error)
	CompleteRun(ctx context.Context, q db.Querier, id uuid.UUID, finishedAt time.Time, sizeBytes, objectCount int64, fileName string) error
	FailRun(ctx context.Context, q db.Querier, id uuid.UUID, finishedAt time.Time, reason string) error
	MarkInterrupted(ctx context.Context, q db.Querier, finishedAt time.Time) (int, error)

	HasActiveRun(ctx context.Context, q db.Querier, kind BackupKind) (bool, error)
	LastSuccessfulRun(ctx context.Context, q db.Querier, kind BackupKind) (*BackupRun, error)
	ExpiredSuccessfulRuns(ctx context.Context, q db.Querier, kind BackupKind, cutoff time.Time, keepID uuid.UUID) ([]BackupRun, error)
	MarkFileDeleted(ctx context.Context, q db.Querier, id uuid.UUID, deletedAt time.Time) (bool, error)
}

const getSettingsQuery = `
SELECT
    kind,
    enabled,
    to_char(time_of_day, 'HH24:MI'),
    timezone,
    retention_days,
    format,
    next_run_at,
    updated_at,
    updated_by
FROM maintenance.backup_settings
WHERE kind = $1
`

const updateSettingsQuery = `
UPDATE maintenance.backup_settings
SET
    enabled = $2,
    time_of_day = $3::time,
    timezone = $4,
    retention_days = $5,
    format = $6,
    next_run_at = $7,
    updated_at = $8,
    updated_by = $9
WHERE kind = $1
`

const insertRunQuery = `
INSERT INTO maintenance.backup_runs (
    id,
    kind,
    trigger,
    status,
    created_at,
    started_at,
    finished_at,
    size_bytes,
    object_count,
    file_name,
    error,
    created_by,
    file_deleted_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
`

const getRunQuery = `
SELECT
    id,
    kind,
    trigger,
    status,
    created_at,
    started_at,
    finished_at,
    size_bytes,
    COALESCE(object_count, 0),
    file_name,
    error,
    created_by,
    file_deleted_at
FROM maintenance.backup_runs
WHERE id = $1
`

const listRunsQuery = `
SELECT
    id,
    kind,
    trigger,
    status,
    created_at,
    started_at,
    finished_at,
    size_bytes,
    COALESCE(object_count, 0),
    file_name,
    error,
    created_by,
    file_deleted_at
FROM maintenance.backup_runs
WHERE kind = $1
  AND ($2::uuid IS NULL OR id < $2)
ORDER BY id DESC
LIMIT $3
`

const claimPendingRunQuery = `
UPDATE maintenance.backup_runs
SET status = 'running', started_at = $1
WHERE id = (
    SELECT id
    FROM maintenance.backup_runs
    WHERE status = 'pending'
    ORDER BY created_at, id
    LIMIT 1
    FOR UPDATE SKIP LOCKED
)
RETURNING
    id,
    kind,
    trigger,
    status,
    created_at,
    started_at,
    finished_at,
    size_bytes,
    COALESCE(object_count, 0),
    file_name,
    error,
    created_by,
    file_deleted_at
`

const completeRunQuery = `
UPDATE maintenance.backup_runs
SET
    status = 'succeeded',
    finished_at = $2,
    size_bytes = $3,
    object_count = $4,
    file_name = $5,
    error = NULL
WHERE id = $1
`

const failRunQuery = `
UPDATE maintenance.backup_runs
SET status = 'failed', finished_at = $2, error = $3
WHERE id = $1
`

const markInterruptedQuery = `
UPDATE maintenance.backup_runs
SET status = 'interrupted', finished_at = $1
WHERE status = 'running'
`

const hasActiveRunQuery = `
SELECT EXISTS (
    SELECT 1
    FROM maintenance.backup_runs
    WHERE kind = $1
      AND status IN ('pending', 'running')
)
`

const lastSuccessfulRunQuery = `
SELECT
    id,
    kind,
    trigger,
    status,
    created_at,
    started_at,
    finished_at,
    size_bytes,
    COALESCE(object_count, 0),
    file_name,
    error,
    created_by,
    file_deleted_at
FROM maintenance.backup_runs
WHERE kind = $1
  AND status = 'succeeded'
  AND file_name IS NOT NULL
  AND file_deleted_at IS NULL
ORDER BY finished_at DESC NULLS LAST, created_at DESC
LIMIT 1
`

const expiredSuccessfulRunsQuery = `
SELECT
    id,
    kind,
    trigger,
    status,
    created_at,
    started_at,
    finished_at,
    size_bytes,
    COALESCE(object_count, 0),
    file_name,
    error,
    created_by,
    file_deleted_at
FROM maintenance.backup_runs
WHERE kind = $1
  AND status = 'succeeded'
  AND file_name IS NOT NULL
  AND file_deleted_at IS NULL
  AND finished_at < $2
  AND id <> $3
ORDER BY finished_at
`

const markFileDeletedQuery = `
UPDATE maintenance.backup_runs
SET file_deleted_at = $2
WHERE id = $1 AND file_deleted_at IS NULL
`

// PgRepository работает с PostgreSQL.
type PgRepository struct{}

// NewPgRepository создаёт репозиторий maintenance.
func NewPgRepository() *PgRepository {
	return &PgRepository{}
}

// GetSettings возвращает настройки резервного копирования заданного типа.
func (r *PgRepository) GetSettings(ctx context.Context, q db.Querier, kind BackupKind) (*BackupSettings, error) {
	var (
		settings  BackupSettings
		kindValue string
		nextRunAt *time.Time
		updatedBy *uuid.UUID
	)

	err := q.QueryRow(ctx, getSettingsQuery, string(kind)).Scan(
		&kindValue,
		&settings.Enabled,
		&settings.TimeOfDay,
		&settings.Timezone,
		&settings.RetentionDays,
		&settings.Format,
		&nextRunAt,
		&settings.UpdatedAt,
		&updatedBy,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать настройки резервного копирования: %w", err)
	}

	settings.Kind = BackupKind(kindValue)
	settings.NextRunAt = nextRunAt
	settings.UpdatedBy = updatedBy

	return &settings, nil
}

// UpdateSettings сохраняет настройки заданного типа.
func (r *PgRepository) UpdateSettings(ctx context.Context, q db.Querier, settings *BackupSettings) error {
	if _, err := q.Exec(ctx, updateSettingsQuery,
		string(settings.Kind),
		settings.Enabled,
		settings.TimeOfDay,
		settings.Timezone,
		settings.RetentionDays,
		settings.Format,
		settings.NextRunAt,
		settings.UpdatedAt,
		settings.UpdatedBy,
	); err != nil {
		return fmt.Errorf("сохранить настройки резервного копирования: %w", err)
	}

	return nil
}

// InsertRun создаёт запуск; конфликт активного запуска возвращается как ErrActiveRun.
func (r *PgRepository) InsertRun(ctx context.Context, q db.Querier, run *BackupRun) error {
	_, err := q.Exec(ctx, insertRunQuery,
		run.ID,
		string(run.Kind),
		string(run.Trigger),
		string(run.Status),
		run.CreatedAt,
		run.StartedAt,
		run.FinishedAt,
		run.SizeBytes,
		run.ObjectCount,
		nullableString(run.FileName),
		nullableString(run.Error),
		run.CreatedBy,
		nil,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrActiveRun
		}

		return fmt.Errorf("создать запуск резервного копирования: %w", err)
	}

	return nil
}

// GetRun возвращает запуск по идентификатору.
func (r *PgRepository) GetRun(ctx context.Context, q db.Querier, id uuid.UUID) (*BackupRun, error) {
	run, err := scanRun(q.QueryRow(ctx, getRunQuery, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать запуск резервного копирования: %w", err)
	}

	return &run, nil
}

// ListRuns возвращает запуски заданного типа в обратном хронологическом порядке.
func (r *PgRepository) ListRuns(ctx context.Context, q db.Querier, kind BackupKind, cursor *uuid.UUID, limit int) ([]BackupRun, error) {
	rows, err := q.Query(ctx, listRunsQuery, string(kind), cursor, limit)
	if err != nil {
		return nil, fmt.Errorf("выбрать запуски резервного копирования: %w", err)
	}
	defer rows.Close()

	var runs []BackupRun
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, fmt.Errorf("прочитать запуск резервного копирования: %w", err)
		}
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать список запусков: %w", err)
	}

	return runs, nil
}

// ClaimPendingRun атомарно переводит ожидающий запуск в running.
func (r *PgRepository) ClaimPendingRun(ctx context.Context, q db.Querier, startedAt time.Time) (*BackupRun, error) {
	run, err := scanRun(q.QueryRow(ctx, claimPendingRunQuery, startedAt))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("захватить ожидающий запуск: %w", err)
	}

	return &run, nil
}

// CompleteRun помечает запуск успешным.
func (r *PgRepository) CompleteRun(ctx context.Context, q db.Querier, id uuid.UUID, finishedAt time.Time, sizeBytes, objectCount int64, fileName string) error {
	if _, err := q.Exec(ctx, completeRunQuery, id, finishedAt, sizeBytes, objectCount, fileName); err != nil {
		return fmt.Errorf("завершить запуск резервного копирования: %w", err)
	}

	return nil
}

// FailRun помечает запуск ошибочным.
func (r *PgRepository) FailRun(ctx context.Context, q db.Querier, id uuid.UUID, finishedAt time.Time, reason string) error {
	if _, err := q.Exec(ctx, failRunQuery, id, finishedAt, reason); err != nil {
		return fmt.Errorf("пометить запуск ошибочным: %w", err)
	}

	return nil
}

// MarkInterrupted помечает все выполняющиеся запуски прерванными.
func (r *PgRepository) MarkInterrupted(ctx context.Context, q db.Querier, finishedAt time.Time) (int, error) {
	tag, err := q.Exec(ctx, markInterruptedQuery, finishedAt)
	if err != nil {
		return 0, fmt.Errorf("пометить запуски прерванными: %w", err)
	}

	return int(tag.RowsAffected()), nil
}

// HasActiveRun сообщает, есть ли ожидающий или выполняющийся запуск заданного типа.
func (r *PgRepository) HasActiveRun(ctx context.Context, q db.Querier, kind BackupKind) (bool, error) {
	var active bool
	if err := q.QueryRow(ctx, hasActiveRunQuery, string(kind)).Scan(&active); err != nil {
		return false, fmt.Errorf("проверить активный запуск: %w", err)
	}

	return active, nil
}

// LastSuccessfulRun возвращает последнюю успешную копию заданного типа с существующим файлом.
func (r *PgRepository) LastSuccessfulRun(ctx context.Context, q db.Querier, kind BackupKind) (*BackupRun, error) {
	run, err := scanRun(q.QueryRow(ctx, lastSuccessfulRunQuery, string(kind)))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать последнюю успешную копию: %w", err)
	}

	return &run, nil
}

// ExpiredSuccessfulRuns возвращает успешные запуски заданного типа старше срока, кроме последнего.
func (r *PgRepository) ExpiredSuccessfulRuns(ctx context.Context, q db.Querier, kind BackupKind, cutoff time.Time, keepID uuid.UUID) ([]BackupRun, error) {
	rows, err := q.Query(ctx, expiredSuccessfulRunsQuery, string(kind), cutoff, keepID)
	if err != nil {
		return nil, fmt.Errorf("выбрать истёкшие копии: %w", err)
	}
	defer rows.Close()

	var runs []BackupRun
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, fmt.Errorf("прочитать истёкшую копию: %w", err)
		}
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать истёкшие копии: %w", err)
	}

	return runs, nil
}

// MarkFileDeleted отмечает файл запуска удалённым.
func (r *PgRepository) MarkFileDeleted(ctx context.Context, q db.Querier, id uuid.UUID, deletedAt time.Time) (bool, error) {
	tag, err := q.Exec(ctx, markFileDeletedQuery, id, deletedAt)
	if err != nil {
		return false, fmt.Errorf("пометить файл резервной копии удалённым: %w", err)
	}

	return tag.RowsAffected() > 0, nil
}

type runScanner interface {
	Scan(dest ...any) error
}

func scanRun(row runScanner) (BackupRun, error) {
	var (
		run         BackupRun
		kind        string
		trigger     string
		status      string
		fileName    *string
		errorText   *string
		createdBy   *uuid.UUID
		fileDeleted *time.Time
	)

	err := row.Scan(
		&run.ID,
		&kind,
		&trigger,
		&status,
		&run.CreatedAt,
		&run.StartedAt,
		&run.FinishedAt,
		&run.SizeBytes,
		&run.ObjectCount,
		&fileName,
		&errorText,
		&createdBy,
		&fileDeleted,
	)
	if err != nil {
		return BackupRun{}, err
	}

	run.Kind = BackupKind(kind)
	run.Trigger = BackupTrigger(trigger)
	run.Status = BackupStatus(status)
	if fileName != nil {
		run.FileName = *fileName
	}
	if errorText != nil {
		run.Error = *errorText
	}
	run.CreatedBy = createdBy
	run.FileDeletedAt = fileDeleted

	return run, nil
}

func nullableString(value string) *string {
	if value == "" {
		return nil
	}

	return &value
}
