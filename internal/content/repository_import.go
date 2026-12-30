package content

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

const importJobColumns = `
    id,
    kind,
    exam_year_id,
    status,
    settings,
    cursor,
    total,
    processed,
    verified,
    needs_review,
    failed,
    daily_processed,
    daily_date,
    limit_reached,
    last_error,
    created_by,
    started_at,
    finished_at,
    created_at,
    updated_at
`

const createImportJobQuery = `
INSERT INTO content.import_jobs (
    id, kind, exam_year_id, status, settings, cursor, total, processed, verified,
    needs_review, failed, daily_processed, daily_date, limit_reached, last_error,
    created_by, started_at, finished_at, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5::jsonb, $6::jsonb, $7, $8, $9,
    $10, $11, $12, $13, $14, $15,
    $16, $17, $18, $19, $19
)
`

const updateImportJobQuery = `
UPDATE content.import_jobs
SET settings = $2::jsonb,
    cursor = $3::jsonb,
    total = $4,
    updated_at = $5
WHERE id = $1
`

const adjustImportJobCountersQuery = `
UPDATE content.import_jobs
SET processed = GREATEST(processed + $2, 0),
    verified = GREATEST(verified + $3, 0),
    needs_review = GREATEST(needs_review + $4, 0),
    failed = GREATEST(failed + $5, 0),
    updated_at = $6
WHERE id = $1
`

const recordImportJobProcessedQuery = `
UPDATE content.import_jobs
SET daily_processed = CASE WHEN daily_date = $2::date THEN daily_processed + 1 ELSE 1 END,
    daily_date = $2::date,
    processed = processed + 1,
    verified = verified + CASE WHEN $3 = 'verified' THEN 1 ELSE 0 END,
    needs_review = needs_review + CASE WHEN $3 = 'needs_review' THEN 1 ELSE 0 END,
    failed = failed + CASE WHEN $3 = 'failed' THEN 1 ELSE 0 END,
    limit_reached = limit_reached OR ($4 > 0 AND (CASE WHEN daily_date = $2::date THEN daily_processed + 1 ELSE 1 END) >= $4),
    updated_at = $5
WHERE id = $1
RETURNING ` + importJobColumns

const markImportJobLimitReachedQuery = `
UPDATE content.import_jobs
SET limit_reached = true,
    last_error = $2,
    updated_at = $3
WHERE id = $1
`

const getImportJobQuery = `
SELECT ` + importJobColumns + `
FROM content.import_jobs
WHERE id = $1
`

const getActiveImportJobQuery = `
SELECT ` + importJobColumns + `
FROM content.import_jobs
WHERE status IN ('pending', 'running', 'paused')
ORDER BY created_at
LIMIT 1
`

const listImportJobsQuery = `
SELECT ` + importJobColumns + `
FROM content.import_jobs
WHERE ($1::uuid IS NULL OR id > $1)
  AND ($2::text IS NULL OR status = $2)
  AND ($3::text IS NULL OR kind = $3)
  AND ($4::uuid IS NULL OR exam_year_id = $4)
  AND (NOT $5::boolean OR status IN ('pending', 'running', 'paused') OR needs_review > 0 OR failed > 0)
ORDER BY id
LIMIT $6
`

const setImportJobStatusQuery = `
UPDATE content.import_jobs
SET status = $2,
    last_error = $3,
    limit_reached = CASE WHEN $2 = 'running' THEN false ELSE limit_reached END,
    started_at = CASE WHEN $2 = 'running' AND started_at IS NULL THEN $4 ELSE started_at END,
    finished_at = CASE WHEN $2 IN ('completed', 'failed', 'cancelled') THEN $4 ELSE NULL END,
    updated_at = $4
WHERE id = $1
`

const deleteImportJobQuery = `DELETE FROM content.import_jobs WHERE id = $1`

// CreateImportJob сохраняет работу импорта.
func (r *PgRepository) CreateImportJob(ctx context.Context, q db.Querier, job *ImportJob) error {
	settings, err := json.Marshal(job.Settings)
	if err != nil {
		return fmt.Errorf("сериализовать настройки импорта: %w", err)
	}
	cursor, err := json.Marshal(job.Cursor)
	if err != nil {
		return fmt.Errorf("сериализовать курсор импорта: %w", err)
	}
	if _, err := q.Exec(ctx, createImportJobQuery,
		job.ID, string(job.Kind), job.ExamYearID, string(job.Status), settings, cursor,
		job.Total, job.Processed, job.Verified, job.NeedsReview, job.Failed,
		job.DailyProcessed, job.DailyDate, job.LimitReached, job.LastError,
		job.CreatedBy, job.StartedAt, job.FinishedAt, job.CreatedAt,
	); err != nil {
		return wrapWriteError("создать работу импорта", err)
	}

	return nil
}

