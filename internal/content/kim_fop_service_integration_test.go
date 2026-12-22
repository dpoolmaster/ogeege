package content

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

type kimFopIntegrationFixture struct {
	ctx       context.Context
	repo      *PgRepository
	service   *Service
	pool      *pgxpool.Pool
	year2027  *ExamYear
	year2028  *ExamYear
	docOld    *FopDocument
	docNew    *FopDocument
	codeA     string
	codeB     string
	documents []*FopDocument
}

func setupKimFopIntegration(t *testing.T) *kimFopIntegrationFixture {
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
	now := time.Now().UTC()
	prefix := "kim-fop-svc-" + uuid.Must(uuid.NewV7()).String()
	exam := &Exam{
		ID: uuid.Must(uuid.NewV7()), Code: prefix,
		Title: "Связи КИМ и ФОП", Subject: "math", Status: StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	year2027 := &ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027, DurationMinutes: 235, Status: StatusDraft, CreatedAt: now, UpdatedAt: now}
	year2028 := &ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2028, DurationMinutes: 235, Status: StatusDraft, CreatedAt: now, UpdatedAt: now}
	docOld := &FopDocument{
		ID: uuid.Must(uuid.NewV7()), OrderNumber: prefix,
		OrderDate:    time.Date(2023, 5, 18, 0, 0, 0, 0, time.UTC),
		RevisionDate: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC),
		SourceFile:   "old.pdf", SourceTitle: "Старая", TotalPages: 10, CreatedAt: now, UpdatedAt: now,
	}
	docNew := &FopDocument{
		ID: uuid.Must(uuid.NewV7()), OrderNumber: prefix,
		OrderDate:    time.Date(2023, 5, 18, 0, 0, 0, 0, time.UTC),
		RevisionDate: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC),
		SourceFile:   "new.pdf", SourceTitle: "Новая", TotalPages: 10, CreatedAt: now.Add(time.Minute), UpdatedAt: now,
	}
	fixture := &kimFopIntegrationFixture{
		ctx: ctx, repo: repo, service: service, pool: pool,
		year2027: year2027, year2028: year2028,
		docOld: docOld, docNew: docNew,
		codeA: prefix + ".1", codeB: prefix + ".2",
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.kim_content_elements WHERE exam_year_id IN ($1, $2)`, year2027.ID, year2028.ID)
		for _, document := range fixture.documents {
			_, _ = pool.Exec(context.Background(), `DELETE FROM content.fop_documents WHERE id = $1`, document.ID)
		}
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exam_years WHERE exam_id = $1`, exam.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exams WHERE id = $1`, exam.ID)
	})

	if err := repo.CreateExam(ctx, pool, exam); err != nil {
		t.Fatalf("создать трек: %v", err)
	}
	for _, year := range []*ExamYear{year2027, year2028} {
		if err := repo.CreateExamYear(ctx, pool, year); err != nil {
			t.Fatalf("создать учебный год: %v", err)
		}
		for _, number := range []int{1, 2} {
			kim := &KimNumber{
				ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Number: number, Part: 1,
				AnswerType: AnswerTypeShort, MaxPrimaryScore: 1, CreatedAt: now, UpdatedAt: now,
			}
			if err := repo.CreateKimNumber(ctx, pool, kim); err != nil {
				t.Fatalf("создать номер КИМ: %v", err)
			}
		}
	}
	fixture.addFopDocument(t, docOld, now)

	return fixture
}

func (f *kimFopIntegrationFixture) addFopDocument(t *testing.T, document *FopDocument, now time.Time) {
	t.Helper()
	if err := f.repo.CreateFopDocument(f.ctx, f.pool, document); err != nil {
		t.Fatalf("создать документ ФОП: %v", err)
	}
	f.documents = append(f.documents, document)
	nodes := []FopNode{
		{ID: uuid.Must(uuid.NewV7()), DocumentID: document.ID, NodeType: FopNodeSection, SourceID: "a", Code: f.codeA, OrderIndex: 1, PageStart: 1, PageEnd: 1, CreatedAt: now, UpdatedAt: now},
		{ID: uuid.Must(uuid.NewV7()), DocumentID: document.ID, NodeType: FopNodeSection, SourceID: "b", Code: f.codeB, OrderIndex: 2, PageStart: 1, PageEnd: 1, CreatedAt: now, UpdatedAt: now},
	}
	if err := f.repo.CreateFopNodes(f.ctx, f.pool, nodes); err != nil {
		t.Fatalf("создать узлы ФОП: %v", err)
	}
}

func kimFopTestFile(t *testing.T, pairs []KimFopLinkPair) []byte {
	t.Helper()
	type item struct {
		TaskNumber  int    `json:"task_number"`
		ContentCode string `json:"content_code"`
	}
	items := make([]item, 0, len(pairs))
	for _, pair := range pairs {
		items = append(items, item{TaskNumber: pair.TaskNumber, ContentCode: pair.ContentCode})
	}
	data, err := json.Marshal(items)
	if err != nil {
		t.Fatalf("сериализовать файл связей: %v", err)
	}
	return data
}

func TestKimFopLinksImportScenarioIntegration(t *testing.T) {
	fixture := setupKimFopIntegration(t)
	validFile := kimFopTestFile(t, []KimFopLinkPair{
		{TaskNumber: 1, ContentCode: fixture.codeA},
		{TaskNumber: 2, ContentCode: fixture.codeB},
	})

	preview, err := fixture.service.PreviewKimFopLinksImport(fixture.ctx, fixture.year2027.ID, "oge-2027-kim-content-codes.json", validFile)
	if err != nil {
		t.Fatalf("предпросмотр: %v", err)
	}
	if len(preview.Errors) != 0 || preview.FopDocument == nil || preview.FopDocument.ID != fixture.docOld.ID {
		t.Fatalf("предпросмотр = %+v", preview)
	}
	if preview.LinkCount != 2 || len(preview.Added) != 2 || len(preview.Removed) != 0 || preview.Unchanged {
		t.Fatalf("различия предпросмотра = %+v", preview)
	}

	result, err := fixture.service.ApplyKimFopLinksImport(fixture.ctx, fixture.year2027.ID, "oge-2027-kim-content-codes.json", validFile, preview.SourceHash, preview.FopDocument.ID)
	if err != nil {
		t.Fatalf("применить: %v", err)
	}
	if result.Unchanged || result.LinkCount != 2 || len(result.Added) != 2 {
		t.Fatalf("результат применения = %+v", result)
	}

	view, err := fixture.service.GetKimFopLinks(fixture.ctx, fixture.year2027.ID)
	if err != nil {
		t.Fatalf("прочитать связи: %v", err)
	}
	if view.FopDocument == nil || view.FopDocument.ID != fixture.docOld.ID || len(view.Links) != 2 {
		t.Fatalf("связи года 2027 = %+v", view)
	}
	if view.Links[0].KimNumber != 1 || view.Links[0].ContentCode != fixture.codeA || view.Links[1].KimNumber != 2 || view.Links[1].ContentCode != fixture.codeB {
		t.Fatalf("состав связей = %+v", view.Links)
	}

	// Повторное применение идентичного снимка не меняет данные.
	firstIDs := make([]uuid.UUID, 0, len(view.Links))
	for _, link := range view.Links {
		firstIDs = append(firstIDs, link.ID)
	}
	identicalPreview, err := fixture.service.PreviewKimFopLinksImport(fixture.ctx, fixture.year2027.ID, "oge-2027-kim-content-codes.json", validFile)
	if err != nil {
		t.Fatalf("предпросмотр идентичного снимка: %v", err)
	}
	if !identicalPreview.Unchanged || identicalPreview.FopDocument.ID != fixture.docOld.ID {
		t.Fatalf("идентичный предпросмотр = %+v", identicalPreview)
	}
	identicalResult, err := fixture.service.ApplyKimFopLinksImport(fixture.ctx, fixture.year2027.ID, "oge-2027-kim-content-codes.json", validFile, identicalPreview.SourceHash, fixture.docOld.ID)
	if err != nil {
		t.Fatalf("повторно применить: %v", err)
	}
	if !identicalResult.Unchanged {
		t.Fatalf("результат идентичного применения = %+v", identicalResult)
	}
	afterIdentical, err := fixture.service.GetKimFopLinks(fixture.ctx, fixture.year2027.ID)
	if err != nil {
		t.Fatalf("прочитать связи после идентичного применения: %v", err)
	}
	for index, link := range afterIdentical.Links {
		if link.ID != firstIDs[index] {
			t.Fatal("идентичное применение заменило связи")
		}
	}

	// Появление новой редакции ФОП не меняет зафиксированную редакцию связей.
	fixture.addFopDocument(t, fixture.docNew, time.Now().UTC())
	view, err = fixture.service.GetKimFopLinks(fixture.ctx, fixture.year2027.ID)
	if err != nil {
		t.Fatalf("прочитать связи после новой редакции: %v", err)
	}
	if view.FopDocument == nil || view.FopDocument.ID != fixture.docOld.ID {
		t.Fatalf("редакция связей изменилась: %+v", view.FopDocument)
	}

	// Связи другого года независимы.
	otherFile := kimFopTestFile(t, []KimFopLinkPair{{TaskNumber: 1, ContentCode: fixture.codeA}})
	otherPreview, err := fixture.service.PreviewKimFopLinksImport(fixture.ctx, fixture.year2028.ID, "oge-2028-codes.json", otherFile)
	if err != nil {
		t.Fatalf("предпросмотр года 2028: %v", err)
	}
	if otherPreview.FopDocument == nil || otherPreview.FopDocument.ID != fixture.docNew.ID {
		t.Fatalf("для года 2028 должна выбраться свежая редакция: %+v", otherPreview.FopDocument)
	}
	if _, err := fixture.service.ApplyKimFopLinksImport(fixture.ctx, fixture.year2028.ID, "oge-2028-codes.json", otherFile, otherPreview.SourceHash, otherPreview.FopDocument.ID); err != nil {
		t.Fatalf("применить год 2028: %v", err)
	}
	view2027, err := fixture.service.GetKimFopLinks(fixture.ctx, fixture.year2027.ID)
	if err != nil || len(view2027.Links) != 2 {
		t.Fatalf("связи года 2027 изменились: %+v, ошибка %v", view2027, err)
	}

	// Замена снимка года: старые связи удаляются, другие годы не меняются.
	replacementFile := kimFopTestFile(t, []KimFopLinkPair{{TaskNumber: 2, ContentCode: fixture.codeA}})
	replacementPreview, err := fixture.service.PreviewKimFopLinksImport(fixture.ctx, fixture.year2027.ID, "oge-2027-new.json", replacementFile)
	if err != nil {
		t.Fatalf("предпросмотр замены: %v", err)
	}
	if len(replacementPreview.Added) != 1 || len(replacementPreview.Removed) != 2 {
		t.Fatalf("различия замены = %+v", replacementPreview)
	}
	replacementResult, err := fixture.service.ApplyKimFopLinksImport(fixture.ctx, fixture.year2027.ID, "oge-2027-new.json", replacementFile, replacementPreview.SourceHash, replacementPreview.FopDocument.ID)
	if err != nil {
		t.Fatalf("применить замену: %v", err)
	}
	if replacementResult.LinkCount != 1 || len(replacementResult.Added) != 1 || len(replacementResult.Removed) != 2 {
		t.Fatalf("результат замены = %+v", replacementResult)
	}
	afterReplacement, err := fixture.service.GetKimFopLinks(fixture.ctx, fixture.year2027.ID)
	if err != nil || len(afterReplacement.Links) != 1 || afterReplacement.Links[0].KimNumber != 2 || afterReplacement.Links[0].ContentCode != fixture.codeA {
		t.Fatalf("связи после замены = %+v, ошибка %v", afterReplacement, err)
	}
	afterOther, err := fixture.service.GetKimFopLinks(fixture.ctx, fixture.year2028.ID)
	if err != nil || len(afterOther.Links) != 1 || afterOther.Links[0].ContentCode != fixture.codeA {
		t.Fatalf("связи года 2028 изменились: %+v, ошибка %v", afterOther, err)
	}

	// Ошибка валидации в предпросмотре не меняет сохранённые связи.
	invalidFile := kimFopTestFile(t, []KimFopLinkPair{{TaskNumber: 99, ContentCode: fixture.codeA}})
	invalidPreview, err := fixture.service.PreviewKimFopLinksImport(fixture.ctx, fixture.year2027.ID, "oge-2027-bad.json", invalidFile)
	if err != nil {
		t.Fatalf("предпросмотр неверного файла: %v", err)
	}
	if len(invalidPreview.Errors) == 0 || invalidPreview.FopDocument == nil {
		t.Fatalf("предпросмотр неверного файла = %+v", invalidPreview)
	}
	afterInvalid, err := fixture.service.GetKimFopLinks(fixture.ctx, fixture.year2027.ID)
	if err != nil || len(afterInvalid.Links) != 1 || afterInvalid.Links[0].ContentCode != fixture.codeA {
		t.Fatalf("неверный предпросмотр изменил связи: %+v, ошибка %v", afterInvalid, err)
	}
}

func TestKimFopLinksApplyPreviewConflictIntegration(t *testing.T) {
	fixture := setupKimFopIntegration(t)
	file := kimFopTestFile(t, []KimFopLinkPair{{TaskNumber: 1, ContentCode: fixture.codeA}})
	preview, err := fixture.service.PreviewKimFopLinksImport(fixture.ctx, fixture.year2027.ID, "oge-2027-codes.json", file)
	if err != nil {
		t.Fatalf("предпросмотр: %v", err)
	}
	if preview.FopDocument == nil || preview.FopDocument.ID != fixture.docOld.ID {
		t.Fatalf("редакция предпросмотра = %+v", preview.FopDocument)
	}

	// После предпросмотра появилась новая редакция с тем же кодом.
	fixture.addFopDocument(t, fixture.docNew, time.Now().UTC())

	_, err = fixture.service.ApplyKimFopLinksImport(fixture.ctx, fixture.year2027.ID, "oge-2027-codes.json", file, preview.SourceHash, preview.FopDocument.ID)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("ожидался конфликт из-за смены редакции, получено %v", err)
	}
	end, err := fixture.service.GetKimFopLinks(fixture.ctx, fixture.year2027.ID)
	if err != nil {
		t.Fatalf("прочитать связи: %v", err)
	}
	if len(end.Links) != 0 {
		t.Fatalf("конфликт не должен записывать связи: %+v", end.Links)
	}
}
