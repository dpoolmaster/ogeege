package content

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"oge-ege/internal/shared/db"
)

const lockExamYearQuery = `
SELECT id
FROM content.exam_years
WHERE id = $1
FOR UPDATE
`

const listKimContentElementsQuery = `
SELECT
    id,
    exam_year_id,
    kim_number,
    fop_document_id,
    content_code
FROM content.kim_content_elements
WHERE exam_year_id = $1
ORDER BY kim_number, content_code, id
`

const deleteKimContentElementsQuery = `
DELETE FROM content.kim_content_elements
WHERE exam_year_id = $1
`

const createKimContentElementQuery = `
INSERT INTO content.kim_content_elements (
    id, exam_year_id, kim_number, fop_document_id, content_code
) VALUES ($1, $2, $3, $4, $5)
`

const listFopCodeOccurrencesQuery = `
WITH counts AS (
    SELECT document_id, code, count(*)::int AS node_count
    FROM content.fop_nodes
    WHERE code = ANY($1::text[])
    GROUP BY document_id, code
)
SELECT
    d.id,
    d.order_number,
    d.order_date,
    d.revision_date,
    d.source_file,
    d.source_title,
    d.total_pages,
    d.generated_at,
    d.created_at,
    d.updated_at,
    c.code,
    c.node_count
FROM content.fop_documents AS d
JOIN counts AS c ON c.document_id = d.id
ORDER BY d.revision_date DESC, d.order_date DESC, d.created_at DESC, d.id DESC, c.code
`

const listKimFopCodesQuery = `
SELECT DISTINCT ON (kn.id, e.content_code)
    kn.id,
    e.content_code,
    COALESCE(
        NULLIF(btrim(n.title), ''),
        NULLIF(btrim(n.heading), ''),
        NULLIF(btrim(n.text), ''),
        NULLIF(btrim(n.caption), ''),
        ''
    )
FROM content.kim_content_elements AS e
JOIN content.kim_numbers AS kn
    ON kn.exam_year_id = e.exam_year_id
   AND kn.number = e.kim_number
LEFT JOIN content.fop_nodes AS n
    ON n.document_id = e.fop_document_id
   AND n.code = e.content_code
WHERE ($1::uuid IS NULL OR e.exam_year_id = $1)
ORDER BY kn.id, e.content_code, n.order_index, n.id
`

const listKimFopHierarchyQuery = `
WITH RECURSIVE linked AS (
    SELECT
        e.exam_year_id,
        e.kim_number,
        e.content_code,
        (
            SELECT n.id
            FROM content.fop_nodes AS n
            WHERE n.document_id = e.fop_document_id
              AND n.code = e.content_code
            ORDER BY n.order_index, n.id
            LIMIT 1
        ) AS node_id
    FROM content.kim_content_elements AS e
    WHERE ($1::uuid IS NULL OR e.exam_year_id = $1)
),
chain AS (
    SELECT
        l.exam_year_id,
        l.kim_number,
        l.content_code,
        n.id,
        n.parent_id,
        n.node_type,
        n.code,
        n.heading,
        n.title,
        n.text,
        n.caption,
        0 AS depth
    FROM linked AS l
    JOIN content.fop_nodes AS n ON n.id = l.node_id
    UNION ALL
    SELECT
        c.exam_year_id,
        c.kim_number,
        c.content_code,
        p.id,
        p.parent_id,
        p.node_type,
        p.code,
        p.heading,
        p.title,
        p.text,
        p.caption,
        c.depth + 1
    FROM chain AS c
    JOIN content.fop_nodes AS p ON p.id = c.parent_id
)
SELECT
    kn.id,
    c.content_code,
    c.depth,
    c.id,
    c.node_type,
    c.code,
    c.heading,
    c.title,
    c.text,
    c.caption
FROM chain AS c
JOIN content.kim_numbers AS kn
    ON kn.exam_year_id = c.exam_year_id
   AND kn.number = c.kim_number
WHERE ($1::uuid IS NULL OR c.exam_year_id = $1)
ORDER BY kn.id, c.content_code, c.depth DESC
`

