package notify

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

// TestErasePIIIntegration проверяет, что обезличивание аккаунта удаляет
// in-app ленту пользователя на реальной PostgreSQL.
func TestErasePIIIntegration(t *testing.T) {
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
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM notify.inapp WHERE user_id = $1`, userID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM notify.outbox WHERE user_id = $1`, userID)
	})

	service := NewService(NewPgRepository(), db.NewTxManager(pool), &fakeSender{}, clock.New(), discardLogger())

	if err := service.EnqueueInApp(ctx, pool, InAppMessage{
		UserID:   userID,
		Template: TemplateCodeSessionReminder,
		Payload:  map[string]any{"count": "1"},
		Link:     "/app/plan",
		DedupKey: "erase-integration-" + userID.String(),
	}); err != nil {
		t.Fatalf("поставить уведомление: %v", err)
	}

	items, _, err := service.ListInApp(ctx, userID, nil, 10)
	if err != nil {
		t.Fatalf("лента до обезличивания: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("до обезличивания уведомлений = %d, ожидалось одно", len(items))
	}

	if err := service.ErasePII(ctx, userID); err != nil {
		t.Fatalf("обезличивание: %v", err)
	}

	items, _, err = service.ListInApp(ctx, userID, nil, 10)
	if err != nil {
		t.Fatalf("лента после обезличивания: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("после обезличивания осталось %d уведомлений", len(items))
	}

	var remaining int
	if err := pool.QueryRow(ctx, `SELECT count(*)::int FROM notify.inapp WHERE user_id = $1`, userID).Scan(&remaining); err != nil {
		t.Fatalf("посчитать in-app: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("в таблице осталось %d строк пользователя", remaining)
	}
}
