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

const kimNumberColumns = `
    id,
    exam_year_id,
    number,
    part,
    answer_type,
    max_primary_score::int,
    COALESCE(title, ''),
    COALESCE(description, ''),
    created_at,
    updated_at
`

const createKimNumberQuery = `
INSERT INTO content.kim_numbers (
    id, exam_year_id, number, part, answer_type, max_primary_score, title, description, created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), NULLIF($8, ''), $9, $9)
`

const updateKimNumberQuery = `
UPDATE content.kim_numbers
SET number = $2,
    part = $3,
    answer_type = $4,
    max_primary_score = $5,
    title = NULLIF($6, ''),
    description = NULLIF($7, ''),
    updated_at = $8
WHERE id = $1
`

const updateKimNumberDescriptionQuery = `
UPDATE content.kim_numbers
SET description = NULLIF($2, ''),
    updated_at = $3
WHERE id = $1
`

const getKimNumberQuery = `
SELECT ` + kimNumberColumns + `
FROM content.kim_numbers
WHERE id = $1
`

const getKimNumberByNumberQuery = `
SELECT ` + kimNumberColumns + `
FROM content.kim_numbers
WHERE exam_year_id = $1 AND number = $2
`

const lockKimNumberQuery = `
SELECT id FROM content.kim_numbers WHERE id = $1 FOR UPDATE
`

const listKimNumbersQuery = `
SELECT ` + kimNumberColumns + `
FROM content.kim_numbers
WHERE ($1::uuid IS NULL OR id > $1)
  AND ($2::uuid IS NULL OR exam_year_id = $2)
ORDER BY id
LIMIT $3
`

const deleteKimNumberQuery = `DELETE FROM content.kim_numbers WHERE id = $1`

const sumMaxPrimaryScoreQuery = `
SELECT COALESCE(SUM(max_primary_score), 0)::int
FROM content.kim_numbers
WHERE exam_year_id = $1
`

// CreateKimNumber сохраняет номер КИМ.
func (r *PgRepository) CreateKimNumber(ctx context.Context, q db.Querier, number *KimNumber) error {
	if _, err := q.Exec(ctx, createKimNumberQuery,
		number.ID, number.ExamYearID, number.Number, number.Part, string(number.AnswerType),
		number.MaxPrimaryScore, number.Title, number.Description, number.CreatedAt,
	); err != nil {
		return wrapWriteError("создать номер КИМ", err)
	}

	return nil
}

// UpdateKimNumber обновляет номер КИМ.
func (r *PgRepository) UpdateKimNumber(ctx context.Context, q db.Querier, number *KimNumber) error {
	if _, err := q.Exec(ctx, updateKimNumberQuery,
		number.ID, number.Number, number.Part, string(number.AnswerType),
		number.MaxPrimaryScore, number.Title, number.Description, number.UpdatedAt,
	); err != nil {
		return wrapWriteError("обновить номер КИМ", err)
	}

	return nil
}

// UpdateKimNumberDescription изменяет только описание номера КИМ и время обновления.
func (r *PgRepository) UpdateKimNumberDescription(
	ctx context.Context, q db.Querier, id uuid.UUID, description string, now time.Time,
) error {
	if _, err := q.Exec(ctx, updateKimNumberDescriptionQuery, id, description, now); err != nil {
		return wrapWriteError("обновить описание номера КИМ", err)
	}

	return nil
}

// GetKimNumber возвращает номер КИМ по идентификатору.
func (r *PgRepository) GetKimNumber(ctx context.Context, q db.Querier, id uuid.UUID) (*KimNumber, error) {
	return scanKimNumber(q.QueryRow(ctx, getKimNumberQuery, id))
}

// GetKimNumberByNumber возвращает номер КИМ учебного года.
func (r *PgRepository) GetKimNumberByNumber(ctx context.Context, q db.Querier, examYearID uuid.UUID, number int) (*KimNumber, error) {
	return scanKimNumber(q.QueryRow(ctx, getKimNumberByNumberQuery, examYearID, number))
}

