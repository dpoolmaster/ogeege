package content

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

type fopEditRepo struct {
	Repository
	node        *FopNode
	document    *FopDocument
	row         *FopTableRow
	updatedNode *FopNode
	updatedRow  *FopTableRow
	linkRefs    []KimFopLinkRef
}

func (r *fopEditRepo) ListKimContentLinkRefs(_ context.Context, _ db.Querier, _ uuid.UUID, code string) ([]KimFopLinkRef, error) {
	var result []KimFopLinkRef
	for _, ref := range r.linkRefs {
		if code != "" && ref.ContentCode != code {
			continue
		}
		result = append(result, ref)
	}
	return result, nil
}

func (r *fopEditRepo) GetFopNode(context.Context, db.Querier, uuid.UUID) (*FopNode, error) {
	if r.node == nil {
		return nil, ErrNotFound
	}
	copy := *r.node
	return &copy, nil
}

func (r *fopEditRepo) GetFopDocument(context.Context, db.Querier, uuid.UUID) (*FopDocument, error) {
	if r.document == nil {
		return nil, ErrNotFound
	}
	copy := *r.document
	return &copy, nil
}

func (r *fopEditRepo) UpdateFopNodeFields(_ context.Context, _ db.Querier, node *FopNode) error {
	copy := *node
	r.updatedNode = &copy
	r.node = &copy
	return nil
}

func (r *fopEditRepo) GetFopTableRow(context.Context, db.Querier, uuid.UUID) (*FopTableRow, error) {
	if r.row == nil {
		return nil, ErrNotFound
	}
	copy := *r.row
	return &copy, nil
}

func (r *fopEditRepo) UpdateFopTableRowFields(_ context.Context, _ db.Querier, row *FopTableRow) error {
	copy := *row
	r.updatedRow = &copy
	r.row = &copy
	return nil
}

func newFopEditFixture(nodeType FopNodeType) (*fopEditRepo, *FopNode, *Service) {
	documentID := uuid.Must(uuid.NewV7())
	parentID := uuid.Must(uuid.NewV7())
	node := &FopNode{
		ID: uuid.Must(uuid.NewV7()), DocumentID: documentID, ParentID: &parentID, NodeType: nodeType,
		SourceID: "src-1", Code: "19.1", OrderIndex: 1, Heading: "Заголовок", Title: "Название",
		Text: "Текст", Kind: FopParagraphBody, Caption: "Таблица 1",
		Columns:   []FopColumn{{Key: "code", Label: "Код"}},
		PageStart: 2, PageEnd: 4,
	}
	repo := &fopEditRepo{
		node: node,
		document: &FopDocument{
			ID: documentID, OrderNumber: "370", TotalPages: 100,
		},
	}
	service := NewService(repo, nil, nil, clock.New(), nil, discardLogger())

	return repo, node, service
}

func fopPatch(fields map[string]any) FopNodePatch {
	raw := make(map[string]json.RawMessage, len(fields))
	for name, value := range fields {
		encoded, _ := json.Marshal(value)
		raw[name] = encoded
	}

	return FopNodePatch{Fields: raw}
}

