package content

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func setupFopServiceIntegration(t *testing.T) (context.Context, *PgRepository, *Service, *pgxpool.Pool) {
	t.Helper()
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL, 0, 2)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(pool.Close)
	repo := NewPgRepository()
	service := NewService(repo, pool, db.NewTxManager(pool), clock.New(), nil, discardLogger())

	return ctx, repo, service, pool
}

func cleanupFopTestDocuments(t *testing.T, ctx context.Context, pool *pgxpool.Pool, repo *PgRepository, prefix string) {
	t.Helper()
	t.Cleanup(func() {
		rows, err := pool.Query(context.Background(),
			`SELECT id FROM content.fop_documents WHERE order_number LIKE $1`, prefix+"%")
		if err != nil {
			return
		}
		var ids []uuid.UUID
		for rows.Next() {
			var id uuid.UUID
			if scanErr := rows.Scan(&id); scanErr == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			roots, _ := repo.ListFopChapters(context.Background(), pool, id)
			for _, root := range roots {
				_ = repo.DeleteFopChapterSubtree(context.Background(), pool, id, root.ID)
			}
			_, _ = pool.Exec(context.Background(), `DELETE FROM content.fop_documents WHERE id = $1`, id)
		}
	})
}

func fopTestJSON(orderNumber, revisionDate string, modifications ...func(string) string) []byte {
	raw := strings.Replace(fopValidChapterJSON, `"order_number": "370"`, `"order_number": "`+orderNumber+`"`, 1)
	raw = strings.Replace(raw, `"revision_date": "2026-08-19"`, `"revision_date": "`+revisionDate+`"`, 1)
	for _, modify := range modifications {
		raw = modify(raw)
	}

	return []byte(raw)
}

