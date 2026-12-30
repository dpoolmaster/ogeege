package content

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"oge-ege/internal/shared/db"
)

const taskColumns = `
    id,
    exam_year_id,
    kim_number_id,
    topic_id,
    kes_element_id,
    difficulty,
    statement_md,
    statement_raw,
    answer_spec,
    COALESCE(answer_display, ''),
    COALESCE(reference_solution_md, ''),
    source,
    COALESCE(source_ref, ''),
    status,
    is_public,
    content_hash,
    version,
    created_by,
    created_at,
    updated_at,
    COALESCE((
        SELECT ii.external_id
        FROM content.import_items ii
        WHERE ii.task_id = content.tasks.id
        ORDER BY (ii.source = 'fipi') DESC, ii.created_at
        LIMIT 1
    ), ''),
    COALESCE((
        SELECT ii.source_url
        FROM content.import_items ii
        WHERE ii.task_id = content.tasks.id
        ORDER BY (ii.source = 'fipi') DESC, ii.created_at
        LIMIT 1
    ), ''),
    EXISTS (
        SELECT 1
        FROM content.rubrics r
        WHERE r.kim_number_id = content.tasks.kim_number_id
          AND r.exam_year_id = content.tasks.exam_year_id
          AND r.status = 'published'
    ),
    EXISTS (
        SELECT 1
        FROM content.topics tp
        WHERE tp.id = content.tasks.topic_id
          AND tp.node_type = 'subtopic'
    ),
    EXISTS (
        SELECT 1
        FROM content.kim_topics kt
        JOIN content.topics ktp ON ktp.id = kt.topic_id
        JOIN content.exam_years kt_year ON kt_year.id = content.tasks.exam_year_id
        WHERE kt.kim_number_id = content.tasks.kim_number_id
          AND ktp.node_type = 'subtopic'
          AND ktp.exam_id = kt_year.exam_id
    ),
    COALESCE((
        SELECT m.error_step
        FROM content.task_ai_fill_marks m
        WHERE m.task_id = content.tasks.id
    ), ''),
    COALESCE((
        SELECT m.error_message
        FROM content.task_ai_fill_marks m
        WHERE m.task_id = content.tasks.id
    ), ''),
    (
        SELECT m.failed_at
        FROM content.task_ai_fill_marks m
        WHERE m.task_id = content.tasks.id
    ),
    (
        SELECT m.kim_changed_at
        FROM content.task_ai_fill_marks m
        WHERE m.task_id = content.tasks.id
    ),
    (
        SELECT m.previous_kim_number
        FROM content.task_ai_fill_marks m
        WHERE m.task_id = content.tasks.id
    )
`

const createTaskQuery = `
INSERT INTO content.tasks (
    id, exam_year_id, kim_number_id, topic_id, kes_element_id, difficulty, statement_md, statement_raw, answer_spec,
    answer_display, reference_solution_md, source, source_ref, status, is_public, content_hash,
    version, created_by, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb,
    NULLIF($10, ''), NULLIF($11, ''), $12, NULLIF($13, ''), $14, $15, $16,
    $17, $18, $19, $19
)
`

const updateTaskQuery = `
UPDATE content.tasks
SET kim_number_id = $2,
    topic_id = $3,
    kes_element_id = $4,
    difficulty = $5,
    statement_md = $6,
    statement_raw = $7,
    answer_spec = $8::jsonb,
    answer_display = NULLIF($9, ''),
    reference_solution_md = NULLIF($10, ''),
    source = $11,
    source_ref = NULLIF($12, ''),
    status = $13,
    is_public = $14,
    content_hash = $15,
    version = $16,
    updated_at = $17
WHERE id = $1
`

const getTaskQuery = `
SELECT ` + taskColumns + `
FROM content.tasks
WHERE id = $1
`

const getTaskByHashInYearQuery = `
SELECT ` + taskColumns + `
FROM content.tasks
WHERE exam_year_id = $1 AND content_hash = $2
`

