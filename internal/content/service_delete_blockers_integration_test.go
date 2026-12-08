package content

import (
	"context"
	"errors"
	"math/rand"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func TestDeleteBlockersIntegration(t *testing.T) {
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

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("начать транзакцию: %v", err)
	}
	defer func() {
		_ = tx.Rollback(context.Background())
	}()

	service := NewService(NewPgRepository(), tx, txOnly{tx: tx}, clock.New(), rand.New(rand.NewSource(1)), discardLogger())

	exam, err := service.CreateExam(ctx, ExamInput{Code: "del_" + uuid.Must(uuid.NewV7()).String(), Title: "Черновик", Subject: "math"})
	if err != nil {
		t.Fatalf("создать трек: %v", err)
	}
	year, err := service.CreateExamYear(ctx, ExamYearInput{ExamID: exam.ID, Year: 2026, DurationMinutes: 235})
	if err != nil {
		t.Fatalf("создать учебный год: %v", err)
	}
	kim := createKim(t, ctx, service, year.ID, 1, 1, AnswerTypeShort, 1)
	topic := createNestedTopic(t, ctx, service, exam.ID, "blocker", "Тема")
	task := createTask(t, ctx, service, year.ID, kim.ID, topic.ID, "Задание $1+1$")

	assertBlocked := func(name string, err error) {
		t.Helper()
		var conflict *DeleteConflictError
		if !errors.As(err, &conflict) {
			t.Fatalf("%s: ожидался конфликт со связанными данными, получено %v", name, err)
		}
		found := false
		for _, item := range conflict.Related {
			if item.Kind == RelatedTasks && item.Count > 0 {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: связанные данные = %+v", name, conflict.Related)
		}
	}

	assertBlocked("трек", service.DeleteExam(ctx, exam.ID))
	assertBlocked("учебный год", service.DeleteExamYear(ctx, year.ID))
	assertBlocked("номер КИМ", service.DeleteKimNumber(ctx, kim.ID))
	assertBlocked("тема", service.DeleteTopic(ctx, topic.ID))

	jobID := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO content.import_jobs (id, kind, exam_year_id, status) VALUES ($1, 'fipi_scan', $2, 'completed')`, jobID, year.ID); err != nil {
		t.Fatalf("создать работу импорта: %v", err)
	}
	itemID := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO content.import_items (id, job_id, exam_year_id, source, external_id, status, task_id) VALUES ($1, $2, $3, 'fipi', $4, 'imported', $5)`, itemID, jobID, year.ID, itemID.String(), task.ID); err != nil {
		t.Fatalf("создать элемент импорта: %v", err)
	}

	err = service.DeleteTask(ctx, task.ID)
	var conflict *DeleteConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("элемент импорта не заблокировал удаление задания: %v", err)
	}
	found := false
	for _, item := range conflict.Related {
		if item.Kind == RelatedImportItems && item.Count > 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("связанные данные = %+v", conflict.Related)
	}
}
