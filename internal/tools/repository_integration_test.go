package tools

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

func TestDrawingRepositoryIntegration(t *testing.T) {
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL, 0, 2)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
	})

	if _, err := pool.Exec(ctx, `DELETE FROM tools.drawings`); err != nil {
		t.Fatalf("очистить рисунки: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM tools.drawings`)
	})

	repo := NewPgDrawingRepository()
	id := uuid.Must(uuid.NewV7())
	author := uuid.Must(uuid.NewV7())
	drawing := &Drawing{
		ID:         id,
		StorageKey: "drawings/" + id.String() + ".svg",
		TaskText:   "Дан треугольник ABC",
		SourceMP:   "beginfig(1); endfig;",
		SVGSize:    512,
		CreatedBy:  &author,
		CreatedAt:  time.Now().UTC().Truncate(time.Microsecond),
	}

	if err := repo.CreateDrawing(ctx, pool, drawing); err != nil {
		t.Fatalf("сохранить рисунок: %v", err)
	}

	stored, err := repo.GetDrawing(ctx, pool, id)
	if err != nil {
		t.Fatalf("прочитать рисунок: %v", err)
	}
	if stored.StorageKey != drawing.StorageKey || stored.TaskText != drawing.TaskText || stored.SourceMP != drawing.SourceMP || stored.SVGSize != drawing.SVGSize {
		t.Fatalf("рисунок = %+v", stored)
	}
	if stored.CreatedBy == nil || *stored.CreatedBy != author {
		t.Fatalf("автор = %v", stored.CreatedBy)
	}

	byKey, err := repo.GetDrawingByKey(ctx, pool, drawing.StorageKey)
	if err != nil {
		t.Fatalf("прочитать рисунок по ключу: %v", err)
	}
	if byKey.ID != id {
		t.Fatalf("идентификатор по ключу = %s", byKey.ID)
	}

	if err := repo.DeleteDrawing(ctx, pool, id); err != nil {
		t.Fatalf("удалить рисунок: %v", err)
	}

	if _, err := repo.GetDrawing(ctx, pool, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ожидалась ошибка ErrNotFound, получено %v", err)
	}

	// Повторное удаление идемпотентно: сервис удаляет объект и запись
	// независимо, поэтому отсутствие записи не считается ошибкой.
	if err := repo.DeleteDrawing(ctx, pool, id); err != nil {
		t.Fatalf("повторное удаление: %v", err)
	}

	// Обезличивание автора отвязывает рисунок, но не удаляет его.
	anonymized := &Drawing{
		ID:         uuid.Must(uuid.NewV7()),
		StorageKey: "drawings/" + uuid.Must(uuid.NewV7()).String() + ".svg",
		TaskText:   "условие",
		SourceMP:   "beginfig(1); endfig;",
		SVGSize:    10,
		CreatedBy:  &author,
		CreatedAt:  time.Now().UTC(),
	}
	if err := repo.CreateDrawing(ctx, pool, anonymized); err != nil {
		t.Fatalf("сохранить рисунок: %v", err)
	}
	if err := repo.ClearDrawingAuthor(ctx, pool, author); err != nil {
		t.Fatalf("отвязать автора: %v", err)
	}
	cleared, err := repo.GetDrawing(ctx, pool, anonymized.ID)
	if err != nil {
		t.Fatalf("прочитать рисунок: %v", err)
	}
	if cleared.CreatedBy != nil {
		t.Fatalf("автор не обнулён: %v", cleared.CreatedBy)
	}
}
