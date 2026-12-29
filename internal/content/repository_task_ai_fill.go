package content

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"oge-ege/internal/shared/db"
)

const taskAIFillTopicMissingSQL = `(topic_id IS NULL OR NOT EXISTS (
    SELECT 1
    FROM content.topics tp
    WHERE tp.id = content.tasks.topic_id
      AND tp.node_type = 'subtopic'
))`

const taskAIFillSolutionMissingSQL = `btrim(COALESCE(reference_solution_md, '')) = ''`

const taskAIFillAnswerMissingSQL = `btrim(COALESCE(answer_display, '')) = ''`

// Условие согласовано с ParseIllustrations: маркер — строка, которая после
// обрезки пробелов равна ```illustration.
const taskAIFillIllustrationsMissingSQL = "reference_solution_md ~ '(^|\\n)[[:blank:]]*```illustration[[:blank:]]*\\r?(\\n|$)'"

const taskAIFillAnyMissingSQL = `(` + taskAIFillTopicMissingSQL + ` OR ` +
	taskAIFillSolutionMissingSQL + ` OR ` + taskAIFillAnswerMissingSQL + ` OR ` +
	taskAIFillIllustrationsMissingSQL + `)`

const taskAIFillFilterSQL = `
WHERE status = 'draft'
  AND ($1::uuid IS NULL OR exam_year_id = $1)
  AND ($2::uuid IS NULL OR kim_number_id = $2)
  AND ($3::uuid IS NULL OR topic_id = $3)
  AND ($4::text = ''
      OR statement_md ILIKE '%' || $4 || '%'
      OR EXISTS (
          SELECT 1
          FROM content.import_items ii
          WHERE ii.task_id = content.tasks.id
            AND ii.external_id ILIKE '%' || $4 || '%'
      ))
  AND ($5::text IS NULL OR $5::text = 'draft')
  AND ($6::uuid IS NULL OR id = $6)
`

const taskAIFillStatsQuery = `
SELECT
    COUNT(*) FILTER (WHERE ` + taskAIFillTopicMissingSQL + `),
    COUNT(*) FILTER (WHERE ` + taskAIFillSolutionMissingSQL + `),
    COUNT(*) FILTER (WHERE ` + taskAIFillAnswerMissingSQL + `),
    COUNT(*) FILTER (WHERE ` + taskAIFillIllustrationsMissingSQL + `),
    COUNT(*) FILTER (WHERE ` + taskAIFillAnyMissingSQL + `)
FROM content.tasks
` + taskAIFillFilterSQL

const listTaskAIFillCandidatesQuery = `
SELECT ` + taskColumns + `
FROM content.tasks
` + taskAIFillFilterSQL + `
  AND ` + taskAIFillAnyMissingSQL + `
ORDER BY id
LIMIT $7
`

const lockTaskQuery = `SELECT id FROM content.tasks WHERE id = $1 FOR UPDATE`

const deleteTaskAIFillMarksQuery = `DELETE FROM content.task_ai_fill_marks WHERE task_id = $1`

const markTaskAIFillErrorQuery = `
INSERT INTO content.task_ai_fill_marks (task_id, error_step, error_message, failed_at, updated_at)
VALUES ($1, $2, $3, $4, $4)
ON CONFLICT (task_id) DO UPDATE
SET error_step = EXCLUDED.error_step,
    error_message = EXCLUDED.error_message,
    failed_at = EXCLUDED.failed_at,
    updated_at = EXCLUDED.updated_at
`

const clearTaskAIFillErrorQuery = `
UPDATE content.task_ai_fill_marks
SET error_step = '',
    error_message = '',
    failed_at = NULL,
    updated_at = $2
WHERE task_id = $1
`

const deleteEmptyTaskAIFillMarksQuery = `
DELETE FROM content.task_ai_fill_marks
WHERE task_id = $1
  AND error_step = ''
  AND error_message = ''
  AND failed_at IS NULL
  AND kim_changed_at IS NULL
  AND previous_kim_number IS NULL
`

const setTaskAIFillKimChangeQuery = `
INSERT INTO content.task_ai_fill_marks (task_id, kim_changed_at, previous_kim_number, updated_at)
VALUES ($1, $2, $3, $2)
ON CONFLICT (task_id) DO UPDATE
SET kim_changed_at = EXCLUDED.kim_changed_at,
    previous_kim_number = COALESCE(content.task_ai_fill_marks.previous_kim_number, EXCLUDED.previous_kim_number),
    updated_at = EXCLUDED.updated_at
`

