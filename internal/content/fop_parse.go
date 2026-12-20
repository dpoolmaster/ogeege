package content

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	fopSchemaName    = "fop_chapter_tree"
	fopSchemaVersion = "1.0"
)

type fopChapterFileJSON struct {
	Meta    fopMetaJSON `json:"meta"`
	Chapter fopNodeJSON `json:"chapter"`
}

type fopMetaJSON struct {
	Schema         string `json:"schema"`
	SchemaVersion  string `json:"schema_version"`
	GeneratedAt    string `json:"generated_at"`
	SourceDocument struct {
		File         string `json:"file"`
		Title        string `json:"title"`
		OrderNumber  string `json:"order_number"`
		OrderDate    string `json:"order_date"`
		RevisionDate string `json:"revision_date"`
		TotalPages   int    `json:"total_pages"`
	} `json:"source_document"`
	Chapter struct {
		Code  string `json:"code"`
		Title string `json:"title"`
	} `json:"chapter"`
}

type fopNodeJSON struct {
	ID             string        `json:"id"`
	ParentID       *string       `json:"parent_id"`
	Code           string        `json:"code"`
	NodeType       string        `json:"node_type"`
	Order          *int          `json:"order"`
	Heading        string        `json:"heading"`
	Title          string        `json:"title"`
	Text           string        `json:"text"`
	Kind           string        `json:"kind"`
	Caption        string        `json:"caption"`
	CodeOccurrence *int          `json:"code_occurrence"`
	PageStart      *int          `json:"page_start"`
	PageEnd        *int          `json:"page_end"`
	Columns        fopColumns    `json:"columns"`
	Rows           []fopRowJSON  `json:"rows"`
	Children       []fopNodeJSON `json:"children"`
}

// fopColumns сохраняет порядок колонок из JSON-объекта: jsonb в PostgreSQL
// порядок ключей объекта не хранит, поэтому в базу пишется массив пар.
type fopColumns []FopColumn

func (c *fopColumns) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*c = nil
		return nil
	}

	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	token, err := decoder.Token()
	if err != nil {
		return fmt.Errorf("прочитать колонки таблицы: %w", err)
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return errors.New("колонки таблицы должны быть объектом")
	}

	var columns fopColumns
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return fmt.Errorf("прочитать название колонки: %w", err)
		}
		key, ok := keyToken.(string)
		if !ok {
			return errors.New("название колонки должно быть строкой")
		}
		var label string
		if err := decoder.Decode(&label); err != nil {
			return fmt.Errorf("подпись колонки %q должна быть строкой: %w", key, err)
		}
		columns = append(columns, FopColumn{Key: key, Label: label})
	}
	if _, err := decoder.Token(); err != nil {
		return fmt.Errorf("завершить чтение колонок таблицы: %w", err)
	}
	if decoder.More() {
		return errors.New("лишние данные после колонок таблицы")
	}

	*c = columns
	return nil
}

type fopRowJSON struct {
	ID      string
	Code    string
	RowType string
	Order   *int
	Text    string
	Items   []fopRowJSON
	Extra   json.RawMessage
}

type fopRowKnownJSON struct {
	ID      string       `json:"id"`
	Code    string       `json:"code"`
	RowType string       `json:"row_type"`
	Order   *int         `json:"order"`
	Text    string       `json:"text"`
	Items   []fopRowJSON `json:"items"`
}

var fopRowKnownFields = map[string]struct{}{
	"id": {}, "code": {}, "row_type": {}, "order": {}, "text": {}, "items": {},
}

