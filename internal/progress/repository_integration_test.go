package progress

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

// TestReplaceDailyStatsIdempotentIntegration проверяет, что повторный пересчёт
// без новых данных не удваивает счётчики и не создаёт вторую строку.
func TestReplaceDailyStatsIdempotentIntegration(t *testing.T) {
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

	repo := NewPgRepository()
	userID := uuid.New()
	yearID := uuid.New()
	date := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM progress.daily_stats WHERE user_id = $1`, userID)
	})

	stats := []DailyStat{{UserID: userID, ExamYearID: yearID, Date: date, Tasks: 3, Correct: 2, Seconds: 600, Sessions: 1}}
	if err := repo.ReplaceDailyStats(ctx, pool, userID, yearID, stats); err != nil {
		t.Fatalf("первый пересчёт: %v", err)
	}
	if err := repo.ReplaceDailyStats(ctx, pool, userID, yearID, stats); err != nil {
		t.Fatalf("второй пересчёт: %v", err)
	}

	rows, err := repo.ListDailyStats(ctx, pool, userID, yearID)
	if err != nil {
		t.Fatalf("прочитать статистику: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("строк = %d, ожидалась одна", len(rows))
	}
	if rows[0].Tasks != 3 || rows[0].Sessions != 1 {
		t.Fatalf("счётчики удвоились: %+v", rows[0])
	}
}