func TestFopImportScenarioIntegration(t *testing.T) {
	ctx, repo, service, pool := setupFopServiceIntegration(t)
	prefix := "fop-imp-" + uuid.Must(uuid.NewV7()).String()
	cleanupFopTestDocuments(t, ctx, pool, repo, prefix)
	orderNumber := prefix + "-370"

	base := fopTestJSON(orderNumber, "2026-08-19")

	preview, err := service.PreviewFopImport(ctx, "chapter_19.json", base)
	if err != nil {
		t.Fatalf("предпросмотр новой редакции: %v", err)
	}
	if preview.DocumentExists || preview.ChapterExists || preview.Unchanged || preview.RequiresConfirmation {
		t.Fatalf("ожидалось создание нового документа: %+v", preview)
	}
	if preview.NodeCount != 5 || preview.RowCount != 3 {
		t.Fatalf("счётчики = %d/%d", preview.NodeCount, preview.RowCount)
	}

	created, err := service.ApplyFopImport(ctx, "chapter_19.json", base, preview.SourceHash, false)
	if err != nil {
		t.Fatalf("применить новую редакцию: %v", err)
	}
	if !created.CreatedDocument || !created.CreatedChapter || created.Replaced || created.Unchanged {
		t.Fatalf("результат импорта = %+v", created)
	}
	if created.Nodes != 5 || created.Rows != 3 {
		t.Fatalf("сохранено узлов/строк = %d/%d", created.Nodes, created.Rows)
	}

	tree, err := service.GetFopChapterTree(ctx, created.DocumentID, "19")
	if err != nil {
		t.Fatalf("прочитать дерево главы: %v", err)
	}
	if tree.Document.ID != created.DocumentID || tree.Chapter.Code != "19" || len(tree.Nodes) != 5 || len(tree.Rows) != 3 {
		t.Fatalf("дерево = %+v", tree)
	}
	root := tree.Nodes[0]
	if root.NodeType != FopNodeChapter || root.ParentID != nil || !bytes.Equal(root.SourceHash, preview.SourceHash) {
		t.Fatalf("корень главы = %+v", root)
	}
	section := findFopNode(t, tree.Nodes, FopNodeSection, "19.1")
	if section.ParentID == nil || *section.ParentID != root.ID {
		t.Fatalf("родитель раздела = %v", section.ParentID)
	}
	note := findFopNode(t, tree.Nodes, FopNodeParagraph, "19.1.note")
	if note.ParentID == nil || *note.ParentID != section.ID || note.Kind != FopParagraphAmendmentNote {
		t.Fatalf("примечание = %+v", note)
	}
	table := findFopNode(t, tree.Nodes, FopNodeTable, "19.1.table.1")
	if len(table.Columns) != 3 || table.Columns[0].Key != "code" || table.Columns[2].Key != "practice_hours" {
		t.Fatalf("колонки таблицы = %+v", table.Columns)
	}
	group := findFopRowBySource(t, tree.Rows, "r1")
	item := findFopRowBySource(t, tree.Rows, "r1.1")
	if item.ParentRowID == nil || *item.ParentRowID != group.ID || item.TableNodeID != table.ID {
		t.Fatalf("вложенная строка = %+v", item)
	}
	if !jsonEqual(item.Extra, json.RawMessage(`{"practice_hours":2}`)) {
		t.Fatalf("extra вложенной строки = %s", item.Extra)
	}

	// Повторная загрузка идентичного файла ничего не меняет.
	identicalPreview, err := service.PreviewFopImport(ctx, "chapter_19.json", base)
	if err != nil {
		t.Fatalf("предпросмотр идентичного файла: %v", err)
	}
	if !identicalPreview.Unchanged || !identicalPreview.ChapterExists || identicalPreview.RequiresConfirmation || !identicalPreview.Diff.Empty() {
		t.Fatalf("предпросмотр идентичного файла = %+v", identicalPreview)
	}
	unchanged, err := service.ApplyFopImport(ctx, "chapter_19.json", base, identicalPreview.SourceHash, false)
	if err != nil {
		t.Fatalf("применить идентичный файл: %v", err)
	}
	if !unchanged.Unchanged || unchanged.Replaced || unchanged.ChapterNodeID != tree.Chapter.NodeID {
		t.Fatalf("результат идентичного импорта = %+v", unchanged)
	}

	// Вторая глава той же редакции добавляется в существующий документ.
	secondRaw := fopTestJSON(orderNumber, "2026-08-19", func(raw string) string {
		raw = strings.ReplaceAll(raw, `"19`, `"20`)
		return strings.ReplaceAll(raw, "Глава 19", "Глава 20")
	})
	secondPreview, err := service.PreviewFopImport(ctx, "chapter_20.json", secondRaw)
	if err != nil {
		t.Fatalf("предпросмотр второй главы: %v", err)
	}
	if !secondPreview.DocumentExists || secondPreview.ChapterExists || secondPreview.RequiresConfirmation {
		t.Fatalf("предпросмотр второй главы = %+v", secondPreview)
	}
	second, err := service.ApplyFopImport(ctx, "chapter_20.json", secondRaw, secondPreview.SourceHash, false)
	if err != nil {
		t.Fatalf("применить вторую главу: %v", err)
	}
	if second.CreatedDocument || !second.CreatedChapter || second.DocumentID != created.DocumentID || second.ChapterCode != "20" {
		t.Fatalf("результат второй главы = %+v", second)
	}
	chapters, err := service.ListFopChapters(ctx, created.DocumentID)
	if err != nil || len(chapters) != 2 {
		t.Fatalf("главы документа = %+v, ошибка %v", chapters, err)
	}
	firstTreeAfterSecond, err := service.GetFopChapterTree(ctx, created.DocumentID, "19")
	if err != nil || len(firstTreeAfterSecond.Nodes) != 5 || firstTreeAfterSecond.Chapter.NodeID != tree.Chapter.NodeID {
		t.Fatalf("первая глава изменилась: %+v, ошибка %v", firstTreeAfterSecond, err)
	}

	// Новая редакция приказа создаёт новый документ, старая остаётся без изменений.
	newRevision := fopTestJSON(orderNumber, "2026-09-01")
	newRevisionPreview, err := service.PreviewFopImport(ctx, "chapter_19.json", newRevision)
	if err != nil {
		t.Fatalf("предпросмотр новой редакции: %v", err)
	}
	if newRevisionPreview.DocumentExists || newRevisionPreview.ChapterExists {
		t.Fatalf("новая редакция должна быть новым документом: %+v", newRevisionPreview)
	}
	newRevisionResult, err := service.ApplyFopImport(ctx, "chapter_19.json", newRevision, newRevisionPreview.SourceHash, false)
	if err != nil {
		t.Fatalf("применить новую редакцию: %v", err)
	}
	if !newRevisionResult.CreatedDocument || newRevisionResult.DocumentID == created.DocumentID {
		t.Fatalf("результат новой редакции = %+v", newRevisionResult)
	}
	oldTree, err := service.GetFopChapterTree(ctx, created.DocumentID, "19")
	if err != nil || oldTree.Chapter.NodeID != tree.Chapter.NodeID || len(oldTree.Nodes) != 5 {
		t.Fatalf("старая редакция изменилась: %+v, ошибка %v", oldTree, err)
	}

	// Изменённый файл той же редакции и главы — только после подтверждения.
	modifiedRaw := fopTestJSON(orderNumber, "2026-08-19", func(raw string) string {
		raw = strings.Replace(raw, `"title": "Раздел"`, `"title": "Изменённый раздел"`, 1)
		return strings.Replace(raw, `"text": "Элемент"`, `"text": "Изменённый элемент"`, 1)
	})
	modifiedPreview, err := service.PreviewFopImport(ctx, "chapter_19.json", modifiedRaw)
	if err != nil {
		t.Fatalf("предпросмотр изменённого файла: %v", err)
	}
	if modifiedPreview.Unchanged || !modifiedPreview.RequiresConfirmation || !modifiedPreview.ChapterExists {
		t.Fatalf("предпросмотр изменённого файла = %+v", modifiedPreview)
	}
	if !diffHasSourceID(modifiedPreview.Diff.ChangedNodes, "19.1") || !diffHasSourceID(modifiedPreview.Diff.ChangedRows, "r1.1") {
		t.Fatalf("diff изменённого файла = %+v", modifiedPreview.Diff)
	}
	if _, err := service.ApplyFopImport(ctx, "chapter_19.json", modifiedRaw, modifiedPreview.SourceHash, false); err == nil {
		t.Fatal("ожидалась ошибка подтверждения перезаписи")
	} else {
		var validationErr *ValidationError
		if !errors.As(err, &validationErr) || validationErr.Field != "confirm_overwrite" {
			t.Fatalf("ошибка подтверждения = %v", err)
		}
	}
	afterRejected, err := service.GetFopChapterTree(ctx, created.DocumentID, "19")
	if err != nil || afterRejected.Chapter.NodeID != tree.Chapter.NodeID {
		t.Fatalf("данные изменились без подтверждения: %+v, ошибка %v", afterRejected, err)
	}
	replaced, err := service.ApplyFopImport(ctx, "chapter_19.json", modifiedRaw, modifiedPreview.SourceHash, true)
	if err != nil {
		t.Fatalf("перезаписать главу: %v", err)
	}
	if !replaced.Replaced || replaced.Unchanged || replaced.ChapterNodeID == tree.Chapter.NodeID {
		t.Fatalf("результат перезаписи = %+v", replaced)
	}
	afterReplace, err := service.GetFopChapterTree(ctx, created.DocumentID, "19")
	if err != nil {
		t.Fatalf("прочитать заменённое дерево: %v", err)
	}
	replacedSection := findFopNode(t, afterReplace.Nodes, FopNodeSection, "19.1")
	if replacedSection.Title != "Изменённый раздел" {
		t.Fatalf("раздел не обновлён: %+v", replacedSection)
	}
	replacedItem := findFopRowBySource(t, afterReplace.Rows, "r1.1")
	if replacedItem.Text != "Изменённый элемент" {
		t.Fatalf("строка не обновлена: %+v", replacedItem)
	}

	// Ошибка валидации отклоняет весь импорт без частичной записи.
	invalidRaw := fopTestJSON(orderNumber, "2026-08-19", func(raw string) string {
		return strings.Replace(raw, `"schema": "fop_chapter_tree"`, `"schema": "unknown"`, 1)
	})
	if _, err := service.PreviewFopImport(ctx, "bad.json", invalidRaw); err == nil {
		t.Fatal("ожидалась ошибка схемы")
	}
	if _, err := service.ApplyFopImport(ctx, "bad.json", invalidRaw, modifiedPreview.SourceHash, true); err == nil {
		t.Fatal("ожидалась ошибка импорта")
	}
	afterInvalid, err := service.GetFopChapterTree(ctx, created.DocumentID, "19")
	if err != nil || len(afterInvalid.Nodes) != 5 || len(afterInvalid.Rows) != 3 {
		t.Fatalf("данные изменились после ошибки: %+v, ошибка %v", afterInvalid, err)
	}
}