// UpdateImportJob обновляет работу импорта.
func (r *PgRepository) UpdateImportJob(ctx context.Context, q db.Querier, job *ImportJob) error {
	settings, err := json.Marshal(job.Settings)
	if err != nil {
		return fmt.Errorf("сериализовать настройки импорта: %w", err)
	}
	cursor, err := json.Marshal(job.Cursor)
	if err != nil {
		return fmt.Errorf("сериализовать курсор импорта: %w", err)
	}
	if _, err := q.Exec(ctx, updateImportJobQuery,
		job.ID, settings, cursor, job.Total, job.UpdatedAt,
	); err != nil {
		return wrapWriteError("обновить работу импорта", err)
	}

	return nil
}

// AdjustImportJobCounters атомарно меняет счётчики работы импорта.
func (r *PgRepository) AdjustImportJobCounters(ctx context.Context, q db.Querier, id uuid.UUID, delta ImportJobCounterDelta, now time.Time) error {
	if _, err := q.Exec(ctx, adjustImportJobCountersQuery,
		id, delta.Processed, delta.Verified, delta.NeedsReview, delta.Failed, now,
	); err != nil {
		return wrapWriteError("изменить счётчики работы импорта", err)
	}

	return nil
}

// RecordImportJobProcessed атомарно учитывает обработанный элемент и возвращает работу.
func (r *PgRepository) RecordImportJobProcessed(ctx context.Context, q db.Querier, id uuid.UUID, status ImportItemStatus, day time.Time, maxItemsPerDay int, now time.Time) (*ImportJob, error) {
	job, err := scanImportJob(q.QueryRow(ctx, recordImportJobProcessedQuery,
		id, day, string(status), maxItemsPerDay, now,
	))
	if err != nil {
		return nil, wrapWriteError("учесть обработанный элемент импорта", err)
	}

	return job, nil
}

// MarkImportJobLimitReached фиксирует достижение суточного предела.
func (r *PgRepository) MarkImportJobLimitReached(ctx context.Context, q db.Querier, id uuid.UUID, reason string, now time.Time) error {
	if _, err := q.Exec(ctx, markImportJobLimitReachedQuery, id, reason, now); err != nil {
		return wrapWriteError("зафиксировать предел работы импорта", err)
	}

	return nil
}

// GetImportJob возвращает работу импорта по идентификатору.
func (r *PgRepository) GetImportJob(ctx context.Context, q db.Querier, id uuid.UUID) (*ImportJob, error) {
	return scanImportJob(q.QueryRow(ctx, getImportJobQuery, id))
}

// GetActiveImportJob возвращает единственную активную работу.
func (r *PgRepository) GetActiveImportJob(ctx context.Context, q db.Querier) (*ImportJob, error) {
	return scanImportJob(q.QueryRow(ctx, getActiveImportJobQuery))
}

// ListImportJobs возвращает страницу работ импорта.
func (r *PgRepository) ListImportJobs(ctx context.Context, q db.Querier, filter ImportJobFilter) ([]ImportJob, error) {
	rows, err := q.Query(ctx, listImportJobsQuery,
		nullableUUID(filter.Cursor), nullableImportJobStatus(filter.Status),
		nullableImportJobKind(filter.Kind), nullableUUIDPtr(filter.ExamYearID), filter.Unfinished,
		normalizeLimit(filter.Limit),
	)
	if err != nil {
		return nil, fmt.Errorf("выбрать работы импорта: %w", err)
	}
	defer rows.Close()

	var jobs []ImportJob
	for rows.Next() {
		job, err := scanImportJob(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, *job)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать работы импорта: %w", err)
	}

	return jobs, nil
}

// SetImportJobStatus меняет состояние работы и фиксирует временные отметки.
func (r *PgRepository) SetImportJobStatus(ctx context.Context, q db.Querier, id uuid.UUID, status ImportJobStatus, lastError string, now time.Time) error {
	if _, err := q.Exec(ctx, setImportJobStatusQuery, id, string(status), lastError, now); err != nil {
		return fmt.Errorf("изменить состояние работы импорта: %w", err)
	}

	return nil
}

