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

const kesCodifierColumns = `
    id,
    exam_year_id,
    source,
    source_url,
    source_hash,
    fetched_at,
    created_at,
    updated_at
`

const kesElementColumns = `
    id,
    codifier_id,
    parent_id,
    code,
    title,
    order_index,
    level,
    study_class,
    in_previous_years,
    included,
    removed_at,
    topic_id,
    created_at,
    updated_at
`

const getKesCodifierQuery = `
SELECT ` + kesCodifierColumns + `
FROM content.kes_codifiers
WHERE id = $1
`

const getKesCodifierByExamYearQuery = `
SELECT ` + kesCodifierColumns + `
FROM content.kes_codifiers
WHERE exam_year_id = $1
`

const createKesCodifierQuery = `
INSERT INTO content.kes_codifiers (
    id, exam_year_id, source, source_url, source_hash, fetched_at, created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $7)
`

const updateKesCodifierQuery = `
UPDATE content.kes_codifiers
SET source = $2,
    source_url = $3,
    source_hash = $4,
    fetched_at = $5,
    updated_at = $6
WHERE id = $1
`

const listKesElementsQuery = `
SELECT ` + kesElementColumns + `
FROM content.kes_elements
WHERE codifier_id = $1
  AND ($2::boolean OR removed_at IS NULL)
ORDER BY order_index, code
`

const listKesElementsByExamYearQuery = `
SELECT e.id, e.codifier_id, e.parent_id, e.code, e.title, e.order_index, e.level,
       e.study_class, e.in_previous_years, e.included, e.removed_at, e.topic_id,
       e.created_at, e.updated_at
FROM content.kes_elements AS e
JOIN content.kes_codifiers AS c ON c.id = e.codifier_id
WHERE c.exam_year_id = $1
  AND e.removed_at IS NULL
ORDER BY e.order_index, e.code
`

const getKesElementQuery = `
SELECT ` + kesElementColumns + `
FROM content.kes_elements
WHERE id = $1
`

const getKesElementByYearCodeQuery = `
SELECT e.id, e.codifier_id, e.parent_id, e.code, e.title, e.order_index, e.level,
       e.study_class, e.in_previous_years, e.included, e.removed_at, e.topic_id,
       e.created_at, e.updated_at
FROM content.kes_elements AS e
JOIN content.kes_codifiers AS c ON c.id = e.codifier_id
WHERE c.exam_year_id = $1
  AND e.code = $2
  AND e.removed_at IS NULL
`

const getKesElementForYearQuery = `
SELECT e.id, e.codifier_id, e.parent_id, e.code, e.title, e.order_index, e.level,
       e.study_class, e.in_previous_years, e.included, e.removed_at, e.topic_id,
       e.created_at, e.updated_at
FROM content.kes_elements AS e
JOIN content.kes_codifiers AS c ON c.id = e.codifier_id
WHERE e.id = $1
  AND c.exam_year_id = $2
`

const upsertKesElementQuery = `
INSERT INTO content.kes_elements (
    id, codifier_id, parent_id, code, title, order_index, level, study_class,
    in_previous_years, included, removed_at, topic_id, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NULL, NULL, $11, $11
)
ON CONFLICT (codifier_id, code) DO UPDATE
SET parent_id = EXCLUDED.parent_id,
    title = EXCLUDED.title,
    order_index = EXCLUDED.order_index,
    level = EXCLUDED.level,
    study_class = EXCLUDED.study_class,
    in_previous_years = EXCLUDED.in_previous_years,
    included = EXCLUDED.included,
    removed_at = NULL,
    updated_at = EXCLUDED.updated_at
`

const markKesElementsRemovedQuery = `
UPDATE content.kes_elements
SET removed_at = $2,
    included = false,
    updated_at = $2
WHERE codifier_id = $1
  AND removed_at IS NULL
  AND NOT (code = ANY($3::text[]))
`

const setKesElementTopicQuery = `
UPDATE content.kes_elements
SET topic_id = $2, updated_at = $3
WHERE id = $1
`

// GetKesCodifier возвращает шапку снимка по идентификатору.
func (r *PgRepository) GetKesCodifier(ctx context.Context, q db.Querier, id uuid.UUID) (*KesCodifier, error) {
	return scanKesCodifier(q.QueryRow(ctx, getKesCodifierQuery, id))
}

// GetKesCodifierByExamYear возвращает снимок учебного года.
func (r *PgRepository) GetKesCodifierByExamYear(ctx context.Context, q db.Querier, examYearID uuid.UUID) (*KesCodifier, error) {
	return scanKesCodifier(q.QueryRow(ctx, getKesCodifierByExamYearQuery, examYearID))
}

// CreateKesCodifier сохраняет шапку снимка.
func (r *PgRepository) CreateKesCodifier(ctx context.Context, q db.Querier, codifier *KesCodifier) error {
	if _, err := q.Exec(ctx, createKesCodifierQuery,
		codifier.ID, codifier.ExamYearID, codifier.Source, codifier.SourceURL,
		codifier.SourceHash, codifier.FetchedAt, codifier.CreatedAt,
	); err != nil {
		return wrapWriteError("создать снимок кодификатора", err)
	}

	return nil
}

