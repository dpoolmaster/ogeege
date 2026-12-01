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
	GetSettings(ctx context.Context, q db.Querier) (*BackupSettings, error)
	UpdateSettings(ctx context.Context, q db.Querier, settings *BackupSettings) error

	InsertRun(ctx context.Context, q db.Querier, run *BackupRun) error
	GetRun(ctx context.Context, q db.Querier, id uuid.UUID) (*BackupRun, error)
	ListRuns(ctx context.Context, q db.Querier, cursor *uuid.UUID, limit int) ([]BackupRun, error)
	ClaimPendingRun(ctx context.Context, q db.Querier, startedAt time.Time) (*BackupRun, error)
	CompleteRun(ctx context.Context, q db.Querier, id uuid.UUID, finishedAt time.Time, sizeBytes int64, fileName string) error
	FailRun(ctx context.Context, q db.Querier, id uuid.UUID, finishedAt time.Time, reason string) error
	MarkInterrupted(ctx context.Context, q db.Querier, finishedAt time.Time) (int, error)

	HasActiveRun(ctx context.Context, q db.Querier) (bool, error)
	LastSuccessfulRun(ctx context.Context, q db.Querier) (*BackupRun, error)
	ExpiredSuccessfulRuns(ctx context.Context, q db.Querier, cutoff time.Time, keepID uuid.UUID) ([]BackupRun, error)
	MarkFileDeleted(ctx context.Context, q db.Querier, id uuid.UUID, deletedAt time.Time) (bool, error)
}

const getSettingsQuery = `
SELECT
    enabled,
    to_char(time_of_day, 'HH24:MI'),
    timezone,
    retention_days,
    format,
    next_run_at,
    updated_at,
    updated_by
FROM maintenance.backup_settings
WHERE id = 1
`

const updateSettingsQuery = `
UPDATE maintenance.backup_settings
SET
    enabled = $1,
    time_of_day = $2::time,
    timezone = $3,
    retention_days = $4,
    format = $5,
    next_run_at = $6,
    updated_at = $7,
    updated_by = $8
WHERE id = 1
`

const insertRunQuery = `
INSERT INTO maintenance.backup_runs (
    id,
    trigger,
    status,
    created_at,
    started_at,
    finished_at,
    size_bytes,
    file_name,
    error,
    created_by,
    file_deleted_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
`

const getRunQuery = `
SELECT
    id,
    trigger,
    status,
    created_at,
    started_at,
    finished_at,
    size_bytes,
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
    trigger,
    status,
    created_at,
    started_at,
    finished_at,
    size_bytes,
    file_name,
    error,
    created_by,
    file_deleted_at
FROM maintenance.backup_runs
WHERE ($1::uuid IS NULL OR id < $1)
ORDER BY id DESC
LIMIT $2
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
    trigger,
    status,
    created_at,
    started_at,
    finished_at,
    size_bytes,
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
    file_name = $4,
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
    WHERE status IN ('pending', 'running')
)
`

const lastSuccessfulRunQuery = `
SELECT
    id,
    trigger,
    status,
    created_at,
    started_at,
    finished_at,
    size_bytes,
    file_name,
    error,
    created_by,
    file_deleted_at
FROM maintenance.backup_runs
WHERE status = 'succeeded'
  AND file_name IS NOT NULL
  AND file_deleted_at IS NULL
ORDER BY finished_at DESC NULLS LAST, created_at DESC
LIMIT 1
`

const expiredSuccessfulRunsQuery = `
SELECT
    id,
    trigger,
    status,
    created_at,
    started_at,
    finished_at,
    size_bytes,
    file_name,
    error,
    created_by,
    file_deleted_at
FROM maintenance.backup_runs
WHERE status = 'succeeded'
  AND file_name IS NOT NULL
  AND file_deleted_at IS NULL
  AND finished_at < $1
  AND id <> $2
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

// GetSettings возвращает singleton-настройки резервного копирования.
func (r *PgRepository) GetSettings(ctx context.Context, q db.Querier) (*BackupSettings, error) {
	var (
		settings  BackupSettings
		nextRunAt *time.Time
		updatedBy *uuid.UUID
	)

	err := q.QueryRow(ctx, getSettingsQuery).Scan(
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

	settings.NextRunAt = nextRunAt
	settings.UpdatedBy = updatedBy

	return &settings, nil
}

// UpdateSettings сохраняет singleton-настройки.
func (r *PgRepository) UpdateSettings(ctx context.Context, q db.Querier, settings *BackupSettings) error {
	if _, err := q.Exec(ctx, updateSettingsQuery,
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
		string(run.Trigger),
		string(run.Status),
		run.CreatedAt,
		run.StartedAt,
		run.FinishedAt,
		run.SizeBytes,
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

// ListRuns возвращает запуски в обратном хронологическом порядке.
func (r *PgRepository) ListRuns(ctx context.Context, q db.Querier, cursor *uuid.UUID, limit int) ([]BackupRun, error) {
	rows, err := q.Query(ctx, listRunsQuery, cursor, limit)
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
func (r *PgRepository) CompleteRun(ctx context.Context, q db.Querier, id uuid.UUID, finishedAt time.Time, sizeBytes int64, fileName string) error {
	if _, err := q.Exec(ctx, completeRunQuery, id, finishedAt, sizeBytes, fileName); err != nil {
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

// HasActiveRun сообщает, есть ли ожидающий или выполняющийся запуск.
func (r *PgRepository) HasActiveRun(ctx context.Context, q db.Querier) (bool, error) {
	var active bool
	if err := q.QueryRow(ctx, hasActiveRunQuery).Scan(&active); err != nil {
		return false, fmt.Errorf("проверить активный запуск: %w", err)
	}

	return active, nil
}

// LastSuccessfulRun возвращает последнюю успешную копию с существующим файлом.
func (r *PgRepository) LastSuccessfulRun(ctx context.Context, q db.Querier) (*BackupRun, error) {
	run, err := scanRun(q.QueryRow(ctx, lastSuccessfulRunQuery))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать последнюю успешную копию: %w", err)
	}

	return &run, nil
}

// ExpiredSuccessfulRuns возвращает успешные запуски старше срока, кроме последнего.
func (r *PgRepository) ExpiredSuccessfulRuns(ctx context.Context, q db.Querier, cutoff time.Time, keepID uuid.UUID) ([]BackupRun, error) {
	rows, err := q.Query(ctx, expiredSuccessfulRunsQuery, cutoff, keepID)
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
		trigger     string
		status      string
		fileName    *string
		errorText   *string
		createdBy   *uuid.UUID
		fileDeleted *time.Time
	)

	err := row.Scan(
		&run.ID,
		&trigger,
		&status,
		&run.CreatedAt,
		&run.StartedAt,
		&run.FinishedAt,
		&run.SizeBytes,
		&fileName,
		&errorText,
		&createdBy,
		&fileDeleted,
	)
	if err != nil {
		return BackupRun{}, err
	}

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
