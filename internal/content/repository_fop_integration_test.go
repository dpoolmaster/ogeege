package content

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

func TestFopRepositoryIntegration(t *testing.T) {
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
	now := time.Now().UTC()
	orderNumber := "fop-repo-" + uuid.Must(uuid.NewV7()).String()
	generatedAt := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	document := &FopDocument{
		ID: uuid.Must(uuid.NewV7()), OrderNumber: orderNumber,
		OrderDate:    time.Date(2023, 5, 18, 0, 0, 0, 0, time.UTC),
		RevisionDate: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC),
		SourceFile:   "fop.pdf", SourceTitle: "Приказ", TotalPages: 100,
		GeneratedAt: &generatedAt, CreatedAt: now, UpdatedAt: now,
	}
	t.Cleanup(func() {
		roots, _ := repo.ListFopChapters(ctx, pool, document.ID)
		for _, root := range roots {
			_ = repo.DeleteFopChapterSubtree(ctx, pool, document.ID, root.ID)
		}
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.fop_documents WHERE id = $1`, document.ID)
	})

	if err := repo.CreateFopDocument(ctx, pool, document); err != nil {
		t.Fatalf("создать документ: %v", err)
	}
	byRevision, err := repo.GetFopDocumentByRevision(ctx, pool, orderNumber, document.OrderDate, document.RevisionDate)
	if err != nil || byRevision.ID != document.ID || byRevision.TotalPages != 100 {
		t.Fatalf("документ по редакции = %+v, ошибка %v", byRevision, err)
	}
	documents, err := repo.ListFopDocuments(ctx, pool)
	if err != nil {
		t.Fatalf("список документов: %v", err)
	}
	found := false
	for _, item := range documents {
		if item.ID == document.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("созданный документ не найден в списке")
	}

	rootID := uuid.Must(uuid.NewV7())
	sectionID := uuid.Must(uuid.NewV7())
	paragraphID := uuid.Must(uuid.NewV7())
	tableID := uuid.Must(uuid.NewV7())
	nodes := []FopNode{
		{ID: rootID, DocumentID: document.ID, NodeType: FopNodeChapter, SourceID: "19", Code: "19", OrderIndex: 1, Heading: "Глава 19", Title: "Глава", PageStart: 1, PageEnd: 10, CreatedAt: now, UpdatedAt: now},
		{ID: sectionID, DocumentID: document.ID, ParentID: &rootID, NodeType: FopNodeSection, SourceID: "19.1", Code: "19.1", OrderIndex: 1, Heading: "19.1. Раздел", Title: "Раздел", PageStart: 2, PageEnd: 4, CreatedAt: now, UpdatedAt: now},
		{ID: paragraphID, DocumentID: document.ID, ParentID: &sectionID, NodeType: FopNodeParagraph, SourceID: "19.1.p1", OrderIndex: 1, Kind: FopParagraphBody, Text: "Текст", PageStart: 2, PageEnd: 2, CreatedAt: now, UpdatedAt: now},
		{ID: tableID, DocumentID: document.ID, ParentID: &sectionID, NodeType: FopNodeTable, SourceID: "19.1.table.1", OrderIndex: 2, Caption: "Таблица 1", Title: "Требования", Columns: []FopColumn{{Key: "code", Label: "Код"}, {Key: "content", Label: "Содержание"}}, PageStart: 3, PageEnd: 4, CreatedAt: now, UpdatedAt: now},
	}
	if err := repo.CreateFopNodes(ctx, pool, nodes); err != nil {
		t.Fatalf("создать узлы: %v", err)
	}

	groupID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	standaloneID := uuid.Must(uuid.NewV7())
	rows := []FopTableRow{
		{ID: groupID, TableNodeID: tableID, SourceID: "r1", RowType: FopRowGroup, Code: "1", Text: "Группа", OrderIndex: 1, CreatedAt: now, UpdatedAt: now},
		{ID: itemID, TableNodeID: tableID, ParentRowID: &groupID, SourceID: "r1.1", RowType: FopRowItem, Code: "1.1", Text: "Элемент", Extra: json.RawMessage(`{"practice_hours":2}`), OrderIndex: 1, CreatedAt: now, UpdatedAt: now},
		{ID: standaloneID, TableNodeID: tableID, SourceID: "r2", RowType: FopRowItem, Code: "2", Text: "Отдельная", OrderIndex: 2, CreatedAt: now, UpdatedAt: now},
	}
	if err := repo.CreateFopTableRows(ctx, pool, rows); err != nil {
		t.Fatalf("создать строки: %v", err)
	}

	chapters, err := repo.ListFopChapters(ctx, pool, document.ID)
	if err != nil || len(chapters) != 1 || chapters[0].ID != rootID {
		t.Fatalf("главы = %+v, ошибка %v", chapters, err)
	}
	chapter, err := repo.GetFopChapterByCode(ctx, pool, document.ID, "19")
	if err != nil || chapter.ID != rootID {
		t.Fatalf("глава по коду = %+v, ошибка %v", chapter, err)
	}
	chapterNodes, err := repo.ListFopChapterNodes(ctx, pool, document.ID, rootID)
	if err != nil || len(chapterNodes) != 4 {
		t.Fatalf("узлы главы = %d, ошибка %v", len(chapterNodes), err)
	}
	chapterRows, err := repo.ListFopChapterRows(ctx, pool, document.ID, rootID)
	if err != nil || len(chapterRows) != 3 {
		t.Fatalf("строки главы = %d, ошибка %v", len(chapterRows), err)
	}
	loadedTable, err := repo.GetFopNode(ctx, pool, tableID)
	if err != nil || len(loadedTable.Columns) != 2 || loadedTable.Columns[1].Key != "content" {
		t.Fatalf("колонки таблицы = %+v, ошибка %v", loadedTable, err)
	}
	loadedItem, err := repo.GetFopTableRow(ctx, pool, itemID)
	if err != nil || loadedItem.ParentRowID == nil || *loadedItem.ParentRowID != groupID || !jsonEqual(loadedItem.Extra, rows[1].Extra) {
		t.Fatalf("строка = %+v, ошибка %v", loadedItem, err)
	}

	nodes[1].Heading = "Новый заголовок"
	nodes[1].Title = "Новое название"
	nodes[1].PageEnd = 6
	nodes[1].UpdatedAt = now.Add(time.Minute)
	if err := repo.UpdateFopNodeFields(ctx, pool, &nodes[1]); err != nil {
		t.Fatalf("обновить узел: %v", err)
	}
	updatedSection, err := repo.GetFopNode(ctx, pool, sectionID)
	if err != nil {
		t.Fatalf("прочитать узел: %v", err)
	}
	if updatedSection.Heading != "Новый заголовок" || updatedSection.PageEnd != 6 {
		t.Fatalf("поля узла не обновлены: %+v", updatedSection)
	}
	if updatedSection.ParentID == nil || *updatedSection.ParentID != rootID || updatedSection.NodeType != FopNodeSection ||
		updatedSection.SourceID != "19.1" || updatedSection.DocumentID != document.ID {
		t.Fatalf("служебные поля узла изменились: %+v", updatedSection)
	}

	rows[1].Text = "Новый элемент"
	rows[1].Code = "1.2"
	rows[1].OrderIndex = 5
	rows[1].UpdatedAt = now.Add(time.Minute)
	if err := repo.UpdateFopTableRowFields(ctx, pool, &rows[1]); err != nil {
		t.Fatalf("обновить строку: %v", err)
	}
	updatedRow, err := repo.GetFopTableRow(ctx, pool, itemID)
	if err != nil {
		t.Fatalf("прочитать строку: %v", err)
	}
	if updatedRow.Text != "Новый элемент" || updatedRow.Code != "1.2" || updatedRow.OrderIndex != 5 {
		t.Fatalf("поля строки не обновлены: %+v", updatedRow)
	}
	if updatedRow.ParentRowID == nil || *updatedRow.ParentRowID != groupID || updatedRow.TableNodeID != tableID ||
		updatedRow.SourceID != "r1.1" || updatedRow.RowType != FopRowItem {
		t.Fatalf("служебные поля строки изменились: %+v", updatedRow)
	}

	hash := []byte("chapter-hash")
	if err := repo.UpdateFopChapterSourceHash(ctx, pool, rootID, hash, now.Add(time.Minute)); err != nil {
		t.Fatalf("обновить хеш главы: %v", err)
	}
	updatedRoot, err := repo.GetFopNode(ctx, pool, rootID)
	if err != nil || string(updatedRoot.SourceHash) != "chapter-hash" {
		t.Fatalf("хеш главы = %q, ошибка %v", updatedRoot.SourceHash, err)
	}

	if err := repo.DeleteFopChapterSubtree(ctx, pool, document.ID, rootID); err != nil {
		t.Fatalf("удалить поддерево главы: %v", err)
	}
	remainingNodes, err := repo.ListFopChapterNodes(ctx, pool, document.ID, rootID)
	if err != nil || len(remainingNodes) != 0 {
		t.Fatalf("узлы после удаления = %d, ошибка %v", len(remainingNodes), err)
	}
	remainingRows, err := repo.ListFopChapterRows(ctx, pool, document.ID, rootID)
	if err != nil || len(remainingRows) != 0 {
		t.Fatalf("строки после удаления = %d, ошибка %v", len(remainingRows), err)
	}
}

func TestFopRepositoryRollbackIntegration(t *testing.T) {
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
	now := time.Now().UTC()
	orderNumber := "fop-rb-" + uuid.Must(uuid.NewV7()).String()
	document := &FopDocument{
		ID: uuid.Must(uuid.NewV7()), OrderNumber: orderNumber,
		OrderDate:    time.Date(2023, 5, 18, 0, 0, 0, 0, time.UTC),
		RevisionDate: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC),
		TotalPages:   100, CreatedAt: now, UpdatedAt: now,
	}
	t.Cleanup(func() {
		roots, _ := repo.ListFopChapters(ctx, pool, document.ID)
		for _, root := range roots {
			_ = repo.DeleteFopChapterSubtree(ctx, pool, document.ID, root.ID)
		}
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.fop_documents WHERE id = $1`, document.ID)
	})
	if err := repo.CreateFopDocument(ctx, pool, document); err != nil {
		t.Fatalf("создать документ: %v", err)
	}
	rootID := uuid.Must(uuid.NewV7())
	childID := uuid.Must(uuid.NewV7())
	if err := repo.CreateFopNodes(ctx, pool, []FopNode{
		{ID: rootID, DocumentID: document.ID, NodeType: FopNodeChapter, SourceID: "1", Code: "1", OrderIndex: 1, PageStart: 1, PageEnd: 2, CreatedAt: now, UpdatedAt: now},
		{ID: childID, DocumentID: document.ID, ParentID: &rootID, NodeType: FopNodeParagraph, SourceID: "1.p1", OrderIndex: 1, Kind: FopParagraphBody, Text: "Текст", PageStart: 1, PageEnd: 1, CreatedAt: now, UpdatedAt: now},
	}); err != nil {
		t.Fatalf("создать узлы: %v", err)
	}

	tx := db.NewTxManager(pool)
	rollbackErr := errors.New("тестовая ошибка")
	err = tx.WithTx(ctx, func(q db.Querier) error {
		if err := repo.DeleteFopChapterSubtree(ctx, q, document.ID, rootID); err != nil {
			return err
		}
		return rollbackErr
	})
	if !errors.Is(err, rollbackErr) {
		t.Fatalf("ожидалась ошибка транзакции, получено %v", err)
	}
	nodes, err := repo.ListFopChapterNodes(ctx, pool, document.ID, rootID)
	if err != nil || len(nodes) != 2 {
		t.Fatalf("после отката узлов = %d, ошибка %v", len(nodes), err)
	}
}