// DeleteImportJob удаляет работу импорта вместе с элементами очереди.
func (r *PgRepository) DeleteImportJob(ctx context.Context, q db.Querier, id uuid.UUID) error {
	if _, err := q.Exec(ctx, deleteImportJobQuery, id); err != nil {
		return wrapWriteError("удалить работу импорта", err)
	}

	return nil
}

const importItemColumns = `
    id,
    job_id,
    exam_year_id,
    source,
    external_id,
    COALESCE(external_guid, ''),
    COALESCE(source_url, ''),
    status,
    COALESCE(answer_type, ''),
    kes_codes,
    kim_number_id,
    topic_id,
    COALESCE(difficulty, ''),
    COALESCE(max_primary_score, 0),
    statement_md,
    statement_raw,
    images,
    options,
    COALESCE(answer_candidate, ''),
    COALESCE(answer_display, ''),
    answer_verified,
    ai_attempts,
    solve_attempts,
    content_hash,
    image_phash,
    task_id,
    error,
    review_reason,
    created_at,
    updated_at,
    (
        content.import_items.status = 'needs_review'
        OR EXISTS (
            SELECT 1
            FROM content.tasks t
            WHERE t.id = content.import_items.task_id
              AND (
                  COALESCE(t.answer_spec ->> 'kind', '') = ''
                  OR (
                      t.answer_spec ->> 'kind' = 'extended'
                      AND (
                          COALESCE(t.reference_solution_md, '') = ''
                          OR NOT EXISTS (
                              SELECT 1
                              FROM content.rubrics r
                              WHERE r.kim_number_id = t.kim_number_id
                                AND r.exam_year_id = t.exam_year_id
                                AND r.status = 'published'
                          )
                      )
                  )
              )
        )
    )
`

const createImportItemQuery = `
INSERT INTO content.import_items (
    id, job_id, exam_year_id, source, external_id, external_guid, source_url, status, answer_type,
    kes_codes, kim_number_id, topic_id, difficulty, max_primary_score, statement_md,
    statement_raw, images, options, answer_candidate, answer_display, answer_verified,
    ai_attempts, solve_attempts, content_hash, image_phash, task_id, error, review_reason,
    created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, NULLIF($6, ''), NULLIF($7, ''), $8, NULLIF($9, ''),
    $10, $11, $12, NULLIF($13, ''), $14, $15,
    $16, $17::jsonb, $18::jsonb, NULLIF($19, ''), NULLIF($20, ''), $21,
    $22, $23, $24, $25, $26, $27, $28,
    $29, $29
)
ON CONFLICT (exam_year_id, source, external_id) DO NOTHING
`

const getImportItemQuery = `
SELECT ` + importItemColumns + `
FROM content.import_items
WHERE id = $1
`

const getImportItemByExternalQuery = `
SELECT ` + importItemColumns + `
FROM content.import_items
WHERE exam_year_id = $1 AND source = $2 AND external_id = $3
`

const listImportItemsQuery = `
SELECT ` + importItemColumns + `
FROM content.import_items
WHERE job_id = $1
  AND ($2::timestamptz IS NULL OR (content.import_items.updated_at, content.import_items.id) < ($2::timestamptz, $3::uuid))
  AND ($4::text IS NULL OR status = $4)
  AND ($5::text = '' OR source = $5)
  AND ($6::numeric IS NULL OR EXISTS (
      SELECT 1 FROM content.external_task_matches m
      WHERE m.import_item_id = content.import_items.id AND m.score >= $6
  ))
  AND (NOT $8::boolean OR content.import_items.status = 'needs_review' OR EXISTS (
      SELECT 1
      FROM content.tasks t
      WHERE t.id = content.import_items.task_id
        AND (
            COALESCE(t.answer_spec ->> 'kind', '') = ''
            OR (
                t.answer_spec ->> 'kind' = 'extended'
                AND (
                    COALESCE(t.reference_solution_md, '') = ''
                    OR NOT EXISTS (
                        SELECT 1
                        FROM content.rubrics r
                        WHERE r.kim_number_id = t.kim_number_id
                          AND r.exam_year_id = t.exam_year_id
                          AND r.status = 'published'
                    )
                )
            )
        )
  ))
ORDER BY content.import_items.updated_at DESC, content.import_items.id DESC
LIMIT $7
`