// LockKimNumber блокирует номер КИМ до конца транзакции, чтобы изменение
// типа ответа и сохранение задания не создали рассогласованную пару.
func (r *PgRepository) LockKimNumber(ctx context.Context, q db.Querier, id uuid.UUID) error {
	if _, err := q.Exec(ctx, lockKimNumberQuery, id); err != nil {
		return fmt.Errorf("заблокировать номер КИМ: %w", err)
	}

	return nil
}

// ListKimNumbers возвращает страницу номеров КИМ.
func (r *PgRepository) ListKimNumbers(ctx context.Context, q db.Querier, filter KimNumberFilter) ([]KimNumber, error) {
	rows, err := q.Query(ctx, listKimNumbersQuery,
		nullableUUID(filter.Cursor), nullableUUIDPtr(filter.ExamYearID), normalizeLimit(filter.Limit),
	)
	if err != nil {
		return nil, fmt.Errorf("выбрать номера КИМ: %w", err)
	}
	defer rows.Close()

	var numbers []KimNumber
	for rows.Next() {
		number, err := scanKimNumber(rows)
		if err != nil {
			return nil, err
		}
		numbers = append(numbers, *number)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать номера КИМ: %w", err)
	}

	return numbers, nil
}

// DeleteKimNumber удаляет номер КИМ.
func (r *PgRepository) DeleteKimNumber(ctx context.Context, q db.Querier, id uuid.UUID) error {
	if _, err := q.Exec(ctx, deleteKimNumberQuery, id); err != nil {
		return fmt.Errorf("удалить номер КИМ: %w", err)
	}

	return nil
}

// SumMaxPrimaryScore возвращает сумму максимальных баллов учебного года.
func (r *PgRepository) SumMaxPrimaryScore(ctx context.Context, q db.Querier, examYearID uuid.UUID) (int, error) {
	var sum int
	if err := q.QueryRow(ctx, sumMaxPrimaryScoreQuery, examYearID).Scan(&sum); err != nil {
		return 0, fmt.Errorf("посчитать максимальный первичный балл: %w", err)
	}

	return sum, nil
}

const topicColumns = `
    id,
    exam_id,
    parent_id,
    code,
    title,
    order_index,
    node_type,
    COALESCE(description, ''),
    target_grade,
    introduced_in_grade,
    recommended_grades,
    content,
    learning_outcomes,
    oge_significance,
    oge_relevance,
    methodological_recommendations,
    EXISTS (SELECT 1 FROM content.theory AS theory WHERE theory.topic_id = content.topics.id),
    created_at,
    updated_at
`

const createTopicQuery = `
INSERT INTO content.topics (
    id, exam_id, parent_id, code, title, order_index, node_type,
    description, target_grade, introduced_in_grade, recommended_grades,
    content, learning_outcomes, oge_significance, oge_relevance,
    methodological_recommendations, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7,
    NULLIF($8, ''), $9, $10, $11,
    $12, $13, $14, $15,
    $16, $17, $17
)
`

const updateTopicQuery = `
UPDATE content.topics
SET parent_id = $2,
    code = $3,
    title = $4,
    order_index = $5,
    description = NULLIF($6, ''),
    target_grade = $7,
    introduced_in_grade = $8,
    recommended_grades = $9,
    content = $10,
    learning_outcomes = $11,
    oge_significance = $12,
    oge_relevance = $13,
    methodological_recommendations = $14,
    updated_at = $15
WHERE id = $1
`

const getTopicQuery = `
SELECT ` + topicColumns + `
FROM content.topics
WHERE id = $1
`

const getTopicByCodeQuery = `
SELECT ` + topicColumns + `
FROM content.topics
WHERE exam_id = $1 AND code = $2
`

const listTopicsQuery = `
SELECT ` + topicColumns + `
FROM content.topics
WHERE ($1::uuid IS NULL OR id > $1)
  AND ($2::uuid IS NULL OR exam_id = $2)
  AND ($3::uuid IS NULL OR parent_id = $3)
  AND ($4::text = '' OR code ILIKE '%' || $4 || '%')
ORDER BY id
LIMIT $5
`

