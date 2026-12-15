package billing

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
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
	assertCount(t, pool, `SELECT count(*) FROM billing.plans WHERE code = 'free' AND exam_id IS NULL
		AND NOT (features_json->'features' ? 'practice_check')
		AND (features_json->'limits'->>'practice_check')::int = 20`, 1)
	assertCount(t, pool, `SELECT count(*) FROM (SELECT exam_id, code FROM billing.plans WHERE code IN ('track_month', 'track_year') GROUP BY exam_id, code HAVING count(*) > 1) d`, 0)
}

func TestSeedDemoPublicationFlag(t *testing.T) {
	pool := openTestPool(t)
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	restoreDraft := func() {
		_, err := pool.Exec(ctx, `UPDATE billing.plans SET status = 'draft', price_kopecks = 0 WHERE code IN ('track_month', 'track_year')`)
		if err != nil {
			t.Fatalf("вернуть тарифы в черновики: %v", err)
		}
	}
	type planState struct {
		status string
		price  int64
	}
	previous := make(map[uuid.UUID]planState)
	rows, err := pool.Query(ctx, `SELECT id, status, price_kopecks FROM billing.plans WHERE code IN ('track_month', 'track_year')`)
	if err != nil {
		t.Fatalf("прочитать тарифы: %v", err)
	}
	for rows.Next() {
		var id uuid.UUID
		var state planState
		if err := rows.Scan(&id, &state.status, &state.price); err != nil {
			rows.Close()
			t.Fatalf("прочитать тариф: %v", err)
		}
		previous[id] = state
	}
	rows.Close()
	t.Cleanup(func() {
		for id, state := range previous {
			_, _ = pool.Exec(ctx, `UPDATE billing.plans SET status = $1, price_kopecks = $2 WHERE id = $3`, state.status, state.price, id)
		}
	})

	restoreDraft()
	t.Run("без флага тарифы остаются черновиками и бесплатными", func(t *testing.T) {
		if err := SeedWithOptions(ctx, pool, logger, SeedOptions{}); err != nil {
			t.Fatalf("seed: %v", err)
		}
		assertCount(t, pool, `SELECT count(*) FROM billing.plans WHERE code IN ('track_month', 'track_year') AND (status <> 'draft' OR price_kopecks <> 0)`, 0)
	})

	t.Run("с флагом тарифы публикуются с ценой", func(t *testing.T) {
		if err := SeedWithOptions(ctx, pool, logger, SeedOptions{PublishDemoPlans: true}); err != nil {
			t.Fatalf("seed с флагом: %v", err)
		}
		assertCount(t, pool, `SELECT count(*) FROM billing.plans WHERE code IN ('track_month', 'track_year') AND (status <> 'published' OR price_kopecks <= 0)`, 0)
	})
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
