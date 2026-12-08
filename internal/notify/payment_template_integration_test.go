package notify

import (
	"context"
	"os"
	"strings"
	"testing"

	"oge-ege/internal/shared/db"
)

func TestPaymentSucceededTemplateIntegration(t *testing.T) {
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

	var active int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notify.templates WHERE code = 'payment_succeeded' AND status = 'active'`).Scan(&active); err != nil {
		t.Fatalf("посчитать активные версии: %v", err)
	}
	if active != 1 {
		t.Fatalf("активных версий шаблона = %d, ожидалась 1", active)
	}

	var subject, body string
	if err := pool.QueryRow(ctx, `SELECT subject, body_md FROM notify.templates WHERE code = 'payment_succeeded' AND status = 'active'`).Scan(&subject, &body); err != nil {
		t.Fatalf("прочитать шаблон: %v", err)
	}
	if strings.TrimSpace(subject) == "" {
		t.Fatal("тема письма пуста")
	}
	for _, field := range []string{"plan_title", "period", "amount"} {
		if !strings.Contains(body, "{{."+field+"}}") {
			t.Fatalf("шаблон не содержит поле %q: %s", field, body)
		}
	}
}