const listKimFopDescendantsQuery = `
WITH RECURSIVE linked AS (
    SELECT
        e.exam_year_id,
        e.kim_number,
        e.content_code,
        (
            SELECT n.id
            FROM content.fop_nodes AS n
            WHERE n.document_id = e.fop_document_id
              AND n.code = e.content_code
            ORDER BY n.order_index, n.id
            LIMIT 1
        ) AS node_id
    FROM content.kim_content_elements AS e
    WHERE ($1::uuid IS NULL OR e.exam_year_id = $1)
),
subtree AS (
    SELECT
        l.exam_year_id,
        l.kim_number,
        l.content_code,
        n.id,
        n.node_type,
        n.code,
        n.heading,
        n.title,
        n.text,
        n.caption,
        1 AS level,
        ARRAY[n.order_index] AS path
    FROM linked AS l
    JOIN content.fop_nodes AS n ON n.parent_id = l.node_id
    UNION ALL
    SELECT
        s.exam_year_id,
        s.kim_number,
        s.content_code,
        c.id,
        c.node_type,
        c.code,
        c.heading,
        c.title,
        c.text,
        c.caption,
        s.level + 1,
        s.path || c.order_index
    FROM subtree AS s
    JOIN content.fop_nodes AS c ON c.parent_id = s.id
)
SELECT
    kn.id,
    s.content_code,
    s.level,
    s.id,
    s.node_type,
    s.code,
    s.heading,
    s.title,
    s.text,
    s.caption
FROM subtree AS s
JOIN content.kim_numbers AS kn
    ON kn.exam_year_id = s.exam_year_id
   AND kn.number = s.kim_number
WHERE ($1::uuid IS NULL OR s.exam_year_id = $1)
ORDER BY kn.id, s.content_code, s.path, s.id
`

type kimFopHierarchyKey struct {
	kimNumberID uuid.UUID
	code        string
}

const listKimContentLinkRefsQuery = `
SELECT
    e.content_code,
    e.exam_year_id,
    y.year,
    e.kim_number
FROM content.kim_content_elements AS e
JOIN content.exam_years AS y ON y.id = e.exam_year_id
WHERE e.fop_document_id = $1
  AND ($2 = '' OR e.content_code = $2)
ORDER BY e.content_code, y.year, e.kim_number, e.exam_year_id
`

// LockExamYear блокирует учебный год до конца транзакции, чтобы импорт
// снимка связей не гонялся с изменением структуры КИМ того же года.
func (r *PgRepository) LockExamYear(ctx context.Context, q db.Querier, id uuid.UUID) error {
	var locked uuid.UUID
	err := q.QueryRow(ctx, lockExamYearQuery, id).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("заблокировать учебный год: %w", err)
	}

	return nil
}

// ListKimContentElements возвращает связи номеров КИМ с кодами ФОП за учебный год.
func (r *PgRepository) ListKimContentElements(ctx context.Context, q db.Querier, examYearID uuid.UUID) ([]KimContentElement, error) {
	rows, err := q.Query(ctx, listKimContentElementsQuery, examYearID)
	if err != nil {
		return nil, fmt.Errorf("выбрать связи КИМ и ФОП: %w", err)
	}
	defer rows.Close()

	var elements []KimContentElement
	for rows.Next() {
		var element KimContentElement
		if err := rows.Scan(
			&element.ID, &element.ExamYearID, &element.KimNumber,
			&element.FopDocumentID, &element.ContentCode,
		); err != nil {
			return nil, fmt.Errorf("прочитать связь КИМ и ФОП: %w", err)
		}
		elements = append(elements, element)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать связи КИМ и ФОП: %w", err)
	}

	return elements, nil
}