func TestFopDuplicateCodeIntegration(t *testing.T) {
	ctx, repo, service, pool := setupFopServiceIntegration(t)
	prefix := "fop-dup-" + uuid.Must(uuid.NewV7()).String()
	cleanupFopTestDocuments(t, ctx, pool, repo, prefix)
	orderNumber := prefix + "-370"

	raw := fopTestJSON(orderNumber, "2026-08-19", func(raw string) string {
		raw = strings.Replace(raw, `"code": "19.1",`, `"code": "19.1",
        "code_occurrence": 1,`, 1)
		return strings.Replace(raw, `"children": [
          {
            "id": "19.1.p1",`, `"children": [
          {
            "id": "19.1.dup",
            "parent_id": "19.1",
            "code": "19.1",
            "code_occurrence": 2,
            "node_type": "section",
            "order": 4,
            "heading": "19.1. Повтор",
            "title": "Повтор",
            "page_start": 4,
            "page_end": 4,
            "children": []
          },
          {
            "id": "19.1.p1",`, 1)
	})
	preview, err := service.PreviewFopImport(ctx, "chapter_19.json", raw)
	if err != nil {
		t.Fatalf("предпросмотр: %v", err)
	}
	imported, err := service.ApplyFopImport(ctx, "chapter_19.json", raw, preview.SourceHash, false)
	if err != nil {
		t.Fatalf("импорт: %v", err)
	}
	tree, err := service.GetFopChapterTree(ctx, imported.DocumentID, "19")
	if err != nil {
		t.Fatalf("прочитать дерево: %v", err)
	}
	occurrences := make(map[int]string)
	for _, node := range tree.Nodes {
		if node.Code == "19.1" && node.CodeOccurrence != nil {
			occurrences[*node.CodeOccurrence] = node.SourceID
		}
	}
	if len(occurrences) != 2 || occurrences[1] != "19.1" || occurrences[2] != "19.1.dup" {
		t.Fatalf("повторяющиеся коды не сохранены: %+v", occurrences)
	}
}

