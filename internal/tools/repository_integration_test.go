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

	// Тест работает в транзакции с откатом, чтобы не удалять реальные
	// рисунки из общей базы при запуске с TEST_DATABASE_URL.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("начать транзакцию: %v", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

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
		Scene:      mustScene(t),
	}

	if err := repo.CreateDrawing(ctx, tx, drawing); err != nil {
		t.Fatalf("сохранить рисунок: %v", err)
	}

	stored, err := repo.GetDrawing(ctx, tx, id)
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
	if stored.Scene == nil || stored.Scene.Version != SceneVersion || len(stored.Scene.Items) != 2 || stored.Scene.Canvas.Width != 320 {
		t.Fatalf("сцена = %+v", stored.Scene)
	}

	byKey, err := repo.GetDrawingByKey(ctx, tx, drawing.StorageKey)
	if err != nil {
		t.Fatalf("прочитать рисунок по ключу: %v", err)
	}
	if byKey.ID != id || byKey.Scene == nil || len(byKey.Scene.Items) != 2 {
		t.Fatalf("рисунок по ключу = %+v", byKey)
	}

	if err := repo.DeleteDrawing(ctx, tx, id); err != nil {
		t.Fatalf("удалить рисунок: %v", err)
	}

	if _, err := repo.GetDrawing(ctx, tx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ожидалась ошибка ErrNotFound, получено %v", err)
	}

	// Повторное удаление идемпотентно: сервис удаляет объект и запись
	// независимо, поэтому отсутствие записи не считается ошибкой.
	if err := repo.DeleteDrawing(ctx, tx, id); err != nil {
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
	if err := repo.CreateDrawing(ctx, tx, anonymized); err != nil {
		t.Fatalf("сохранить рисунок: %v", err)
	}
	if err := repo.ClearDrawingAuthor(ctx, tx, author); err != nil {
		t.Fatalf("отвязать автора: %v", err)
	}
	cleared, err := repo.GetDrawing(ctx, tx, anonymized.ID)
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

	// Тест работает в транзакции с откатом и не удаляет чужие рисунки.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("начать транзакцию: %v", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	repo := NewPgDrawingRepository()

	baselineTotal, err := repo.CountDrawings(ctx, tx, "")
	if err != nil {
		t.Fatalf("посчитать исходные рисунки: %v", err)
	}
	baselineTheory, err := repo.CountDrawings(ctx, tx, SourceTheory)
	if err != nil {
		t.Fatalf("посчитать исходные рисунки теории: %v", err)
	}

	// Тестовые рисунки получают время позже всех существующих, чтобы
	// проверять порядок страниц независимо от данных в общей базе.
	var latest time.Time
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(created_at), to_timestamp(0)) FROM tools.drawings`).Scan(&latest); err != nil {
		t.Fatalf("найти последний рисунок: %v", err)
	}
	base := latest.Add(time.Hour).UTC().Truncate(time.Microsecond)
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
		if i == 1 {
			drawing.Scene = mustScene(t)
		}
		if err := repo.CreateDrawing(ctx, tx, drawing); err != nil {
			t.Fatalf("сохранить рисунок: %v", err)
		}
	}

	total, err := repo.CountDrawings(ctx, tx, "")
	if err != nil {
		t.Fatalf("посчитать рисунки: %v", err)
	}
	if total != baselineTotal+2 {
		t.Fatalf("всего = %d, ожидалось %d", total, baselineTotal+2)
	}

	page, err := repo.ListDrawingsPage(ctx, tx, "", 1, 0)
	if err != nil {
		t.Fatalf("прочитать страницу: %v", err)
	}
	if len(page) != 1 || page[0].ID != second {
		t.Fatalf("страница = %+v", page)
	}
	if page[0].Scene != nil {
		t.Fatalf("список вернул сцену: %+v", page[0].Scene)
	}

	next, err := repo.ListDrawingsPage(ctx, tx, "", 1, 1)
	if err != nil {
		t.Fatalf("прочитать вторую страницу: %v", err)
	}
	if len(next) != 1 || next[0].ID != first {
		t.Fatalf("вторая страница = %+v", next)
	}

	theoryTotal, err := repo.CountDrawings(ctx, tx, SourceTheory)
	if err != nil {
		t.Fatalf("посчитать рисунки теории: %v", err)
	}
	if theoryTotal != baselineTheory+1 {
		t.Fatalf("рисунков теории = %d, ожидалось %d", theoryTotal, baselineTheory+1)
	}
	theoryPage, err := repo.ListDrawingsPage(ctx, tx, SourceTheory, 10, 0)
	if err != nil {
		t.Fatalf("прочитать рисунки теории: %v", err)
	}
	if len(theoryPage) == 0 || theoryPage[0].ID != second {
		t.Fatalf("рисунки теории = %+v", theoryPage)
	}
}
