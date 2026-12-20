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

const fopDocumentColumns = `
    id,
    order_number,
    order_date,
    revision_date,
    source_file,
    source_title,
    total_pages,
    generated_at,
    created_at,
    updated_at
`

const fopNodeColumns = `
    id,
    document_id,
    parent_id,
    node_type,
    source_id,
    code,
    code_occurrence,
    order_index,
    heading,
    title,
    text,
    kind,
    caption,
    columns,
    page_start,
    page_end,
    source_hash,
    created_at,
    updated_at
`

const fopNodeColumnsPrefixed = `
    n.id,
    n.document_id,
    n.parent_id,
    n.node_type,
    n.source_id,
    n.code,
    n.code_occurrence,
    n.order_index,
    n.heading,
    n.title,
    n.text,
    n.kind,
    n.caption,
    n.columns,
    n.page_start,
    n.page_end,
    n.source_hash,
    n.created_at,
    n.updated_at
`

const fopTableRowColumns = `
    id,
    table_node_id,
    parent_row_id,
    source_id,
    row_type,
    code,
    text,
    extra,
    order_index,
    created_at,
    updated_at
`

const fopTableRowColumnsPrefixed = `
    r.id,
    r.table_node_id,
    r.parent_row_id,
    r.source_id,
    r.row_type,
    r.code,
    r.text,
    r.extra,
    r.order_index,
    r.created_at,
    r.updated_at
`

const getFopDocumentQuery = `
SELECT ` + fopDocumentColumns + `
FROM content.fop_documents
WHERE id = $1
`

const getFopDocumentByRevisionQuery = `
SELECT ` + fopDocumentColumns + `
FROM content.fop_documents
WHERE order_number = $1
  AND order_date = $2
  AND revision_date = $3
`

const listFopDocumentsQuery = `
SELECT ` + fopDocumentColumns + `
FROM content.fop_documents
ORDER BY order_date DESC, revision_date DESC, created_at DESC, id
`

const createFopDocumentQuery = `
INSERT INTO content.fop_documents (
    id, order_number, order_date, revision_date, source_file, source_title,
    total_pages, generated_at, created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9)
`

const updateFopDocumentQuery = `
UPDATE content.fop_documents
SET source_file = $2,
    source_title = $3,
    total_pages = $4,
    generated_at = $5,
    updated_at = $6
WHERE id = $1
`

const listFopChaptersQuery = `
SELECT ` + fopNodeColumns + `
FROM content.fop_nodes
WHERE document_id = $1
  AND node_type = 'chapter'
ORDER BY order_index, code
`

const getFopChapterByCodeQuery = `
SELECT ` + fopNodeColumns + `
FROM content.fop_nodes
WHERE document_id = $1
  AND node_type = 'chapter'
  AND code = $2
`

const getFopNodeQuery = `
SELECT ` + fopNodeColumns + `
FROM content.fop_nodes
WHERE id = $1
`

const listFopChapterNodesQuery = `
WITH RECURSIVE subtree AS (
    SELECT id, parent_id, 0 AS depth
    FROM content.fop_nodes
    WHERE id = $2
      AND document_id = $1
    UNION ALL
    SELECT child.id, child.parent_id, subtree.depth + 1
    FROM content.fop_nodes AS child
    JOIN subtree ON child.parent_id = subtree.id
    WHERE child.document_id = $1
)
SELECT ` + fopNodeColumnsPrefixed + `
FROM content.fop_nodes AS n
JOIN subtree ON subtree.id = n.id
ORDER BY subtree.depth, n.order_index, n.code, n.source_id, n.id
`

const listFopChapterRowsQuery = `
WITH RECURSIVE subtree AS (
    SELECT id, parent_id, 0 AS depth
    FROM content.fop_nodes
    WHERE id = $2
      AND document_id = $1
    UNION ALL
    SELECT child.id, child.parent_id, subtree.depth + 1
    FROM content.fop_nodes AS child
    JOIN subtree ON child.parent_id = subtree.id
    WHERE child.document_id = $1
)
SELECT ` + fopTableRowColumnsPrefixed + `
FROM content.fop_table_rows AS r
JOIN content.fop_nodes AS t ON t.id = r.table_node_id
JOIN subtree ON subtree.id = t.id
WHERE t.node_type = 'table'
ORDER BY t.order_index, t.source_id, r.parent_row_id NULLS FIRST, r.order_index, r.source_id, r.id
`

const getFopTableRowQuery = `
SELECT ` + fopTableRowColumns + `
FROM content.fop_table_rows
WHERE id = $1
`