const listExamTopicsQuery = `
SELECT ` + topicColumns + `
FROM content.topics
WHERE exam_id = $1
ORDER BY order_index, code, id
`

const deleteTopicQuery = `DELETE FROM content.topics WHERE id = $1`

const deleteKimTopicsQuery = `DELETE FROM content.kim_topics WHERE kim_number_id = $1`

const insertKimTopicQuery = `
INSERT INTO content.kim_topics (kim_number_id, topic_id, weight)
VALUES ($1, $2, $3)
`

const ensureKimTopicQuery = `
INSERT INTO content.kim_topics (kim_number_id, topic_id, weight)
VALUES ($1, $2, $3)
ON CONFLICT (kim_number_id, topic_id) DO NOTHING
`

// Ветки ФОП для темы: связанные с темой абзацы поднимаются до ближайшего
// предка с кодом элемента содержания, для каждого целевого кода выбирается
// первый узел редакции ФОП и собирается всё его поддерево с сохранением пути.
const listTopicFopBranchNodesQuery = `
WITH RECURSIVE node_path AS (
    SELECT
        fnt.fop_document_id,
        fnt.fop_node_id AS start_id,
        n.id,
        n.parent_id,
        n.code,
        0 AS depth
    FROM content.fop_node_topics AS fnt
    JOIN content.fop_nodes AS n
      ON n.id = fnt.fop_node_id
     AND n.document_id = fnt.fop_document_id
    WHERE fnt.topic_id = $2
    UNION ALL
    SELECT
        p.fop_document_id,
        p.start_id,
        parent.id,
        parent.parent_id,
        parent.code,
        p.depth + 1
    FROM node_path AS p
    JOIN content.fop_nodes AS parent
      ON parent.id = p.parent_id
     AND parent.document_id = p.fop_document_id
    WHERE p.code = ''
      AND p.depth < 20
),
nearest_codes AS (
    SELECT DISTINCT ON (fop_document_id, start_id)
        fop_document_id,
        code
    FROM node_path
    WHERE code <> ''
    ORDER BY fop_document_id, start_id, depth
),
target_codes AS (
    SELECT DISTINCT
        n.fop_document_id,
        n.code
    FROM nearest_codes AS n
    JOIN content.kim_content_elements AS kce
      ON kce.exam_year_id = $1
     AND kce.fop_document_id = n.fop_document_id
     AND kce.content_code = n.code
),
target_nodes AS (
    SELECT DISTINCT ON (tc.code, tc.fop_document_id)
        tc.code AS content_code,
        tc.fop_document_id,
        f.id AS node_id
    FROM target_codes AS tc
    JOIN content.fop_nodes AS f
      ON f.document_id = tc.fop_document_id
     AND f.code = tc.code
    ORDER BY tc.code, tc.fop_document_id, f.order_index, f.id
),
branch_nodes AS (
    SELECT
        tn.content_code,
        tn.fop_document_id,
        f.id,
        f.parent_id,
        f.node_type,
        f.code,
        f.heading,
        f.title,
        f.text,
        f.caption,
        0 AS depth,
        ARRAY[lpad(f.order_index::text, 10, '0') || ':' || f.id::text] AS path
    FROM target_nodes AS tn
    JOIN content.fop_nodes AS f ON f.id = tn.node_id
    UNION ALL
    SELECT
        b.content_code,
        b.fop_document_id,
        c.id,
        c.parent_id,
        c.node_type,
        c.code,
        c.heading,
        c.title,
        c.text,
        c.caption,
        b.depth + 1,
        b.path || ARRAY[lpad(c.order_index::text, 10, '0') || ':' || c.id::text]
    FROM branch_nodes AS b
    JOIN content.fop_nodes AS c
      ON c.parent_id = b.id
     AND c.document_id = b.fop_document_id
    WHERE b.depth < 20
)
SELECT
    content_code,
    fop_document_id,
    depth,
    node_type,
    code,
    COALESCE(
        NULLIF(btrim(heading), ''),
        NULLIF(btrim(title), ''),
        NULLIF(btrim(text), ''),
        NULLIF(btrim(caption), ''),
        ''
    )
FROM branch_nodes
ORDER BY content_code, fop_document_id, path
`