func (r *fopRowJSON) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	var known fopRowKnownJSON
	for name, raw := range fields {
		if _, ok := fopRowKnownFields[name]; !ok {
			continue
		}
		switch name {
		case "id":
			if err := json.Unmarshal(raw, &known.ID); err != nil {
				return fmt.Errorf("поле id: %w", err)
			}
		case "code":
			if err := json.Unmarshal(raw, &known.Code); err != nil {
				return fmt.Errorf("поле code: %w", err)
			}
		case "row_type":
			if err := json.Unmarshal(raw, &known.RowType); err != nil {
				return fmt.Errorf("поле row_type: %w", err)
			}
		case "order":
			if err := json.Unmarshal(raw, &known.Order); err != nil {
				return fmt.Errorf("поле order: %w", err)
			}
		case "text":
			if err := json.Unmarshal(raw, &known.Text); err != nil {
				return fmt.Errorf("поле text: %w", err)
			}
		case "items":
			if err := json.Unmarshal(raw, &known.Items); err != nil {
				return fmt.Errorf("поле items: %w", err)
			}
		}
	}

	extra := make(map[string]json.RawMessage)
	for name, raw := range fields {
		if _, ok := fopRowKnownFields[name]; ok {
			continue
		}
		extra[name] = raw
	}
	var extraRaw json.RawMessage
	if len(extra) > 0 {
		encoded, err := json.Marshal(extra)
		if err != nil {
			return fmt.Errorf("сериализовать дополнительные колонки строки: %w", err)
		}
		extraRaw = encoded
	}

	*r = fopRowJSON{
		ID: known.ID, Code: known.Code, RowType: known.RowType, Order: known.Order,
		Text: known.Text, Items: known.Items, Extra: extraRaw,
	}
	return nil
}

// ParseFopChapterFile разбирает и проверяет JSON-файл главы ФОП.
func ParseFopChapterFile(data []byte) (*FopParsedChapter, error) {
	var file fopChapterFileJSON
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, invalid("file", "некорректный JSON: "+err.Error())
	}
	if file.Meta.Schema != fopSchemaName {
		return nil, invalid("meta.schema", "ожидается схема "+fopSchemaName)
	}
	if file.Meta.SchemaVersion != fopSchemaVersion {
		return nil, invalid("meta.schema_version", "ожидается версия "+fopSchemaVersion)
	}

	orderNumber := strings.TrimSpace(file.Meta.SourceDocument.OrderNumber)
	if orderNumber == "" {
		return nil, invalid("meta.source_document.order_number", "обязательное поле")
	}
	orderDate, err := parseFopDate("meta.source_document.order_date", file.Meta.SourceDocument.OrderDate)
	if err != nil {
		return nil, err
	}
	revisionDate, err := parseFopDate("meta.source_document.revision_date", file.Meta.SourceDocument.RevisionDate)
	if err != nil {
		return nil, err
	}
	if file.Meta.SourceDocument.TotalPages <= 0 {
		return nil, invalid("meta.source_document.total_pages", "должно быть положительным")
	}
	var generatedAt *time.Time
	if strings.TrimSpace(file.Meta.GeneratedAt) != "" {
		parsed, err := parseFopDate("meta.generated_at", file.Meta.GeneratedAt)
		if err != nil {
			return nil, err
		}
		generatedAt = &parsed
	}

	if FopNodeType(file.Chapter.NodeType) != FopNodeChapter {
		return nil, invalid("chapter.node_type", "корнем дерева должен быть узел chapter")
	}
	rootCode := strings.TrimSpace(file.Chapter.Code)
	if rootCode == "" {
		return nil, invalid("chapter.code", "обязательное поле")
	}
	if metaCode := strings.TrimSpace(file.Meta.Chapter.Code); metaCode != "" && metaCode != rootCode {
		return nil, invalid("meta.chapter.code", "код главы не совпадает с корневым узлом")
	}

	meta := FopDocumentMeta{
		OrderNumber:  orderNumber,
		OrderDate:    orderDate,
		RevisionDate: revisionDate,
		SourceFile:   strings.TrimSpace(file.Meta.SourceDocument.File),
		SourceTitle:  strings.TrimSpace(file.Meta.SourceDocument.Title),
		TotalPages:   file.Meta.SourceDocument.TotalPages,
		GeneratedAt:  generatedAt,
		ChapterCode:  rootCode,
		ChapterTitle: strings.TrimSpace(file.Meta.Chapter.Title),
	}
	if meta.ChapterTitle == "" {
		meta.ChapterTitle = strings.TrimSpace(file.Chapter.Title)
	}

	parser := &fopParser{
		meta:    meta,
		seenIDs: make(map[string]string),
		result:  &FopParsedChapter{Meta: meta},
	}
	if err := parser.walkNode(file.Chapter, "", "", 0, "chapter"); err != nil {
		return nil, err
	}
	if err := parser.validateCodeOccurrences(); err != nil {
		return nil, err
	}
	if len(meta.ChapterTitle) == 0 {
		meta.ChapterTitle = strings.TrimSpace(parser.result.Nodes[0].Title)
		if meta.ChapterTitle == "" {
			meta.ChapterTitle = parser.result.Nodes[0].Heading
		}
	}
	parser.result.Meta = meta
	parser.result.Hash = hashFopParsed(parser.result)

	return parser.result, nil
}