// ReplaceKimContentElements атомарно заменяет снимок связей учебного года.
// Вызывается внутри транзакции сервиса.
func (r *PgRepository) ReplaceKimContentElements(ctx context.Context, q db.Querier, examYearID uuid.UUID, elements []KimContentElement) error {
	if _, err := q.Exec(ctx, deleteKimContentElementsQuery, examYearID); err != nil {
		return wrapWriteError("очистить связи КИМ и ФОП", err)
	}
	for _, element := range elements {
		if _, err := q.Exec(ctx, createKimContentElementQuery,
			element.ID, element.ExamYearID, element.KimNumber,
			element.FopDocumentID, element.ContentCode,
		); err != nil {
			return wrapWriteError("сохранить связь КИМ и ФОП", err)
		}
	}

	return nil
}

// ListFopCodeOccurrences возвращает количество узлов каждого кода в редакциях ФОП.
// Результат отсортирован от самой свежей редакции к более старым.
func (r *PgRepository) ListFopCodeOccurrences(ctx context.Context, q db.Querier, codes []string) ([]KimFopCodeOccurrence, error) {
	if len(codes) == 0 {
		return nil, nil
	}
	rows, err := q.Query(ctx, listFopCodeOccurrencesQuery, codes)
	if err != nil {
		return nil, fmt.Errorf("выбрать вхождения кодов ФОП: %w", err)
	}
	defer rows.Close()

	var result []KimFopCodeOccurrence
	for rows.Next() {
		var occurrence KimFopCodeOccurrence
		document := &occurrence.Document
		if err := rows.Scan(
			&document.ID, &document.OrderNumber, &document.OrderDate, &document.RevisionDate,
			&document.SourceFile, &document.SourceTitle, &document.TotalPages,
			&document.GeneratedAt, &document.CreatedAt, &document.UpdatedAt,
			&occurrence.Code, &occurrence.Count,
		); err != nil {
			return nil, fmt.Errorf("прочитать вхождение кода ФОП: %w", err)
		}
		result = append(result, occurrence)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать вхождения кодов ФОП: %w", err)
	}

	return result, nil
}

// ListKimFopCodes возвращает связанные коды ФОП с расшифровкой по номерам КИМ;
// пустой год означает все годы. Коды внутри номера КИМ упорядочены по возрастанию.
func (r *PgRepository) ListKimFopCodes(ctx context.Context, q db.Querier, examYearID *uuid.UUID) ([]KimFopCode, error) {
	rows, err := q.Query(ctx, listKimFopCodesQuery, nullableUUIDPtr(examYearID))
	if err != nil {
		return nil, fmt.Errorf("выбрать коды ФОП номеров КИМ: %w", err)
	}
	defer rows.Close()

	var codes []KimFopCode
	for rows.Next() {
		var code KimFopCode
		if err := rows.Scan(&code.KimNumberID, &code.Code, &code.Title); err != nil {
			return nil, fmt.Errorf("прочитать код ФОП номера КИМ: %w", err)
		}
		codes = append(codes, code)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать коды ФОП номеров КИМ: %w", err)
	}
	if len(codes) == 0 {
		return codes, nil
	}

	hierarchies, err := r.listKimFopHierarchies(ctx, q, examYearID)
	if err != nil {
		return nil, err
	}
	for i := range codes {
		key := kimFopHierarchyKey{kimNumberID: codes[i].KimNumberID, code: codes[i].Code}
		codes[i].Hierarchy = hierarchies[key]
	}

	return codes, nil
}

