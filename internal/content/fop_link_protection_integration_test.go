package content

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestFopLinkedCodeProtectionIntegration(t *testing.T) {
	ctx, repo, service, pool := setupFopServiceIntegration(t)
	prefix := "fop-links-" + uuid.Must(uuid.NewV7()).String()
	cleanupFopTestDocuments(t, ctx, pool, repo, prefix)
	orderNumber := prefix + "-370"

	now := time.Now().UTC()
	exam := &Exam{
		ID: uuid.Must(uuid.NewV7()), Code: prefix, Title: "ФОП и связи", Subject: "math",
		Status: StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	year := &ExamYear{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027, DurationMinutes: 235,
		Status: StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	kim1 := &KimNumber{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Number: 1, Part: 1,
		AnswerType: AnswerTypeShort, MaxPrimaryScore: 1, CreatedAt: now, UpdatedAt: now,
	}
	kim2 := &KimNumber{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Number: 2, Part: 1,
		AnswerType: AnswerTypeShort, MaxPrimaryScore: 1, CreatedAt: now, UpdatedAt: now,
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.kim_content_elements WHERE exam_year_id = $1`, year.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exam_years WHERE exam_id = $1`, exam.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exams WHERE id = $1`, exam.ID)
	})

	if err := repo.CreateExam(ctx, pool, exam); err != nil {
		t.Fatalf("создать трек: %v", err)
	}
	if err := repo.CreateExamYear(ctx, pool, year); err != nil {
		t.Fatalf("создать учебный год: %v", err)
	}
	if err := repo.CreateKimNumber(ctx, pool, kim1); err != nil {
		t.Fatalf("создать номер КИМ 1: %v", err)
	}
	if err := repo.CreateKimNumber(ctx, pool, kim2); err != nil {
		t.Fatalf("создать номер КИМ 2: %v", err)
	}

	base := fopTestJSON(orderNumber, "2026-08-19")
	preview, err := service.PreviewFopImport(ctx, "chapter_19.json", base)
	if err != nil {
		t.Fatalf("предпросмотр главы: %v", err)
	}
	imported, err := service.ApplyFopImport(ctx, "chapter_19.json", base, preview.SourceHash, false)
	if err != nil {
		t.Fatalf("импорт главы: %v", err)
	}
	tree, err := service.GetFopChapterTree(ctx, imported.DocumentID, "19")
	if err != nil {
		t.Fatalf("прочитать дерево: %v", err)
	}
	section := findFopNode(t, tree.Nodes, FopNodeSection, "19.1")

	links := []KimContentElement{
		{ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, KimNumber: 1, FopDocumentID: imported.DocumentID, ContentCode: "19.1"},
		{ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, KimNumber: 2, FopDocumentID: imported.DocumentID, ContentCode: "19.1"},
		// Код другой главы того же документа не должен блокировать перезапись главы 19.
		{ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, KimNumber: 1, FopDocumentID: imported.DocumentID, ContentCode: "99.9"},
	}
	if err := repo.ReplaceKimContentElements(ctx, pool, year.ID, links); err != nil {
		t.Fatalf("сохранить связи: %v", err)
	}

	if _, err := service.UpdateFopNode(ctx, section.ID, fopPatch(map[string]any{"code": "19.1.1"})); !errors.Is(err, ErrConflict) {
		t.Fatalf("изменение используемого кода: ожидался конфликт, получено %v", err)
	} else {
		var conflict *FopLinkConflictError
		if !errors.As(err, &conflict) {
			t.Fatalf("ожидалась FopLinkConflictError, получено %T", err)
		}
		for _, fragment := range []string{`код "19.1"`, "2026/2027", "№1", "№2"} {
			if !strings.Contains(conflict.Message, fragment) {
				t.Fatalf("в конфликте нет %q: %s", fragment, conflict.Message)
			}
		}
		if strings.Contains(conflict.Message, "99.9") {
			t.Fatalf("конфликт содержит код другой главы: %s", conflict.Message)
		}
	}
	unchanged, err := service.GetFopNode(ctx, section.ID)
	if err != nil || unchanged.Code != "19.1" {
		t.Fatalf("код узла изменился при конфликте: %+v, ошибка %v", unchanged, err)
	}

	updated, err := service.UpdateFopNode(ctx, section.ID, fopPatch(map[string]any{"heading": "19.1. Новый заголовок"}))
	if err != nil {
		t.Fatalf("изменение заголовка используемого узла: %v", err)
	}
	if updated.Code != "19.1" || updated.Heading != "19.1. Новый заголовок" {
		t.Fatalf("узел после обновления = %+v", updated)
	}

	// Перезапись главы, меняющая используемый код, отклоняется с сохранением данных.
	changedCode := fopTestJSON(orderNumber, "2026-08-19", func(raw string) string {
		return strings.Replace(raw, `"code": "19.1"`, `"code": "19.1.1"`, 1)
	})
	changedPreview, err := service.PreviewFopImport(ctx, "chapter_19.json", changedCode)
	if err != nil {
		t.Fatalf("предпросмотр изменённой главы: %v", err)
	}
	_, err = service.ApplyFopImport(ctx, "chapter_19.json", changedCode, changedPreview.SourceHash, true)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("перезапись с исчезновением используемого кода: ожидался конфликт, получено %v", err)
	}
	var rewriteConflict *FopLinkConflictError
	if !errors.As(err, &rewriteConflict) || !strings.Contains(rewriteConflict.Message, "2026/2027") || !strings.Contains(rewriteConflict.Message, "№1") {
		t.Fatalf("конфликт перезаписи = %v", err)
	}
	afterRejected, err := service.GetFopChapterTree(ctx, imported.DocumentID, "19")
	if err != nil {
		t.Fatalf("прочитать главу после отклонения: %v", err)
	}
	if rejectedSection := findFopNode(t, afterRejected.Nodes, FopNodeSection, "19.1"); rejectedSection.Code != "19.1" {
		t.Fatalf("глава изменилась после отклонения: %+v", rejectedSection)
	}
	storedLinks, err := repo.ListKimContentElements(ctx, pool, year.ID)
	if err != nil || len(storedLinks) != 3 {
		t.Fatalf("связи изменились после отклонения: %+v, ошибка %v", storedLinks, err)
	}

	// Перезапись главы с сохранением используемого кода разрешена.
	changedTitle := fopTestJSON(orderNumber, "2026-08-19", func(raw string) string {
		return strings.Replace(raw, `"title": "Раздел"`, `"title": "Новый раздел"`, 1)
	})
	titlePreview, err := service.PreviewFopImport(ctx, "chapter_19.json", changedTitle)
	if err != nil {
		t.Fatalf("предпросмотр главы с новым названием: %v", err)
	}
	replaced, err := service.ApplyFopImport(ctx, "chapter_19.json", changedTitle, titlePreview.SourceHash, true)
	if err != nil {
		t.Fatalf("перезапись главы с сохранённым кодом: %v", err)
	}
	if !replaced.Replaced {
		t.Fatalf("результат перезаписи = %+v", replaced)
	}
	afterReplace, err := service.GetFopChapterTree(ctx, imported.DocumentID, "19")
	if err != nil {
		t.Fatalf("прочитать главу после перезаписи: %v", err)
	}
	if replacedSection := findFopNode(t, afterReplace.Nodes, FopNodeSection, "19.1"); replacedSection.Title != "Новый раздел" || replacedSection.Code != "19.1" {
		t.Fatalf("раздел после перезаписи = %+v", replacedSection)
	}
	storedLinks, err = repo.ListKimContentElements(ctx, pool, year.ID)
	if err != nil || len(storedLinks) != 3 {
		t.Fatalf("связи после перезаписи = %+v, ошибка %v", storedLinks, err)
	}
}