func parseFopDate(field, value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, invalid(field, "обязательное поле")
	}
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return time.Time{}, invalid(field, "ожидается дата в формате ГГГГ-ММ-ДД")
	}

	return parsed.UTC(), nil
}

type fopParser struct {
	meta    FopDocumentMeta
	seenIDs map[string]string
	result  *FopParsedChapter
}

func (p *fopParser) walkNode(node fopNodeJSON, parentID string, parentType FopNodeType, depth int, path string) error {
	sourceID := strings.TrimSpace(node.ID)
	if sourceID == "" {
		return invalid(path+".id", "обязательное поле")
	}
	if previous, ok := p.seenIDs[sourceID]; ok {
		return invalid(path+".id", fmt.Sprintf("идентификатор %q уже встречается в %s", sourceID, previous))
	}
	p.seenIDs[sourceID] = path

	nodeType := FopNodeType(node.NodeType)
	if !nodeType.Valid() {
		return invalid(path+".node_type", "неизвестный тип узла")
	}
	if depth == 0 {
		if node.ParentID != nil && strings.TrimSpace(*node.ParentID) != "" {
			return invalid(path+".parent_id", "у корневого узла не должно быть родителя")
		}
	} else {
		if node.ParentID == nil || strings.TrimSpace(*node.ParentID) != parentID {
			return invalid(path+".parent_id", "родитель не соответствует вложенности узла")
		}
	}

	if node.Order == nil {
		return invalid(path+".order", "обязательное поле")
	}
	if *node.Order <= 0 {
		return invalid(path+".order", "порядок должен быть положительным")
	}
	if err := p.validatePages(path, node.PageStart, node.PageEnd); err != nil {
		return err
	}

	parsed := FopParsedNode{
		SourceID:       sourceID,
		ParentSourceID: parentID,
		NodeType:       nodeType,
		Code:           strings.TrimSpace(node.Code),
		CodeOccurrence: node.CodeOccurrence,
		OrderIndex:     *node.Order,
		Heading:        strings.TrimSpace(node.Heading),
		Title:          strings.TrimSpace(node.Title),
		Text:           strings.TrimSpace(node.Text),
		Kind:           FopParagraphKind(node.Kind),
		Caption:        strings.TrimSpace(node.Caption),
		Columns:        append([]FopColumn(nil), node.Columns...),
		PageStart:      *node.PageStart,
		PageEnd:        *node.PageEnd,
	}
	if node.CodeOccurrence != nil && *node.CodeOccurrence < 1 {
		return invalid(path+".code_occurrence", "признак повторения должен быть положительным")
	}

	switch nodeType {
	case FopNodeChapter:
		if depth != 0 {
			return invalid(path+".node_type", "глава может быть только корневым узлом")
		}
		if parsed.Code == "" {
			return invalid(path+".code", "обязательное поле")
		}
		if len(node.Rows) > 0 {
			return invalid(path+".rows", "строки допустимы только для таблицы")
		}
	case FopNodeSection:
		if depth == 0 {
			return invalid(path+".node_type", "раздел не может быть корнем дерева")
		}
		if parentType != FopNodeChapter && parentType != FopNodeSection {
			return invalid(path+".parent_id", "родителем раздела может быть глава или раздел")
		}
		if parsed.Code == "" {
			return invalid(path+".code", "обязательное поле")
		}
		if len(node.Rows) > 0 {
			return invalid(path+".rows", "строки допустимы только для таблицы")
		}
	case FopNodeParagraph:
		if depth == 0 {
			return invalid(path+".node_type", "абзац не может быть корнем дерева")
		}
		if parentType != FopNodeChapter && parentType != FopNodeSection {
			return invalid(path+".parent_id", "родителем абзаца может быть глава или раздел")
		}
		if !parsed.Kind.Valid() {
			return invalid(path+".kind", "вид абзаца должен быть body или amendment_note")
		}
		if parsed.Text == "" {
			return invalid(path+".text", "обязательное поле")
		}
		if len(node.Children) > 0 {
			return invalid(path+".children", "у абзаца не может быть дочерних узлов")
		}
		if len(node.Columns) > 0 {
			return invalid(path+".columns", "колонки допустимы только для таблицы")
		}
		if len(node.Rows) > 0 {
			return invalid(path+".rows", "строки допустимы только для таблицы")
		}
		if parsed.Caption != "" {
			return invalid(path+".caption", "подпись допустима только для таблицы")
		}
		if parsed.Code != "" {
			return invalid(path+".code", "код допустим только для главы и раздела")
		}
	case FopNodeTable:
		if depth == 0 {
			return invalid(path+".node_type", "таблица не может быть корнем дерева")
		}
		if parentType != FopNodeChapter && parentType != FopNodeSection {
			return invalid(path+".parent_id", "родителем таблицы может быть глава или раздел")
		}
		if len(node.Children) > 0 {
			return invalid(path+".children", "у таблицы не может быть дочерних узлов")
		}
		if parsed.Code != "" || parsed.CodeOccurrence != nil {
			return invalid(path+".code", "код допустим только для главы и раздела")
		}
		if parsed.Kind != "" {
			return invalid(path+".kind", "вид допустим только для абзаца")
		}
		if parsed.Text != "" {
			return invalid(path+".text", "текст допустим только для абзаца")
		}
		if err := validateFopColumns(path+".columns", node.Columns); err != nil {
			return err
		}
		if err := p.flattenRows(node.Rows, sourceID, "", path+".rows"); err != nil {
			return err
		}
	}
	if nodeType != FopNodeParagraph && parsed.Kind != "" {
		return invalid(path+".kind", "вид допустим только для абзаца")
	}
	if nodeType != FopNodeTable && parsed.Caption != "" {
		return invalid(path+".caption", "подпись допустима только для таблицы")
	}
	if nodeType != FopNodeTable && len(node.Columns) > 0 {
		return invalid(path+".columns", "колонки допустимы только для таблицы")
	}
	if nodeType != FopNodeParagraph && parsed.Text != "" {
		return invalid(path+".text", "текст допустим только для абзаца")
	}

	p.result.Nodes = append(p.result.Nodes, parsed)

	childOrders := make(map[int]string, len(node.Children))
	for index, child := range node.Children {
		childPath := fmt.Sprintf("%s.children[%d]", path, index)
		if child.Order != nil {
			if previous, ok := childOrders[*child.Order]; ok {
				return invalid(childPath+".order", fmt.Sprintf("порядок %d уже занят узлом %s", *child.Order, previous))
			}
			childOrders[*child.Order] = child.ID
		}
		if err := p.walkNode(child, sourceID, nodeType, depth+1, childPath); err != nil {
			return err
		}
	}

	return nil
}

