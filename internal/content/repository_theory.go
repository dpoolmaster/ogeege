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

const theoryColumns = `
    id,
    topic_id,
    content_md,
    version,
    status,
    updated_by,
    created_at,
    updated_at
`

const createTheoryQuery = `
INSERT INTO content.theory (id, topic_id, content_md, version, status, updated_by, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $7)
`

const getTheoryQuery = `
SELECT ` + theoryColumns + `
FROM content.theory
WHERE id = $1
`

const updateTheoryQuery = `
UPDATE content.theory
SET content_md = $2, updated_by = $3, updated_at = $4
WHERE id = $1
`

const deleteTheoryQuery = `
DELETE FROM content.theory
WHERE id = $1
`

const getActiveTheoryQuery = `
SELECT ` + theoryColumns + `
FROM content.theory
WHERE topic_id = $1 AND status = 'published'
ORDER BY version DESC
LIMIT 1
`

const getPublishedTheoryTopicQuery = `
SELECT ` + topicColumns + `
FROM content.topics
WHERE id = $1
  AND EXISTS (
      SELECT 1
      FROM content.exams AS exam
      WHERE exam.id = content.topics.exam_id AND exam.status = 'published'
  )
`

const getPublishedTheoryTopicByCodeQuery = `
SELECT ` + topicColumns + `
FROM content.topics
WHERE exam_id = $1
  AND code = $2
  AND EXISTS (
      SELECT 1
      FROM content.exams AS exam
      WHERE exam.id = content.topics.exam_id AND exam.status = 'published'
  )
`

const listTopicAncestorsQuery = `
WITH RECURSIVE ancestors AS (
    SELECT id, parent_id, code, title, order_index, node_type, 0 AS depth
    FROM content.topics
    WHERE id = (SELECT parent_id FROM content.topics WHERE id = $1)
    UNION ALL
    SELECT parent.id, parent.parent_id, parent.code, parent.title, parent.order_index, parent.node_type, ancestors.depth + 1
    FROM content.topics AS parent
    JOIN ancestors ON ancestors.parent_id = parent.id
)
SELECT id, code, title, order_index, node_type
FROM ancestors
ORDER BY depth DESC
`

const listTheoryTopicsQuery = `
SELECT ` + topicColumns + `,
       EXISTS (
           SELECT 1
           FROM content.theory AS theory
           WHERE theory.topic_id = content.topics.id AND theory.status = 'published'
       ),
       (
           SELECT theory.updated_at
           FROM content.theory AS theory
           WHERE theory.topic_id = content.topics.id AND theory.status = 'published'
           ORDER BY theory.version DESC
           LIMIT 1
       )
FROM content.topics
WHERE exam_id = $1
  AND EXISTS (
      SELECT 1
      FROM content.exams AS exam
      WHERE exam.id = content.topics.exam_id AND exam.status = 'published'
  )
ORDER BY order_index, id
`

const listPublishedTheoryTopicIDsQuery = `
SELECT topic.id
FROM content.topics AS topic
JOIN content.exams AS exam ON exam.id = topic.exam_id
WHERE topic.exam_id = $1
  AND exam.status = 'published'
  AND EXISTS (
      SELECT 1
      FROM content.theory AS theory
      WHERE theory.topic_id = topic.id AND theory.status = 'published'
  )
ORDER BY topic.order_index, topic.id
`

const getLatestTheoryVersionQuery = `
SELECT COALESCE(MAX(version), 0)
FROM content.theory
WHERE topic_id = $1
`

const listTheoryVersionsQuery = `
SELECT ` + theoryColumns + `
FROM content.theory
WHERE topic_id = $1
ORDER BY version DESC
`

const setTheoryStatusQuery = `
UPDATE content.theory
SET status = $2, updated_at = $3
WHERE id = $1
`

// CreateTheory сохраняет новую версию теории.
func (r *PgRepository) CreateTheory(ctx context.Context, q db.Querier, theory *Theory) error {
	if _, err := q.Exec(ctx, createTheoryQuery,
		theory.ID, theory.TopicID, theory.ContentMD, theory.Version, string(theory.Status), theory.UpdatedBy, theory.CreatedAt,
	); err != nil {
		return wrapWriteError("создать версию теории", err)
	}

	return nil
}

// GetTheory возвращает версию теории по идентификатору.
func (r *PgRepository) GetTheory(ctx context.Context, q db.Querier, id uuid.UUID) (*Theory, error) {
	return scanTheory(q.QueryRow(ctx, getTheoryQuery, id))
}

// UpdateTheory обновляет текст черновой версии теории.
func (r *PgRepository) UpdateTheory(ctx context.Context, q db.Querier, theory *Theory) error {
	if _, err := q.Exec(ctx, updateTheoryQuery,
		theory.ID, theory.ContentMD, theory.UpdatedBy, theory.UpdatedAt,
	); err != nil {
		return wrapWriteError("обновить версию теории", err)
	}

	return nil
}

// DeleteTheory удаляет версию теории по идентификатору.
func (r *PgRepository) DeleteTheory(ctx context.Context, q db.Querier, id uuid.UUID) error {
	if _, err := q.Exec(ctx, deleteTheoryQuery, id); err != nil {
		return wrapWriteError("удалить версию теории", err)
	}

	return nil
}

// GetActiveTheory возвращает действующую опубликованную версию теории.
func (r *PgRepository) GetActiveTheory(ctx context.Context, q db.Querier, topicID uuid.UUID) (*Theory, error) {
	return scanTheory(q.QueryRow(ctx, getActiveTheoryQuery, topicID))
}