const listTasksQuery = `
SELECT ` + taskColumns + `
FROM content.tasks
WHERE ($1::uuid IS NULL OR id > $1)
  AND ($9::uuid IS NULL OR id = $9)
  AND ($2::uuid IS NULL OR exam_year_id = $2)
  AND ($3::uuid IS NULL OR kim_number_id = $3)
  AND ($4::uuid IS NULL OR topic_id = $4)
  AND ($5::text IS NULL OR status = $5)
  AND ($6::text = ''
      OR statement_md ILIKE '%' || $6 || '%'
      OR EXISTS (
          SELECT 1
          FROM content.import_items ii
          WHERE ii.task_id = content.tasks.id
            AND ii.external_id ILIKE '%' || $6 || '%'
      ))
  AND (NOT $8::boolean OR (
      COALESCE(answer_spec ->> 'kind', '') = ''
      OR (
          answer_spec ->> 'kind' = 'extended'
          AND (
              COALESCE(reference_solution_md, '') = ''
              OR NOT EXISTS (
                  SELECT 1
                  FROM content.rubrics r
                  WHERE r.kim_number_id = content.tasks.kim_number_id
                    AND r.exam_year_id = content.tasks.exam_year_id
                    AND r.status = 'published'
              )
          )
      )
  ))
ORDER BY id
LIMIT $7
`

const taskFilterPredicates = `
WHERE ($1::uuid IS NULL OR exam_year_id = $1)
  AND ($2::uuid IS NULL OR kim_number_id = $2)
  AND ($3::uuid IS NULL OR topic_id = $3)
  AND ($4::text IS NULL OR status = $4)
  AND ($7::uuid IS NULL OR id = $7)
  AND ($5::text = ''
      OR statement_md ILIKE '%' || $5 || '%'
      OR EXISTS (
          SELECT 1
          FROM content.import_items ii
          WHERE ii.task_id = content.tasks.id
            AND ii.external_id ILIKE '%' || $5 || '%'
      ))
  AND (NOT $6::boolean OR (
      COALESCE(answer_spec ->> 'kind', '') = ''
      OR (
          answer_spec ->> 'kind' = 'extended'
          AND (
              COALESCE(reference_solution_md, '') = ''
              OR NOT EXISTS (
                  SELECT 1
                  FROM content.rubrics r
                  WHERE r.kim_number_id = content.tasks.kim_number_id
                    AND r.exam_year_id = content.tasks.exam_year_id
                    AND r.status = 'published'
              )
          )
      )
  ))
`

const listTasksPageQuery = `
SELECT ` + taskColumns + `
FROM content.tasks
` + taskFilterPredicates + `
ORDER BY id
LIMIT $8 OFFSET $9
`

const countTasksQuery = `
SELECT COUNT(*)
FROM content.tasks
` + taskFilterPredicates + `
`

const listPublicTasksQuery = `
SELECT ` + taskColumns + `
FROM content.tasks
WHERE status = 'published' AND is_public = true
  AND ($1::uuid IS NULL OR id > $1)
  AND ($2::uuid IS NULL OR exam_year_id = $2)
  AND ($3::uuid IS NULL OR kim_number_id = $3)
  AND ($4::uuid IS NULL OR topic_id = $4)
  AND ($5::text = '' OR statement_md ILIKE '%' || $5 || '%')
  AND ($6::uuid IS NULL OR exam_year_id IN (
      SELECT id FROM content.exam_years WHERE exam_id = $6
  ))
  AND ($7::text[] IS NULL OR answer_spec->>'kind' = ANY($7::text[]))
  AND (NOT $8::boolean OR NOT EXISTS (
      SELECT 1
      FROM content.variant_tasks vt
      JOIN content.variants v ON v.id = vt.variant_id
      WHERE vt.task_id = content.tasks.id
        AND v.kind = 'mock'
        AND v.status = 'published'
  ))
  AND ($9::uuid[] IS NULL OR topic_id = ANY($9::uuid[]))
ORDER BY id
LIMIT $10
`

const listLearningUnitsQuery = `
SELECT DISTINCT t.topic_id
FROM content.tasks AS t
JOIN content.topics AS tp ON tp.id = t.topic_id
WHERE t.exam_year_id = $1
  AND t.status = 'published'
  AND t.is_public
  AND t.topic_id IS NOT NULL
  AND tp.node_type <> 'section'
  AND t.answer_spec ->> 'kind' = ANY($2::text[])
ORDER BY t.topic_id
`

const setTaskStatusQuery = `
UPDATE content.tasks
SET status = $2, is_public = $3, updated_at = $4
WHERE id = $1
`

const updateTaskTopicQuery = `
UPDATE content.tasks
SET topic_id = $2,
    version = $3,
    updated_at = $4
WHERE id = $1
`