func (p *fopParser) validatePages(path string, pageStart, pageEnd *int) error {
	if pageStart == nil {
		return invalid(path+".page_start", "обязательное поле")
	}
	if pageEnd == nil {
		return invalid(path+".page_end", "обязательное поле")
	}
	if *pageStart < 1 {
		return invalid(path+".page_start", "страница должна быть положительной")
	}
	if *pageEnd < *pageStart {
		return invalid(path+".page_end", "конец диапазона раньше начала")
	}
	if *pageEnd > p.meta.TotalPages {
		return invalid(path+".page_end", fmt.Sprintf("страница выходит за пределы документа (%d)", p.meta.TotalPages))
	}

	return nil
}

func validateFopColumns(path string, columns []FopColumn) error {
	if len(columns) == 0 {
		return invalid(path, "таблица должна содержать колонки")
	}
	seen := make(map[string]struct{}, len(columns))
	for index, column := range columns {
		key := strings.TrimSpace(column.Key)
		if key == "" {
			return invalid(fmt.Sprintf("%s[%d].key", path, index), "обязательное поле")
		}
		if strings.TrimSpace(column.Label) == "" {
			return invalid(fmt.Sprintf("%s[%d].label", path, index), "обязательное поле")
		}
		if _, ok := seen[key]; ok {
			return invalid(fmt.Sprintf("%s[%d].key", path, index), "ключ колонки повторяется")
		}
		seen[key] = struct{}{}
	}

	return nil
}