func (r *PgRepository) listKimFopHierarchies(ctx context.Context, q db.Querier, examYearID *uuid.UUID) (map[kimFopHierarchyKey][]KimFopHierarchyNode, error) {
	rows, err := q.Query(ctx, listKimFopHierarchyQuery, nullableUUIDPtr(examYearID))
	if err != nil {
		return nil, fmt.Errorf("выбрать иерархию кодов ФОП номеров КИМ: %w", err)
	}

	result := make(map[kimFopHierarchyKey][]KimFopHierarchyNode)
	for rows.Next() {
		var (
			kimNumberID uuid.UUID
			contentCode string
			targetDepth int
			node        KimFopHierarchyNode
			nodeType    string
		)
		if err := rows.Scan(
			&kimNumberID, &contentCode, &targetDepth, &node.ID, &nodeType,
			&node.Code, &node.Heading, &node.Title, &node.Text, &node.Caption,
		); err != nil {
			rows.Close()
			return nil, fmt.Errorf("прочитать узел иерархии ФОП: %w", err)
		}
		node.NodeType = FopNodeType(nodeType)
		key := kimFopHierarchyKey{kimNumberID: kimNumberID, code: contentCode}
		node.Depth = len(result[key])
		node.IsTarget = targetDepth == 0
		result[key] = append(result[key], node)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("прочитать иерархию кодов ФОП номеров КИМ: %w", err)
	}
	rows.Close()
	if len(result) == 0 {
		return result, nil
	}

	descendants, err := r.listKimFopDescendants(ctx, q, examYearID)
	if err != nil {
		return nil, err
	}
	for key, nodes := range descendants {
		path, ok := result[key]
		if !ok || len(path) == 0 {
			continue
		}
		targetDepth := len(path) - 1
		for i := range nodes {
			nodes[i].Depth += targetDepth
		}
		result[key] = append(path, nodes...)
	}

	return result, nil
}

func (r *PgRepository) listKimFopDescendants(ctx context.Context, q db.Querier, examYearID *uuid.UUID) (map[kimFopHierarchyKey][]KimFopHierarchyNode, error) {
	rows, err := q.Query(ctx, listKimFopDescendantsQuery, nullableUUIDPtr(examYearID))
	if err != nil {
		return nil, fmt.Errorf("выбрать подпункты кодов ФОП номеров КИМ: %w", err)
	}
	defer rows.Close()

	result := make(map[kimFopHierarchyKey][]KimFopHierarchyNode)
	for rows.Next() {
		var (
			kimNumberID uuid.UUID
			contentCode string
			level       int
			node        KimFopHierarchyNode
			nodeType    string
		)
		if err := rows.Scan(
			&kimNumberID, &contentCode, &level, &node.ID, &nodeType,
			&node.Code, &node.Heading, &node.Title, &node.Text, &node.Caption,
		); err != nil {
			return nil, fmt.Errorf("прочитать подпункт иерархии ФОП: %w", err)
		}
		node.NodeType = FopNodeType(nodeType)
		node.Depth = level
		key := kimFopHierarchyKey{kimNumberID: kimNumberID, code: contentCode}
		result[key] = append(result[key], node)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать подпункты кодов ФОП номеров КИМ: %w", err)
	}

	return result, nil
}

// ListKimContentLinkRefs возвращает связанные учебные годы и номера КИМ
// для документа ФОП; пустой code выбирает все коды документа.
func (r *PgRepository) ListKimContentLinkRefs(ctx context.Context, q db.Querier, documentID uuid.UUID, code string) ([]KimFopLinkRef, error) {
	rows, err := q.Query(ctx, listKimContentLinkRefsQuery, documentID, code)
	if err != nil {
		return nil, fmt.Errorf("выбрать ссылки на коды ФОП: %w", err)
	}
	defer rows.Close()

	var refs []KimFopLinkRef
	for rows.Next() {
		var ref KimFopLinkRef
		if err := rows.Scan(&ref.ContentCode, &ref.ExamYearID, &ref.Year, &ref.KimNumber); err != nil {
			return nil, fmt.Errorf("прочитать ссылку на код ФОП: %w", err)
		}
		refs = append(refs, ref)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать ссылки на коды ФОП: %w", err)
	}

	return refs, nil
}