const listPendingImportItemsQuery = `
SELECT ` + importItemColumns + `
FROM content.import_items
WHERE job_id = $1
  AND status IN ('pending', 'mapped')
  AND ($2::uuid IS NULL OR id > $2)
ORDER BY id
LIMIT $3
`

const updateImportItemQuery = `
UPDATE content.import_items
SET status = $2,
    answer_type = NULLIF($3, ''),
    kes_codes = $4,
    kim_number_id = $5,
    topic_id = $6,
    difficulty = NULLIF($7, ''),
    max_primary_score = $8,
    statement_md = $9,
    statement_raw = $10,
    images = $11::jsonb,
    options = $12::jsonb,
    answer_candidate = NULLIF($13, ''),
    answer_display = NULLIF($14, ''),
    answer_verified = $15,
    ai_attempts = $16,
    solve_attempts = $17,
    content_hash = $18,
    image_phash = $19,
    task_id = $20,
    error = $21,
    review_reason = $22,
    updated_at = $23
WHERE id = $1
`

const countImportItemsQuery = `
SELECT status, count(*)
FROM content.import_items
WHERE job_id = $1
GROUP BY status
`

// CreateImportItems пакетно сохраняет элементы очереди.
func (r *PgRepository) CreateImportItems(ctx context.Context, q db.Querier, items []ImportQueueItem) error {
	for _, item := range items {
		images, err := json.Marshal(item.Images)
		if err != nil {
			return fmt.Errorf("сериализовать изображения элемента импорта: %w", err)
		}
		options, err := json.Marshal(item.Options)
		if err != nil {
			return fmt.Errorf("сериализовать варианты элемента импорта: %w", err)
		}
		if _, err := q.Exec(ctx, createImportItemQuery,
			item.ID, item.JobID, item.ExamYearID, item.Source, item.ExternalID, item.ExternalGUID, item.SourceURL,
			string(item.Status), item.AnswerType, item.KesCodes, item.KimNumberID, item.TopicID,
			string(item.Difficulty), item.MaxPrimaryScore, item.StatementMD, item.StatementRaw,
			images, options, item.AnswerCandidate, item.AnswerDisplay, item.AnswerVerified,
			item.AIAttempts, item.SolveAttempts, item.ContentHash, item.ImagePHash, item.TaskID, item.Error,
			item.ReviewReason, item.CreatedAt,
		); err != nil {
			return wrapWriteError("сохранить элемент импорта", err)
		}
	}

	return nil
}

// GetImportItem возвращает элемент очереди.
func (r *PgRepository) GetImportItem(ctx context.Context, q db.Querier, id uuid.UUID) (*ImportQueueItem, error) {
	return scanImportItem(q.QueryRow(ctx, getImportItemQuery, id))
}

// GetImportItemByExternal возвращает элемент года по идентификатору источника.
func (r *PgRepository) GetImportItemByExternal(ctx context.Context, q db.Querier, examYearID uuid.UUID, source, externalID string) (*ImportQueueItem, error) {
	return scanImportItem(q.QueryRow(ctx, getImportItemByExternalQuery, examYearID, source, externalID))
}

// ListImportItems возвращает страницу элементов очереди.
func (r *PgRepository) ListImportItems(ctx context.Context, q db.Querier, filter ImportItemFilter) ([]ImportQueueItem, error) {
	var (
		cursorUpdatedAt any
		cursorID        any
	)
	if filter.Cursor != nil {
		cursorUpdatedAt = filter.Cursor.UpdatedAt
		cursorID = filter.Cursor.ID
	}
	rows, err := q.Query(ctx, listImportItemsQuery,
		filter.JobID, cursorUpdatedAt, cursorID, nullableImportItemStatus(filter.Status),
		filter.Source, filter.MinMatchScore, normalizeLimit(filter.Limit), filter.Incomplete,
	)
	if err != nil {
		return nil, fmt.Errorf("выбрать элементы импорта: %w", err)
	}
	defer rows.Close()

	return collectImportItems(rows)
}

// ListPendingImportItems возвращает следующую пачку необработанных элементов.
func (r *PgRepository) ListPendingImportItems(ctx context.Context, q db.Querier, jobID uuid.UUID, cursor uuid.UUID, limit int) ([]ImportQueueItem, error) {
	rows, err := q.Query(ctx, listPendingImportItemsQuery, jobID, nullableUUID(cursor), normalizeLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("выбрать необработанные элементы импорта: %w", err)
	}
	defer rows.Close()

	return collectImportItems(rows)
}