const listKimTopicsQuery = `
SELECT kim_number_id, topic_id, weight::float8
FROM content.kim_topics
WHERE kim_number_id = $1
ORDER BY topic_id
`

const getKimTopicQuery = `
SELECT kim_number_id, topic_id, weight::float8
FROM content.kim_topics
WHERE kim_number_id = $1 AND topic_id = $2
`

const listKimTopicsByExamYearQuery = `
SELECT kt.kim_number_id, kt.topic_id, kt.weight::float8
FROM content.kim_topics kt
JOIN content.kim_numbers kn ON kn.id = kt.kim_number_id
WHERE kn.exam_year_id = $1
ORDER BY kt.kim_number_id, kt.topic_id
`

const listKimTopicCodesQuery = `
SELECT
    kt.kim_number_id,
    t.id,
    t.code,
    CASE
        WHEN active.id IS NOT NULL THEN
            CASE
                WHEN active.content_md ~ '[^[:space:]]' THEN
                    CASE
                        WHEN EXISTS (
                            SELECT 1
                            FROM content.theory AS draft
                            WHERE draft.topic_id = t.id
                              AND draft.status = 'draft'
                              AND draft.version > active.version
                        ) THEN 'published_with_draft'
                        ELSE 'published'
                    END
                ELSE 'empty'
            END
        WHEN EXISTS (
            SELECT 1
            FROM content.theory AS any_theory
            WHERE any_theory.topic_id = t.id
        ) THEN 'unpublished'
        ELSE 'missing'
    END AS theory_state
FROM content.kim_topics kt
JOIN content.kim_numbers kn ON kn.id = kt.kim_number_id
JOIN content.topics t ON t.id = kt.topic_id
LEFT JOIN LATERAL (
    SELECT th.id, th.content_md, th.version
    FROM content.theory AS th
    WHERE th.topic_id = t.id AND th.status = 'published'
    ORDER BY th.version DESC
    LIMIT 1
) AS active ON TRUE
WHERE ($1::uuid IS NULL OR kn.exam_year_id = $1)
ORDER BY kt.kim_number_id, t.code
`

// CreateTopic сохраняет тему.
func (r *PgRepository) CreateTopic(ctx context.Context, q db.Querier, topic *Topic) error {
	if _, err := q.Exec(ctx, createTopicQuery,
		topic.ID, topic.ExamID, topic.ParentID, topic.Code, topic.Title, topic.OrderIndex, string(topic.NodeType),
		topic.Description, topic.TargetGrade, topic.IntroducedInGrade, nullableIntArray(topic.RecommendedGrades),
		nullableJSON(topic.Content), nullableJSON(topic.LearningOutcomes), nullableJSON(topic.OgeSignificance),
		nullableJSON(topic.OgeRelevance), nullableJSON(topic.MethodologicalRecommendations),
		topic.CreatedAt,
	); err != nil {
		return wrapWriteError("создать тему", err)
	}

	return nil
}

// UpdateTopic обновляет тему.
func (r *PgRepository) UpdateTopic(ctx context.Context, q db.Querier, topic *Topic) error {
	if _, err := q.Exec(ctx, updateTopicQuery,
		topic.ID, topic.ParentID, topic.Code, topic.Title, topic.OrderIndex,
		topic.Description, topic.TargetGrade, topic.IntroducedInGrade, nullableIntArray(topic.RecommendedGrades),
		nullableJSON(topic.Content), nullableJSON(topic.LearningOutcomes), nullableJSON(topic.OgeSignificance),
		nullableJSON(topic.OgeRelevance), nullableJSON(topic.MethodologicalRecommendations),
		topic.UpdatedAt,
	); err != nil {
		return wrapWriteError("обновить тему", err)
	}

	return nil
}

// GetTopic возвращает тему по идентификатору.
func (r *PgRepository) GetTopic(ctx context.Context, q db.Querier, id uuid.UUID) (*Topic, error) {
	return scanTopic(q.QueryRow(ctx, getTopicQuery, id))
}