const deleteFopChapterRowsQuery = `
WITH RECURSIVE subtree AS (
    SELECT id
    FROM content.fop_nodes
    WHERE id = $1
      AND document_id = $2
    UNION ALL
    SELECT child.id
    FROM content.fop_nodes AS child
    JOIN subtree ON child.parent_id = subtree.id
    WHERE child.document_id = $2
)
DELETE FROM content.fop_table_rows
WHERE table_node_id IN (SELECT id FROM subtree)
`

const deleteFopChapterLeavesQuery = `
WITH RECURSIVE subtree AS (
    SELECT id
    FROM content.fop_nodes
    WHERE id = $1
      AND document_id = $2
    UNION ALL
    SELECT child.id
    FROM content.fop_nodes AS child
    JOIN subtree ON child.parent_id = subtree.id
    WHERE child.document_id = $2
)
DELETE FROM content.fop_nodes AS n
WHERE n.id IN (SELECT id FROM subtree)
  AND NOT EXISTS (
      SELECT 1
      FROM content.fop_nodes AS child
      WHERE child.parent_id = n.id
  )
`

const updateFopChapterSourceHashQuery = `
UPDATE content.fop_nodes
SET source_hash = $2,
    updated_at = $3
WHERE id = $1
  AND node_type = 'chapter'
`

const createFopNodeQuery = `
INSERT INTO content.fop_nodes (
    id, document_id, parent_id, node_type, source_id, code, code_occurrence,
    order_index, heading, title, text, kind, caption, columns, page_start,
    page_end, source_hash, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $18
)
`

const createFopTableRowQuery = `
INSERT INTO content.fop_table_rows (
    id, table_node_id, parent_row_id, source_id, row_type, code, text, extra,
    order_index, created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10)
`

const updateFopNodeFieldsQuery = `
UPDATE content.fop_nodes
SET code = $2,
    code_occurrence = $3,
    heading = $4,
    title = $5,
    text = $6,
    kind = $7,
    caption = $8,
    columns = $9,
    order_index = $10,
    page_start = $11,
    page_end = $12,
    updated_at = $13
WHERE id = $1
`

const updateFopTableRowFieldsQuery = `
UPDATE content.fop_table_rows
SET code = $2,
    text = $3,
    extra = $4,
    order_index = $5,
    updated_at = $6
WHERE id = $1
`

// GetFopDocument возвращает редакцию документа ФОП.
func (r *PgRepository) GetFopDocument(ctx context.Context, q db.Querier, id uuid.UUID) (*FopDocument, error) {
	return scanFopDocument(q.QueryRow(ctx, getFopDocumentQuery, id))
}

// GetFopDocumentByRevision возвращает редакцию по номеру и датам приказа.
func (r *PgRepository) GetFopDocumentByRevision(ctx context.Context, q db.Querier, orderNumber string, orderDate, revisionDate time.Time) (*FopDocument, error) {
	return scanFopDocument(q.QueryRow(ctx, getFopDocumentByRevisionQuery, orderNumber, orderDate, revisionDate))
}

// ListFopDocuments возвращает редакции документов ФОП.
func (r *PgRepository) ListFopDocuments(ctx context.Context, q db.Querier) ([]FopDocument, error) {
	rows, err := q.Query(ctx, listFopDocumentsQuery)
	if err != nil {
		return nil, fmt.Errorf("выбрать редакции ФОП: %w", err)
	}
	defer rows.Close()

	var documents []FopDocument
	for rows.Next() {
		document, err := scanFopDocument(rows)
		if err != nil {
			return nil, err
		}
		documents = append(documents, *document)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать редакции ФОП: %w", err)
	}

	return documents, nil
}

// CreateFopDocument сохраняет редакцию документа ФОП.
func (r *PgRepository) CreateFopDocument(ctx context.Context, q db.Querier, document *FopDocument) error {
	if _, err := q.Exec(ctx, createFopDocumentQuery,
		document.ID, document.OrderNumber, document.OrderDate, document.RevisionDate,
		document.SourceFile, document.SourceTitle, document.TotalPages, document.GeneratedAt,
		document.CreatedAt,
	); err != nil {
		return wrapWriteError("создать редакцию ФОП", err)
	}

	return nil
}

// UpdateFopDocument обновляет метаданные редакции документа ФОП.
func (r *PgRepository) UpdateFopDocument(ctx context.Context, q db.Querier, document *FopDocument) error {
	if _, err := q.Exec(ctx, updateFopDocumentQuery,
		document.ID, document.SourceFile, document.SourceTitle, document.TotalPages,
		document.GeneratedAt, document.UpdatedAt,
	); err != nil {
		return wrapWriteError("обновить редакцию ФОП", err)
	}

	return nil
}

