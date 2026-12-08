package review

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func TestConcurrentDecisionsApplyOnceIntegration(t *testing.T) {
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL, 0, 4)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(pool.Close)

	now := time.Now().UTC()
	item := &QueueItem{
		ID: uuid.Must(uuid.NewV7()), Kind: KindLowConfidence, RefID: uuid.Must(uuid.NewV7()),
		Priority: PriorityNeedsHuman, Status: StatusPending,
		Snapshot: json.RawMessage(`{}`), AIDraft: json.RawMessage(`{"awarded_points":1}`),
		MaxPoints: 2, CreatedAt: now, UpdatedAt: now,
	}
	if created, err := NewPgRepository().InsertQueue(ctx, pool, item); err != nil || !created {
		t.Fatalf("поставить работу: %v, created=%v", err, created)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM review.decisions WHERE queue_id = $1`, item.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM review.queue WHERE id = $1`, item.ID)
	})

	service := NewService(NewPgRepository(), pool, db.NewTxManager(pool), clock.New(), 48,
		slog.New(slog.NewTextHandler(io.Discard, nil)))

	points := []float64{2, 0}
	var wg sync.WaitGroup
	errs := make(chan error, len(points))
	for _, value := range points {
		wg.Add(1)
		go func(awarded float64) {
			defer wg.Done()
			_, err := service.Decide(context.Background(), DecideInput{
				QueueID: item.ID, ReviewerID: uuid.Must(uuid.NewV7()), AwardedPoints: awarded, Comment: "решение",
			})
			errs <- err
		}(value)
	}
	wg.Wait()
	close(errs)

	success, conflicts := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, ErrConflict):
			conflicts++
		default:
			t.Fatalf("неожиданная ошибка: %v", err)
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatalf("успешных = %d, конфликтов = %d, ожидалось 1 и 1", success, conflicts)
	}

	var decisions int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM review.decisions WHERE queue_id = $1`, item.ID).Scan(&decisions); err != nil {
		t.Fatalf("посчитать решения: %v", err)
	}
	if decisions != 1 {
		t.Fatalf("решений = %d, ожидалось 1", decisions)
	}
	stored, err := service.Get(ctx, item.ID)
	if err != nil || stored.Status != StatusDecided {
		t.Fatalf("работа = %+v, ошибка = %v", stored, err)
	}
}