// GetTopicByCode возвращает тему трека по коду.
func (r *PgRepository) GetTopicByCode(ctx context.Context, q db.Querier, examID uuid.UUID, code string) (*Topic, error) {
	return scanTopic(q.QueryRow(ctx, getTopicByCodeQuery, examID, code))
}

// ListTopics возвращает страницу тем.
func (r *PgRepository) ListTopics(ctx context.Context, q db.Querier, filter TopicFilter) ([]Topic, error) {
	rows, err := q.Query(ctx, listTopicsQuery,
		nullableUUID(filter.Cursor), nullableUUIDPtr(filter.ExamID), nullableUUIDPtr(filter.ParentID), strings.TrimSpace(filter.Code), normalizeLimit(filter.Limit),
	)
	if err != nil {
		return nil, fmt.Errorf("выбрать темы: %w", err)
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
		return nil, fmt.Errorf("прочитать темы: %w", err)
	}

	return topics, nil
}

// ListExamTopics возвращает все темы трека в порядке рубрикатора.
func (r *PgRepository) ListExamTopics(ctx context.Context, q db.Querier, examID uuid.UUID) ([]Topic, error) {
	rows, err := q.Query(ctx, listExamTopicsQuery, examID)
	if err != nil {
		return nil, fmt.Errorf("выбрать темы трека: %w", err)
	}
	defer rows.Close()

	topics := make([]Topic, 0)
	for rows.Next() {
		topic, err := scanTopic(rows)
		if err != nil {
			return nil, err
		}
		topics = append(topics, *topic)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать темы трека: %w", err)
	}

	return topics, nil
}

// DeleteTopic удаляет тему.
func (r *PgRepository) DeleteTopic(ctx context.Context, q db.Querier, id uuid.UUID) error {
	if _, err := q.Exec(ctx, deleteTopicQuery, id); err != nil {
		return wrapWriteError("удалить тему", err)
	}

	return nil
}

// ReplaceKimTopics заменяет связи номера КИМ с темами.
func (r *PgRepository) ReplaceKimTopics(ctx context.Context, q db.Querier, kimNumberID uuid.UUID, topics []KimTopic) error {
	if _, err := q.Exec(ctx, deleteKimTopicsQuery, kimNumberID); err != nil {
		return fmt.Errorf("очистить связи тем: %w", err)
	}

	for _, topic := range topics {
		if _, err := q.Exec(ctx, insertKimTopicQuery, kimNumberID, topic.TopicID, topic.Weight); err != nil {
			return wrapWriteError("сохранить связь темы", err)
		}
	}

	return nil
}

// EnsureKimTopic создаёт связь темы с номером КИМ, если её ещё нет.
func (r *PgRepository) EnsureKimTopic(ctx context.Context, q db.Querier, kimNumberID, topicID uuid.UUID, weight float64) error {
	if _, err := q.Exec(ctx, ensureKimTopicQuery, kimNumberID, topicID, weight); err != nil {
		return wrapWriteError("сохранить связь темы", err)
	}

	return nil
}

// ListKimTopics возвращает связи номера КИМ с темами.
func (r *PgRepository) ListKimTopics(ctx context.Context, q db.Querier, kimNumberID uuid.UUID) ([]KimTopic, error) {
	rows, err := q.Query(ctx, listKimTopicsQuery, kimNumberID)
	if err != nil {
		return nil, fmt.Errorf("выбрать связи тем: %w", err)
	}
	defer rows.Close()

	var topics []KimTopic
	for rows.Next() {
		var topic KimTopic
		if err := rows.Scan(&topic.KimNumberID, &topic.TopicID, &topic.Weight); err != nil {
			return nil, fmt.Errorf("прочитать связь темы: %w", err)
		}
		topics = append(topics, topic)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать связи тем: %w", err)
	}

	return topics, nil
}

