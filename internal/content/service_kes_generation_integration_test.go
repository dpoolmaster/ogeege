package content

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func TestKesTopicGenerationIntegration(t *testing.T) {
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
	exam := &Exam{
		ID: uuid.Must(uuid.NewV7()), Code: "kes_generation_" + uuid.Must(uuid.NewV7()).String(),
		Title: "Тест", Subject: "math", Status: StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	year1 := &ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2025, DurationMinutes: 235, Status: StatusDraft, CreatedAt: now, UpdatedAt: now}
	year2 := &ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2026, DurationMinutes: 235, Status: StatusDraft, CreatedAt: now, UpdatedAt: now}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.kes_elements WHERE codifier_id IN (SELECT id FROM content.kes_codifiers WHERE exam_year_id IN ($1, $2))`, year1.ID, year2.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.kes_codifiers WHERE exam_year_id IN ($1, $2)`, year1.ID, year2.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.topics WHERE exam_id = $1`, exam.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exam_years WHERE exam_id = $1`, exam.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exams WHERE id = $1`, exam.ID)
	})

	if err := repo.CreateExam(ctx, pool, exam); err != nil {
		t.Fatalf("создать трек: %v", err)
	}
	if err := repo.CreateExamYear(ctx, pool, year1); err != nil {
		t.Fatalf("создать год 1: %v", err)
	}
	if err := repo.CreateExamYear(ctx, pool, year2); err != nil {
		t.Fatalf("создать год 2: %v", err)
	}
	manualTopic := &Topic{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: "manual", Title: "Ручная тема",
		OrderIndex: 10, NodeType: NodeTopic, CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.CreateTopic(ctx, pool, manualTopic); err != nil {
		t.Fatalf("создать ручную тему: %v", err)
	}

	codifier1 := &KesCodifier{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year1.ID, Source: "bank",
		SourceHash: []byte("year1"), FetchedAt: now, CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.CreateKesCodifier(ctx, pool, codifier1); err != nil {
		t.Fatalf("создать снимок года 1: %v", err)
	}
	section1 := uuid.Must(uuid.NewV7())
	child11 := uuid.Must(uuid.NewV7())
	child12 := uuid.Must(uuid.NewV7())
	removedElement := uuid.Must(uuid.NewV7())
	excludedElement := uuid.Must(uuid.NewV7())
	elements1 := []KesElement{
		{ID: section1, CodifierID: codifier1.ID, Code: "1", Title: "Числа", OrderIndex: 0, Included: true, CreatedAt: now, UpdatedAt: now},
		{ID: child11, CodifierID: codifier1.ID, ParentID: &section1, Code: "1.1", Title: "Натуральные", OrderIndex: 1, Included: true, CreatedAt: now, UpdatedAt: now},
		{ID: child12, CodifierID: codifier1.ID, ParentID: &section1, Code: "1.2", Title: "Дроби", OrderIndex: 2, Included: true, CreatedAt: now, UpdatedAt: now},
		{ID: removedElement, CodifierID: codifier1.ID, Code: "2", Title: "Удалено", OrderIndex: 3, Included: true, CreatedAt: now, UpdatedAt: now},
		{ID: excludedElement, CodifierID: codifier1.ID, Code: "3", Title: "Исключено", OrderIndex: 4, Included: false, CreatedAt: now, UpdatedAt: now},
	}
	if err := repo.UpsertKesElements(ctx, pool, elements1); err != nil {
		t.Fatalf("сохранить элементы года 1: %v", err)
	}
	if err := repo.MarkKesElementsRemoved(ctx, pool, codifier1.ID, []string{"1", "1.1", "1.2", "3"}, now); err != nil {
		t.Fatalf("удалить элемент 2: %v", err)
	}
	if err := repo.SetKesElementTopic(ctx, pool, child12, &manualTopic.ID, now); err != nil {
		t.Fatalf("привязать элемент 1.2 вручную: %v", err)
	}

	preview, err := service.PreviewKesTopicGeneration(ctx, year1.ID)
	if err != nil {
		t.Fatalf("предпросмотр года 1: %v", err)
	}
	if got := creationCodes(preview.Create); !equalCodes(got, []string{"1", "1.1", "1.2"}) {
		t.Fatalf("создаваемые темы = %v", got)
	}
	if len(preview.Skipped) != 0 || preview.BindingCount != 2 {
		t.Fatalf("предпросмотр = %+v", preview)
	}

	result, err := service.ApplyKesTopicGeneration(ctx, year1.ID)
	if err != nil {
		t.Fatalf("применить генерацию года 1: %v", err)
	}
	if result.Created != 3 || result.Bound != 2 || result.Skipped != 0 {
		t.Fatalf("результат года 1 = %+v", result)
	}

	topic1 := mustTopicByCode(t, ctx, repo, pool, exam.ID, "1")
	topic11 := mustTopicByCode(t, ctx, repo, pool, exam.ID, "1.1")
	topic12 := mustTopicByCode(t, ctx, repo, pool, exam.ID, "1.2")
	if topic1.ParentID != nil || topic1.Title != "Числа" {
		t.Fatalf("тема 1 = %+v", topic1)
	}
	if topic1.NodeType != NodeSection || topic11.NodeType != NodeTopic || topic12.NodeType != NodeTopic {
		t.Fatalf("типы узлов = %q/%q/%q", topic1.NodeType, topic11.NodeType, topic12.NodeType)
	}
	if topic11.ParentID == nil || *topic11.ParentID != topic1.ID || topic11.Title != "Натуральные" {
		t.Fatalf("тема 1.1 = %+v", topic11)
	}
	if topic12.ParentID == nil || *topic12.ParentID != topic1.ID || topic12.Title != "Дроби" {
		t.Fatalf("тема 1.2 = %+v", topic12)
	}
	assertElementTopic(t, ctx, repo, pool, section1, topic1.ID)
	assertElementTopic(t, ctx, repo, pool, child11, topic11.ID)
	assertElementTopic(t, ctx, repo, pool, child12, manualTopic.ID)
	if _, err := repo.GetTopicByCode(ctx, pool, exam.ID, "2"); err != ErrNotFound {
		t.Fatalf("тема удалённого элемента: %v", err)
	}
	if _, err := repo.GetTopicByCode(ctx, pool, exam.ID, "3"); err != ErrNotFound {
		t.Fatalf("тема исключённого элемента: %v", err)
	}

	repeatPreview, err := service.PreviewKesTopicGeneration(ctx, year1.ID)
	if err != nil {
		t.Fatalf("повторный предпросмотр: %v", err)
	}
	if len(repeatPreview.Create) != 0 || repeatPreview.BindingCount != 0 || !equalCodes(repeatPreview.Skipped, []string{"1", "1.1", "1.2"}) {
		t.Fatalf("повторный предпросмотр = %+v", repeatPreview)
	}
	repeatResult, err := service.ApplyKesTopicGeneration(ctx, year1.ID)
	if err != nil {
		t.Fatalf("повторная генерация: %v", err)
	}
	if repeatResult.Created != 0 || repeatResult.Bound != 0 || repeatResult.Skipped != 3 {
		t.Fatalf("повторный результат = %+v", repeatResult)
	}
	storedTopic1 := mustTopicByCode(t, ctx, repo, pool, exam.ID, "1")
	if storedTopic1.ID != topic1.ID || storedTopic1.Title != "Числа" || storedTopic1.OrderIndex != 0 {
		t.Fatalf("тема 1 изменилась: %+v", storedTopic1)
	}

	codifier2 := &KesCodifier{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year2.ID, Source: "bank",
		SourceHash: []byte("year2"), FetchedAt: now, CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.CreateKesCodifier(ctx, pool, codifier2); err != nil {
		t.Fatalf("создать снимок года 2: %v", err)
	}
	section2 := uuid.Must(uuid.NewV7())
	child21 := uuid.Must(uuid.NewV7())
	child24 := uuid.Must(uuid.NewV7())
	elements2 := []KesElement{
		{ID: section2, CodifierID: codifier2.ID, Code: "1", Title: "Числа", OrderIndex: 0, Included: true, CreatedAt: now, UpdatedAt: now},
		{ID: child21, CodifierID: codifier2.ID, ParentID: &section2, Code: "1.1", Title: "Натуральные", OrderIndex: 1, Included: true, CreatedAt: now, UpdatedAt: now},
		{ID: child24, CodifierID: codifier2.ID, ParentID: &section2, Code: "1.4", Title: "Проценты", OrderIndex: 2, Included: true, CreatedAt: now, UpdatedAt: now},
	}
	if err := repo.UpsertKesElements(ctx, pool, elements2); err != nil {
		t.Fatalf("сохранить элементы года 2: %v", err)
	}

	year2Preview, err := service.PreviewKesTopicGeneration(ctx, year2.ID)
	if err != nil {
		t.Fatalf("предпросмотр года 2: %v", err)
	}
	if got := creationCodes(year2Preview.Create); !equalCodes(got, []string{"1.4"}) {
		t.Fatalf("создаваемые темы года 2 = %v", got)
	}
	if year2Preview.BindingCount != 3 || !equalCodes(year2Preview.Skipped, []string{"1", "1.1"}) {
		t.Fatalf("предпросмотр года 2 = %+v", year2Preview)
	}
	year2Result, err := service.ApplyKesTopicGeneration(ctx, year2.ID)
	if err != nil {
		t.Fatalf("применить генерацию года 2: %v", err)
	}
	if year2Result.Created != 1 || year2Result.Bound != 3 || year2Result.Skipped != 2 {
		t.Fatalf("результат года 2 = %+v", year2Result)
	}
	topic14 := mustTopicByCode(t, ctx, repo, pool, exam.ID, "1.4")
	if topic14.ParentID == nil || *topic14.ParentID != topic1.ID {
		t.Fatalf("тема 1.4 = %+v", topic14)
	}
	if stored, err := repo.GetTopicByCode(ctx, pool, exam.ID, "1"); err != nil || stored.ID != topic1.ID {
		t.Fatalf("тема 1 года 1 изменилась: %+v, %v", stored, err)
	}
	assertElementTopic(t, ctx, repo, pool, child12, manualTopic.ID)
}

func creationCodes(creations []KesTopicCreation) []string {
	codes := make([]string, 0, len(creations))
	for _, creation := range creations {
		codes = append(codes, creation.Code)
	}

	return codes
}

func equalCodes(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range want {
		if got[index] != want[index] {
			return false
		}
	}

	return true
}

func mustTopicByCode(t *testing.T, ctx context.Context, repo *PgRepository, q db.Querier, examID uuid.UUID, code string) *Topic {
	t.Helper()
	topic, err := repo.GetTopicByCode(ctx, q, examID, code)
	if err != nil {
		t.Fatalf("прочитать тему %s: %v", code, err)
	}

	return topic
}

func assertElementTopic(t *testing.T, ctx context.Context, repo *PgRepository, q db.Querier, elementID, topicID uuid.UUID) {
	t.Helper()
	element, err := repo.GetKesElement(ctx, q, elementID)
	if err != nil {
		t.Fatalf("прочитать элемент %s: %v", elementID, err)
	}
	if element.TopicID == nil || *element.TopicID != topicID {
		t.Fatalf("привязка элемента %s = %v, ожидалась %s", element.Code, element.TopicID, topicID)
	}
}