// ListFopChapters возвращает корневые узлы глав документа.
func (r *PgRepository) ListFopChapters(ctx context.Context, q db.Querier, documentID uuid.UUID) ([]FopNode, error) {
	rows, err := q.Query(ctx, listFopChaptersQuery, documentID)
	if err != nil {
		return nil, fmt.Errorf("выбрать главы ФОП: %w", err)
	}
	defer rows.Close()

	return collectFopNodes(rows)
}

// GetFopChapterByCode возвращает корневой узел главы документа по коду.
func (r *PgRepository) GetFopChapterByCode(ctx context.Context, q db.Querier, documentID uuid.UUID, code string) (*FopNode, error) {
	return scanFopNode(q.QueryRow(ctx, getFopChapterByCodeQuery, documentID, code))
}

// GetFopNode возвращает узел дерева ФОП.
func (r *PgRepository) GetFopNode(ctx context.Context, q db.Querier, id uuid.UUID) (*FopNode, error) {
	return scanFopNode(q.QueryRow(ctx, getFopNodeQuery, id))
}

// ListFopChapterNodes возвращает корень главы и все его потомки.
func (r *PgRepository) ListFopChapterNodes(ctx context.Context, q db.Querier, documentID, chapterNodeID uuid.UUID) ([]FopNode, error) {
	rows, err := q.Query(ctx, listFopChapterNodesQuery, documentID, chapterNodeID)
	if err != nil {
		return nil, fmt.Errorf("выбрать узлы главы ФОП: %w", err)
	}
	defer rows.Close()

	return collectFopNodes(rows)
}

// ListFopChapterRows возвращает строки всех таблиц главы.
func (r *PgRepository) ListFopChapterRows(ctx context.Context, q db.Querier, documentID, chapterNodeID uuid.UUID) ([]FopTableRow, error) {
	rows, err := q.Query(ctx, listFopChapterRowsQuery, documentID, chapterNodeID)
	if err != nil {
		return nil, fmt.Errorf("выбрать строки таблиц главы ФОП: %w", err)
	}
	defer rows.Close()

	return collectFopTableRows(rows)
}

// GetFopTableRow возвращает строку таблицы ФОП.
func (r *PgRepository) GetFopTableRow(ctx context.Context, q db.Querier, id uuid.UUID) (*FopTableRow, error) {
	return scanFopTableRow(q.QueryRow(ctx, getFopTableRowQuery, id))
}

// CreateFopNodes сохраняет узлы дерева главы.
func (r *PgRepository) CreateFopNodes(ctx context.Context, q db.Querier, nodes []FopNode) error {
	for _, node := range nodes {
		columnsArg, err := fopColumnsArg(node.Columns)
		if err != nil {
			return err
		}
		if _, err := q.Exec(ctx, createFopNodeQuery,
			node.ID, node.DocumentID, node.ParentID, string(node.NodeType), node.SourceID,
			node.Code, node.CodeOccurrence, node.OrderIndex, node.Heading, node.Title, node.Text,
			string(node.Kind), node.Caption, columnsArg, node.PageStart, node.PageEnd,
			node.SourceHash, node.CreatedAt,
		); err != nil {
			return wrapWriteError("сохранить узел ФОП", err)
		}
	}

	return nil
}

// CreateFopTableRows сохраняет строки таблиц главы.
func (r *PgRepository) CreateFopTableRows(ctx context.Context, q db.Querier, rows []FopTableRow) error {
	for _, row := range rows {
		extraArg := fopExtraArg(row.Extra)
		if _, err := q.Exec(ctx, createFopTableRowQuery,
			row.ID, row.TableNodeID, row.ParentRowID, row.SourceID, string(row.RowType),
			row.Code, row.Text, extraArg, row.OrderIndex, row.CreatedAt,
		); err != nil {
			return wrapWriteError("сохранить строку таблицы ФОП", err)
		}
	}

	return nil
}