// ListTopicFopBranchNodes возвращает узлы веток ФОП от целевых элементов
// содержания, связанных с темой.
func (r *PgRepository) ListTopicFopBranchNodes(ctx context.Context, q db.Querier, examYearID, topicID uuid.UUID) ([]TopicFopBranchNode, error) {
	rows, err := q.Query(ctx, listTopicFopBranchNodesQuery, examYearID, topicID)
	if err != nil {
		return nil, fmt.Errorf("выбрать ветки ФОП темы: %w", err)
	}
	defer rows.Close()

	result := make([]TopicFopBranchNode, 0)
	for rows.Next() {
		var item TopicFopBranchNode
		if err := rows.Scan(
			&item.ContentCode, &item.FopDocumentID, &item.Depth,
			&item.NodeType, &item.Code, &item.Text,
		); err != nil {
			return nil, fmt.Errorf("прочитать ветку ФОП темы: %w", err)
		}
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать ветки ФОП темы: %w", err)
	}

	return result, nil
}

// ListKimTopicsByExamYear возвращает все связи тем учебного года одним запросом.
func (r *PgRepository) ListKimTopicsByExamYear(ctx context.Context, q db.Querier, examYearID uuid.UUID) ([]KimTopic, error) {
	rows, err := q.Query(ctx, listKimTopicsByExamYearQuery, examYearID)
	if err != nil {
		return nil, fmt.Errorf("выбрать связи тем учебного года: %w", err)
	}
	defer rows.Close()

	var topics []KimTopic
	for rows.Next() {
		var topic KimTopic
		if err := rows.Scan(&topic.KimNumberID, &topic.TopicID, &topic.Weight); err != nil {
			return nil, fmt.Errorf("прочитать связь темы: %w", err)
		}
		topics = append(topics, topic)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать связи тем учебного года: %w", err)
	}

	return topics, nil
}

// ListKimTopicCodes возвращает коды тем, связанных с номерами КИМ.
func (r *PgRepository) ListKimTopicCodes(ctx context.Context, q db.Querier, examYearID *uuid.UUID) ([]KimTopicCode, error) {
	rows, err := q.Query(ctx, listKimTopicCodesQuery, nullableUUIDPtr(examYearID))
	if err != nil {
		return nil, fmt.Errorf("выбрать коды тем: %w", err)
	}
	defer rows.Close()

	var codes []KimTopicCode
	for rows.Next() {
		code, err := scanKimTopicCode(rows)
		if err != nil {
			return nil, err
		}
		codes = append(codes, code)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать коды тем: %w", err)
	}

	return codes, nil
}

func scanKimTopicCode(row rowScanner) (KimTopicCode, error) {
	var code KimTopicCode
	var state string
	if err := row.Scan(&code.KimNumberID, &code.TopicID, &code.Code, &state); err != nil {
		return KimTopicCode{}, fmt.Errorf("прочитать код темы: %w", err)
	}
	code.TheoryState = TheoryState(state)

	return code, nil
}

// GetKimTopic возвращает связь номера КИМ с темой.
func (r *PgRepository) GetKimTopic(ctx context.Context, q db.Querier, kimNumberID, topicID uuid.UUID) (*KimTopic, error) {
	var topic KimTopic
	err := q.QueryRow(ctx, getKimTopicQuery, kimNumberID, topicID).Scan(&topic.KimNumberID, &topic.TopicID, &topic.Weight)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать связь темы: %w", err)
	}

	return &topic, nil
}

func scanKimNumber(row rowScanner) (*KimNumber, error) {
	var number KimNumber
	err := row.Scan(
		&number.ID,
		&number.ExamYearID,
		&number.Number,
		&number.Part,
		&number.AnswerType,
		&number.MaxPrimaryScore,
		&number.Title,
		&number.Description,
		&number.CreatedAt,
		&number.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать номер КИМ: %w", err)
	}

	return &number, nil
}

func scanTopic(row rowScanner) (*Topic, error) {
	var topic Topic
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
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать тему: %w", err)
	}

	return &topic, nil
}

func nullableIntArray(values []int) any {
	if len(values) == 0 {
		return nil
	}
	result := make([]int16, len(values))
	for i, value := range values {
		result[i] = int16(value)
	}

	return result
}

func nullableJSON(value json.RawMessage) any {
	if len(value) == 0 {
		return nil
	}

	return value
}
