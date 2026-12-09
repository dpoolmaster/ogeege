package auth_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/notify"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

// TestCountUsersIntegration проверяет подсчёт пользователей на реальной
// PostgreSQL: регистрация увеличивает счётчик ровно на одного.
func TestCountUsersIntegration(t *testing.T) {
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

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	tx := db.NewTxManager(pool)
	notifyService := notify.NewService(notify.NewPgRepository(), tx, noopSender{}, clock.New(), logger)
	service := auth.NewService(auth.NewPgRepository(), pool, tx, notifyService, clock.New(), "https://example.ru", logger)

	email := "count-" + uuid.Must(uuid.NewV7()).String() + "@example.ru"
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM notify.outbox WHERE recipient = $1`, email)
		_, _ = pool.Exec(context.Background(), `DELETE FROM profile.profiles WHERE user_id IN (SELECT id FROM auth.users WHERE email = $1)`, email)
		_, _ = pool.Exec(context.Background(), `DELETE FROM profile.consents WHERE user_id IN (SELECT id FROM auth.users WHERE email = $1)`, email)
		_, _ = pool.Exec(context.Background(), `DELETE FROM auth.login_attempts WHERE lower(email) = lower($1)`, email)
		_, _ = pool.Exec(context.Background(), `DELETE FROM auth.users WHERE email = $1`, email)
	})

	before, err := service.CountUsers(ctx)
	if err != nil {
		t.Fatalf("счётчик до регистрации: %v", err)
	}

	if _, err := service.Register(ctx, auth.RegisterInput{
		Email:    email,
		Password: "strong-password",
		Role:     auth.RoleStudent,
		Consents: []auth.ConsentGrant{{Kind: auth.ConsentPersonalData, Granted: true}},
		IP:       "127.0.0.1",
	}); err != nil {
		t.Fatalf("регистрация: %v", err)
	}

	after, err := service.CountUsers(ctx)
	if err != nil {
		t.Fatalf("счётчик после регистрации: %v", err)
	}
	if after != before+1 {
		t.Fatalf("пользователей = %d, ожидалось %d", after, before+1)
	}
}
