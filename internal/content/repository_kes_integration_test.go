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

func TestKesRepositoryIntegration(t *testing.T) {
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
	exam := &Exam{
		ID: uuid.Must(uuid.NewV7()), Code: "kes_it_" + uuid.Must(uuid.NewV7()).String(),
		Title: "Тест", Subject: "math", Status: StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	year := &ExamYear{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2026,
		DurationMinutes: 235, Status: StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	topic := &Topic{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: "1.1", Title: "Тема",
		OrderIndex: 1, NodeType: NodeTopic, CreatedAt: now, UpdatedAt: now,
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.kes_elements WHERE codifier_id IN (SELECT id FROM content.kes_codifiers WHERE exam_year_id = $1)`, year.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.kes_codifiers WHERE exam_year_id = $1`, year.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.topics WHERE exam_id = $1`, exam.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exam_years WHERE exam_id = $1`, exam.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exams WHERE id = $1`, exam.ID)
	})

	if err := repo.CreateExam(ctx, pool, exam); err != nil {
		t.Fatalf("создать трек: %v", err)
	}
	if err := repo.CreateExamYear(ctx, pool, year); err != nil {
		t.Fatalf("создать учебный год: %v", err)
	}
	if err := repo.CreateTopic(ctx, pool, topic); err != nil {
		t.Fatalf("создать тему: %v", err)
	}

	codifier := &KesCodifier{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Source: "bank",
		SourceURL: "https://ege.fipi.ru/bank/index.php?proj=test", SourceHash: []byte("hash"),
		FetchedAt: now, CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.CreateKesCodifier(ctx, pool, codifier); err != nil {
		t.Fatalf("создать снимок: %v", err)
	}
	if _, err := repo.GetKesCodifierByExamYear(ctx, pool, year.ID); err != nil {
		t.Fatalf("прочитать снимок: %v", err)
	}

	sectionID := uuid.Must(uuid.NewV7())
	childID := uuid.Must(uuid.NewV7())
	elements := []KesElement{
		{ID: sectionID, CodifierID: codifier.ID, Code: "1", Title: "Числа", OrderIndex: 0, Included: true, CreatedAt: now, UpdatedAt: now},
		{ID: childID, CodifierID: codifier.ID, ParentID: &sectionID, Code: "1.1", Title: "Натуральные", OrderIndex: 1, Included: true, CreatedAt: now, UpdatedAt: now},
	}
	if err := repo.UpsertKesElements(ctx, pool, elements); err != nil {
		t.Fatalf("сохранить элементы: %v", err)
	}

	loaded, err := repo.ListKesElements(ctx, pool, codifier.ID, false)
	if err != nil {
		t.Fatalf("прочитать элементы: %v", err)
	}
	if len(loaded) != 2 {
		t.Fatalf("элементов = %d", len(loaded))
	}
	byCode, err := repo.GetKesElementByYearCode(ctx, pool, year.ID, "1.1")
	if err != nil || byCode.ID != childID || byCode.ParentID == nil || *byCode.ParentID != sectionID {
		t.Fatalf("элемент 1.1 = %+v, ошибка %v", byCode, err)
	}

	if err := repo.SetKesElementTopic(ctx, pool, childID, &topic.ID, now); err != nil {
		t.Fatalf("привязать тему: %v", err)
	}
	if err := repo.MarkKesElementsRemoved(ctx, pool, codifier.ID, []string{"1"}, now); err != nil {
		t.Fatalf("мягко удалить элементы: %v", err)
	}
	remaining, err := repo.ListKesElements(ctx, pool, codifier.ID, false)
	if err != nil {
		t.Fatalf("прочитать актуальные элементы: %v", err)
	}
	if len(remaining) != 1 || remaining[0].Code != "1" {
		t.Fatalf("актуальные элементы = %+v", remaining)
	}
	removed, err := repo.GetKesElement(ctx, pool, childID)
	if err != nil || removed.RemovedAt == nil || removed.TopicID == nil || *removed.TopicID != topic.ID {
		t.Fatalf("удалённый элемент = %+v, ошибка %v", removed, err)
	}
	if _, err := repo.GetKesElementByYearCode(ctx, pool, year.ID, "1.1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ожидалась ErrNotFound для удалённого элемента, получено %v", err)
	}
}
