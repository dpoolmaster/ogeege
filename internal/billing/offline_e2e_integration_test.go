package billing

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/billing/offline"
	"oge-ege/internal/content"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/config"
	"oge-ege/internal/shared/db"
)

// offlineE2EContent отдаёт опубликованный трек.
type offlineE2EContent struct {
	ContentProvider
	examID uuid.UUID
}

func (c offlineE2EContent) GetExam(_ context.Context, id uuid.UUID) (*content.Exam, error) {
	return &content.Exam{ID: id, Code: "math", Status: content.StatusPublished}, nil
}

func (c offlineE2EContent) GetExamByCode(_ context.Context, _ string) (*content.Exam, error) {
	return &content.Exam{ID: c.examID, Code: "math", Status: content.StatusPublished}, nil
}

// TestOfflinePaymentEndToEnd проверяет полный сценарий оплаты на PostgreSQL:
// заказ → оплата → уведомление → активная подписка → платные возможности →
// повтор уведомления без второй подписки → полный возврат → подписка отменена.
func TestOfflinePaymentEndToEnd(t *testing.T) {
	pool := openTestPool(t)
	ctx := context.Background()
	repo := NewPgRepository()
	txManager := db.NewTxManager(pool)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	examID := uuid.Must(uuid.NewV7())
	userID := uuid.Must(uuid.NewV7())
	now := time.Now().UTC()
	t.Cleanup(func() { cleanupBilling(t, pool, examID) })

	plan := &Plan{
		ID: uuid.Must(uuid.NewV7()), Code: "e2e-" + uuid.NewString(), Title: "Месяц",
		ExamID: &examID, Period: PeriodMonth, PriceKopecks: 149000,
		Features: []string{FeatureForecast, FeatureFullPlan}, Limits: map[string]int{},
		Status: PlanPublished, CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.CreatePlan(ctx, pool, plan); err != nil {
		t.Fatalf("создать тариф: %v", err)
	}

	provider := offline.NewProvider(offline.Options{ConfirmationURL: "http://localhost/app/billing/offline"})
	service := NewService(Options{
		Repository:   repo,
		DB:           pool,
		Tx:           txManager,
		Clock:        clock.New(),
		Provider:     provider,
		ProviderName: ProviderOffline,
		Content:      offlineE2EContent{examID: examID},
		Account:      fakeAccount{email: "student@example.ru"},
		Profile:      fakeProfile{timezone: "UTC"},
		Notifier:     &fakeNotifier{},
		Config:       config.BillingConfig{Enabled: true, ReturnURL: "https://example.ru/app/billing/history"},
		Logger:       logger,
	})
	service.SetOfflineController(provider)

	order, err := service.CreateOrder(ctx, userID, plan.ID, "key-"+uuid.NewString())
	if err != nil {
		t.Fatalf("создать заказ: %v", err)
	}
	if order.Status != OrderPending {
		t.Fatalf("статус заказа = %s", order.Status)
	}

	payment, confirmationURL, err := service.PayOrder(ctx, userID, order.ID, order.IdempotencyKey)
	if err != nil {
		t.Fatalf("оплатить: %v", err)
	}
	if payment.Provider != ProviderOffline {
		t.Fatalf("провайдер платежа = %q", payment.Provider)
	}
	if confirmationURL == "" {
		t.Fatal("пустая ссылка подтверждения")
	}

	view, err := service.ConfirmOfflinePayment(ctx, userID, order.ID)
	if err != nil {
		t.Fatalf("подтвердить оплату: %v", err)
	}
	if view.Order.Status != OrderPaid {
		t.Fatalf("статус заказа после оплаты = %s", view.Order.Status)
	}

	hasForecast, err := service.HasFeature(ctx, userID, examID, FeatureForecast)
	if err != nil {
		t.Fatalf("проверить возможность: %v", err)
	}
	if !hasForecast {
		t.Fatal("платная возможность недоступна после оплаты")
	}
	hasFullPlan, err := service.HasFeature(ctx, userID, examID, FeatureFullPlan)
	if err != nil || !hasFullPlan {
		t.Fatalf("вторая возможность недоступна: %v", err)
	}

	active, err := repo.GetActiveSubscription(ctx, pool, userID, examID, time.Now().UTC())
	if err != nil {
		t.Fatalf("подписка не активна: %v", err)
	}
	firstEnd := active.CurrentPeriodEnd

	subscriptionsBefore, err := repo.ListSubscriptionsByUser(ctx, pool, userID)
	if err != nil {
		t.Fatalf("список подписок: %v", err)
	}

	// Повтор уведомления не должен продлевать подписку и создавать вторую.
	if _, err := service.ConfirmOfflinePayment(ctx, userID, order.ID); err != nil {
		t.Fatalf("повторное подтверждение: %v", err)
	}
	again, err := repo.GetActiveSubscription(ctx, pool, userID, examID, time.Now().UTC())
	if err != nil {
		t.Fatalf("подписка после повтора: %v", err)
	}
	if !again.CurrentPeriodEnd.Equal(firstEnd) {
		t.Fatalf("подписка продлена повторно: %s -> %s", firstEnd, again.CurrentPeriodEnd)
	}
	subscriptionsAfter, err := repo.ListSubscriptionsByUser(ctx, pool, userID)
	if err != nil {
		t.Fatalf("список подписок после повтора: %v", err)
	}
	if len(subscriptionsAfter) != len(subscriptionsBefore) {
		t.Fatalf("создана вторая подписка: %d -> %d", len(subscriptionsBefore), len(subscriptionsAfter))
	}

	actor := AuditActor{ID: uuid.New(), Role: "admin"}
	if _, err := service.RefundPayment(ctx, actor, payment.ID, plan.PriceKopecks, "полный возврат"); err != nil {
		t.Fatalf("оформить возврат: %v", err)
	}
	canceled, err := repo.GetCurrentSubscription(ctx, pool, userID, examID)
	if err != nil {
		t.Fatalf("подписка не найдена: %v", err)
	}
	if canceled.Status != SubscriptionCanceled {
		t.Fatalf("статус подписки после возврата = %s", canceled.Status)
	}
}