// UpdateImportItem обновляет элемент очереди.
func (r *PgRepository) UpdateImportItem(ctx context.Context, q db.Querier, item *ImportQueueItem) error {
	images, err := json.Marshal(item.Images)
	if err != nil {
		return fmt.Errorf("сериализовать изображения элемента импорта: %w", err)
	}
	options, err := json.Marshal(item.Options)
	if err != nil {
		return fmt.Errorf("сериализовать варианты элемента импорта: %w", err)
	}
	if _, err := q.Exec(ctx, updateImportItemQuery,
		item.ID, string(item.Status), item.AnswerType, item.KesCodes, item.KimNumberID, item.TopicID,
		string(item.Difficulty), item.MaxPrimaryScore, item.StatementMD, item.StatementRaw,
		images, options, item.AnswerCandidate, item.AnswerDisplay, item.AnswerVerified,
		item.AIAttempts, item.SolveAttempts, item.ContentHash, item.ImagePHash, item.TaskID, item.Error,
		item.ReviewReason, item.UpdatedAt,
	); err != nil {
		return wrapWriteError("обновить элемент импорта", err)
	}

	return nil
}

const syncImportItemTaskMappingQuery = `
UPDATE content.import_items
SET kim_number_id = $2,
    topic_id = $3
WHERE task_id = $1
`

// SyncImportItemTaskMapping обновляет сохранённое сопоставление элемента
// импорта после изменения темы или номера КИМ связанного задания.
func (r *PgRepository) SyncImportItemTaskMapping(
	ctx context.Context, q db.Querier, taskID, kimNumberID uuid.UUID, topicID *uuid.UUID,
) error {
	if _, err := q.Exec(ctx, syncImportItemTaskMappingQuery, taskID, kimNumberID, topicID); err != nil {
		return wrapWriteError("обновить сопоставление элемента импорта", err)
	}

	return nil
}

// CountImportItems возвращает число элементов по статусам.
func (r *PgRepository) CountImportItems(ctx context.Context, q db.Querier, jobID uuid.UUID) (map[ImportItemStatus]int, error) {
	rows, err := q.Query(ctx, countImportItemsQuery, jobID)
	if err != nil {
		return nil, fmt.Errorf("посчитать элементы импорта: %w", err)
	}
	defer rows.Close()

	counts := make(map[ImportItemStatus]int)
	for rows.Next() {
		var status ImportItemStatus
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, fmt.Errorf("прочитать счётчики элементов импорта: %w", err)
		}
		counts[status] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать счётчики элементов импорта: %w", err)
	}

	return counts, nil
}

const externalTaskColumns = `
    id,
    source,
    external_id,
    COALESCE(url, ''),
    statement_md,
    answer_text,
    solution_md,
    content_hash,
    image_phash,
    fetched_at
`

const upsertExternalTaskQuery = `
INSERT INTO content.external_tasks (
    id, source, external_id, url, statement_md, answer_text, solution_md, content_hash, image_phash, fetched_at
) VALUES ($1, $2, $3, NULLIF($4, ''), $5, $6, $7, $8, $9, $10)
ON CONFLICT (source, external_id) DO UPDATE
SET url = EXCLUDED.url,
    statement_md = EXCLUDED.statement_md,
    answer_text = EXCLUDED.answer_text,
    solution_md = EXCLUDED.solution_md,
    content_hash = EXCLUDED.content_hash,
    image_phash = EXCLUDED.image_phash,
    fetched_at = EXCLUDED.fetched_at
RETURNING id
`

const getExternalTaskQuery = `
SELECT ` + externalTaskColumns + `
FROM content.external_tasks
WHERE id = $1
`

const externalMatchColumns = `
    id,
    external_task_id,
    import_item_id,
    score,
    method,
    status,
    decided_by,
    created_at,
    updated_at
`

const createExternalMatchQuery = `
INSERT INTO content.external_task_matches (
    id, external_task_id, import_item_id, score, method, status, decided_by, created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8)
ON CONFLICT (external_task_id, import_item_id) DO NOTHING
`

const getExternalMatchQuery = `
SELECT ` + externalMatchColumns + `
FROM content.external_task_matches
WHERE id = $1
`