func TestUpdateFopNodeValidByType(t *testing.T) {
	tests := []struct {
		name     string
		nodeType FopNodeType
		patch    map[string]any
		check    func(t *testing.T, node *FopNode)
	}{
		{
			name: "раздел", nodeType: FopNodeSection,
			patch: map[string]any{
				"code": "19.1.1", "code_occurrence": 2, "heading": "Новый заголовок",
				"title": "Новое название", "order_index": 3, "page_start": 5, "page_end": 7,
			},
			check: func(t *testing.T, node *FopNode) {
				if node.Code != "19.1.1" || node.CodeOccurrence == nil || *node.CodeOccurrence != 2 {
					t.Fatalf("код = %q, повторение = %v", node.Code, node.CodeOccurrence)
				}
				if node.Heading != "Новый заголовок" || node.Title != "Новое название" || node.PageStart != 5 || node.PageEnd != 7 {
					t.Fatalf("поля узла = %+v", node)
				}
			},
		},
		{
			name: "абзац", nodeType: FopNodeParagraph,
			patch: map[string]any{
				"text": "Новый текст", "kind": "amendment_note", "order_index": 2, "page_start": 3, "page_end": 3,
			},
			check: func(t *testing.T, node *FopNode) {
				if node.Text != "Новый текст" || node.Kind != FopParagraphAmendmentNote || node.OrderIndex != 2 {
					t.Fatalf("поля абзаца = %+v", node)
				}
			},
		},
		{
			name: "таблица", nodeType: FopNodeTable,
			patch: map[string]any{
				"caption": "Таблица 2", "title": "Новое название",
				"columns":     []map[string]string{{"key": "code", "label": "Код"}, {"key": "content", "label": "Содержание"}},
				"order_index": 4, "page_start": 6, "page_end": 8,
			},
			check: func(t *testing.T, node *FopNode) {
				if node.Caption != "Таблица 2" || node.Title != "Новое название" || len(node.Columns) != 2 {
					t.Fatalf("поля таблицы = %+v", node)
				}
			},
		},
		{
			name: "глава со снятием повторения", nodeType: FopNodeChapter,
			patch: map[string]any{"code": "19", "code_occurrence": nil, "title": "Глава"},
			check: func(t *testing.T, node *FopNode) {
				if node.Code != "19" || node.CodeOccurrence != nil || node.Title != "Глава" {
					t.Fatalf("поля главы = %+v", node)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, original, service := newFopEditFixture(tt.nodeType)
			if tt.nodeType == FopNodeChapter {
				repo.node.ParentID = nil
			}
			updated, err := service.UpdateFopNode(context.Background(), original.ID, fopPatch(tt.patch))
			if err != nil {
				t.Fatalf("обновить узел: %v", err)
			}
			tt.check(t, updated)
			if repo.updatedNode == nil {
				t.Fatal("изменения не переданы в репозиторий")
			}
			if original.ParentID != nil && (repo.updatedNode.ParentID == nil || *repo.updatedNode.ParentID != *original.ParentID) {
				t.Fatalf("родитель изменён: %v", repo.updatedNode.ParentID)
			}
			if repo.updatedNode.NodeType != original.NodeType || repo.updatedNode.SourceID != original.SourceID || repo.updatedNode.DocumentID != original.DocumentID {
				t.Fatalf("служебные поля изменены: %+v", repo.updatedNode)
			}
		})
	}
}

func TestUpdateFopNodeLinkedCodeConflict(t *testing.T) {
	repo, original, service := newFopEditFixture(FopNodeSection)
	examYearID := uuid.Must(uuid.NewV7())
	repo.linkRefs = []KimFopLinkRef{
		{ContentCode: "19.1", ExamYearID: examYearID, Year: 2027, KimNumber: 1},
		{ContentCode: "19.1", ExamYearID: examYearID, Year: 2027, KimNumber: 2},
	}

	_, err := service.UpdateFopNode(context.Background(), original.ID, fopPatch(map[string]any{"code": "19.1.1"}))
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("ожидался конфликт, получено %v", err)
	}
	var conflict *FopLinkConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("ожидалась FopLinkConflictError, получено %T", err)
	}
	if conflict.Field != "code" || len(conflict.Refs) != 2 {
		t.Fatalf("конфликт = %+v", conflict)
	}
	for _, fragment := range []string{"код \"19.1\"", "2026/2027", "№1", "№2"} {
		if !strings.Contains(conflict.Message, fragment) {
			t.Fatalf("в сообщении конфликта нет %q: %s", fragment, conflict.Message)
		}
	}
	if repo.updatedNode != nil {
		t.Fatal("при конфликте код узла изменён")
	}

	updated, err := service.UpdateFopNode(context.Background(), original.ID, fopPatch(map[string]any{"heading": "Новый заголовок"}))
	if err != nil {
		t.Fatalf("изменение остальных полей: %v", err)
	}
	if updated.Code != "19.1" || updated.Heading != "Новый заголовок" || repo.updatedNode == nil {
		t.Fatalf("узел = %+v", updated)
	}
}

func TestUpdateFopNodeRejectsInvalid(t *testing.T) {
	tests := []struct {
		name     string
		nodeType FopNodeType
		patch    map[string]any
		field    string
	}{
		{name: "поле таблицы у абзаца", nodeType: FopNodeParagraph, patch: map[string]any{"caption": "Подпись"}, field: "caption"},
		{name: "пустой вид абзаца", nodeType: FopNodeParagraph, patch: map[string]any{"kind": "unknown"}, field: "kind"},
		{name: "пустые колонки", nodeType: FopNodeTable, patch: map[string]any{"columns": []map[string]string{}}, field: "columns"},
		{name: "повтор ключа колонки", nodeType: FopNodeTable, patch: map[string]any{"columns": []map[string]string{{"key": "a", "label": "A"}, {"key": "a", "label": "B"}}}, field: "columns[1].key"},
		{name: "пустой код раздела", nodeType: FopNodeSection, patch: map[string]any{"code": "  "}, field: "code"},
		{name: "конец раньше начала", nodeType: FopNodeSection, patch: map[string]any{"page_start": 10, "page_end": 5}, field: "page_end"},
		{name: "страница вне документа", nodeType: FopNodeSection, patch: map[string]any{"page_end": 101}, field: "page_end"},
		{name: "отрицательный порядок", nodeType: FopNodeSection, patch: map[string]any{"order_index": -1}, field: "order_index"},
		{name: "нулевое повторение", nodeType: FopNodeSection, patch: map[string]any{"code_occurrence": 0}, field: "code_occurrence"},
		{name: "родитель запрещён", nodeType: FopNodeSection, patch: map[string]any{"parent_id": uuid.Must(uuid.NewV7()).String()}, field: "parent_id"},
		{name: "тип узла запрещён", nodeType: FopNodeSection, patch: map[string]any{"node_type": "paragraph"}, field: "node_type"},
		{name: "исходный идентификатор запрещён", nodeType: FopNodeSection, patch: map[string]any{"source_id": "other"}, field: "source_id"},
		{name: "документ запрещён", nodeType: FopNodeSection, patch: map[string]any{"document_id": uuid.Must(uuid.NewV7()).String()}, field: "document_id"},
		{name: "неизвестное поле", nodeType: FopNodeSection, patch: map[string]any{"children": []any{}}, field: "children"},
		{name: "пустой запрос", nodeType: FopNodeSection, patch: map[string]any{}, field: "fields"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, original, service := newFopEditFixture(tt.nodeType)
			_, err := service.UpdateFopNode(context.Background(), original.ID, fopPatch(tt.patch))
			if err == nil {
				t.Fatal("ожидалась ошибка валидации")
			}
			var validationErr *ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("ожидалась ValidationError, получено %T: %v", err, err)
			}
			if validationErr.Field != tt.field {
				t.Fatalf("поле = %q, ожидалось %q", validationErr.Field, tt.field)
			}
			if repo.updatedNode != nil {
				t.Fatal("при ошибке валидации данные изменены")
			}
		})
	}
}

