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
	defer pool.Close()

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
	topic := createTopic(t, ctx, service, exam.ID, nil, "blocker", "Тема")
	createTask(t, ctx, service, year.ID, kim.ID, topic.ID, "Задание $1+1$")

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
}
