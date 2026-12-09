package notify

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

// TestInAppFeedIsolationIntegration проверяет, что два пользователя видят
// только свои уведомления и не могут отметить чужое.
func TestInAppFeedIsolationIntegration(t *testing.T) {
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

	svc := NewService(NewPgRepository(), db.NewTxManager(pool), &fakeSender{}, clock.New(), discardLogger())
	userA := uuid.Must(uuid.NewV7())
	userB := uuid.Must(uuid.NewV7())
	prefix := "test-" + uuid.Must(uuid.NewV7()).String()
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM notify.inapp WHERE user_id = ANY($1)`, []uuid.UUID{userA, userB})
	})

	for _, userID := range []uuid.UUID{userA, userB} {
		if err := svc.EnqueueInApp(ctx, pool, InAppMessage{
			UserID:   userID,
			Template: TemplateCodeSessionReminder,
			Payload:  map[string]any{"count": 1, "link": "/app/plan"},
			Link:     "/app/plan",
			DedupKey: prefix + "-" + userID.String(),
		}); err != nil {
			t.Fatalf("постановка для %s: %v", userID, err)
		}
	}

	itemsA, _, err := svc.ListInApp(ctx, userA, nil, InAppPageSize)
	if err != nil {
		t.Fatalf("лента A: %v", err)
	}
	if len(itemsA) != 1 || itemsA[0].UserID != userA {
		t.Fatalf("A видит %d уведомлений", len(itemsA))
	}

	if err := svc.MarkInAppRead(ctx, userA, uuid.Nil); !errors.Is(err, ErrInAppNotFound) {
		t.Fatalf("несуществующее уведомление: получено %v", err)
	}

	itemsB, _, err := svc.ListInApp(ctx, userB, nil, InAppPageSize)
	if err != nil {
		t.Fatalf("лента B: %v", err)
	}
	if len(itemsB) != 1 || itemsB[0].UserID != userB {
		t.Fatalf("B видит %d уведомлений", len(itemsB))
	}

	if err := svc.MarkInAppRead(ctx, userA, itemsB[0].ID); !errors.Is(err, ErrInAppNotFound) {
		t.Fatalf("чужое уведомление: получено %v", err)
	}
	if err := svc.MarkInAppRead(ctx, userB, itemsB[0].ID); err != nil {
		t.Fatalf("своё уведомление: %v", err)
	}
	if count, err := svc.UnreadInAppCount(ctx, userB); err != nil || count != 0 {
		t.Fatalf("непрочитанных у B = %d, ошибка %v", count, err)
	}
	if count, err := svc.UnreadInAppCount(ctx, userA); err != nil || count != 1 {
		t.Fatalf("непрочитанных у A = %d, ошибка %v", count, err)
	}

	// Повторная отметка идемпотентна.
	if err := svc.MarkInAppRead(ctx, userB, itemsB[0].ID); err != nil {
		t.Fatalf("повторная отметка: %v", err)
	}
}