const listTaskTopicCandidatesQuery = `
SELECT
    t.id,
    t.code,
    t.title,
    t.node_type,
    COALESCE(section.code, ''),
    COALESCE(section.title, ''),
    COALESCE(parent.code, ''),
    COALESCE(parent.title, '')
FROM content.kim_topics kt
JOIN content.topics t ON t.id = kt.topic_id
LEFT JOIN content.topics parent ON parent.id = t.parent_id
LEFT JOIN content.topics section ON section.id = parent.parent_id
WHERE kt.kim_number_id = $1
  AND t.node_type = 'subtopic'
  AND t.exam_id = $2
ORDER BY t.order_index, t.code, t.id
`

const deleteTaskQuery = `DELETE FROM content.tasks WHERE id = $1`

const createTaskVersionQuery = `
INSERT INTO content.task_versions (
    id, task_id, version, statement_md, statement_raw, answer_spec, answer_display, reference_solution_md,
    difficulty, kim_number_id, topic_id, source, source_ref, created_by, created_at
) VALUES ($1, $2, $3, $4, $5, $6::jsonb, NULLIF($7, ''), NULLIF($8, ''), $9, $10, $11, $12, NULLIF($13, ''), $14, $15)
`

const taskVersionColumns = `
    id,
    task_id,
    version,
    statement_md,
    statement_raw,
    answer_spec,
    COALESCE(answer_display, ''),
    COALESCE(reference_solution_md, ''),
    difficulty,
    kim_number_id,
    topic_id,
    source,
    COALESCE(source_ref, ''),
    created_by,
    created_at
`

const listTaskVersionsQuery = `
SELECT ` + taskVersionColumns + `
FROM content.task_versions
WHERE task_id = $1
ORDER BY version DESC
`

const listCandidateTasksQuery = `
SELECT ` + taskColumns + `
FROM content.tasks
WHERE status = 'published' AND is_public = true
  AND exam_year_id = $1
  AND kim_number_id = $2
  AND ($3::text IS NULL OR difficulty = $3)
  AND ($4::uuid IS NULL OR topic_id = $4)
ORDER BY id
`

const createTaskAttachmentQuery = `
INSERT INTO content.task_attachments (id, task_id, kind, storage_key, url, alt, created_at)
VALUES ($1, $2, $3, $4, NULLIF($5, ''), NULLIF($6, ''), $7)
`

const listTaskAttachmentsQuery = `
SELECT id, task_id, kind, storage_key, COALESCE(url, ''), COALESCE(alt, ''), created_at
FROM content.task_attachments
WHERE task_id = $1
ORDER BY created_at
`

const listTaskOptionsQuery = `
SELECT id, task_id, position, content_md, is_correct
FROM content.task_options
WHERE task_id = $1
ORDER BY position
`

const deleteTaskOptionsQuery = `DELETE FROM content.task_options WHERE task_id = $1`

const createTaskOptionQuery = `
INSERT INTO content.task_options (id, task_id, position, content_md, is_correct)
VALUES ($1, $2, $3, $4, $5)
`

const insertTaskChangeQuery = `
INSERT INTO content.task_changes (id, task_id, actor_id, actor_role, action, changes, created_at)
VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7)
`

const listTaskChangesQuery = `
SELECT id, task_id, actor_id, actor_role, action, changes, created_at
FROM content.task_changes
WHERE task_id = $1
  AND ($2::timestamptz IS NULL OR (created_at, id) < ($2::timestamptz, $3::uuid))
ORDER BY created_at DESC, id DESC
LIMIT $4
`

// CreateTask сохраняет активную версию задания.
func (r *PgRepository) CreateTask(ctx context.Context, q db.Querier, task *Task) error {
	if _, err := q.Exec(ctx, createTaskQuery,
		task.ID, task.ExamYearID, task.KimNumberID, task.TopicID, task.KesElementID, string(task.Difficulty),
		task.StatementMD, task.StatementRaw, []byte(task.AnswerSpec), task.AnswerDisplay, task.ReferenceSolutionMD,
		task.Source, task.SourceRef, string(task.Status), task.IsPublic, task.ContentHash, task.Version,
		task.CreatedBy, task.CreatedAt,
	); err != nil {
		return wrapWriteError("создать задание", err)
	}

	return nil
}

