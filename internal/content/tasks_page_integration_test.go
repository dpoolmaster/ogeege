package content

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func TestListTasksPageIntegration(t *testing.T) {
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

	service := NewService(NewPgRepository(), tx, txOnly{tx: tx}, clock.New(), nil, discardLogger())
	exam := createExam(t, ctx, service, "it_tasks_page_"+uuid.Must(uuid.NewV7()).String())
	year := createYear(t, ctx, service, exam.ID)
	topic := createNestedTopic(t, ctx, service, exam.ID, "page", "Пагинация")
	mainKim := createKim(t, ctx, service, year.ID, 1, 1, AnswerTypeShort, 1)
	otherKim := createKim(t, ctx, service, year.ID, 2, 1, AnswerTypeShort, 1)

	const mainCount = 12
	const otherCount = 3
	for i := 0; i < mainCount; i++ {
		createTask(t, ctx, service, year.ID, mainKim.ID, topic.ID, fmt.Sprintf("Основное задание %d", i))
	}
	for i := 0; i < otherCount; i++ {
		createTask(t, ctx, service, year.ID, otherKim.ID, topic.ID, fmt.Sprintf("Другое задание %d", i))
	}

	total := mainCount + otherCount
	pageOne, count, err := service.ListTasksPage(ctx, TaskFilter{ExamYearID: &year.ID, Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("первая страница: %v", err)
	}
	if count != total {
		t.Fatalf("всего = %d, ожидалось %d", count, total)
	}
	if len(pageOne) != 10 {
		t.Fatalf("записей на первой странице = %d, ожидалось 10", len(pageOne))
	}

	pageTwo, count, err := service.ListTasksPage(ctx, TaskFilter{ExamYearID: &year.ID, Page: 2, PageSize: 10})
	if err != nil {
		t.Fatalf("вторая страница: %v", err)
	}
	if count != total {
		t.Fatalf("всего = %d, ожидалось %d", count, total)
	}
	if len(pageTwo) != total-10 {
		t.Fatalf("записей на второй странице = %d, ожидалось %d", len(pageTwo), total-10)
	}

	seen := make(map[uuid.UUID]bool, len(pageOne)+len(pageTwo))
	for _, task := range append(pageOne, pageTwo...) {
		if seen[task.ID] {
			t.Fatalf("задание %s повторяется на страницах", task.ID)
		}
		seen[task.ID] = true
	}
	if len(seen) != total {
		t.Fatalf("уникальных заданий = %d, ожидалось %d", len(seen), total)
	}

	empty, count, err := service.ListTasksPage(ctx, TaskFilter{ExamYearID: &year.ID, Page: 3, PageSize: 10})
	if err != nil {
		t.Fatalf("страница вне диапазона: %v", err)
	}
	if count != total {
		t.Fatalf("всего на пустой странице = %d, ожидалось %d", count, total)
	}
	if len(empty) != 0 {
		t.Fatalf("записей вне диапазона = %d, ожидалось 0", len(empty))
	}

	filtered, count, err := service.ListTasksPage(ctx, TaskFilter{ExamYearID: &year.ID, KimNumberID: &otherKim.ID, Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("страница с фильтром: %v", err)
	}
	if count != otherCount {
		t.Fatalf("всего по фильтру = %d, ожидалось %d", count, otherCount)
	}
	if len(filtered) != otherCount {
		t.Fatalf("записей по фильтру = %d, ожидалось %d", len(filtered), otherCount)
	}
	for _, task := range filtered {
		if task.KimNumberID != otherKim.ID {
			t.Fatalf("задание %s не относится к фильтру", task.ID)
		}
	}

	singleID := filtered[0].ID
	single, count, err := service.ListTasksPage(ctx, TaskFilter{TaskID: &singleID, Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("страница по ID задания: %v", err)
	}
	if count != 1 || len(single) != 1 || single[0].ID != singleID {
		t.Fatalf("по ID задания получено: count = %d, items = %+v", count, single)
	}
}
