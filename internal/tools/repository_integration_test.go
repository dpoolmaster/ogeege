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
		Kind:       KindGeometry,
		Caption:    DefaultCaption,
		Source:     SourceTask,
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
	if stored.Kind != KindGeometry || stored.Caption != DefaultCaption || stored.Source != SourceTask {
		t.Fatalf("вид, подпись и источник = %+v", stored)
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
		Kind:       KindGeometry,
		Caption:    DefaultCaption,
		Source:     SourceTask,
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

func TestDrawingRepositoryListIntegration(t *testing.T) {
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
	base := time.Now().UTC().Truncate(time.Microsecond)
	first := uuid.Must(uuid.NewV7())
	second := uuid.Must(uuid.NewV7())
	for i, id := range []uuid.UUID{first, second} {
		source := SourceTask
		if i == 1 {
			source = SourceTheory
		}
		drawing := &Drawing{
			ID:         id,
			StorageKey: "drawings/" + id.String() + ".svg",
			TaskText:   "условие " + id.String(),
			Kind:       KindGeometry,
			Caption:    DefaultCaption,
			Source:     source,
			SourceMP:   "beginfig(1); endfig;",
			SVGSize:    10,
			CreatedAt:  base.Add(time.Duration(i) * time.Minute),
		}
		if err := repo.CreateDrawing(ctx, pool, drawing); err != nil {
			t.Fatalf("сохранить рисунок: %v", err)
		}
	}

	total, err := repo.CountDrawings(ctx, pool, "")
	if err != nil {
		t.Fatalf("посчитать рисунки: %v", err)
	}
	if total != 2 {
		t.Fatalf("всего = %d", total)
	}

	page, err := repo.ListDrawingsPage(ctx, pool, "", 1, 0)
	if err != nil {
		t.Fatalf("прочитать страницу: %v", err)
	}
	if len(page) != 1 || page[0].ID != second {
		t.Fatalf("страница = %+v", page)
	}

	next, err := repo.ListDrawingsPage(ctx, pool, "", 1, 1)
	if err != nil {
		t.Fatalf("прочитать вторую страницу: %v", err)
	}
	if len(next) != 1 || next[0].ID != first {
		t.Fatalf("вторая страница = %+v", next)
	}

	theoryTotal, err := repo.CountDrawings(ctx, pool, SourceTheory)
	if err != nil {
		t.Fatalf("посчитать рисунки теории: %v", err)
	}
	if theoryTotal != 1 {
		t.Fatalf("рисунков теории = %d", theoryTotal)
	}
	theoryPage, err := repo.ListDrawingsPage(ctx, pool, SourceTheory, 10, 0)
	if err != nil {
		t.Fatalf("прочитать рисунки теории: %v", err)
	}
	if len(theoryPage) != 1 || theoryPage[0].ID != second {
		t.Fatalf("рисунки теории = %+v", theoryPage)
	}
}