// UpdateTask обновляет активную версию задания.
func (r *PgRepository) UpdateTask(ctx context.Context, q db.Querier, task *Task) error {
	if _, err := q.Exec(ctx, updateTaskQuery,
		task.ID, task.KimNumberID, task.TopicID, task.KesElementID, string(task.Difficulty), task.StatementMD, task.StatementRaw,
		[]byte(task.AnswerSpec), task.AnswerDisplay, task.ReferenceSolutionMD, task.Source,
		task.SourceRef, string(task.Status), task.IsPublic, task.ContentHash, task.Version, task.UpdatedAt,
	); err != nil {
		return wrapWriteError("обновить задание", err)
	}

	return nil
}

// GetTask возвращает задание по идентификатору.
func (r *PgRepository) GetTask(ctx context.Context, q db.Querier, id uuid.UUID) (*Task, error) {
	return scanTask(q.QueryRow(ctx, getTaskQuery, id))
}

// GetTaskByHashInYear возвращает задание года по хешу условия.
func (r *PgRepository) GetTaskByHashInYear(ctx context.Context, q db.Querier, examYearID uuid.UUID, hash []byte) (*Task, error) {
	return scanTask(q.QueryRow(ctx, getTaskByHashInYearQuery, examYearID, hash))
}

// ListTasks возвращает страницу заданий.
func (r *PgRepository) ListTasks(ctx context.Context, q db.Querier, filter TaskFilter) ([]Task, error) {
	rows, err := q.Query(ctx, listTasksQuery,
		nullableUUID(filter.Cursor), nullableUUIDPtr(filter.ExamYearID), nullableUUIDPtr(filter.KimNumberID),
		nullableUUIDPtr(filter.TopicID), nullableStatus(filter.Status), filter.Query, normalizeLimit(filter.Limit),
		filter.Incomplete, nullableUUIDPtr(filter.TaskID),
	)
	if err != nil {
		return nil, fmt.Errorf("выбрать задания: %w", err)
	}
	defer rows.Close()

	return collectTasks(rows)
}

// ListTasksPage возвращает запрошенную страницу заданий.
func (r *PgRepository) ListTasksPage(ctx context.Context, q db.Querier, filter TaskFilter) ([]Task, error) {
	page := NormalizePage(filter.Page)
	pageSize := NormalizePageSize(filter.PageSize)
	offset := (page - 1) * pageSize
	rows, err := q.Query(ctx, listTasksPageQuery,
		nullableUUIDPtr(filter.ExamYearID), nullableUUIDPtr(filter.KimNumberID),
		nullableUUIDPtr(filter.TopicID), nullableStatus(filter.Status), filter.Query,
		filter.Incomplete, nullableUUIDPtr(filter.TaskID), pageSize, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("выбрать страницу заданий: %w", err)
	}
	defer rows.Close()

	return collectTasks(rows)
}

// CountTasks возвращает число заданий, соответствующих фильтру.
func (r *PgRepository) CountTasks(ctx context.Context, q db.Querier, filter TaskFilter) (int, error) {
	var total int
	err := q.QueryRow(ctx, countTasksQuery,
		nullableUUIDPtr(filter.ExamYearID), nullableUUIDPtr(filter.KimNumberID),
		nullableUUIDPtr(filter.TopicID), nullableStatus(filter.Status), filter.Query,
		filter.Incomplete, nullableUUIDPtr(filter.TaskID),
	).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("посчитать задания: %w", err)
	}

	return total, nil
}

// ListPublicTasks возвращает опубликованные публичные задания.
func (r *PgRepository) ListPublicTasks(ctx context.Context, q db.Querier, filter TaskFilter) ([]Task, error) {
	rows, err := q.Query(ctx, listPublicTasksQuery,
		nullableUUID(filter.Cursor), nullableUUIDPtr(filter.ExamYearID), nullableUUIDPtr(filter.KimNumberID),
		nullableUUIDPtr(filter.TopicID), filter.Query, nullableUUIDPtr(filter.ExamID),
		nullableStrings(filter.Kinds), filter.ExcludePublishedMock, nullableUUIDs(filter.TopicIDs),
		normalizeLimit(filter.Limit),
	)
	if err != nil {
		return nil, fmt.Errorf("выбрать публичные задания: %w", err)
	}
	defer rows.Close()

	return collectTasks(rows)
}