// UpdateKesCodifier обновляет шапку снимка.
func (r *PgRepository) UpdateKesCodifier(ctx context.Context, q db.Querier, codifier *KesCodifier) error {
	if _, err := q.Exec(ctx, updateKesCodifierQuery,
		codifier.ID, codifier.Source, codifier.SourceURL, codifier.SourceHash,
		codifier.FetchedAt, codifier.UpdatedAt,
	); err != nil {
		return wrapWriteError("обновить снимок кодификатора", err)
	}

	return nil
}

// ListKesElements возвращает элементы снимка; includeRemoved включает мягко удалённые.
func (r *PgRepository) ListKesElements(ctx context.Context, q db.Querier, codifierID uuid.UUID, includeRemoved bool) ([]KesElement, error) {
	rows, err := q.Query(ctx, listKesElementsQuery, codifierID, includeRemoved)
	if err != nil {
		return nil, fmt.Errorf("выбрать элементы кодификатора: %w", err)
	}
	defer rows.Close()

	return scanKesElements(rows)
}

// ListKesElementsByExamYear возвращает актуальные элементы снимка года.
func (r *PgRepository) ListKesElementsByExamYear(ctx context.Context, q db.Querier, examYearID uuid.UUID) ([]KesElement, error) {
	rows, err := q.Query(ctx, listKesElementsByExamYearQuery, examYearID)
	if err != nil {
		return nil, fmt.Errorf("выбрать элементы кодификатора года: %w", err)
	}
	defer rows.Close()

	return scanKesElements(rows)
}

// GetKesElement возвращает элемент снимка по идентификатору.
func (r *PgRepository) GetKesElement(ctx context.Context, q db.Querier, id uuid.UUID) (*KesElement, error) {
	return scanKesElement(q.QueryRow(ctx, getKesElementQuery, id))
}

// GetKesElementByYearCode возвращает актуальный элемент года по коду.
func (r *PgRepository) GetKesElementByYearCode(ctx context.Context, q db.Querier, examYearID uuid.UUID, code string) (*KesElement, error) {
	return scanKesElement(q.QueryRow(ctx, getKesElementByYearCodeQuery, examYearID, code))
}

// GetKesElementForYear возвращает элемент, если он принадлежит снимку года.
func (r *PgRepository) GetKesElementForYear(ctx context.Context, q db.Querier, id, examYearID uuid.UUID) (*KesElement, error) {
	return scanKesElement(q.QueryRow(ctx, getKesElementForYearQuery, id, examYearID))
}

// UpsertKesElements вставляет и обновляет элементы снимка, сохраняя привязки тем.
func (r *PgRepository) UpsertKesElements(ctx context.Context, q db.Querier, elements []KesElement) error {
	for _, element := range elements {
		if _, err := q.Exec(ctx, upsertKesElementQuery,
			element.ID, element.CodifierID, element.ParentID, element.Code, element.Title,
			element.OrderIndex, element.Level, element.StudyClass, element.InPreviousYears,
			element.Included, element.UpdatedAt,
		); err != nil {
			return wrapWriteError("сохранить элемент кодификатора", err)
		}
	}

	return nil
}

// MarkKesElementsRemoved мягко удаляет элементы, отсутствующие в новом дереве.
func (r *PgRepository) MarkKesElementsRemoved(ctx context.Context, q db.Querier, codifierID uuid.UUID, keepCodes []string, now time.Time) error {
	if keepCodes == nil {
		keepCodes = []string{}
	}
	if _, err := q.Exec(ctx, markKesElementsRemovedQuery, codifierID, now, keepCodes); err != nil {
		return wrapWriteError("пометить удалённые элементы кодификатора", err)
	}

	return nil
}

// SetKesElementTopic заменяет привязку элемента к теме.
func (r *PgRepository) SetKesElementTopic(ctx context.Context, q db.Querier, elementID uuid.UUID, topicID *uuid.UUID, now time.Time) error {
	if _, err := q.Exec(ctx, setKesElementTopicQuery, elementID, topicID, now); err != nil {
		return wrapWriteError("привязать элемент кодификатора к теме", err)
	}

	return nil
}

func scanKesCodifier(row rowScanner) (*KesCodifier, error) {
	var codifier KesCodifier
	err := row.Scan(
		&codifier.ID,
		&codifier.ExamYearID,
		&codifier.Source,
		&codifier.SourceURL,
		&codifier.SourceHash,
		&codifier.FetchedAt,
		&codifier.CreatedAt,
		&codifier.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать снимок кодификатора: %w", err)
	}

	return &codifier, nil
}

func scanKesElement(row rowScanner) (*KesElement, error) {
	var element KesElement
	err := row.Scan(
		&element.ID,
		&element.CodifierID,
		&element.ParentID,
		&element.Code,
		&element.Title,
		&element.OrderIndex,
		&element.Level,
		&element.StudyClass,
		&element.InPreviousYears,
		&element.Included,
		&element.RemovedAt,
		&element.TopicID,
		&element.CreatedAt,
		&element.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать элемент кодификатора: %w", err)
	}

	return &element, nil
}

func scanKesElements(rows pgx.Rows) ([]KesElement, error) {
	var elements []KesElement
	for rows.Next() {
		element, err := scanKesElement(rows)
		if err != nil {
			return nil, err
		}
		elements = append(elements, *element)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать элементы кодификатора: %w", err)
	}

	return elements, nil
}