func TestFopEditingIntegration(t *testing.T) {
	ctx, repo, service, pool := setupFopServiceIntegration(t)
	prefix := "fop-edit-" + uuid.Must(uuid.NewV7()).String()
	cleanupFopTestDocuments(t, ctx, pool, repo, prefix)
	orderNumber := prefix + "-370"

	raw := fopTestJSON(orderNumber, "2026-08-19")
	preview, err := service.PreviewFopImport(ctx, "chapter_19.json", raw)
	if err != nil {
		t.Fatalf("предпросмотр: %v", err)
	}
	imported, err := service.ApplyFopImport(ctx, "chapter_19.json", raw, preview.SourceHash, false)
	if err != nil {
		t.Fatalf("импорт: %v", err)
	}
	tree, err := service.GetFopChapterTree(ctx, imported.DocumentID, "19")
	if err != nil {
		t.Fatalf("прочитать дерево: %v", err)
	}
	section := findFopNode(t, tree.Nodes, FopNodeSection, "19.1")
	paragraph := findFopNode(t, tree.Nodes, FopNodeParagraph, "19.1.p1")
	table := findFopNode(t, tree.Nodes, FopNodeTable, "19.1.table.1")
	group := findFopRowBySource(t, tree.Rows, "r1")
	item := findFopRowBySource(t, tree.Rows, "r1.1")
	neighbor := findFopRowBySource(t, tree.Rows, "r2")

	updatedSection, err := service.UpdateFopNode(ctx, section.ID, fopPatch(map[string]any{
		"code": "19.1.1", "heading": "19.1.1. Новый заголовок", "title": "Новый раздел",
		"order_index": 2, "page_start": 5, "page_end": 6,
	}))
	if err != nil {
		t.Fatalf("обновить раздел: %v", err)
	}
	if updatedSection.ParentID == nil || *updatedSection.ParentID != tree.Chapter.NodeID {
		t.Fatalf("родитель раздела изменился: %v", updatedSection.ParentID)
	}
	afterSection, err := service.GetFopChapterTree(ctx, imported.DocumentID, "19")
	if err != nil {
		t.Fatalf("перечитать дерево: %v", err)
	}
	loadedSection := findFopNode(t, afterSection.Nodes, FopNodeSection, "19.1")
	if loadedSection.Title != "Новый раздел" || loadedSection.PageStart != 5 || loadedSection.PageEnd != 6 {
		t.Fatalf("раздел не сохранён: %+v", loadedSection)
	}
	loadedParagraph := findFopNode(t, afterSection.Nodes, FopNodeParagraph, "19.1.p1")
	if loadedParagraph.ParentID == nil || *loadedParagraph.ParentID != section.ID || loadedParagraph.Text != paragraph.Text {
		t.Fatalf("вложенный абзац изменился: %+v", loadedParagraph)
	}
	loadedTable := findFopNode(t, afterSection.Nodes, FopNodeTable, "19.1.table.1")
	if loadedTable.ParentID == nil || *loadedTable.ParentID != section.ID || len(loadedTable.Columns) != 3 {
		t.Fatalf("вложенная таблица изменилась: %+v", loadedTable)
	}

	// Недопустимое поле для типа узла и недопустимый вид абзаца отклоняются.
	if _, err := service.UpdateFopNode(ctx, paragraph.ID, fopPatch(map[string]any{"caption": "Нельзя"})); err == nil {
		t.Fatal("ожидался отказ для поля таблицы у абзаца")
	}
	if _, err := service.UpdateFopNode(ctx, paragraph.ID, fopPatch(map[string]any{"kind": "unknown"})); err == nil {
		t.Fatal("ожидался отказ для недопустимого вида абзаца")
	}
	if _, err := service.UpdateFopNode(ctx, section.ID, fopPatch(map[string]any{"parent_id": uuid.Must(uuid.NewV7()).String()})); err == nil {
		t.Fatal("ожидался отказ при попытке перемещения узла")
	}
	unchangedParagraph, err := service.GetFopNode(ctx, paragraph.ID)
	if err != nil || unchangedParagraph.Text != paragraph.Text || unchangedParagraph.Kind != paragraph.Kind {
		t.Fatalf("абзац изменился после отказа: %+v, ошибка %v", unchangedParagraph, err)
	}

	// Редактирование строки таблицы сохраняет родителя и соседей.
	updatedRow, err := service.UpdateFopTableRow(ctx, item.ID, fopRowPatch(map[string]any{
		"code": "1.9", "text": "Новый элемент", "order_index": 7,
		"extra": map[string]any{"practice_hours": 4},
	}))
	if err != nil {
		t.Fatalf("обновить строку: %v", err)
	}
	if updatedRow.ParentRowID == nil || *updatedRow.ParentRowID != group.ID || updatedRow.TableNodeID != table.ID {
		t.Fatalf("служебные поля строки изменились: %+v", updatedRow)
	}
	afterRow, err := service.GetFopChapterTree(ctx, imported.DocumentID, "19")
	if err != nil {
		t.Fatalf("перечитать дерево: %v", err)
	}
	loadedItem := findFopRowBySource(t, afterRow.Rows, "r1.1")
	if loadedItem.Code != "1.9" || loadedItem.Text != "Новый элемент" || loadedItem.OrderIndex != 7 || !jsonEqual(loadedItem.Extra, json.RawMessage(`{"practice_hours":4}`)) {
		t.Fatalf("строка не сохранена: %+v", loadedItem)
	}
	if loadedItem.ParentRowID == nil || *loadedItem.ParentRowID != group.ID {
		t.Fatalf("родитель строки изменился: %v", loadedItem.ParentRowID)
	}
	loadedGroup := findFopRowBySource(t, afterRow.Rows, "r1")
	loadedNeighbor := findFopRowBySource(t, afterRow.Rows, "r2")
	if loadedGroup.Text != group.Text || loadedNeighbor.Text != neighbor.Text || loadedNeighbor.OrderIndex != neighbor.OrderIndex {
		t.Fatalf("соседние строки изменились: группа %+v, сосед %+v", loadedGroup, loadedNeighbor)
	}
	if _, err := service.UpdateFopTableRow(ctx, item.ID, fopRowPatch(map[string]any{"parent_row_id": group.ID.String()})); err == nil {
		t.Fatal("ожидался отказ при попытке перемещения строки")
	}
	if _, err := service.UpdateFopTableRow(ctx, item.ID, FopTableRowPatch{Fields: map[string]json.RawMessage{}}); err == nil {
		t.Fatal("ожидался отказ для пустого запроса")
	}
}

func findFopNode(t *testing.T, nodes []FopNode, nodeType FopNodeType, sourceID string) FopNode {
	t.Helper()
	for _, node := range nodes {
		if node.NodeType == nodeType && node.SourceID == sourceID {
			return node
		}
	}
	t.Fatalf("узел %s с source_id=%q не найден", nodeType, sourceID)
	return FopNode{}
}

func findFopRowBySource(t *testing.T, rows []FopTableRow, sourceID string) FopTableRow {
	t.Helper()
	for _, row := range rows {
		if row.SourceID == sourceID {
			return row
		}
	}
	t.Fatalf("строка с source_id=%q не найдена", sourceID)
	return FopTableRow{}
}

func diffHasSourceID(items []FopDiffItem, sourceID string) bool {
	for _, item := range items {
		if item.SourceID == sourceID {
			return true
		}
	}

	return false
}