func (p *fopParser) flattenRows(rows []fopRowJSON, tableSourceID, parentRowSourceID, path string) error {
	orders := make(map[int]string, len(rows))
	for index, row := range rows {
		rowPath := fmt.Sprintf("%s[%d]", path, index)
		sourceID := strings.TrimSpace(row.ID)
		if sourceID == "" {
			return invalid(rowPath+".id", "обязательное поле")
		}
		if previous, ok := p.seenIDs[sourceID]; ok {
			return invalid(rowPath+".id", fmt.Sprintf("идентификатор %q уже встречается в %s", sourceID, previous))
		}
		p.seenIDs[sourceID] = rowPath

		rowType := FopRowType(row.RowType)
		if !rowType.Valid() {
			return invalid(rowPath+".row_type", "тип строки должен быть group или item")
		}
		if row.Order == nil {
			return invalid(rowPath+".order", "обязательное поле")
		}
		if *row.Order <= 0 {
			return invalid(rowPath+".order", "порядок должен быть положительным")
		}
		if previous, ok := orders[*row.Order]; ok {
			return invalid(rowPath+".order", fmt.Sprintf("порядок %d уже занят строкой %s", *row.Order, previous))
		}
		orders[*row.Order] = row.ID

		code := strings.TrimSpace(row.Code)
		if code == "" {
			return invalid(rowPath+".code", "обязательное поле")
		}
		text := strings.TrimSpace(row.Text)
		if text == "" {
			return invalid(rowPath+".text", "обязательное поле")
		}
		if rowType == FopRowItem && len(row.Items) > 0 {
			return invalid(rowPath+".items", "вложенные строки допустимы только у группы")
		}
		if rowType == FopRowGroup {
			for itemIndex, item := range row.Items {
				if FopRowType(item.RowType) != FopRowItem {
					return invalid(fmt.Sprintf("%s[%d].row_type", rowPath+".items", itemIndex), "вложенная строка группы должна иметь тип item")
				}
			}
		}

		p.result.Rows = append(p.result.Rows, FopParsedRow{
			SourceID:          sourceID,
			TableSourceID:     tableSourceID,
			ParentRowSourceID: parentRowSourceID,
			RowType:           rowType,
			Code:              code,
			Text:              text,
			Extra:             append(json.RawMessage(nil), row.Extra...),
			OrderIndex:        *row.Order,
		})

		if len(row.Items) > 0 {
			if err := p.flattenRows(row.Items, tableSourceID, sourceID, rowPath+".items"); err != nil {
				return err
			}
		}
	}

	return nil
}