// GetLatestTheoryVersion возвращает последний номер версии теории.
func (r *PgRepository) GetLatestTheoryVersion(ctx context.Context, q db.Querier, topicID uuid.UUID) (int, error) {
	var version int
	if err := q.QueryRow(ctx, getLatestTheoryVersionQuery, topicID).Scan(&version); err != nil {
		return 0, fmt.Errorf("получить версию теории: %w", err)
	}

	return version, nil
}

// ListTheoryVersions возвращает историю версий теории.
func (r *PgRepository) ListTheoryVersions(ctx context.Context, q db.Querier, topicID uuid.UUID) ([]Theory, error) {
	rows, err := q.Query(ctx, listTheoryVersionsQuery, topicID)
	if err != nil {
		return nil, fmt.Errorf("выбрать версии теории: %w", err)
	}
	defer rows.Close()

	var versions []Theory
	for rows.Next() {
		version, err := scanTheory(rows)
		if err != nil {
			return nil, err
		}
		versions = append(versions, *version)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать версии теории: %w", err)
	}

	return versions, nil
}

// SetTheoryStatus меняет статус версии теории.
func (r *PgRepository) SetTheoryStatus(ctx context.Context, q db.Querier, id uuid.UUID, status Status, now time.Time) error {
	if _, err := q.Exec(ctx, setTheoryStatusQuery, id, string(status), now); err != nil {
		return fmt.Errorf("изменить статус теории: %w", err)
	}

	return nil
}

// GetPublishedTheoryTopic возвращает тему опубликованного трека по идентификатору.
func (r *PgRepository) GetPublishedTheoryTopic(ctx context.Context, q db.Querier, topicID uuid.UUID) (*Topic, error) {
	return scanTopic(q.QueryRow(ctx, getPublishedTheoryTopicQuery, topicID))
}

// GetPublishedTheoryTopicByCode возвращает тему опубликованного трека по коду.
func (r *PgRepository) GetPublishedTheoryTopicByCode(ctx context.Context, q db.Querier, examID uuid.UUID, code string) (*Topic, error) {
	return scanTopic(q.QueryRow(ctx, getPublishedTheoryTopicByCodeQuery, examID, code))
}

// ListTopicAncestors возвращает предков темы от корня к родителю.
func (r *PgRepository) ListTopicAncestors(ctx context.Context, q db.Querier, topicID uuid.UUID) ([]Topic, error) {
	rows, err := q.Query(ctx, listTopicAncestorsQuery, topicID)
	if err != nil {
		return nil, fmt.Errorf("выбрать предков темы: %w", err)
	}
	defer rows.Close()

	var ancestors []Topic
	for rows.Next() {
		var topic Topic
		if err := rows.Scan(&topic.ID, &topic.Code, &topic.Title, &topic.OrderIndex, &topic.NodeType); err != nil {
			return nil, fmt.Errorf("прочитать предка темы: %w", err)
		}
		ancestors = append(ancestors, topic)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать предков темы: %w", err)
	}

	return ancestors, nil
}

// ListTheoryTopics возвращает темы опубликованного трека с признаком опубликованной теории.
func (r *PgRepository) ListTheoryTopics(ctx context.Context, q db.Querier, examID uuid.UUID) ([]TheoryTopic, error) {
	rows, err := q.Query(ctx, listTheoryTopicsQuery, examID)
	if err != nil {
		return nil, fmt.Errorf("выбрать темы каталога теории: %w", err)
	}
	defer rows.Close()

	var topics []TheoryTopic
	for rows.Next() {
		item, err := scanTheoryTopic(rows)
		if err != nil {
			return nil, err
		}
		topics = append(topics, *item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать темы каталога теории: %w", err)
	}

	return topics, nil
}

// ListPublishedTheoryTopicIDs возвращает идентификаторы учебных единиц с опубликованной теорией.
func (r *PgRepository) ListPublishedTheoryTopicIDs(ctx context.Context, q db.Querier, examID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, listPublishedTheoryTopicIDsQuery, examID)
	if err != nil {
		return nil, fmt.Errorf("выбрать темы с опубликованной теорией: %w", err)
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("прочитать тему с опубликованной теорией: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать темы с опубликованной теорией: %w", err)
	}

	return ids, nil
}

func scanTheoryTopic(row rowScanner) (*TheoryTopic, error) {
	var item TheoryTopic
	topic := &item.Topic
	err := row.Scan(
		&topic.ID,
		&topic.ExamID,
		&topic.ParentID,
		&topic.Code,
		&topic.Title,
		&topic.OrderIndex,
		&topic.NodeType,
		&topic.Description,
		&topic.TargetGrade,
		&topic.IntroducedInGrade,
		&topic.RecommendedGrades,
		&topic.Content,
		&topic.LearningOutcomes,
		&topic.OgeSignificance,
		&topic.OgeRelevance,
		&topic.MethodologicalRecommendations,
		&topic.HasTheory,
		&topic.CreatedAt,
		&topic.UpdatedAt,
		&item.HasPublishedTheory,
		&item.PublishedTheoryUpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать тему каталога теории: %w", err)
	}

	return &item, nil
}

func scanTheory(row rowScanner) (*Theory, error) {
	var theory Theory
	err := row.Scan(
		&theory.ID,
		&theory.TopicID,
		&theory.ContentMD,
		&theory.Version,
		&theory.Status,
		&theory.UpdatedBy,
		&theory.CreatedAt,
		&theory.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать теорию: %w", err)
	}

	return &theory, nil
}