// DeleteFopChapterSubtree удаляет поддерево главы вместе со строками таблиц.
// Узлы удаляются от листьев к корню, чтобы не нарушить ON DELETE RESTRICT.
func (r *PgRepository) DeleteFopChapterSubtree(ctx context.Context, q db.Querier, documentID, chapterNodeID uuid.UUID) error {
	if _, err := q.Exec(ctx, deleteFopChapterRowsQuery, chapterNodeID, documentID); err != nil {
		return wrapWriteError("удалить строки таблиц главы ФОП", err)
	}
	const maxDepth = 64
	for step := 0; step < maxDepth; step++ {
		tag, err := q.Exec(ctx, deleteFopChapterLeavesQuery, chapterNodeID, documentID)
		if err != nil {
			return wrapWriteError("удалить узлы главы ФОП", err)
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
	}

	return fmt.Errorf("удалить поддерево главы ФОП: превышена глубина обхода")
}

// UpdateFopChapterSourceHash обновляет канонический хеш дерева главы.
func (r *PgRepository) UpdateFopChapterSourceHash(ctx context.Context, q db.Querier, nodeID uuid.UUID, hash []byte, now time.Time) error {
	if _, err := q.Exec(ctx, updateFopChapterSourceHashQuery, nodeID, hash, now); err != nil {
		return wrapWriteError("обновить хеш главы ФОП", err)
	}

	return nil
}

// UpdateFopNodeFields обновляет только редактируемые поля узла, не меняя связи и тип.
func (r *PgRepository) UpdateFopNodeFields(ctx context.Context, q db.Querier, node *FopNode) error {
	columnsArg, err := fopColumnsArg(node.Columns)
	if err != nil {
		return err
	}
	if _, err := q.Exec(ctx, updateFopNodeFieldsQuery,
		node.ID, node.Code, node.CodeOccurrence, node.Heading, node.Title, node.Text,
		string(node.Kind), node.Caption, columnsArg, node.OrderIndex, node.PageStart,
		node.PageEnd, node.UpdatedAt,
	); err != nil {
		return wrapWriteError("обновить узел ФОП", err)
	}

	return nil
}

// UpdateFopTableRowFields обновляет только редактируемые поля строки таблицы.
func (r *PgRepository) UpdateFopTableRowFields(ctx context.Context, q db.Querier, row *FopTableRow) error {
	if _, err := q.Exec(ctx, updateFopTableRowFieldsQuery,
		row.ID, row.Code, row.Text, fopExtraArg(row.Extra), row.OrderIndex, row.UpdatedAt,
	); err != nil {
		return wrapWriteError("обновить строку таблицы ФОП", err)
	}

	return nil
}

func fopColumnsArg(columns []FopColumn) (any, error) {
	if columns == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(columns)
	if err != nil {
		return nil, fmt.Errorf("сериализовать колонки таблицы ФОП: %w", err)
	}

	return encoded, nil
}

func fopExtraArg(extra json.RawMessage) any {
	if len(extra) == 0 {
		return nil
	}

	return []byte(extra)
}

func scanFopDocument(row rowScanner) (*FopDocument, error) {
	var document FopDocument
	err := row.Scan(
		&document.ID,
		&document.OrderNumber,
		&document.OrderDate,
		&document.RevisionDate,
		&document.SourceFile,
		&document.SourceTitle,
		&document.TotalPages,
		&document.GeneratedAt,
		&document.CreatedAt,
		&document.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать редакцию ФОП: %w", err)
	}

	return &document, nil
}

func scanFopNode(row rowScanner) (*FopNode, error) {
	var (
		node         FopNode
		nodeType     string
		kind         string
		columnsBytes []byte
	)
	err := row.Scan(
		&node.ID,
		&node.DocumentID,
		&node.ParentID,
		&nodeType,
		&node.SourceID,
		&node.Code,
		&node.CodeOccurrence,
		&node.OrderIndex,
		&node.Heading,
		&node.Title,
		&node.Text,
		&kind,
		&node.Caption,
		&columnsBytes,
		&node.PageStart,
		&node.PageEnd,
		&node.SourceHash,
		&node.CreatedAt,
		&node.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать узел ФОП: %w", err)
	}
	node.NodeType = FopNodeType(nodeType)
	node.Kind = FopParagraphKind(kind)
	if len(columnsBytes) > 0 {
		if err := json.Unmarshal(columnsBytes, &node.Columns); err != nil {
			return nil, fmt.Errorf("разобрать колонки узла ФОП: %w", err)
		}
	}

	return &node, nil
}

func collectFopNodes(rows pgx.Rows) ([]FopNode, error) {
	var nodes []FopNode
	for rows.Next() {
		node, err := scanFopNode(rows)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, *node)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать узлы ФОП: %w", err)
	}

	return nodes, nil
}

func scanFopTableRow(scanner rowScanner) (*FopTableRow, error) {
	var (
		record     FopTableRow
		rowType    string
		extraBytes []byte
	)
	err := scanner.Scan(
		&record.ID,
		&record.TableNodeID,
		&record.ParentRowID,
		&record.SourceID,
		&rowType,
		&record.Code,
		&record.Text,
		&extraBytes,
		&record.OrderIndex,
		&record.CreatedAt,
		&record.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать строку таблицы ФОП: %w", err)
	}
	record.RowType = FopRowType(rowType)
	if len(extraBytes) > 0 {
		record.Extra = append(json.RawMessage(nil), extraBytes...)
	}

	return &record, nil
}

func collectFopTableRows(rows pgx.Rows) ([]FopTableRow, error) {
	var result []FopTableRow
	for rows.Next() {
		row, err := scanFopTableRow(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, *row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать строки таблиц ФОП: %w", err)
	}

	return result, nil
}