func (p *fopParser) validateCodeOccurrences() error {
	byCode := make(map[string][]FopParsedNode)
	order := make([]string, 0)
	for _, node := range p.result.Nodes {
		if node.Code == "" {
			continue
		}
		if _, ok := byCode[node.Code]; !ok {
			order = append(order, node.Code)
		}
		byCode[node.Code] = append(byCode[node.Code], node)
	}
	for _, code := range order {
		nodes := byCode[code]
		if len(nodes) == 1 {
			if nodes[0].CodeOccurrence != nil && *nodes[0].CodeOccurrence < 1 {
				return invalid("chapter.code_occurrence", "признак повторения должен быть положительным")
			}
			continue
		}
		seen := make(map[int]string, len(nodes))
		for _, node := range nodes {
			if node.CodeOccurrence == nil {
				return invalid("chapter.code_occurrence", fmt.Sprintf("код %q повторяется: укажите code_occurrence", code))
			}
			occurrence := *node.CodeOccurrence
			if previous, ok := seen[occurrence]; ok {
				return invalid("chapter.code_occurrence", fmt.Sprintf("код %q и повторение %d уже указаны у %s", code, occurrence, previous))
			}
			seen[occurrence] = node.SourceID
		}
	}

	return nil
}

type canonicalFopNode struct {
	Parent         string           `json:"parent"`
	NodeType       FopNodeType      `json:"node_type"`
	SourceID       string           `json:"source_id"`
	Code           string           `json:"code"`
	CodeOccurrence *int             `json:"code_occurrence"`
	OrderIndex     int              `json:"order_index"`
	Heading        string           `json:"heading"`
	Title          string           `json:"title"`
	Text           string           `json:"text"`
	Kind           FopParagraphKind `json:"kind"`
	Caption        string           `json:"caption"`
	Columns        []FopColumn      `json:"columns"`
	PageStart      int              `json:"page_start"`
	PageEnd        int              `json:"page_end"`
}

type canonicalFopRow struct {
	Table      string          `json:"table"`
	Parent     string          `json:"parent"`
	SourceID   string          `json:"source_id"`
	RowType    FopRowType      `json:"row_type"`
	Code       string          `json:"code"`
	Text       string          `json:"text"`
	Extra      json.RawMessage `json:"extra"`
	OrderIndex int             `json:"order_index"`
}

// hashFopParsed считает канонический хеш дерева главы: он не зависит от
// форматирования JSON и служит для обнаружения идентичной повторной загрузки.
func hashFopParsed(parsed *FopParsedChapter) []byte {
	nodes := make([]canonicalFopNode, 0, len(parsed.Nodes))
	for _, node := range parsed.Nodes {
		nodes = append(nodes, canonicalFopNode{
			Parent: node.ParentSourceID, NodeType: node.NodeType, SourceID: node.SourceID,
			Code: node.Code, CodeOccurrence: node.CodeOccurrence, OrderIndex: node.OrderIndex,
			Heading: node.Heading, Title: node.Title, Text: node.Text, Kind: node.Kind,
			Caption: node.Caption, Columns: node.Columns, PageStart: node.PageStart, PageEnd: node.PageEnd,
		})
	}
	rows := make([]canonicalFopRow, 0, len(parsed.Rows))
	for _, row := range parsed.Rows {
		rows = append(rows, canonicalFopRow{
			Table: row.TableSourceID, Parent: row.ParentRowSourceID, SourceID: row.SourceID,
			RowType: row.RowType, Code: row.Code, Text: row.Text, Extra: row.Extra, OrderIndex: row.OrderIndex,
		})
	}
	encoded, _ := json.Marshal(struct {
		Nodes []canonicalFopNode `json:"nodes"`
		Rows  []canonicalFopRow  `json:"rows"`
	}{Nodes: nodes, Rows: rows})
	sum := sha256.Sum256(encoded)

	return sum[:]
}