// ListLearningUnits возвращает темы учебного года с опубликованными проверяемыми заданиями.
func (r *PgRepository) ListLearningUnits(ctx context.Context, q db.Querier, examYearID uuid.UUID, kinds []string) ([]uuid.UUID, error) {
	if len(kinds) == 0 {
		return nil, nil
	}
	rows, err := q.Query(ctx, listLearningUnitsQuery, examYearID, kinds)
	if err != nil {
		return nil, fmt.Errorf("выбрать учебные единицы: %w", err)
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("прочитать учебную единицу: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать учебные единицы: %w", err)
	}

	return ids, nil
}

// SetTaskStatus меняет статус задания.
func (r *PgRepository) SetTaskStatus(ctx context.Context, q db.Querier, id uuid.UUID, status Status, isPublic bool, now time.Time) error {
	if _, err := q.Exec(ctx, setTaskStatusQuery, id, string(status), isPublic, now); err != nil {
		return fmt.Errorf("изменить статус задания: %w", err)
	}

	return nil
}

// UpdateTaskTopic сохраняет тему задания, не затрагивая остальные поля.
func (r *PgRepository) UpdateTaskTopic(ctx context.Context, q db.Querier, id, topicID uuid.UUID, version int, now time.Time) error {
	if _, err := q.Exec(ctx, updateTaskTopicQuery, id, topicID, version, now); err != nil {
		return wrapWriteError("сохранить тему задания", err)
	}

	return nil
}

// ListTaskTopicCandidates возвращает подтемы трека, связанные с номером КИМ.
func (r *PgRepository) ListTaskTopicCandidates(ctx context.Context, q db.Querier, kimNumberID, examID uuid.UUID) ([]TaskTopicCandidate, error) {
	rows, err := q.Query(ctx, listTaskTopicCandidatesQuery, kimNumberID, examID)
	if err != nil {
		return nil, fmt.Errorf("выбрать подтемы для темы задания: %w", err)
	}
	defer rows.Close()

	candidates := make([]TaskTopicCandidate, 0)
	for rows.Next() {
		var (
			candidate                 TaskTopicCandidate
			nodeType                  string
			sectionCode, sectionTitle string
			parentCode, parentTitle   string
		)
		if err := rows.Scan(
			&candidate.ID, &candidate.Code, &candidate.Title, &nodeType,
			&sectionCode, &sectionTitle, &parentCode, &parentTitle,
		); err != nil {
			return nil, fmt.Errorf("прочитать подтему задания: %w", err)
		}
		candidate.NodeType = NodeType(nodeType)
		candidate.ParentContext = taskTopicParentContext(sectionCode, sectionTitle, parentCode, parentTitle)
		candidates = append(candidates, candidate)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать подтемы задания: %w", err)
	}

	return candidates, nil
}

func taskTopicParentContext(sectionCode, sectionTitle, parentCode, parentTitle string) string {
	parts := make([]string, 0, 2)
	if section := strings.TrimSpace(strings.TrimSpace(sectionCode) + " " + strings.TrimSpace(sectionTitle)); section != "" {
		parts = append(parts, section)
	}
	if parent := strings.TrimSpace(strings.TrimSpace(parentCode) + " " + strings.TrimSpace(parentTitle)); parent != "" {
		parts = append(parts, parent)
	}

	return strings.Join(parts, " / ")
}

// DeleteTask удаляет задание.
func (r *PgRepository) DeleteTask(ctx context.Context, q db.Querier, id uuid.UUID) error {
	if _, err := q.Exec(ctx, deleteTaskQuery, id); err != nil {
		return wrapWriteError("удалить задание", err)
	}

	return nil
}

// CreateTaskVersion сохраняет историческую версию задания.
func (r *PgRepository) CreateTaskVersion(ctx context.Context, q db.Querier, version *TaskVersion) error {
	if _, err := q.Exec(ctx, createTaskVersionQuery,
		version.ID, version.TaskID, version.Version, version.StatementMD, version.StatementRaw, []byte(version.AnswerSpec),
		version.AnswerDisplay, version.ReferenceSolutionMD, string(version.Difficulty), version.KimNumberID,
		version.TopicID, version.Source, version.SourceRef, version.CreatedBy, version.CreatedAt,
	); err != nil {
		return wrapWriteError("сохранить версию задания", err)
	}

	return nil
}