const listExternalMatchesByItemQuery = `
SELECT ` + externalMatchColumns + `
FROM content.external_task_matches
WHERE import_item_id = $1
ORDER BY score DESC, id
`

const setExternalMatchStatusQuery = `
UPDATE content.external_task_matches
SET status = $2, decided_by = $3, updated_at = $4
WHERE id = $1
`

// UpsertExternalTask сохраняет снимок внешнего источника.
func (r *PgRepository) UpsertExternalTask(ctx context.Context, q db.Querier, task *ExternalTask) error {
	if err := q.QueryRow(ctx, upsertExternalTaskQuery,
		task.ID, task.Source, task.ExternalID, task.URL, task.StatementMD, task.AnswerText,
		task.SolutionMD, task.ContentHash, task.ImagePHash, task.FetchedAt,
	).Scan(&task.ID); err != nil {
		return wrapWriteError("сохранить снимок внешнего задания", err)
	}

	return nil
}

// GetExternalTask возвращает снимок внешнего источника.
func (r *PgRepository) GetExternalTask(ctx context.Context, q db.Querier, id uuid.UUID) (*ExternalTask, error) {
	return scanExternalTask(q.QueryRow(ctx, getExternalTaskQuery, id))
}

// CreateExternalMatch сохраняет привязку снимка к элементу.
func (r *PgRepository) CreateExternalMatch(ctx context.Context, q db.Querier, match *ExternalTaskMatch) error {
	if _, err := q.Exec(ctx, createExternalMatchQuery,
		match.ID, match.ExternalTaskID, match.ImportItemID, match.Score, string(match.Method),
		string(match.Status), match.DecidedBy, match.CreatedAt,
	); err != nil {
		return wrapWriteError("сохранить привязку снимка", err)
	}

	return nil
}

// GetExternalMatch возвращает привязку снимка.
func (r *PgRepository) GetExternalMatch(ctx context.Context, q db.Querier, id uuid.UUID) (*ExternalTaskMatch, error) {
	return scanExternalMatch(q.QueryRow(ctx, getExternalMatchQuery, id))
}

// ListExternalMatchesByItem возвращает привязки элемента.
func (r *PgRepository) ListExternalMatchesByItem(ctx context.Context, q db.Querier, importItemID uuid.UUID) ([]ExternalTaskMatch, error) {
	rows, err := q.Query(ctx, listExternalMatchesByItemQuery, importItemID)
	if err != nil {
		return nil, fmt.Errorf("выбрать привязки снимков: %w", err)
	}
	defer rows.Close()

	var matches []ExternalTaskMatch
	for rows.Next() {
		match, err := scanExternalMatch(rows)
		if err != nil {
			return nil, err
		}
		matches = append(matches, *match)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать привязки снимков: %w", err)
	}

	return matches, nil
}

// SetExternalMatchStatus меняет состояние привязки.
func (r *PgRepository) SetExternalMatchStatus(ctx context.Context, q db.Querier, id uuid.UUID, status ExternalMatchStatus, decidedBy *uuid.UUID, now time.Time) error {
	if _, err := q.Exec(ctx, setExternalMatchStatusQuery, id, string(status), decidedBy, now); err != nil {
		return fmt.Errorf("изменить состояние привязки снимка: %w", err)
	}

	return nil
}

const getImportPresetQuery = `
SELECT
    exam_id,
    source_bank,
    project_guid,
    list_url,
    sdamgia_url,
    updated_at
FROM content.import_presets
WHERE exam_id = $1
`

const upsertImportPresetQuery = `
INSERT INTO content.import_presets (
    exam_id, source_bank, project_guid, list_url, sdamgia_url, updated_at
) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (exam_id) DO UPDATE SET
    source_bank = EXCLUDED.source_bank,
    project_guid = EXCLUDED.project_guid,
    list_url = EXCLUDED.list_url,
    sdamgia_url = EXCLUDED.sdamgia_url,
    updated_at = EXCLUDED.updated_at
`

// GetImportPreset возвращает сохранённые настройки источника для трека.
func (r *PgRepository) GetImportPreset(ctx context.Context, q db.Querier, examID uuid.UUID) (*ImportPreset, error) {
	var preset ImportPreset
	err := q.QueryRow(ctx, getImportPresetQuery, examID).Scan(
		&preset.ExamID, &preset.SourceBank, &preset.ProjectGUID, &preset.ListURL, &preset.SdamgiaURL, &preset.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать настройки источника импорта: %w", err)
	}

	return &preset, nil
}

