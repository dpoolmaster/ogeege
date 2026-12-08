package billing

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSeedIdempotent(t *testing.T) {
	pool := openTestPool(t)
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	if err := Seed(ctx, pool, logger); err != nil {
		t.Fatalf("первый seed: %v", err)
	}
	if err := Seed(ctx, pool, logger); err != nil {
		t.Fatalf("повторный seed: %v", err)
	}

	assertCount(t, pool, `SELECT count(*) FROM billing.plans WHERE code = 'free' AND exam_id IS NULL`, 1)
	assertCount(t, pool, `SELECT count(*) FROM (SELECT exam_id, code FROM billing.plans WHERE code IN ('track_month', 'track_year') GROUP BY exam_id, code HAVING count(*) > 1) d`, 0)
}

func assertCount(t *testing.T, pool *pgxpool.Pool, query string, want int) {
	t.Helper()
	var count int
	if err := pool.QueryRow(context.Background(), query).Scan(&count); err != nil {
		t.Fatalf("запрос: %v", err)
	}
	if count != want {
		t.Fatalf("count = %d, ожидалось %d", count, want)
	}
}