// ListTaskVersions возвращает историю версий задания.
func (r *PgRepository) ListTaskVersions(ctx context.Context, q db.Querier, taskID uuid.UUID) ([]TaskVersion, error) {
	rows, err := q.Query(ctx, listTaskVersionsQuery, taskID)
	if err != nil {
		return nil, fmt.Errorf("выбрать версии задания: %w", err)
	}
	defer rows.Close()

	var versions []TaskVersion
	for rows.Next() {
		version, err := scanTaskVersion(rows)
		if err != nil {
			return nil, err
		}
		versions = append(versions, *version)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать версии задания: %w", err)
	}

	return versions, nil
}

// ListCandidateTasks возвращает опубликованные задания для генерации варианта.
func (r *PgRepository) ListCandidateTasks(ctx context.Context, q db.Querier, examYearID, kimNumberID uuid.UUID, difficulty *Difficulty, topicID *uuid.UUID) ([]Task, error) {
	rows, err := q.Query(ctx, listCandidateTasksQuery,
		examYearID, kimNumberID, nullableDifficulty(difficulty), nullableUUIDPtr(topicID),
	)
	if err != nil {
		return nil, fmt.Errorf("выбрать задания для генерации: %w", err)
	}
	defer rows.Close()

	return collectTasks(rows)
}

// CreateTaskAttachment сохраняет изображение задания.
func (r *PgRepository) CreateTaskAttachment(ctx context.Context, q db.Querier, attachment *TaskAttachment) error {
	if _, err := q.Exec(ctx, createTaskAttachmentQuery,
		attachment.ID, attachment.TaskID, attachment.Kind, attachment.StorageKey,
		attachment.URL, attachment.Alt, attachment.CreatedAt,
	); err != nil {
		return wrapWriteError("сохранить изображение задания", err)
	}

	return nil
}

// ListTaskAttachments возвращает изображения задания.
func (r *PgRepository) ListTaskAttachments(ctx context.Context, q db.Querier, taskID uuid.UUID) ([]TaskAttachment, error) {
	rows, err := q.Query(ctx, listTaskAttachmentsQuery, taskID)
	if err != nil {
		return nil, fmt.Errorf("выбрать изображения задания: %w", err)
	}
	defer rows.Close()

	var attachments []TaskAttachment
	for rows.Next() {
		var attachment TaskAttachment
		if err := rows.Scan(
			&attachment.ID, &attachment.TaskID, &attachment.Kind, &attachment.StorageKey,
			&attachment.URL, &attachment.Alt, &attachment.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("прочитать изображение задания: %w", err)
		}
		attachments = append(attachments, attachment)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать изображения задания: %w", err)
	}

	return attachments, nil
}

// ListTaskOptions возвращает варианты ответа задания.
func (r *PgRepository) ListTaskOptions(ctx context.Context, q db.Querier, taskID uuid.UUID) ([]TaskOption, error) {
	rows, err := q.Query(ctx, listTaskOptionsQuery, taskID)
	if err != nil {
		return nil, fmt.Errorf("выбрать варианты задания: %w", err)
	}
	defer rows.Close()

	var options []TaskOption
	for rows.Next() {
		var option TaskOption
		if err := rows.Scan(&option.ID, &option.TaskID, &option.Position, &option.ContentMD, &option.IsCorrect); err != nil {
			return nil, fmt.Errorf("прочитать вариант задания: %w", err)
		}
		options = append(options, option)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать варианты задания: %w", err)
	}

	return options, nil
}

// ReplaceTaskOptions заменяет набор вариантов ответа задания.
func (r *PgRepository) ReplaceTaskOptions(ctx context.Context, q db.Querier, taskID uuid.UUID, options []TaskOption) error {
	if _, err := q.Exec(ctx, deleteTaskOptionsQuery, taskID); err != nil {
		return fmt.Errorf("удалить варианты задания: %w", err)
	}
	for _, option := range options {
		if _, err := q.Exec(ctx, createTaskOptionQuery,
			option.ID, taskID, option.Position, option.ContentMD, option.IsCorrect,
		); err != nil {
			return wrapWriteError("сохранить вариант задания", err)
		}
	}

	return nil
}

