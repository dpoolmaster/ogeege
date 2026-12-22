package content

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

func TestKimFopLinksRepositoryIntegration(t *testing.T) {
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
	prefix := "kim-fop-repo-" + uuid.Must(uuid.NewV7()).String()
	codeA := prefix + "-a"
	codeB := prefix + "-b"
	exam := &Exam{
		ID: uuid.Must(uuid.NewV7()), Code: "kim_fop_repo_" + uuid.Must(uuid.NewV7()).String(),
		Title: "Связи КИМ и ФОП", Subject: "math", Status: StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	year1 := &ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027, DurationMinutes: 235, Status: StatusDraft, CreatedAt: now, UpdatedAt: now}
	year2 := &ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2028, DurationMinutes: 235, Status: StatusDraft, CreatedAt: now, UpdatedAt: now}
	kim1 := &KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: year1.ID, Number: 1, Part: 1, AnswerType: AnswerTypeShort, MaxPrimaryScore: 1, CreatedAt: now, UpdatedAt: now}
	kim2 := &KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: year1.ID, Number: 2, Part: 1, AnswerType: AnswerTypeShort, MaxPrimaryScore: 1, CreatedAt: now, UpdatedAt: now}
	kimOther := &KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: year2.ID, Number: 1, Part: 1, AnswerType: AnswerTypeShort, MaxPrimaryScore: 1, CreatedAt: now, UpdatedAt: now}
	docOld := &FopDocument{
		ID: uuid.Must(uuid.NewV7()), OrderNumber: "repo-old-" + uuid.Must(uuid.NewV7()).String(),
		OrderDate:    time.Date(2023, 5, 18, 0, 0, 0, 0, time.UTC),
		RevisionDate: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC),
		SourceFile:   "old.pdf", SourceTitle: "Старая", TotalPages: 10, CreatedAt: now, UpdatedAt: now,
	}
	docNew := &FopDocument{
		ID: uuid.Must(uuid.NewV7()), OrderNumber: "repo-new-" + uuid.Must(uuid.NewV7()).String(),
		OrderDate:    time.Date(2023, 5, 18, 0, 0, 0, 0, time.UTC),
		RevisionDate: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC),
		SourceFile:   "new.pdf", SourceTitle: "Новая", TotalPages: 10, CreatedAt: now.Add(time.Minute), UpdatedAt: now,
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.kim_content_elements WHERE exam_year_id IN ($1, $2)`, year1.ID, year2.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.fop_documents WHERE id IN ($1, $2)`, docOld.ID, docNew.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exam_years WHERE exam_id = $1`, exam.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exams WHERE id = $1`, exam.ID)
	})

	if err := repo.CreateExam(ctx, pool, exam); err != nil {
		t.Fatalf("создать трек: %v", err)
	}
	for _, year := range []*ExamYear{year1, year2} {
		if err := repo.CreateExamYear(ctx, pool, year); err != nil {
			t.Fatalf("создать учебный год: %v", err)
		}
	}
	for _, kim := range []*KimNumber{kim1, kim2, kimOther} {
		if err := repo.CreateKimNumber(ctx, pool, kim); err != nil {
			t.Fatalf("создать номер КИМ: %v", err)
		}
	}
	for _, document := range []*FopDocument{docOld, docNew} {
		if err := repo.CreateFopDocument(ctx, pool, document); err != nil {
			t.Fatalf("создать документ ФОП: %v", err)
		}
	}

	codeRoot := prefix + "-root"
	oldRootID := uuid.Must(uuid.NewV7())
	newRootID := uuid.Must(uuid.NewV7())
	docOldNodes := []FopNode{
		{ID: oldRootID, DocumentID: docOld.ID, NodeType: FopNodeChapter, SourceID: "old-root", Code: codeRoot, Title: "Глава старая", OrderIndex: 0, PageStart: 1, PageEnd: 10, CreatedAt: now, UpdatedAt: now},
		{ID: uuid.Must(uuid.NewV7()), DocumentID: docOld.ID, ParentID: &oldRootID, NodeType: FopNodeSection, SourceID: "old-a", Code: codeA, Title: "Натуральные числа", OrderIndex: 1, PageStart: 1, PageEnd: 1, CreatedAt: now, UpdatedAt: now},
		{ID: uuid.Must(uuid.NewV7()), DocumentID: docOld.ID, ParentID: &oldRootID, NodeType: FopNodeSection, SourceID: "old-b1", Code: codeB, Title: "Дроби", OrderIndex: 2, PageStart: 1, PageEnd: 1, CreatedAt: now, UpdatedAt: now},
		{ID: uuid.Must(uuid.NewV7()), DocumentID: docOld.ID, ParentID: &oldRootID, NodeType: FopNodeSection, SourceID: "old-b2", Code: codeB, Title: "Дроби", OrderIndex: 3, PageStart: 1, PageEnd: 1, CreatedAt: now, UpdatedAt: now},
	}
	newAID := uuid.Must(uuid.NewV7())
	docNewNodes := []FopNode{
		{ID: newRootID, DocumentID: docNew.ID, NodeType: FopNodeChapter, SourceID: "new-root", Code: codeRoot, Title: "Глава новая", OrderIndex: 0, PageStart: 1, PageEnd: 10, CreatedAt: now, UpdatedAt: now},
		{ID: newAID, DocumentID: docNew.ID, ParentID: &newRootID, NodeType: FopNodeSection, SourceID: "new-a", Code: codeA, Title: "Натуральные числа (новая)", OrderIndex: 1, PageStart: 1, PageEnd: 1, CreatedAt: now, UpdatedAt: now},
		{ID: uuid.Must(uuid.NewV7()), DocumentID: docNew.ID, ParentID: &newRootID, NodeType: FopNodeSection, SourceID: "new-b", Code: codeB, Title: "Дроби (новая)", OrderIndex: 2, PageStart: 1, PageEnd: 1, CreatedAt: now, UpdatedAt: now},
		{ID: uuid.Must(uuid.NewV7()), DocumentID: docNew.ID, ParentID: &newAID, NodeType: FopNodeParagraph, SourceID: "new-a-p", Text: "Определение натуральных чисел", OrderIndex: 1, PageStart: 1, PageEnd: 1, CreatedAt: now, UpdatedAt: now},
	}
	if err := repo.CreateFopNodes(ctx, pool, docOldNodes); err != nil {
		t.Fatalf("создать узлы старого документа: %v", err)
	}
	if err := repo.CreateFopNodes(ctx, pool, docNewNodes); err != nil {
		t.Fatalf("создать узлы нового документа: %v", err)
	}

	if err := repo.LockExamYear(ctx, pool, year1.ID); err != nil {
		t.Fatalf("заблокировать существующий год: %v", err)
	}
	if err := repo.LockExamYear(ctx, pool, uuid.Must(uuid.NewV7())); !errors.Is(err, ErrNotFound) {
		t.Fatalf("блокировка отсутствующего года: %v", err)
	}

	year1Elements := []KimContentElement{
		{ID: uuid.Must(uuid.NewV7()), ExamYearID: year1.ID, KimNumber: 2, FopDocumentID: docNew.ID, ContentCode: codeB},
		{ID: uuid.Must(uuid.NewV7()), ExamYearID: year1.ID, KimNumber: 1, FopDocumentID: docNew.ID, ContentCode: codeA},
	}
	year2Element := KimContentElement{ID: uuid.Must(uuid.NewV7()), ExamYearID: year2.ID, KimNumber: 1, FopDocumentID: docOld.ID, ContentCode: codeA}
	if err := repo.ReplaceKimContentElements(ctx, pool, year1.ID, year1Elements); err != nil {
		t.Fatalf("заменить связи года 1: %v", err)
	}
	if err := repo.ReplaceKimContentElements(ctx, pool, year2.ID, []KimContentElement{year2Element}); err != nil {
		t.Fatalf("заменить связи года 2: %v", err)
	}

	loaded, err := repo.ListKimContentElements(ctx, pool, year1.ID)
	if err != nil {
		t.Fatalf("прочитать связи года 1: %v", err)
	}
	if len(loaded) != 2 || loaded[0].KimNumber != 1 || loaded[0].ContentCode != codeA || loaded[1].KimNumber != 2 {
		t.Fatalf("связи года 1 = %+v", loaded)
	}

	replacement := []KimContentElement{{ID: uuid.Must(uuid.NewV7()), ExamYearID: year1.ID, KimNumber: 2, FopDocumentID: docOld.ID, ContentCode: codeB}}
	if err := repo.ReplaceKimContentElements(ctx, pool, year1.ID, replacement); err != nil {
		t.Fatalf("повторно заменить связи года 1: %v", err)
	}
	loaded, err = repo.ListKimContentElements(ctx, pool, year1.ID)
	if err != nil || len(loaded) != 1 || loaded[0].ContentCode != codeB || loaded[0].FopDocumentID != docOld.ID {
		t.Fatalf("заменённые связи года 1 = %+v, ошибка %v", loaded, err)
	}
	otherYearLinks, err := repo.ListKimContentElements(ctx, pool, year2.ID)
	if err != nil || len(otherYearLinks) != 1 || otherYearLinks[0].ContentCode != codeA || otherYearLinks[0].ID != year2Element.ID {
		t.Fatalf("связи года 2 изменились: %+v, ошибка %v", otherYearLinks, err)
	}

	occurrences, err := repo.ListFopCodeOccurrences(ctx, pool, []string{codeA, codeB})
	if err != nil {
		t.Fatalf("найти вхождения кодов: %v", err)
	}
	if len(occurrences) != 4 {
		t.Fatalf("вхождений = %d, ожидалось 4: %+v", len(occurrences), occurrences)
	}
	if occurrences[0].Document.ID != docNew.ID || occurrences[0].Code != codeA || occurrences[0].Count != 1 {
		t.Fatalf("первое вхождение = %+v", occurrences[0])
	}
	var oldDuplicate *KimFopCodeOccurrence
	for index := range occurrences {
		if occurrences[index].Document.ID == docOld.ID && occurrences[index].Code == codeB {
			oldDuplicate = &occurrences[index]
		}
	}
	if oldDuplicate == nil || oldDuplicate.Count != 2 {
		t.Fatalf("дублирующийся код старой редакции = %+v", oldDuplicate)
	}

	refs, err := repo.ListKimContentLinkRefs(ctx, pool, docOld.ID, "")
	if err != nil {
		t.Fatalf("получить ссылки документа: %v", err)
	}
	if len(refs) != 2 {
		t.Fatalf("ссылок на документ = %d, ожидалось 2: %+v", len(refs), refs)
	}
	foundYear1 := false
	foundYear2 := false
	for _, ref := range refs {
		if ref.ContentCode == codeB && ref.Year == 2027 && ref.KimNumber == 2 && ref.ExamYearID == year1.ID {
			foundYear1 = true
		}
		if ref.ContentCode == codeA && ref.Year == 2028 && ref.KimNumber == 1 && ref.ExamYearID == year2.ID {
			foundYear2 = true
		}
	}
	if !foundYear1 || !foundYear2 {
		t.Fatalf("ссылки документа = %+v", refs)
	}

	codeRefs, err := repo.ListKimContentLinkRefs(ctx, pool, docOld.ID, codeB)
	if err != nil {
		t.Fatalf("получить ссылки по коду: %v", err)
	}
	if len(codeRefs) != 1 || codeRefs[0].ContentCode != codeB || codeRefs[0].KimNumber != 2 {
		t.Fatalf("ссылки по коду = %+v", codeRefs)
	}

	sortedLinks := []KimContentElement{
		{ID: uuid.Must(uuid.NewV7()), ExamYearID: year1.ID, KimNumber: 1, FopDocumentID: docNew.ID, ContentCode: codeB},
		{ID: uuid.Must(uuid.NewV7()), ExamYearID: year1.ID, KimNumber: 1, FopDocumentID: docNew.ID, ContentCode: codeA},
	}
	if err := repo.ReplaceKimContentElements(ctx, pool, year1.ID, sortedLinks); err != nil {
		t.Fatalf("сохранить связи для проверки кодов ФОП: %v", err)
	}
	fopCodes, err := repo.ListKimFopCodes(ctx, pool, &year1.ID)
	if err != nil {
		t.Fatalf("получить коды ФОП номеров КИМ: %v", err)
	}
	if len(fopCodes) != 2 {
		t.Fatalf("кодов ФОП = %d, ожидалось 2: %+v", len(fopCodes), fopCodes)
	}
	if fopCodes[0].KimNumberID != kim1.ID || fopCodes[0].Code != codeA || fopCodes[0].Title != "Натуральные числа (новая)" {
		t.Fatalf("первый код ФОП = %+v", fopCodes[0])
	}
	if fopCodes[1].KimNumberID != kim1.ID || fopCodes[1].Code != codeB || fopCodes[1].Title != "Дроби (новая)" {
		t.Fatalf("второй код ФОП = %+v", fopCodes[1])
	}
	hierarchy := fopCodes[0].Hierarchy
	if len(hierarchy) != 3 || hierarchy[0].ID != newRootID || hierarchy[0].NodeType != FopNodeChapter ||
		hierarchy[0].Code != codeRoot || hierarchy[0].Title != "Глава новая" || hierarchy[0].Depth != 0 || hierarchy[0].IsTarget ||
		hierarchy[1].Code != codeA || hierarchy[1].Title != "Натуральные числа (новая)" || hierarchy[1].NodeType != FopNodeSection ||
		hierarchy[1].Depth != 1 || !hierarchy[1].IsTarget ||
		hierarchy[2].NodeType != FopNodeParagraph || hierarchy[2].Text != "Определение натуральных чисел" ||
		hierarchy[2].Depth != 2 || hierarchy[2].IsTarget {
		t.Fatalf("иерархия первого кода ФОП = %+v", hierarchy)
	}
}
