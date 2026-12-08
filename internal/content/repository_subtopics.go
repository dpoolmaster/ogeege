package content

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

const listSubtopicsQuery = `
SELECT ` + topicColumns + `
FROM content.topics
WHERE parent_id = $1
ORDER BY order_index, id
`

const deleteSubtopicsQuery = `DELETE FROM content.topics WHERE parent_id = $1`

const topicSubtreeMaxDepthQuery = `
WITH RECURSIVE tree AS (
    SELECT id, 0 AS rel_depth
    FROM content.topics
    WHERE id = $1

    UNION ALL

    SELECT child.id, tree.rel_depth + 1
    FROM content.topics AS child
    JOIN tree ON child.parent_id = tree.id
)
SELECT COALESCE(MAX(rel_depth), 0)
FROM tree
`

const recomputeTopicSubtreeTypesQuery = `
WITH RECURSIVE tree AS (
    SELECT id, $2::int AS depth
    FROM content.topics
    WHERE id = $1

    UNION ALL

    SELECT child.id, tree.depth + 1
    FROM content.topics AS child
    JOIN tree ON child.parent_id = tree.id
)
UPDATE content.topics AS topic
SET node_type = CASE tree.depth
    WHEN 0 THEN 'section'
    WHEN 1 THEN 'topic'
    WHEN 2 THEN 'subtopic'
END
FROM tree
WHERE topic.id = tree.id
  AND tree.depth <= 2
`

const isTopicDescendantQuery = `
WITH RECURSIVE tree AS (
    SELECT id
    FROM content.topics
    WHERE id = $1

    UNION ALL

    SELECT child.id
    FROM content.topics AS child
    JOIN tree ON child.parent_id = tree.id
)
SELECT EXISTS (SELECT 1 FROM tree WHERE id = $2)
`

const countTopicReferencesQuery = `
SELECT
    (SELECT count(*) FROM content.kim_topics WHERE topic_id = ANY($1::uuid[]))::int,
    (SELECT count(*) FROM content.kes_elements WHERE topic_id = ANY($1::uuid[]))::int
`

const listTopicSubtreeIDsQuery = `
WITH RECURSIVE tree AS (
    SELECT id
    FROM content.topics
    WHERE id = $1

    UNION ALL

    SELECT child.id
    FROM content.topics AS child
    JOIN tree ON child.parent_id = tree.id
)
SELECT id FROM tree
ORDER BY id
`

// topicHasSubtopicUnitsQuery проверяет, есть ли у крупной темы подтемы,
// которые уже являются учебными единицами или связаны с номером КИМ года.
const topicHasSubtopicUnitsQuery = `
SELECT EXISTS (
    SELECT 1
    FROM content.topics AS child
    WHERE child.parent_id = $1
      AND (
          EXISTS (
              SELECT 1
              FROM content.tasks AS t
              WHERE t.topic_id = child.id
                AND t.exam_year_id = $2
                AND t.status = 'published'
                AND t.is_public
                AND t.answer_spec ->> 'kind' = ANY($3::text[])
          )
          OR EXISTS (
              SELECT 1
              FROM content.kim_topics AS kt
              JOIN content.kim_numbers AS kn ON kn.id = kt.kim_number_id
              WHERE kt.topic_id = child.id
                AND kn.exam_year_id = $2
          )
      )
)
`

// ListSubtopics возвращает прямых потомков темы в порядке отображения.
func (r *PgRepository) ListSubtopics(ctx context.Context, q db.Querier, parentID uuid.UUID) ([]Topic, error) {
	rows, err := q.Query(ctx, listSubtopicsQuery, parentID)
	if err != nil {
		return nil, fmt.Errorf("выбрать подтемы: %w", err)
	}
	defer rows.Close()

	var topics []Topic
	for rows.Next() {
		topic, err := scanTopic(rows)
		if err != nil {
			return nil, err
		}
		topics = append(topics, *topic)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать подтемы: %w", err)
	}

	return topics, nil
}

// DeleteSubtopics удаляет всех прямых потомков темы.
func (r *PgRepository) DeleteSubtopics(ctx context.Context, q db.Querier, parentID uuid.UUID) error {
	if _, err := q.Exec(ctx, deleteSubtopicsQuery, parentID); err != nil {
		return wrapWriteError("удалить подтемы", err)
	}

	return nil
}

// CreateTopics сохраняет набор тем в одной транзакции вызывающего кода.
func (r *PgRepository) CreateTopics(ctx context.Context, q db.Querier, topics []Topic) error {
	for i := range topics {
		if err := r.CreateTopic(ctx, q, &topics[i]); err != nil {
			return err
		}
	}

	return nil
}

// TopicSubtreeMaxDepth возвращает максимальную относительную глубину поддерева.
func (r *PgRepository) TopicSubtreeMaxDepth(ctx context.Context, q db.Querier, id uuid.UUID) (int, error) {
	var depth int
	if err := q.QueryRow(ctx, topicSubtreeMaxDepthQuery, id).Scan(&depth); err != nil {
		return 0, fmt.Errorf("посчитать глубину поддерева темы: %w", err)
	}

	return depth, nil
}

// RecomputeTopicSubtreeTypes пересчитывает тип узла у темы и её потомков.
func (r *PgRepository) RecomputeTopicSubtreeTypes(ctx context.Context, q db.Querier, id uuid.UUID, rootDepth int) error {
	if _, err := q.Exec(ctx, recomputeTopicSubtreeTypesQuery, id, rootDepth); err != nil {
		return wrapWriteError("пересчитать типы поддерева", err)
	}

	return nil
}

// IsTopicDescendant сообщает, входит ли candidateID в поддерево ancestorID.
func (r *PgRepository) IsTopicDescendant(ctx context.Context, q db.Querier, ancestorID, candidateID uuid.UUID) (bool, error) {
	var result bool
	if err := q.QueryRow(ctx, isTopicDescendantQuery, ancestorID, candidateID).Scan(&result); err != nil {
		return false, fmt.Errorf("проверить вложенность темы: %w", err)
	}

	return result, nil
}

// ListTopicSubtreeIDs возвращает идентификаторы темы и всех её потомков.
func (r *PgRepository) ListTopicSubtreeIDs(ctx context.Context, q db.Querier, topicID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, listTopicSubtreeIDsQuery, topicID)
	if err != nil {
		return nil, fmt.Errorf("выбрать поддерево темы: %w", err)
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("прочитать поддерево темы: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать поддерево темы: %w", err)
	}

	return ids, nil
}

// TopicHasSubtopicUnits сообщает, есть ли у темы подтемы с заданиями года или связями КИМ.
func (r *PgRepository) TopicHasSubtopicUnits(ctx context.Context, q db.Querier, topicID, examYearID uuid.UUID, kinds []string) (bool, error) {
	var result bool
	if err := q.QueryRow(ctx, topicHasSubtopicUnitsQuery, topicID, examYearID, nullableStrings(kinds)).Scan(&result); err != nil {
		return false, fmt.Errorf("проверить подтемы учебной единицы: %w", err)
	}

	return result, nil
}

// CountTopicReferences возвращает число привязок тем к номерам КИМ и элементам КЭС.
func (r *PgRepository) CountTopicReferences(ctx context.Context, q db.Querier, ids []uuid.UUID) (int, int, error) {
	var kim, kes int
	if len(ids) == 0 {
		return 0, 0, nil
	}
	if err := q.QueryRow(ctx, countTopicReferencesQuery, ids).Scan(&kim, &kes); err != nil {
		return 0, 0, fmt.Errorf("посчитать привязки тем: %w", err)
	}

	return kim, kes, nil
}