// InsertTaskChange сохраняет запись журнала изменений задания.
func (r *PgRepository) InsertTaskChange(ctx context.Context, q db.Querier, change *TaskChange) error {
	changes, err := json.Marshal(change.Changes)
	if err != nil {
		return fmt.Errorf("сериализовать изменения задания: %w", err)
	}
	if _, err := q.Exec(ctx, insertTaskChangeQuery,
		change.ID, change.TaskID, change.ActorID, change.ActorRole, string(change.Action), changes, change.CreatedAt,
	); err != nil {
		return wrapWriteError("сохранить изменение задания", err)
	}

	return nil
}

// ListTaskChanges возвращает страницу журнала изменений задания от новых к старым.
func (r *PgRepository) ListTaskChanges(ctx context.Context, q db.Querier, taskID uuid.UUID, cursor *TaskChangeCursor, limit int) ([]TaskChange, error) {
	var (
		cursorTime any
		cursorID   any
	)
	if cursor != nil {
		cursorTime = cursor.CreatedAt.UTC()
		cursorID = cursor.ID
	}
	rows, err := q.Query(ctx, listTaskChangesQuery, taskID, cursorTime, cursorID, normalizeTaskChangeLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("выбрать изменения задания: %w", err)
	}
	defer rows.Close()

	changes := make([]TaskChange, 0)
	for rows.Next() {
		var (
			change     TaskChange
			action     string
			rawChanges []byte
		)
		if err := rows.Scan(
			&change.ID, &change.TaskID, &change.ActorID, &change.ActorRole,
			&action, &rawChanges, &change.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("прочитать изменение задания: %w", err)
		}
		if err := json.Unmarshal(rawChanges, &change.Changes); err != nil {
			return nil, fmt.Errorf("разобрать изменение задания: %w", err)
		}
		if change.Changes == nil {
			change.Changes = make([]TaskChangeField, 0)
		}
		change.Action = TaskChangeAction(action)
		changes = append(changes, change)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать изменения задания: %w", err)
	}

	return changes, nil
}

func normalizeTaskChangeLimit(limit int) int {
	const (
		defaultLimit = 10
		maxLimit     = 100
	)
	if limit <= 0 {
		return defaultLimit
	}
	if limit > maxLimit {
		return maxLimit
	}

	return limit
}

func collectTasks(rows pgx.Rows) ([]Task, error) {
	var tasks []Task
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, *task)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать задания: %w", err)
	}

	return tasks, nil
}

func scanTask(row rowScanner) (*Task, error) {
	var (
		task       Task
		answerSpec []byte
	)
	err := row.Scan(
		&task.ID,
		&task.ExamYearID,
		&task.KimNumberID,
		&task.TopicID,
		&task.KesElementID,
		&task.Difficulty,
		&task.StatementMD,
		&task.StatementRaw,
		&answerSpec,
		&task.AnswerDisplay,
		&task.ReferenceSolutionMD,
		&task.Source,
		&task.SourceRef,
		&task.Status,
		&task.IsPublic,
		&task.ContentHash,
		&task.Version,
		&task.CreatedBy,
		&task.CreatedAt,
		&task.UpdatedAt,
		&task.ExternalID,
		&task.ExternalURL,
		&task.HasPublishedRubric,
		&task.TopicIsSubtopic,
		&task.HasKimSubtopics,
		&task.AIFillErrorStep,
		&task.AIFillErrorMessage,
		&task.AIFillFailedAt,
		&task.KimChangedAt,
		&task.PreviousKimNumber,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать задание: %w", err)
	}
	task.AnswerSpec = answerSpec

	return &task, nil
}

func scanTaskVersion(row rowScanner) (*TaskVersion, error) {
	var (
		version    TaskVersion
		answerSpec []byte
	)
	err := row.Scan(
		&version.ID,
		&version.TaskID,
		&version.Version,
		&version.StatementMD,
		&version.StatementRaw,
		&answerSpec,
		&version.AnswerDisplay,
		&version.ReferenceSolutionMD,
		&version.Difficulty,
		&version.KimNumberID,
		&version.TopicID,
		&version.Source,
		&version.SourceRef,
		&version.CreatedBy,
		&version.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать версию задания: %w", err)
	}
	version.AnswerSpec = answerSpec

	return &version, nil
}

func nullableDifficulty(difficulty *Difficulty) any {
	if difficulty == nil {
		return nil
	}

	return string(*difficulty)
}
