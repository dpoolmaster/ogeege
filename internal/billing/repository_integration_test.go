package billing

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"oge-ege/internal/shared/db"
)

func openTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}
	pool, err := db.Open(context.Background(), databaseURL, 0, 4)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(pool.Close)

	return pool
}

func cleanupBilling(t *testing.T, pool *pgxpool.Pool, examID uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	_, _ = pool.Exec(ctx, `DELETE FROM billing.refunds WHERE payment_id IN (SELECT p.id FROM billing.payments p JOIN billing.orders o ON o.id = p.order_id JOIN billing.plans pl ON pl.id = o.plan_id WHERE pl.exam_id = $1)`, examID)
	_, _ = pool.Exec(ctx, `DELETE FROM billing.payments WHERE order_id IN (SELECT o.id FROM billing.orders o JOIN billing.plans pl ON pl.id = o.plan_id WHERE pl.exam_id = $1)`, examID)
	_, _ = pool.Exec(ctx, `DELETE FROM billing.orders WHERE plan_id IN (SELECT id FROM billing.plans WHERE exam_id = $1)`, examID)
	_, _ = pool.Exec(ctx, `DELETE FROM billing.subscriptions WHERE exam_id = $1`, examID)
	_, _ = pool.Exec(ctx, `DELETE FROM billing.plans WHERE exam_id = $1`, examID)
}

func TestRepositoryIntegration(t *testing.T) {
	pool := openTestPool(t)
	ctx := context.Background()
	repo := NewPgRepository()
	examID := uuid.Must(uuid.NewV7())
	userID := uuid.Must(uuid.NewV7())
	now := time.Now().UTC()
	t.Cleanup(func() { cleanupBilling(t, pool, examID) })

	plan := &Plan{
		ID: uuid.Must(uuid.NewV7()), Code: "it-" + uuid.NewString(), Title: "Тест", ExamID: &examID,
		Period: PeriodMonth, PriceKopecks: 1000, Features: []string{FeatureForecast},
		Limits: map[string]int{FeaturePracticeCheck: 20}, Status: PlanPublished, CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.CreatePlan(ctx, pool, plan); err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	got, err := repo.GetPlan(ctx, pool, plan.ID)
	if err != nil {
		t.Fatalf("GetPlan: %v", err)
	}
	if got.PriceKopecks != 1000 || !got.HasFeature(FeatureForecast) || got.Limit(FeaturePracticeCheck) != 20 {
		t.Fatalf("тариф прочитан неверно: %+v", got)
	}
	purchasable, err := repo.ListPurchasePlans(ctx, pool, examID)
	if err != nil || len(purchasable) != 1 {
		t.Fatalf("ListPurchasePlans: %v %d", err, len(purchasable))
	}

	plan.PriceKopecks = 2000
	plan.UpdatedAt = now
	if err := repo.UpdatePlan(ctx, pool, plan); err != nil {
		t.Fatalf("UpdatePlan: %v", err)
	}

	order := &Order{
		ID: uuid.Must(uuid.NewV7()), UserID: &userID, PlanID: plan.ID, AmountKopecks: 2000,
		Status: OrderPending, IdempotencyKey: "key-" + uuid.NewString(), CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.CreateOrder(ctx, pool, order); err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if err := repo.CreateOrder(ctx, pool, order); err != ErrConflict {
		t.Fatalf("повтор заказа: %v", err)
	}
	storedOrder, err := repo.GetOrderByKey(ctx, pool, userID, order.IdempotencyKey)
	if err != nil || storedOrder.ID != order.ID {
		t.Fatalf("GetOrderByKey: %v", err)
	}

	payment := &Payment{
		ID: uuid.Must(uuid.NewV7()), OrderID: order.ID, Provider: ProviderYooKassa,
		ProviderPaymentID: "pp-" + uuid.NewString(), Status: PaymentPending, AmountKopecks: 2000,
		Currency: "RUB", IdempotencyKey: "pay-" + uuid.NewString(), RawJSON: []byte(`{}`),
		CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.InsertPayment(ctx, pool, payment); err != nil {
		t.Fatalf("InsertPayment: %v", err)
	}
	if _, err := repo.GetPaymentByProviderID(ctx, pool, ProviderYooKassa, payment.ProviderPaymentID); err != nil {
		t.Fatalf("GetPaymentByProviderID: %v", err)
	}
	paidAt := now
	if err := repo.SetPaymentStatus(ctx, pool, payment.ID, PaymentSucceeded, &paidAt, []byte(`{"ok":true}`), "registered", "user@example.ru", now); err != nil {
		t.Fatalf("SetPaymentStatus: %v", err)
	}

	sub := &Subscription{
		ID: uuid.Must(uuid.NewV7()), UserID: &userID, PlanID: plan.ID, ExamID: examID,
		Status: SubscriptionActive, StartedAt: now, CurrentPeriodEnd: now.AddDate(0, 1, 0),
		CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.CreateSubscription(ctx, pool, sub); err != nil {
		t.Fatalf("CreateSubscription: %v", err)
	}
	active, err := repo.GetActiveSubscription(ctx, pool, userID, examID, now)
	if err != nil || active.ID != sub.ID {
		t.Fatalf("GetActiveSubscription: %v", err)
	}
	count, err := repo.CountExamSubscriptions(ctx, pool, examID, now)
	if err != nil || count != 1 {
		t.Fatalf("CountExamSubscriptions: %v %d", err, count)
	}
	if err := repo.UpdateSubscriptionPeriod(ctx, pool, sub.ID, now, now.AddDate(0, 2, 0)); err != nil {
		t.Fatalf("UpdateSubscriptionPeriod: %v", err)
	}

	event := &WebhookEvent{
		ID: uuid.Must(uuid.NewV7()), Provider: ProviderYooKassa, EventID: "ev-" + uuid.NewString(),
		PayloadJSON: []byte(`{}`), Status: WebhookReceived, CreatedAt: now,
	}
	inserted, err := repo.InsertWebhookEvent(ctx, pool, event)
	if err != nil || !inserted {
		t.Fatalf("InsertWebhookEvent: %v %v", err, inserted)
	}
	inserted, err = repo.InsertWebhookEvent(ctx, pool, event)
	if err != nil || inserted {
		t.Fatalf("повтор InsertWebhookEvent: %v %v", err, inserted)
	}

	date := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := repo.IncrementUsage(ctx, pool, userID, date, FeaturePracticeCheck); err != nil {
				t.Errorf("IncrementUsage: %v", err)
			}
		}()
	}
	wg.Wait()
	used, err := repo.GetUsage(ctx, pool, userID, date, FeaturePracticeCheck)
	if err != nil || used != 5 {
		t.Fatalf("конкурентное увеличение: %v %d", err, used)
	}

	refund := &Refund{
		ID: uuid.Must(uuid.NewV7()), PaymentID: payment.ID, AmountKopecks: 500,
		Reason: "тест", CreatedAt: now,
	}
	if err := repo.InsertRefund(ctx, pool, refund); err != nil {
		t.Fatalf("InsertRefund: %v", err)
	}
	sum, err := repo.SumRefunds(ctx, pool, payment.ID)
	if err != nil || sum != 500 {
		t.Fatalf("SumRefunds: %v %d", err, sum)
	}
	if refunds, err := repo.ListRefundsByPayment(ctx, pool, payment.ID); err != nil || len(refunds) != 1 {
		t.Fatalf("ListRefundsByPayment: %v %d", err, len(refunds))
	}
}
