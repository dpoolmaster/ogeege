package content

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
)

var fopNodeEditableFields = map[FopNodeType]map[string]struct{}{
	FopNodeChapter: {
		"code": {}, "code_occurrence": {}, "heading": {}, "title": {},
		"order_index": {}, "page_start": {}, "page_end": {},
	},
	FopNodeSection: {
		"code": {}, "code_occurrence": {}, "heading": {}, "title": {},
		"order_index": {}, "page_start": {}, "page_end": {},
	},
	FopNodeParagraph: {
		"kind": {}, "text": {}, "order_index": {}, "page_start": {}, "page_end": {},
	},
	FopNodeTable: {
		"caption": {}, "title": {}, "columns": {}, "order_index": {}, "page_start": {}, "page_end": {},
	},
}

var fopNodeAllEditableFields = map[string]struct{}{
	"code": {}, "code_occurrence": {}, "heading": {}, "title": {}, "text": {},
	"kind": {}, "caption": {}, "columns": {}, "order_index": {}, "page_start": {}, "page_end": {},
}

var fopRowEditableFields = map[string]struct{}{
	"code": {}, "text": {}, "extra": {}, "order_index": {},
}

// ListFopDocuments возвращает редакции документов ФОП.
func (s *Service) ListFopDocuments(ctx context.Context) ([]FopDocument, error) {
	return s.repo.ListFopDocuments(ctx, s.db)
}

// ListFopChapters возвращает главы документа ФОП.
func (s *Service) ListFopChapters(ctx context.Context, documentID uuid.UUID) ([]FopChapter, error) {
	if _, err := s.repo.GetFopDocument(ctx, s.db, documentID); err != nil {
		return nil, err
	}
	nodes, err := s.repo.ListFopChapters(ctx, s.db, documentID)
	if err != nil {
		return nil, err
	}
	chapters := make([]FopChapter, 0, len(nodes))
	for _, node := range nodes {
		chapters = append(chapters, fopChapterFromNode(node))
	}

	return chapters, nil
}

// GetFopChapterTree возвращает главу документа с деревом узлов и строками таблиц.
func (s *Service) GetFopChapterTree(ctx context.Context, documentID uuid.UUID, chapterCode string) (*FopChapterTree, error) {
	document, err := s.repo.GetFopDocument(ctx, s.db, documentID)
	if err != nil {
		return nil, err
	}
	chapterNode, err := s.repo.GetFopChapterByCode(ctx, s.db, documentID, strings.TrimSpace(chapterCode))
	if err != nil {
		return nil, err
	}
	nodes, err := s.repo.ListFopChapterNodes(ctx, s.db, documentID, chapterNode.ID)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListFopChapterRows(ctx, s.db, documentID, chapterNode.ID)
	if err != nil {
		return nil, err
	}
	chapter := fopChapterFromNode(*chapterNode)

	return &FopChapterTree{
		Document: document, Chapter: &chapter, Nodes: nodes, Rows: rows,
	}, nil
}

// GetFopNode возвращает узел ФОП по идентификатору.
func (s *Service) GetFopNode(ctx context.Context, id uuid.UUID) (*FopNode, error) {
	return s.repo.GetFopNode(ctx, s.db, id)
}

// GetFopTableRow возвращает строку таблицы ФОП по идентификатору.
func (s *Service) GetFopTableRow(ctx context.Context, id uuid.UUID) (*FopTableRow, error) {
	return s.repo.GetFopTableRow(ctx, s.db, id)
}