// UpsertImportPreset сохраняет настройки источника для трека.
func (r *PgRepository) UpsertImportPreset(ctx context.Context, q db.Querier, preset *ImportPreset, now time.Time) error {
	if _, err := q.Exec(ctx, upsertImportPresetQuery,
		preset.ExamID, string(preset.SourceBank), preset.ProjectGUID, preset.ListURL, preset.SdamgiaURL, now,
	); err != nil {
		return wrapWriteError("сохранить настройки источника импорта", err)
	}

	return nil
}

func scanImportJob(row rowScanner) (*ImportJob, error) {
	var (
		job      ImportJob
		settings []byte
		cursor   []byte
	)
	err := row.Scan(
		&job.ID, &job.Kind, &job.ExamYearID, &job.Status, &settings, &cursor,
		&job.Total, &job.Processed, &job.Verified, &job.NeedsReview, &job.Failed,
		&job.DailyProcessed, &job.DailyDate, &job.LimitReached, &job.LastError,
		&job.CreatedBy, &job.StartedAt, &job.FinishedAt, &job.CreatedAt, &job.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать работу импорта: %w", err)
	}
	if err := json.Unmarshal(settings, &job.Settings); err != nil {
		return nil, fmt.Errorf("разобрать настройки работы импорта: %w", err)
	}
	if err := json.Unmarshal(cursor, &job.Cursor); err != nil {
		return nil, fmt.Errorf("разобрать курсор работы импорта: %w", err)
	}

	return &job, nil
}

func scanImportItem(row rowScanner) (*ImportQueueItem, error) {
	var (
		item    ImportQueueItem
		images  []byte
		options []byte
	)
	err := row.Scan(
		&item.ID, &item.JobID, &item.ExamYearID, &item.Source, &item.ExternalID, &item.ExternalGUID, &item.SourceURL,
		&item.Status, &item.AnswerType, &item.KesCodes, &item.KimNumberID, &item.TopicID,
		&item.Difficulty, &item.MaxPrimaryScore, &item.StatementMD, &item.StatementRaw,
		&images, &options, &item.AnswerCandidate, &item.AnswerDisplay, &item.AnswerVerified,
		&item.AIAttempts, &item.SolveAttempts, &item.ContentHash, &item.ImagePHash, &item.TaskID, &item.Error,
		&item.ReviewReason, &item.CreatedAt, &item.UpdatedAt, &item.Incomplete,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать элемент импорта: %w", err)
	}
	if len(images) > 0 {
		if err := json.Unmarshal(images, &item.Images); err != nil {
			return nil, fmt.Errorf("разобрать изображения элемента импорта: %w", err)
		}
	}
	if len(options) > 0 {
		if err := json.Unmarshal(options, &item.Options); err != nil {
			return nil, fmt.Errorf("разобрать варианты элемента импорта: %w", err)
		}
	}

	return &item, nil
}

func collectImportItems(rows pgx.Rows) ([]ImportQueueItem, error) {
	var items []ImportQueueItem
	for rows.Next() {
		item, err := scanImportItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать элементы импорта: %w", err)
	}

	return items, nil
}

func scanExternalTask(row rowScanner) (*ExternalTask, error) {
	var task ExternalTask
	err := row.Scan(
		&task.ID, &task.Source, &task.ExternalID, &task.URL, &task.StatementMD,
		&task.AnswerText, &task.SolutionMD, &task.ContentHash, &task.ImagePHash, &task.FetchedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать снимок внешнего задания: %w", err)
	}

	return &task, nil
}

func scanExternalMatch(row rowScanner) (*ExternalTaskMatch, error) {
	var match ExternalTaskMatch
	err := row.Scan(
		&match.ID, &match.ExternalTaskID, &match.ImportItemID, &match.Score, &match.Method,
		&match.Status, &match.DecidedBy, &match.CreatedAt, &match.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать привязку снимка: %w", err)
	}

	return &match, nil
}

func nullableImportJobStatus(status *ImportJobStatus) any {
	if status == nil {
		return nil
	}

	return string(*status)
}

func nullableImportJobKind(kind *ImportJobKind) any {
	if kind == nil {
		return nil
	}

	return string(*kind)
}

func nullableImportItemStatus(status *ImportItemStatus) any {
	if status == nil {
		return nil
	}

	return string(*status)
}
