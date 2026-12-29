package content

import (
	"context"
	"math/rand"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
)

func TestTaskChangesRepositoryIntegration(t *testing.T) {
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

	repo := NewPgRepository()
	service := NewService(repo, tx, txOnly{tx: tx}, clock.New(), rand.New(rand.NewSource(1)), discardLogger())
	exam := createExam(t, ctx, service, "it_changes_"+uuid.Must(uuid.NewV7()).String())
	year := createYear(t, ctx, service, exam.ID)
	kim := createKim(t, ctx, service, year.ID, 1, 1, AnswerTypeShort, 1)
	topic := createNestedTopic(t, ctx, service, exam.ID, "changes", "История")
	task := createTask(t, ctx, service, year.ID, kim.ID, topic.ID, "Задание с историей")

	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	insertedIDs := make(map[uuid.UUID]struct{})
	for index := 0; index < 15; index++ {
		id, err := ids.New()
		if err != nil {
			t.Fatalf("идентификатор записи: %v", err)
		}
		insertedIDs[id] = struct{}{}
		change := &TaskChange{
			ID: id, TaskID: task.ID, ActorID: uuid.Must(uuid.NewV7()), ActorRole: "methodist",
			Action:    TaskChangeUpdate,
			Changes:   []TaskChangeField{{Field: "statement_md", Label: "Условие", Before: "Было", After: "Стало"}},
			CreatedAt: base.Add(time.Duration(index) * time.Minute),
		}
		if err := repo.InsertTaskChange(ctx, tx, change); err != nil {
			t.Fatalf("вставить запись %d: %v", index, err)
		}
	}

	firstPage, err := repo.ListTaskChanges(ctx, tx, task.ID, nil, 10)
	if err != nil {
		t.Fatalf("первая страница: %v", err)
	}
	if len(firstPage) != 10 {
		t.Fatalf("записей на первой странице = %d, ожидалось 10", len(firstPage))
	}
	if !firstPage[0].CreatedAt.Equal(base.Add(14*time.Minute)) || !firstPage[9].CreatedAt.Equal(base.Add(5*time.Minute)) {
		t.Fatalf("порядок первой страницы неверный: первая %s, последняя %s", firstPage[0].CreatedAt, firstPage[9].CreatedAt)
	}
	if len(firstPage[0].Changes) != 1 || firstPage[0].Changes[0].Label != "Условие" ||
		firstPage[0].Changes[0].Before != "Было" || firstPage[0].Changes[0].After != "Стало" {
		t.Fatalf("содержимое записи = %+v", firstPage[0].Changes)
	}
	cursor := TaskChangeCursor{CreatedAt: firstPage[9].CreatedAt, ID: firstPage[9].ID}
	secondPage, err := repo.ListTaskChanges(ctx, tx, task.ID, &cursor, 10)
	if err != nil {
		t.Fatalf("вторая страница: %v", err)
	}
	if len(secondPage) != 5 {
		t.Fatalf("записей на второй странице = %d, ожидалось 5", len(secondPage))
	}
	seen := make(map[uuid.UUID]struct{}, len(firstPage)+len(secondPage))
	for _, change := range append(firstPage, secondPage...) {
		if _, exists := seen[change.ID]; exists {
			t.Fatalf("дубликат записи %s между страницами", change.ID)
		}
		seen[change.ID] = struct{}{}
	}
	if len(seen) != len(insertedIDs) {
		t.Fatalf("прочитано записей = %d, вставлено %d", len(seen), len(insertedIDs))
	}

	if err := service.DeleteTask(ctx, task.ID); err != nil {
		t.Fatalf("удалить черновик: %v", err)
	}
	afterDelete, err := repo.ListTaskChanges(ctx, tx, task.ID, nil, 10)
	if err != nil {
		t.Fatalf("история после удаления: %v", err)
	}
	if len(afterDelete) != 0 {
		t.Fatalf("журнал удалённого задания не удалён: %d записей", len(afterDelete))
	}
}