// PreviewFopImport разбирает файл главы и строит предпросмотр без записи в базу.
func (s *Service) PreviewFopImport(ctx context.Context, filename string, data []byte) (*FopImportPreview, error) {
	parsed, err := ParseFopChapterFile(data)
	if err != nil {
		return nil, err
	}
	if parsed.Meta.SourceFile == "" {
		parsed.Meta.SourceFile = strings.TrimSpace(filename)
	}

	preview := &FopImportPreview{
		SourceHash: parsed.Hash,
		Meta:       parsed.Meta,
		NodeCount:  len(parsed.Nodes),
		RowCount:   len(parsed.Rows),
	}
	document, err := s.repo.GetFopDocumentByRevision(ctx, s.db,
		parsed.Meta.OrderNumber, parsed.Meta.OrderDate, parsed.Meta.RevisionDate)
	if errors.Is(err, ErrNotFound) {
		return preview, nil
	}
	if err != nil {
		return nil, err
	}
	preview.DocumentID = &document.ID
	preview.DocumentExists = true

	chapterNode, err := s.repo.GetFopChapterByCode(ctx, s.db, document.ID, parsed.Meta.ChapterCode)
	if errors.Is(err, ErrNotFound) {
		return preview, nil
	}
	if err != nil {
		return nil, err
	}
	preview.ChapterExists = true
	if bytes.Equal(chapterNode.SourceHash, parsed.Hash) {
		preview.Unchanged = true
		return preview, nil
	}
	nodes, err := s.repo.ListFopChapterNodes(ctx, s.db, document.ID, chapterNode.ID)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListFopChapterRows(ctx, s.db, document.ID, chapterNode.ID)
	if err != nil {
		return nil, err
	}
	preview.RequiresConfirmation = true
	preview.Diff = DiffFopChapter(nodes, rows, parsed)

	return preview, nil
}

// ApplyFopImport применяет файл главы в одной транзакции после сверки хеша.
func (s *Service) ApplyFopImport(ctx context.Context, filename string, data, expectedHash []byte, confirmOverwrite bool) (*FopImportResult, error) {
	parsed, err := ParseFopChapterFile(data)
	if err != nil {
		return nil, err
	}
	if parsed.Meta.SourceFile == "" {
		parsed.Meta.SourceFile = strings.TrimSpace(filename)
	}
	if len(expectedHash) == 0 || !bytes.Equal(parsed.Hash, expectedHash) {
		return nil, fmt.Errorf("файл главы изменился: повторите предпросмотр: %w", ErrConflict)
	}

	now := s.clock.Now()
	var result *FopImportResult
	err = s.tx.WithTx(ctx, func(q db.Querier) error {
		document, createdDocument, err := s.loadOrCreateFopDocument(ctx, q, parsed.Meta, now)
		if err != nil {
			return err
		}

		chapterNode, err := s.repo.GetFopChapterByCode(ctx, q, document.ID, parsed.Meta.ChapterCode)
		switch {
		case errors.Is(err, ErrNotFound):
			nodes, rows, rootID, err := buildFopChapterSubtree(document.ID, parsed, now)
			if err != nil {
				return err
			}
			if err := s.repo.CreateFopNodes(ctx, q, nodes); err != nil {
				return err
			}
			if err := s.repo.CreateFopTableRows(ctx, q, rows); err != nil {
				return err
			}
			if err := s.repo.UpdateFopChapterSourceHash(ctx, q, rootID, parsed.Hash, now); err != nil {
				return err
			}
			document.UpdatedAt = now
			if err := s.repo.UpdateFopDocument(ctx, q, document); err != nil {
				return err
			}
			result = &FopImportResult{
				DocumentID: document.ID, ChapterNodeID: rootID, ChapterCode: parsed.Meta.ChapterCode,
				SourceHash: parsed.Hash, CreatedDocument: createdDocument, CreatedChapter: true,
				Nodes: len(nodes), Rows: len(rows),
			}
			return nil
		case err != nil:
			return err
		default:
			if bytes.Equal(chapterNode.SourceHash, parsed.Hash) {
				result = &FopImportResult{
					DocumentID: document.ID, ChapterNodeID: chapterNode.ID, ChapterCode: chapterNode.Code,
					SourceHash: parsed.Hash, Unchanged: true,
				}
				return nil
			}
			if !confirmOverwrite {
				return invalid("confirm_overwrite", "Файл главы отличается от сохранённого: подтвердите перезапись")
			}
			if err := s.ensureFopChapterLinksPreserved(ctx, q, document.ID, chapterNode.ID, parsed); err != nil {
				return err
			}
			if err := s.repo.DeleteFopChapterSubtree(ctx, q, document.ID, chapterNode.ID); err != nil {
				return err
			}
			nodes, rows, rootID, err := buildFopChapterSubtree(document.ID, parsed, now)
			if err != nil {
				return err
			}
			if err := s.repo.CreateFopNodes(ctx, q, nodes); err != nil {
				return err
			}
			if err := s.repo.CreateFopTableRows(ctx, q, rows); err != nil {
				return err
			}
			if err := s.repo.UpdateFopChapterSourceHash(ctx, q, rootID, parsed.Hash, now); err != nil {
				return err
			}
			document.UpdatedAt = now
			if err := s.repo.UpdateFopDocument(ctx, q, document); err != nil {
				return err
			}
			result = &FopImportResult{
				DocumentID: document.ID, ChapterNodeID: rootID, ChapterCode: parsed.Meta.ChapterCode,
				SourceHash: parsed.Hash, Replaced: true, Nodes: len(nodes), Rows: len(rows),
			}
			return nil
		}
	})
	if err != nil {
		return nil, err
	}

	return result, nil
}

