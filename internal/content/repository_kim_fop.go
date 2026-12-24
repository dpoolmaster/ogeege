package content

import (
	"context"
	"errors"
	"fmt"
	"sort"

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
        n.document_id,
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
        p.document_id,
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
    c.caption,
    NOT EXISTS (
        SELECT 1
        FROM content.fop_nodes AS child
        WHERE child.parent_id = c.id
          AND child.document_id = c.document_id
    ) AS is_leaf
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
        n.document_id,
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
        c.document_id,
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
    s.caption,
    NOT EXISTS (
        SELECT 1
        FROM content.fop_nodes AS child
        WHERE child.parent_id = s.id
          AND child.document_id = s.document_id
    ) AS is_leaf
FROM subtree AS s
JOIN content.kim_numbers AS kn
    ON kn.exam_year_id = s.exam_year_id
   AND kn.number = s.kim_number
WHERE ($1::uuid IS NULL OR s.exam_year_id = $1)
ORDER BY kn.id, s.content_code, s.path, s.id
`

const listKimFopNodeTopicLinksQuery = `
SELECT
    fnt.fop_node_id,
    fnt.topic_id,
    fnt.topic_code,
    CASE
        WHEN active.id IS NOT NULL THEN
            CASE
                WHEN active.content_md ~ '[^[:space:]]' THEN
                    CASE
                        WHEN EXISTS (
                            SELECT 1
                            FROM content.theory AS draft
                            WHERE draft.topic_id = fnt.topic_id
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
            WHERE any_theory.topic_id = fnt.topic_id
        ) THEN 'unpublished'
        ELSE 'missing'
    END AS theory_state
FROM content.fop_node_topics AS fnt
JOIN content.fop_nodes AS n
    ON n.id = fnt.fop_node_id
   AND n.document_id = fnt.fop_document_id
LEFT JOIN LATERAL (
    SELECT th.id, th.content_md, th.version
    FROM content.theory AS th
    WHERE th.topic_id = fnt.topic_id AND th.status = 'published'
    ORDER BY th.version DESC
    LIMIT 1
) AS active ON TRUE
WHERE fnt.fop_node_id = ANY($1::uuid[])
ORDER BY fnt.fop_node_id, fnt.topic_code, fnt.topic_id
`

type kimFopHierarchyKey struct {
	kimNumberID uuid.UUID
	code        string
}

type kimFopNodeTopicRow struct {
	nodeID      uuid.UUID
	topicID     uuid.UUID
	code        string
	theoryState TheoryState
}

// groupKimFopTopicLinks группирует связи тем по узлам без дублей,
// упорядочивая темы каждого узла по коду.
func groupKimFopTopicLinks(rows []kimFopNodeTopicRow) map[uuid.UUID][]KimTopicLink {
	result := make(map[uuid.UUID][]KimTopicLink)
	seen := make(map[uuid.UUID]map[uuid.UUID]struct{})
	for _, row := range rows {
		nodeTopics, ok := seen[row.nodeID]
		if !ok {
			nodeTopics = make(map[uuid.UUID]struct{})
			seen[row.nodeID] = nodeTopics
		}
		if _, exists := nodeTopics[row.topicID]; exists {
			continue
		}
		nodeTopics[row.topicID] = struct{}{}
		result[row.nodeID] = append(result[row.nodeID], KimTopicLink{
			TopicID:     row.topicID,
			Code:        row.code,
			TheoryState: row.theoryState,
		})
	}
	for nodeID := range result {
		links := result[nodeID]
		sort.SliceStable(links, func(i, j int) bool {
			if links[i].Code != links[j].Code {
				return links[i].Code < links[j].Code
			}
			return links[i].TopicID.String() < links[j].TopicID.String()
		})
		result[nodeID] = links
	}

	return result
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
	if err := r.attachKimFopTopicLinks(ctx, q, hierarchies); err != nil {
		return nil, err
	}
	for i := range codes {
		key := kimFopHierarchyKey{kimNumberID: codes[i].KimNumberID, code: codes[i].Code}
		codes[i].Hierarchy = hierarchies[key]
	}

	return codes, nil
}

// attachKimFopTopicLinks одним запросом загружает связи тем для листовых узлов
// всех иерархий; нелистовые узлы и листья без связей получают пустой список.
func (r *PgRepository) attachKimFopTopicLinks(ctx context.Context, q db.Querier, hierarchies map[kimFopHierarchyKey][]KimFopHierarchyNode) error {
	nodeIDs := make([]uuid.UUID, 0)
	seen := make(map[uuid.UUID]struct{})
	for _, nodes := range hierarchies {
		for i := range nodes {
			if !nodes[i].IsLeaf {
				continue
			}
			if _, ok := seen[nodes[i].ID]; ok {
				continue
			}
			seen[nodes[i].ID] = struct{}{}
			nodeIDs = append(nodeIDs, nodes[i].ID)
		}
	}

	grouped := make(map[uuid.UUID][]KimTopicLink)
	if len(nodeIDs) > 0 {
		rows, err := q.Query(ctx, listKimFopNodeTopicLinksQuery, nodeIDs)
		if err != nil {
			return fmt.Errorf("выбрать связи тем листовых узлов ФОП: %w", err)
		}
		var topicRows []kimFopNodeTopicRow
		for rows.Next() {
			var (
				row   kimFopNodeTopicRow
				state string
			)
			if err := rows.Scan(&row.nodeID, &row.topicID, &row.code, &state); err != nil {
				rows.Close()
				return fmt.Errorf("прочитать связь темы листового узла ФОП: %w", err)
			}
			row.theoryState = TheoryState(state)
			topicRows = append(topicRows, row)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return fmt.Errorf("прочитать связи тем листовых узлов ФОП: %w", err)
		}
		rows.Close()
		grouped = groupKimFopTopicLinks(topicRows)
	}

	applyKimFopTopicLinks(hierarchies, grouped)

	return nil
}

// applyKimFopTopicLinks раскладывает сгруппированные связи по листовым узлам;
// нелистовые узлы и листья без связей получают пустой список.
func applyKimFopTopicLinks(hierarchies map[kimFopHierarchyKey][]KimFopHierarchyNode, grouped map[uuid.UUID][]KimTopicLink) {
	for key, nodes := range hierarchies {
		for i := range nodes {
			if !nodes[i].IsLeaf {
				nodes[i].TopicLinks = []KimTopicLink{}
				continue
			}
			links := grouped[nodes[i].ID]
			if links == nil {
				links = []KimTopicLink{}
			}
			nodes[i].TopicLinks = links
		}
		hierarchies[key] = nodes
	}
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
			&node.Code, &node.Heading, &node.Title, &node.Text, &node.Caption, &node.IsLeaf,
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
			&node.Code, &node.Heading, &node.Title, &node.Text, &node.Caption, &node.IsLeaf,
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
