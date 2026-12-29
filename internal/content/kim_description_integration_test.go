package content

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

func TestKimNumberDescriptionRepositoryIntegration(t *testing.T) {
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
		ID: uuid.Must(uuid.NewV7()), Code: "kim_desc_it_" + uuid.Must(uuid.NewV7()).String(),
		Title: "Описание КИМ", Subject: "math", Status: StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.kim_numbers WHERE exam_year_id IN (SELECT id FROM content.exam_years WHERE exam_id = $1)`, exam.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exam_years WHERE exam_id = $1`, exam.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exams WHERE id = $1`, exam.ID)
	})

	if err := repo.CreateExam(ctx, pool, exam); err != nil {
		t.Fatalf("создать трек: %v", err)
	}
	year := &ExamYear{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027,
		DurationMinutes: 235, Status: StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.CreateExamYear(ctx, pool, year); err != nil {
		t.Fatalf("создать учебный год: %v", err)
	}
	kim := &KimNumber{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Number: 1, Part: 1,
		AnswerType: AnswerTypeShort, MaxPrimaryScore: 1, Title: "Заголовок",
		Description: "Методическое описание", CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.CreateKimNumber(ctx, pool, kim); err != nil {
		t.Fatalf("создать номер КИМ: %v", err)
	}
	loaded, err := repo.GetKimNumber(ctx, pool, kim.ID)
	if err != nil || loaded.Description != "Методическое описание" || loaded.Title != "Заголовок" {
		t.Fatalf("прочитанный номер = %+v, ошибка = %v", loaded, err)
	}
	loadedByNumber, err := repo.GetKimNumberByNumber(ctx, pool, year.ID, kim.Number)
	if err != nil || loadedByNumber.Description != "Методическое описание" {
		t.Fatalf("номер по номеру = %+v, ошибка = %v", loadedByNumber, err)
	}
	listed, err := repo.ListKimNumbers(ctx, pool, KimNumberFilter{ExamYearID: &year.ID, Limit: 10})
	if err != nil || len(listed) != 1 || listed[0].Description != "Методическое описание" {
		t.Fatalf("список = %+v, ошибка = %v", listed, err)
	}

	if err := repo.UpdateKimNumberDescription(ctx, pool, kim.ID, "", now.Add(time.Minute)); err != nil {
		t.Fatalf("очистить описание: %v", err)
	}
	var description *string
	if err := pool.QueryRow(ctx, `SELECT description FROM content.kim_numbers WHERE id = $1`, kim.ID).Scan(&description); err != nil {
		t.Fatalf("прочитать сырое описание: %v", err)
	}
	if description != nil {
		t.Fatalf("пустое описание сохранено не как NULL: %q", *description)
	}
	loaded, err = repo.GetKimNumber(ctx, pool, kim.ID)
	if err != nil || loaded.Description != "" {
		t.Fatalf("номер после очистки = %+v, ошибка = %v", loaded, err)
	}

	loaded.Description = "Новое описание"
	loaded.UpdatedAt = now.Add(2 * time.Minute)
	if err := repo.UpdateKimNumber(ctx, pool, loaded); err != nil {
		t.Fatalf("обновить номер КИМ: %v", err)
	}
	updated, err := repo.GetKimNumber(ctx, pool, kim.ID)
	if err != nil || updated.Description != "Новое описание" {
		t.Fatalf("номер после обновления = %+v, ошибка = %v", updated, err)
	}

	updated.Description = ""
	if err := repo.UpdateKimNumber(ctx, pool, updated); err != nil {
		t.Fatalf("обновить номер КИМ пустым описанием: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT description FROM content.kim_numbers WHERE id = $1`, kim.ID).Scan(&description); err != nil {
		t.Fatalf("прочитать сырое описание после полного обновления: %v", err)
	}
	if description != nil {
		t.Fatalf("пустое описание при полном обновлении сохранено не как NULL: %q", *description)
	}
}
