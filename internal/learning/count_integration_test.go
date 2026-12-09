package learning

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

// TestCountSessionsIntegration проверяет подсчёт сессий за период на реальной
// PostgreSQL. Используется отдельное окно 2099 года, чтобы не пересекаться с
// другими тестами, которые создают сессии с текущим временем.
func TestCountSessionsIntegration(t *testing.T) {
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

	userID := uuid.Must(uuid.NewV7())
	examID := uuid.Must(uuid.NewV7())
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM learning.sessions WHERE user_id = $1`, userID)
	})

	base := time.Date(2099, time.January, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 2; i++ {
		if _, err := pool.Exec(ctx, `
INSERT INTO learning.sessions (id, user_id, exam_id, kind, status, started_at, created_at)
VALUES ($1, $2, $3, 'practice', 'completed', $4, $4)`,
			uuid.Must(uuid.NewV7()), userID, examID, base.Add(time.Duration(i)*time.Hour)); err != nil {
			t.Fatalf("вставить сессию: %v", err)
		}
	}

	repo := NewPgRepository()
	count, err := repo.CountSessions(ctx, pool, base, base.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("подсчёт сессий: %v", err)
	}
	if count != 2 {
		t.Fatalf("сессий за период = %d, ожидалось 2", count)
	}

	outside, err := repo.CountSessions(ctx, pool, base.Add(48*time.Hour), base.Add(72*time.Hour))
	if err != nil {
		t.Fatalf("подсчёт сессий вне окна: %v", err)
	}
	if outside != 0 {
		t.Fatalf("сессий вне окна = %d, ожидалось 0", outside)
	}
}