func (s *Service) loadOrCreateFopDocument(ctx context.Context, q db.Querier, meta FopDocumentMeta, now time.Time) (*FopDocument, bool, error) {
	document, err := s.repo.GetFopDocumentByRevision(ctx, q, meta.OrderNumber, meta.OrderDate, meta.RevisionDate)
	if err == nil {
		return document, false, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, false, err
	}
	id, err := ids.New()
	if err != nil {
		return nil, false, err
	}
	document = &FopDocument{
		ID: id, OrderNumber: meta.OrderNumber, OrderDate: meta.OrderDate, RevisionDate: meta.RevisionDate,
		SourceFile: meta.SourceFile, SourceTitle: meta.SourceTitle, TotalPages: meta.TotalPages,
		GeneratedAt: meta.GeneratedAt, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.repo.CreateFopDocument(ctx, q, document); err != nil {
		return nil, false, err
	}

	return document, true, nil
}

func buildFopChapterSubtree(documentID uuid.UUID, parsed *FopParsedChapter, now time.Time) ([]FopNode, []FopTableRow, uuid.UUID, error) {
	nodeIDs := make(map[string]uuid.UUID, len(parsed.Nodes))
	rootID := uuid.Nil
	for _, parsedNode := range parsed.Nodes {
		id, err := ids.New()
		if err != nil {
			return nil, nil, uuid.Nil, err
		}
		nodeIDs[parsedNode.SourceID] = id
		if parsedNode.ParentSourceID == "" && parsedNode.NodeType == FopNodeChapter {
			rootID = id
		}
	}
	if rootID == uuid.Nil {
		return nil, nil, uuid.Nil, errors.New("в дереве главы отсутствует корневой узел chapter")
	}

	nodes := make([]FopNode, 0, len(parsed.Nodes))
	for _, parsedNode := range parsed.Nodes {
		node := FopNode{
			ID: nodeIDs[parsedNode.SourceID], DocumentID: documentID, NodeType: parsedNode.NodeType,
			SourceID: parsedNode.SourceID, Code: parsedNode.Code, CodeOccurrence: parsedNode.CodeOccurrence,
			OrderIndex: parsedNode.OrderIndex, Heading: parsedNode.Heading, Title: parsedNode.Title,
			Text: parsedNode.Text, Kind: parsedNode.Kind, Caption: parsedNode.Caption,
			Columns: append([]FopColumn(nil), parsedNode.Columns...), PageStart: parsedNode.PageStart,
			PageEnd: parsedNode.PageEnd, CreatedAt: now, UpdatedAt: now,
		}
		if parsedNode.ParentSourceID != "" {
			parentID, ok := nodeIDs[parsedNode.ParentSourceID]
			if !ok {
				return nil, nil, uuid.Nil, fmt.Errorf("не найден родительский узел %q", parsedNode.ParentSourceID)
			}
			node.ParentID = &parentID
		}
		nodes = append(nodes, node)
	}

	rowIDs := make(map[string]uuid.UUID, len(parsed.Rows))
	for _, parsedRow := range parsed.Rows {
		id, err := ids.New()
		if err != nil {
			return nil, nil, uuid.Nil, err
		}
		rowIDs[parsedRow.SourceID] = id
	}
	rows := make([]FopTableRow, 0, len(parsed.Rows))
	for _, parsedRow := range parsed.Rows {
		tableID, ok := nodeIDs[parsedRow.TableSourceID]
		if !ok {
			return nil, nil, uuid.Nil, fmt.Errorf("не найдена таблица %q для строки %q", parsedRow.TableSourceID, parsedRow.SourceID)
		}
		row := FopTableRow{
			ID: rowIDs[parsedRow.SourceID], TableNodeID: tableID, SourceID: parsedRow.SourceID,
			RowType: parsedRow.RowType, Code: parsedRow.Code, Text: parsedRow.Text,
			Extra: append(json.RawMessage(nil), parsedRow.Extra...), OrderIndex: parsedRow.OrderIndex,
			CreatedAt: now, UpdatedAt: now,
		}
		if parsedRow.ParentRowSourceID != "" {
			parentID, ok := rowIDs[parsedRow.ParentRowSourceID]
			if !ok {
				return nil, nil, uuid.Nil, fmt.Errorf("не найдена родительская строка %q", parsedRow.ParentRowSourceID)
			}
			row.ParentRowID = &parentID
		}
		rows = append(rows, row)
	}

	return nodes, rows, rootID, nil
}

// UpdateFopNode изменяет только допустимые поля существующего узла ФОП.
func (s *Service) UpdateFopNode(ctx context.Context, id uuid.UUID, patch FopNodePatch) (*FopNode, error) {
	node, err := s.repo.GetFopNode(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	if len(patch.Fields) == 0 {
		return nil, invalid("fields", "укажите хотя бы одно поле для изменения")
	}
	document, err := s.repo.GetFopDocument(ctx, s.db, node.DocumentID)
	if err != nil {
		return nil, err
	}

	allowed := fopNodeEditableFields[node.NodeType]
	fields := sortedFieldNames(patch.Fields)
	for _, field := range fields {
		if _, ok := allowed[field]; ok {
			continue
		}
		if _, known := fopNodeAllEditableFields[field]; known {
			return nil, invalid(field, fmt.Sprintf("поле недоступно для узла типа %q", node.NodeType))
		}
		return nil, invalid(field, "поле нельзя изменять или оно неизвестно")
	}

	updated := *node
	updated.Columns = append([]FopColumn(nil), node.Columns...)
	for _, field := range fields {
		if err := applyFopNodeField(&updated, field, patch.Fields[field]); err != nil {
			return nil, err
		}
	}

	if updated.PageStart < 1 {
		return nil, invalid("page_start", "страница должна быть положительной")
	}
	if updated.PageEnd < updated.PageStart {
		return nil, invalid("page_end", "конец диапазона раньше начала")
	}
	if document.TotalPages > 0 && updated.PageEnd > document.TotalPages {
		return nil, invalid("page_end", fmt.Sprintf("страница выходит за пределы документа (%d)", document.TotalPages))
	}
	if updated.Kind != "" && !updated.Kind.Valid() {
		return nil, invalid("kind", "вид абзаца должен быть body или amendment_note")
	}

	if updated.Code != node.Code {
		refs, err := s.repo.ListKimContentLinkRefs(ctx, s.db, node.DocumentID, node.Code)
		if err != nil {
			return nil, err
		}
		if len(refs) > 0 {
			return nil, &FopLinkConflictError{
				Field:   "code",
				Message: "Изменение кода узла запрещено: " + formatFopLinkRefs(refs),
				Refs:    refs,
			}
		}
	}

	updated.UpdatedAt = s.clock.Now()
	if err := s.repo.UpdateFopNodeFields(ctx, s.db, &updated); err != nil {
		return nil, err
	}

	return &updated, nil
}

func applyFopNodeField(node *FopNode, field string, raw json.RawMessage) error {
	switch field {
	case "code":
		var value string
		if err := decodeFopField(field, raw, &value); err != nil {
			return err
		}
		value = strings.TrimSpace(value)
		if value == "" {
			return invalid(field, "обязательное поле")
		}
		node.Code = value
	case "code_occurrence":
		if isJSONNull(raw) {
			node.CodeOccurrence = nil
			return nil
		}
		var value int
		if err := decodeFopField(field, raw, &value); err != nil {
			return err
		}
		if value < 1 {
			return invalid(field, "признак повторения должен быть положительным")
		}
		node.CodeOccurrence = &value
	case "heading":
		var value string
		if err := decodeFopField(field, raw, &value); err != nil {
			return err
		}
		node.Heading = strings.TrimSpace(value)
	case "title":
		var value string
		if err := decodeFopField(field, raw, &value); err != nil {
			return err
		}
		node.Title = strings.TrimSpace(value)
	case "text":
		var value string
		if err := decodeFopField(field, raw, &value); err != nil {
			return err
		}
		value = strings.TrimSpace(value)
		if node.NodeType == FopNodeParagraph && value == "" {
			return invalid(field, "обязательное поле")
		}
		node.Text = value
	case "kind":
		var value string
		if err := decodeFopField(field, raw, &value); err != nil {
			return err
		}
		kind := FopParagraphKind(strings.TrimSpace(value))
		if !kind.Valid() {
			return invalid(field, "вид абзаца должен быть body или amendment_note")
		}
		node.Kind = kind
	case "caption":
		var value string
		if err := decodeFopField(field, raw, &value); err != nil {
			return err
		}
		node.Caption = strings.TrimSpace(value)
	case "columns":
		if isJSONNull(raw) {
			return invalid(field, "колонки таблицы обязательны")
		}
		var value []FopColumn
		if err := decodeFopField(field, raw, &value); err != nil {
			return err
		}
		if err := validateFopColumns(field, value); err != nil {
			return err
		}
		node.Columns = value
	case "order_index":
		var value int
		if err := decodeFopField(field, raw, &value); err != nil {
			return err
		}
		if value < 0 {
			return invalid(field, "порядок не может быть отрицательным")
		}
		node.OrderIndex = value
	case "page_start":
		var value int
		if err := decodeFopField(field, raw, &value); err != nil {
			return err
		}
		if value < 1 {
			return invalid(field, "страница должна быть положительной")
		}
		node.PageStart = value
	case "page_end":
		var value int
		if err := decodeFopField(field, raw, &value); err != nil {
			return err
		}
		if value < 1 {
			return invalid(field, "страница должна быть положительной")
		}
		node.PageEnd = value
	default:
		return invalid(field, "поле нельзя изменять или оно неизвестно")
	}

	return nil
}

// UpdateFopTableRow изменяет только допустимые поля существующей строки таблицы ФОП.
func (s *Service) UpdateFopTableRow(ctx context.Context, id uuid.UUID, patch FopTableRowPatch) (*FopTableRow, error) {
	row, err := s.repo.GetFopTableRow(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	if len(patch.Fields) == 0 {
		return nil, invalid("fields", "укажите хотя бы одно поле для изменения")
	}

	fields := sortedFieldNames(patch.Fields)
	for _, field := range fields {
		if _, ok := fopRowEditableFields[field]; ok {
			continue
		}
		return nil, invalid(field, "поле нельзя изменять или оно неизвестно")
	}

	updated := *row
	for _, field := range fields {
		if err := applyFopRowField(&updated, field, patch.Fields[field]); err != nil {
			return nil, err
		}
	}

	updated.UpdatedAt = s.clock.Now()
	if err := s.repo.UpdateFopTableRowFields(ctx, s.db, &updated); err != nil {
		return nil, err
	}

	return &updated, nil
}

func applyFopRowField(row *FopTableRow, field string, raw json.RawMessage) error {
	switch field {
	case "code":
		var value string
		if err := decodeFopField(field, raw, &value); err != nil {
			return err
		}
		value = strings.TrimSpace(value)
		if value == "" {
			return invalid(field, "обязательное поле")
		}
		row.Code = value
	case "text":
		var value string
		if err := decodeFopField(field, raw, &value); err != nil {
			return err
		}
		row.Text = strings.TrimSpace(value)
	case "extra":
		if isJSONNull(raw) {
			row.Extra = nil
			return nil
		}
		var value map[string]json.RawMessage
		if err := decodeFopField(field, raw, &value); err != nil {
			return err
		}
		if value == nil {
			return invalid(field, "ожидается JSON-объект")
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return fmt.Errorf("сериализовать дополнительные колонки строки: %w", err)
		}
		row.Extra = encoded
	case "order_index":
		var value int
		if err := decodeFopField(field, raw, &value); err != nil {
			return err
		}
		if value < 0 {
			return invalid(field, "порядок не может быть отрицательным")
		}
		row.OrderIndex = value
	default:
		return invalid(field, "поле нельзя изменять или оно неизвестно")
	}

	return nil
}

func decodeFopField(field string, raw json.RawMessage, target any) error {
	if err := json.Unmarshal(raw, target); err != nil {
		return invalid(field, "некорректное значение поля")
	}

	return nil
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func sortedFieldNames(fields map[string]json.RawMessage) []string {
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)

	return names
}

func (s *Service) ensureFopChapterLinksPreserved(ctx context.Context, q db.Querier, documentID, chapterNodeID uuid.UUID, parsed *FopParsedChapter) error {
	nodes, err := s.repo.ListFopChapterNodes(ctx, q, documentID, chapterNodeID)
	if err != nil {
		return err
	}
	oldCodes := make(map[string]struct{}, len(nodes))
	for _, node := range nodes {
		if node.Code != "" {
			oldCodes[node.Code] = struct{}{}
		}
	}
	if len(oldCodes) == 0 {
		return nil
	}
	refs, err := s.repo.ListKimContentLinkRefs(ctx, q, documentID, "")
	if err != nil {
		return err
	}
	var usedRefs []KimFopLinkRef
	for _, ref := range refs {
		if _, ok := oldCodes[ref.ContentCode]; ok {
			usedRefs = append(usedRefs, ref)
		}
	}
	if len(usedRefs) == 0 {
		return nil
	}
	incomingCounts := make(map[string]int, len(parsed.Nodes))
	for _, node := range parsed.Nodes {
		if node.Code != "" {
			incomingCounts[node.Code]++
		}
	}
	affectedCodes := make(map[string]struct{})
	for _, ref := range usedRefs {
		if incomingCounts[ref.ContentCode] != 1 {
			affectedCodes[ref.ContentCode] = struct{}{}
		}
	}
	if len(affectedCodes) == 0 {
		return nil
	}
	affectedRefs := make([]KimFopLinkRef, 0)
	for _, ref := range usedRefs {
		if _, ok := affectedCodes[ref.ContentCode]; ok {
			affectedRefs = append(affectedRefs, ref)
		}
	}

	return &FopLinkConflictError{
		Field:   "chapter",
		Message: "Перезапись главы запрещена: используемые коды не сохранены однозначно в новой версии главы. " + formatFopLinkRefs(affectedRefs),
		Refs:    affectedRefs,
	}
}

func formatFopLinkRefs(refs []KimFopLinkRef) string {
	type yearKey struct {
		code string
		year int
	}
	numbersByYear := make(map[yearKey]map[int]struct{})
	codes := make(map[string]struct{})
	for _, ref := range refs {
		codes[ref.ContentCode] = struct{}{}
		key := yearKey{code: ref.ContentCode, year: ref.Year}
		if numbersByYear[key] == nil {
			numbersByYear[key] = make(map[int]struct{})
		}
		numbersByYear[key][ref.KimNumber] = struct{}{}
	}
	sortedCodes := make([]string, 0, len(codes))
	for code := range codes {
		sortedCodes = append(sortedCodes, code)
	}
	sort.Strings(sortedCodes)

	parts := make([]string, 0, len(sortedCodes))
	for _, code := range sortedCodes {
		years := make([]int, 0)
		seenYears := make(map[int]struct{})
		for key := range numbersByYear {
			if key.code != code {
				continue
			}
			if _, ok := seenYears[key.year]; ok {
				continue
			}
			seenYears[key.year] = struct{}{}
			years = append(years, key.year)
		}
		sort.Ints(years)
		yearParts := make([]string, 0, len(years))
		for _, year := range years {
			numbers := make([]int, 0, len(numbersByYear[yearKey{code: code, year: year}]))
			for number := range numbersByYear[yearKey{code: code, year: year}] {
				numbers = append(numbers, number)
			}
			sort.Ints(numbers)
			labels := make([]string, 0, len(numbers))
			for _, number := range numbers {
				labels = append(labels, fmt.Sprintf("№%d", number))
			}
			yearParts = append(yearParts, fmt.Sprintf("%d/%d — %s", year-1, year, strings.Join(labels, ", ")))
		}
		parts = append(parts, fmt.Sprintf("код %q: %s", code, strings.Join(yearParts, "; ")))
	}

	return strings.Join(parts, "; ")
}

func fopChapterFromNode(node FopNode) FopChapter {
	return FopChapter{
		NodeID: node.ID, DocumentID: node.DocumentID, Code: node.Code, Title: node.Title,
		Heading: node.Heading, SourceID: node.SourceID, PageStart: node.PageStart,
		PageEnd: node.PageEnd, SourceHash: node.SourceHash, UpdatedAt: node.UpdatedAt,
	}
}
