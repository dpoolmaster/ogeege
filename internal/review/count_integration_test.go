package review

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

// TestCountPendingIntegration проверяет подсчёт очереди ручной проверки на
// реальной PostgreSQL. Тест берёт таблицу под блокировку, чтобы конкурентные
// вставки из других пакетов не искажали разницу.
func TestCountPendingIntegration(t *testing.T) {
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
	t.Cleanup(func() {
		_ = tx.Rollback(context.Background())
	})

	if _, err := tx.Exec(ctx, `LOCK TABLE review.queue IN EXCLUSIVE MODE`); err != nil {
		t.Fatalf("заблокировать очередь: %v", err)
	}

	repo := NewPgRepository()
	before, err := repo.CountPending(ctx, tx)
	if err != nil {
		t.Fatalf("счётчик до вставки: %v", err)
	}

	insert := func(status string) {
		t.Helper()
		if _, err := tx.Exec(ctx, `
INSERT INTO review.queue (id, kind, ref_id, priority, status)
VALUES ($1, 'low_confidence', $2, 1, $3)`,
			uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), status); err != nil {
			t.Fatalf("вставить элемент очереди: %v", err)
		}
	}
	insert("pending")
	insert("pending")
	insert("decided")

	after, err := repo.CountPending(ctx, tx)
	if err != nil {
		t.Fatalf("счётчик после вставки: %v", err)
	}
	if after != before+2 {
		t.Fatalf("ожидающих = %d, ожидалось %d", after, before+2)
	}
}