func fopRowPatch(fields map[string]any) FopTableRowPatch {
	raw := make(map[string]json.RawMessage, len(fields))
	for name, value := range fields {
		encoded, _ := json.Marshal(value)
		raw[name] = encoded
	}

	return FopTableRowPatch{Fields: raw}
}

func newFopRowEditFixture() (*fopEditRepo, *FopTableRow, *Service) {
	tableID := uuid.Must(uuid.NewV7())
	parentRowID := uuid.Must(uuid.NewV7())
	row := &FopTableRow{
		ID: uuid.Must(uuid.NewV7()), TableNodeID: tableID, ParentRowID: &parentRowID,
		SourceID: "row-src", RowType: FopRowItem, Code: "1.1", Text: "Текст строки",
		Extra: json.RawMessage(`{"practice_hours":2}`), OrderIndex: 1,
	}
	repo := &fopEditRepo{row: row}
	service := NewService(repo, nil, nil, clock.New(), nil, discardLogger())

	return repo, row, service
}

func TestUpdateFopTableRow(t *testing.T) {
	repo, original, service := newFopRowEditFixture()
	updated, err := service.UpdateFopTableRow(context.Background(), original.ID, fopRowPatch(map[string]any{
		"code": "2.1", "text": "Новый текст", "extra": map[string]any{"practice_hours": 3}, "order_index": 4,
	}))
	if err != nil {
		t.Fatalf("обновить строку: %v", err)
	}
	if updated.Code != "2.1" || updated.Text != "Новый текст" || updated.OrderIndex != 4 {
		t.Fatalf("поля строки = %+v", updated)
	}
	if string(updated.Extra) != `{"practice_hours":3}` {
		t.Fatalf("extra = %s", updated.Extra)
	}
	if repo.updatedRow == nil || repo.updatedRow.TableNodeID != original.TableNodeID ||
		repo.updatedRow.ParentRowID == nil || *repo.updatedRow.ParentRowID != *original.ParentRowID ||
		repo.updatedRow.SourceID != original.SourceID || repo.updatedRow.RowType != original.RowType {
		t.Fatalf("служебные поля строки изменены: %+v", repo.updatedRow)
	}

	cleared, err := service.UpdateFopTableRow(context.Background(), original.ID, fopRowPatch(map[string]any{"extra": nil}))
	if err != nil {
		t.Fatalf("очистить extra: %v", err)
	}
	if cleared.Extra != nil {
		t.Fatalf("extra не очищен: %s", cleared.Extra)
	}
}

func TestUpdateFopTableRowRejectsInvalid(t *testing.T) {
	tests := []struct {
		name  string
		patch map[string]any
		field string
	}{
		{name: "родительская строка запрещена", patch: map[string]any{"parent_row_id": uuid.Must(uuid.NewV7()).String()}, field: "parent_row_id"},
		{name: "таблица запрещена", patch: map[string]any{"table_node_id": uuid.Must(uuid.NewV7()).String()}, field: "table_node_id"},
		{name: "тип строки запрещён", patch: map[string]any{"row_type": "group"}, field: "row_type"},
		{name: "исходный идентификатор запрещён", patch: map[string]any{"source_id": "other"}, field: "source_id"},
		{name: "пустой код", patch: map[string]any{"code": ""}, field: "code"},
		{name: "extra не объект", patch: map[string]any{"extra": []int{1}}, field: "extra"},
		{name: "отрицательный порядок", patch: map[string]any{"order_index": -1}, field: "order_index"},
		{name: "пустой запрос", patch: map[string]any{}, field: "fields"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, original, service := newFopRowEditFixture()
			_, err := service.UpdateFopTableRow(context.Background(), original.ID, fopRowPatch(tt.patch))
			if err == nil {
				t.Fatal("ожидалась ошибка валидации")
			}
			var validationErr *ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("ожидалась ValidationError, получено %T: %v", err, err)
			}
			if validationErr.Field != tt.field {
				t.Fatalf("поле = %q, ожидалось %q", validationErr.Field, tt.field)
			}
			if repo.updatedRow != nil {
				t.Fatal("при ошибке валидации данные изменены")
			}
		})
	}
}