// LockTask блокирует строку задания до конца транзакции.
func (r *PgRepository) LockTask(ctx context.Context, q db.Querier, id uuid.UUID) error {
	var locked uuid.UUID
	err := q.QueryRow(ctx, lockTaskQuery, id).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("заблокировать задание: %w", err)
	}

	return nil
}

// TaskAIFillStats считает неполные черновики по фильтру списка.
func (r *PgRepository) TaskAIFillStats(ctx context.Context, q db.Querier, filter TaskFilter) (TaskAIFillStats, error) {
	var stats TaskAIFillStats
	err := q.QueryRow(ctx, taskAIFillStatsQuery,
		nullableUUIDPtr(filter.ExamYearID), nullableUUIDPtr(filter.KimNumberID),
		nullableUUIDPtr(filter.TopicID), filter.Query, nullableStatus(filter.Status),
		nullableUUIDPtr(filter.TaskID),
	).Scan(
		&stats.TopicMissing, &stats.SolutionMissing, &stats.AnswerMissing,
		&stats.IllustrationsMissing, &stats.All,
	)
	if err != nil {
		return TaskAIFillStats{}, fmt.Errorf("посчитать неполные черновики: %w", err)
	}

	return stats, nil
}

// ListTaskAIFillCandidates выбирает неполные черновики по фильтру списка.
func (r *PgRepository) ListTaskAIFillCandidates(ctx context.Context, q db.Querier, filter TaskFilter, limit int) ([]Task, error) {
	rows, err := q.Query(ctx, listTaskAIFillCandidatesQuery,
		nullableUUIDPtr(filter.ExamYearID), nullableUUIDPtr(filter.KimNumberID),
		nullableUUIDPtr(filter.TopicID), filter.Query, nullableStatus(filter.Status),
		nullableUUIDPtr(filter.TaskID), limit,
	)
	if err != nil {
		return nil, fmt.Errorf("выбрать черновики для AI-заполнения: %w", err)
	}
	defer rows.Close()

	tasks, err := collectTasks(rows)
	if err != nil {
		return nil, err
	}
	if tasks == nil {
		tasks = make([]Task, 0)
	}

	return tasks, nil
}

// DeleteTaskAIFillMarks снимает обе метки AI-заполнения задания.
func (r *PgRepository) DeleteTaskAIFillMarks(ctx context.Context, q db.Querier, taskID uuid.UUID) error {
	if _, err := q.Exec(ctx, deleteTaskAIFillMarksQuery, taskID); err != nil {
		return fmt.Errorf("снять метки AI-заполнения: %w", err)
	}

	return nil
}

// MarkTaskAIFillError записывает метку ошибки, не затрагивая метку КИМ.
func (r *PgRepository) MarkTaskAIFillError(ctx context.Context, q db.Querier, taskID uuid.UUID, step, message string, now time.Time) error {
	if _, err := q.Exec(ctx, markTaskAIFillErrorQuery, taskID, step, message, now); err != nil {
		return fmt.Errorf("сохранить метку ошибки AI-заполнения: %w", err)
	}

	return nil
}

// ClearTaskAIFillError снимает только метку ошибки AI-заполнения.
func (r *PgRepository) ClearTaskAIFillError(ctx context.Context, q db.Querier, taskID uuid.UUID, now time.Time) error {
	if _, err := q.Exec(ctx, clearTaskAIFillErrorQuery, taskID, now); err != nil {
		return fmt.Errorf("снять метку ошибки AI-заполнения: %w", err)
	}
	if _, err := q.Exec(ctx, deleteEmptyTaskAIFillMarksQuery, taskID); err != nil {
		return fmt.Errorf("удалить пустые метки AI-заполнения: %w", err)
	}

	return nil
}

// SetTaskAIFillKimChange записывает метку изменения КИМ, сохраняя ошибку.
func (r *PgRepository) SetTaskAIFillKimChange(ctx context.Context, q db.Querier, taskID uuid.UUID, previousKimNumber int, now time.Time) error {
	if _, err := q.Exec(ctx, setTaskAIFillKimChangeQuery, taskID, now, previousKimNumber); err != nil {
		return fmt.Errorf("сохранить метку изменения КИМ: %w", err)
	}

	return nil
}
