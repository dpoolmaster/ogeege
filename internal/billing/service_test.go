package billing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/billing/yookassa"
	"oge-ege/internal/content"
	"oge-ege/internal/notify"
	"oge-ege/internal/shared/config"
	"oge-ege/internal/shared/db"
)

type fakeAccount struct {
	AccountProvider
	email string
}

func (a fakeAccount) GetUser(_ context.Context, id uuid.UUID) (*auth.User, error) {
	return &auth.User{ID: id, Email: a.email, Role: auth.RoleStudent}, nil
}

type fakeNotifier struct {
	Notifier
	messages []notify.Message
}

func (n *fakeNotifier) Enqueue(_ context.Context, _ db.Querier, msg notify.Message) error {
	n.messages = append(n.messages, msg)

	return nil
}

func newTestService(t *testing.T, repo *fakeRepo, provider *fakeProvider, cfg config.BillingConfig) (*Service, *fakeClock) {
	t.Helper()

	return newTestServiceNamed(t, repo, provider, cfg, "")
}

func newTestServiceNamed(t *testing.T, repo *fakeRepo, provider yookassa.Provider, cfg config.BillingConfig, providerName string) (*Service, *fakeClock) {
	t.Helper()
	now := time.Date(2026, time.December, 9, 10, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: now}
	service := NewService(Options{
		Repository:   repo,
		Tx:           fakeTx{repo: repo},
		Clock:        clk,
		Provider:     provider,
		ProviderName: providerName,
		Content:      fakeContent{},
		Profile:      fakeProfile{timezone: "UTC"},
		Config:       cfg,
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	return service, clk
}

func publishedPlan(t *testing.T, repo *fakeRepo, examID uuid.UUID, price int64, features ...string) *Plan {
	t.Helper()
	plan := &Plan{
		ID: uuid.New(), Code: "plan-" + uuid.NewString(), Title: "Месяц", ExamID: &examID,
		Period: PeriodMonth, PriceKopecks: price, Features: features,
		Limits: map[string]int{}, Status: PlanPublished,
	}
	if err := repo.CreatePlan(context.Background(), nil, plan); err != nil {
		t.Fatalf("создать тариф: %v", err)
	}

	return plan
}

func freePlan(t *testing.T, repo *fakeRepo) *Plan {
	t.Helper()
	plan := &Plan{
		ID: uuid.New(), Code: FreePlanCode, Title: "Бесплатно", Period: PeriodNone,
		Features: []string{}, Limits: map[string]int{FeaturePracticeCheck: 20},
		Status: PlanPublished,
	}
	if err := repo.CreatePlan(context.Background(), nil, plan); err != nil {
		t.Fatalf("создать бесплатный тариф: %v", err)
	}

	return plan
}

func TestFeatureCodes(t *testing.T) {
	codes := map[string]string{
		"unlimited_trials": FeatureUnlimitedTrials,
		"practice_check":   FeaturePracticeCheck,
		"full_plan":        FeatureFullPlan,
		"extended_review":  FeatureExtendedReview,
		"forecast":         FeatureForecast,
		"ai_explanation":   FeatureAIExplanation,
	}
	for want, got := range codes {
		if got != want {
			t.Fatalf("код возможности = %q, ожидался %q", got, want)
		}
	}
}

func TestFreePlanLimits(t *testing.T) {
	repo := newFakeRepo()
	plan := freePlan(t, repo)
	for _, feature := range []string{FeatureUnlimitedTrials, FeaturePracticeCheck, FeatureFullPlan, FeatureExtendedReview, FeatureForecast, FeatureAIExplanation} {
		if plan.HasFeature(feature) {
			t.Fatalf("бесплатный тариф не должен включать %s", feature)
		}
	}
	if plan.Limit(FeaturePracticeCheck) != 20 {
		t.Fatalf("лимит практики = %d", plan.Limit(FeaturePracticeCheck))
	}

	service, _ := newTestService(t, repo, &fakeProvider{}, config.BillingConfig{Enabled: true})
	allowed, err := service.HasFeature(context.Background(), uuid.New(), uuid.New(), FeaturePracticeCheck)
	if err != nil {
		t.Fatalf("HasFeature: %v", err)
	}
	if allowed {
		t.Fatal("бесплатный тариф не должен давать безлимитную проверку практики")
	}
}

func TestEntitlements(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	otherExam := uuid.New()
	userID := uuid.New()

	tests := []struct {
		name     string
		sub      *Subscription
		want     bool
		features []string
	}{
		{name: "нет подписки", want: false},
		{name: "активная подписка", sub: activeSub(userID, examID), want: true},
		{name: "истёкшая подписка", sub: expiredSub(userID, examID), want: false},
		{name: "подписка другого трека", sub: activeSub(userID, otherExam), want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepo()
			freePlan(t, repo)
			plan := publishedPlan(t, repo, examID, 1000, FeatureForecast, FeatureFullPlan)
			if tt.sub != nil {
				tt.sub.PlanID = plan.ID
				if tt.sub.ExamID == otherExam {
					otherPlan := publishedPlan(t, repo, otherExam, 1000, FeatureForecast)
					tt.sub.PlanID = otherPlan.ID
				}
				if err := repo.CreateSubscription(ctx, nil, tt.sub); err != nil {
					t.Fatalf("создать подписку: %v", err)
				}
			}
			service, _ := newTestService(t, repo, &fakeProvider{}, config.BillingConfig{Enabled: true})
			got, err := service.HasFeature(ctx, userID, examID, FeatureForecast)
			if err != nil {
				t.Fatalf("HasFeature: %v", err)
			}
			if got != tt.want {
				t.Fatalf("HasFeature = %v, ожидалось %v", got, tt.want)
			}
		})
	}
}

func activeSub(userID, examID uuid.UUID) *Subscription {
	now := time.Date(2026, time.December, 9, 10, 0, 0, 0, time.UTC)
	return &Subscription{
		ID: uuid.New(), UserID: &userID, ExamID: examID, Status: SubscriptionActive,
		StartedAt: now.AddDate(0, -1, 0), CurrentPeriodEnd: now.AddDate(0, 1, 0),
	}
}

func expiredSub(userID, examID uuid.UUID) *Subscription {
	now := time.Date(2026, time.December, 9, 10, 0, 0, 0, time.UTC)
	return &Subscription{
		ID: uuid.New(), UserID: &userID, ExamID: examID, Status: SubscriptionActive,
		StartedAt: now.AddDate(0, -2, 0), CurrentPeriodEnd: now.AddDate(0, -1, 0),
	}
}

func TestConsumeWithinAndOverLimit(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	repo := newFakeRepo()
	freePlan(t, repo)
	service, _ := newTestService(t, repo, &fakeProvider{}, config.BillingConfig{Enabled: true})

	for i := 0; i < 3; i++ {
		ok, err := service.Consume(ctx, userID, FeaturePracticeCheck, 3)
		if err != nil {
			t.Fatalf("Consume: %v", err)
		}
		if !ok {
			t.Fatalf("попытка %d должна уложиться в лимит", i+1)
		}
	}
	ok, err := service.Consume(ctx, userID, FeaturePracticeCheck, 3)
	if err != nil {
		t.Fatalf("Consume: %v", err)
	}
	if ok {
		t.Fatal("четвёртая попытка должна быть отклонена")
	}
	used, err := service.Usage(ctx, userID, FeaturePracticeCheck)
	if err != nil {
		t.Fatalf("Usage: %v", err)
	}
	if used != 3 {
		t.Fatalf("счётчик после отказа = %d, ожидалось 3", used)
	}
}

func TestCreateOrderIdempotent(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	userID := uuid.New()
	repo := newFakeRepo()
	plan := publishedPlan(t, repo, examID, 1500, FeatureForecast)
	service, _ := newTestService(t, repo, &fakeProvider{}, config.BillingConfig{Enabled: true})
	service.content = fakeContent{exam: &contentExam{ID: examID, Code: "math", Status: string(content.StatusPublished)}}

	first, err := service.CreateOrder(ctx, userID, plan.ID, "key-1")
	if err != nil {
		t.Fatalf("создать заказ: %v", err)
	}
	second, err := service.CreateOrder(ctx, userID, plan.ID, "key-1")
	if err != nil {
		t.Fatalf("повтор заказа: %v", err)
	}
	if first.ID != second.ID {
		t.Fatal("повтор должен вернуть тот же заказ")
	}

	other := publishedPlan(t, repo, examID, 2000, FeatureForecast)
	if _, err := service.CreateOrder(ctx, userID, other.ID, "key-1"); !errors.Is(err, ErrIdempotencyReuse) {
		t.Fatalf("ожидался конфликт ключа, получено %v", err)
	}
}

func TestCreateOrderUnavailablePlan(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	repo := newFakeRepo()
	plan := publishedPlan(t, repo, examID, 1500)
	plan.Status = PlanDraft
	if err := repo.UpdatePlan(ctx, nil, plan); err != nil {
		t.Fatalf("обновить тариф: %v", err)
	}
	service, _ := newTestService(t, repo, &fakeProvider{}, config.BillingConfig{Enabled: true})

	if _, err := service.CreateOrder(ctx, uuid.New(), plan.ID, "key"); !errors.Is(err, ErrPlanUnavailable) {
		t.Fatalf("ожидалась недоступность тарифа, получено %v", err)
	}
}

func TestPayOrderProviderUnavailable(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	userID := uuid.New()
	repo := newFakeRepo()
	plan := publishedPlan(t, repo, examID, 1500, FeatureForecast)
	provider := &fakeProvider{err: errors.New("network")}
	service, _ := newTestService(t, repo, provider, config.BillingConfig{Enabled: true, ReturnURL: "https://example.ru/return"})

	order, err := service.CreateOrder(ctx, userID, plan.ID, "key")
	if err != nil {
		t.Fatalf("создать заказ: %v", err)
	}
	if _, _, err := service.PayOrder(ctx, userID, order.ID, "pay-key"); !errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("ожидалась недоступность провайдера, получено %v", err)
	}
}

func TestPayOrderIdempotent(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	userID := uuid.New()
	repo := newFakeRepo()
	plan := publishedPlan(t, repo, examID, 1500, FeatureForecast)
	provider := &fakeProvider{payment: &yookassa.Payment{
		ID: "pay-1", Status: "pending", AmountKopecks: 1500, Currency: "RUB",
		ConfirmationURL: "https://yookassa/pay", RawJSON: []byte(`{"confirmation":{"confirmation_url":"https://yookassa/pay"}}`),
	}}
	service, _ := newTestService(t, repo, provider, config.BillingConfig{Enabled: true, ReturnURL: "https://example.ru/return"})

	order, err := service.CreateOrder(ctx, userID, plan.ID, "key")
	if err != nil {
		t.Fatalf("создать заказ: %v", err)
	}
	first, url, err := service.PayOrder(ctx, userID, order.ID, "pay-key")
	if err != nil {
		t.Fatalf("оплатить: %v", err)
	}
	if url != "https://yookassa/pay" {
		t.Fatalf("ссылка подтверждения = %q", url)
	}
	second, _, err := service.PayOrder(ctx, userID, order.ID, "pay-key")
	if err != nil {
		t.Fatalf("повтор оплаты: %v", err)
	}
	if first.ID != second.ID {
		t.Fatal("повтор должен вернуть тот же платёж")
	}
	if provider.created != 1 {
		t.Fatalf("провайдер вызван %d раз, ожидалось 1", provider.created)
	}
}

func TestPayOrderProviderIdempotencyKeyFitsLimit(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	userID := uuid.New()
	repo := newFakeRepo()
	plan := publishedPlan(t, repo, examID, 1500, FeatureForecast)
	provider := &fakeProvider{payment: &yookassa.Payment{
		ID: "pay-1", Status: "pending", AmountKopecks: 1500, Currency: "RUB",
		RawJSON: []byte(`{}`),
	}}
	service, _ := newTestService(t, repo, provider, config.BillingConfig{Enabled: true, ReturnURL: "https://example.ru/return"})

	order, err := service.CreateOrder(ctx, userID, plan.ID, "order-key")
	if err != nil {
		t.Fatalf("создать заказ: %v", err)
	}
	if _, _, err := service.PayOrder(ctx, userID, order.ID, uuid.NewString()); err != nil {
		t.Fatalf("оплатить: %v", err)
	}
	if got := len(provider.lastInput.IdempotencyKey); got == 0 || got > 64 {
		t.Fatalf("ключ идемпотентности провайдера длиной %d, допустимо 1..64", got)
	}
}

func TestHandleWebhookActivatesSubscription(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	userID := uuid.New()
	repo := newFakeRepo()
	plan := publishedPlan(t, repo, examID, 1500, FeatureForecast)
	provider := &fakeProvider{payment: &yookassa.Payment{
		ID: "pay-1", Status: "succeeded", Paid: true, AmountKopecks: 1500, Currency: "RUB",
		RawJSON: []byte(`{}`),
	}}
	service, _ := newTestService(t, repo, provider, config.BillingConfig{Enabled: true, ReturnURL: "https://example.ru/return"})
	notifier := &fakeNotifier{}
	service.account = fakeAccount{email: "student@example.ru"}
	service.notifier = notifier

	order, err := service.CreateOrder(ctx, userID, plan.ID, "key")
	if err != nil {
		t.Fatalf("создать заказ: %v", err)
	}
	if _, _, err := service.PayOrder(ctx, userID, order.ID, "pay-key"); err != nil {
		t.Fatalf("оплатить: %v", err)
	}

	payload := []byte(`{"event":"payment.succeeded","object":{"id":"pay-1","status":"succeeded","paid":true,"metadata":{"order_id":"` + order.ID.String() + `"}}}`)
	result, err := service.HandleWebhook(ctx, payload)
	if err != nil {
		t.Fatalf("вебхук: %v", err)
	}
	if result.Duplicate {
		t.Fatal("первый вебхук не должен считаться повтором")
	}
	sub, err := repo.GetActiveSubscription(ctx, nil, userID, examID, time.Date(2026, time.December, 9, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("подписка не активирована: %v", err)
	}
	if sub.Status != SubscriptionActive {
		t.Fatalf("статус подписки = %s", sub.Status)
	}

	repeat, err := service.HandleWebhook(ctx, payload)
	if err != nil {
		t.Fatalf("повторный вебхук: %v", err)
	}
	if !repeat.Duplicate {
		t.Fatal("повторный вебхук должен быть идемпотентным")
	}
	if len(notifier.messages) != 1 {
		t.Fatalf("писем об оплате = %d, ожидалось 1", len(notifier.messages))
	}
	if !strings.HasPrefix(notifier.messages[0].DedupKey, "payment:") {
		t.Fatalf("ключ дедупликации письма = %q", notifier.messages[0].DedupKey)
	}
	for _, key := range []string{"plan_title", "period", "amount"} {
		if _, ok := notifier.messages[0].Payload[key]; !ok {
			t.Fatalf("письмо не содержит поле %q", key)
		}
	}
}

func TestHandleWebhookAmountMismatch(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	userID := uuid.New()
	repo := newFakeRepo()
	plan := publishedPlan(t, repo, examID, 1500)
	provider := &fakeProvider{payment: &yookassa.Payment{
		ID: "pay-1", Status: "succeeded", Paid: true, AmountKopecks: 999, Currency: "RUB", RawJSON: []byte(`{}`),
	}}
	service, _ := newTestService(t, repo, provider, config.BillingConfig{Enabled: true, ReturnURL: "https://example.ru/return"})

	order, _ := service.CreateOrder(ctx, userID, plan.ID, "key")
	payment := &Payment{
		ID: uuid.New(), OrderID: order.ID, Provider: ProviderYooKassa, ProviderPaymentID: "pay-1",
		Status: PaymentPending, AmountKopecks: 1500, Currency: "RUB", IdempotencyKey: "pay-key",
		RawJSON: []byte(`{}`),
	}
	if err := repo.InsertPayment(ctx, nil, payment); err != nil {
		t.Fatalf("сохранить платёж: %v", err)
	}
	payload := []byte(`{"event":"payment.succeeded","object":{"id":"pay-1","metadata":{"order_id":"` + order.ID.String() + `"}}}`)
	result, err := service.HandleWebhook(ctx, payload)
	if err != nil {
		t.Fatalf("вебхук: %v", err)
	}
	if !result.Ignored {
		t.Fatal("расхождение суммы должно игнорироваться")
	}
	if _, err := repo.GetActiveSubscription(ctx, nil, userID, examID, time.Date(2026, time.December, 9, 10, 0, 0, 0, time.UTC)); !errors.Is(err, ErrNotFound) {
		t.Fatal("подписка не должна активироваться при расхождении суммы")
	}
}

func TestHandleWebhookUnknownOrder(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	service, _ := newTestService(t, repo, &fakeProvider{}, config.BillingConfig{Enabled: true})
	payload := []byte(`{"event":"payment.succeeded","object":{"id":"pay-1","metadata":{"order_id":"` + uuid.New().String() + `"}}}`)
	if _, err := service.HandleWebhook(ctx, payload); !errors.Is(err, ErrUnknownEvent) {
		t.Fatalf("ожидалась неизвестность заказа, получено %v", err)
	}
}

func TestRefundFullCancelsSubscription(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	userID := uuid.New()
	repo := newFakeRepo()
	plan := publishedPlan(t, repo, examID, 1500)
	provider := &fakeProvider{payment: &yookassa.Payment{
		ID: "pay-1", Status: "succeeded", Paid: true, AmountKopecks: 1500, Currency: "RUB", RawJSON: []byte(`{}`),
	}}
	audit := &fakeAudit{}
	service, _ := newTestService(t, repo, provider, config.BillingConfig{Enabled: true, ReturnURL: "https://example.ru/return"})
	service.SetAudit(audit)

	order, _ := service.CreateOrder(ctx, userID, plan.ID, "key")
	payment, _, _ := service.PayOrder(ctx, userID, order.ID, "pay-key")
	payload := []byte(`{"event":"payment.succeeded","object":{"id":"pay-1","metadata":{"order_id":"` + order.ID.String() + `"}}}`)
	if _, err := service.HandleWebhook(ctx, payload); err != nil {
		t.Fatalf("вебхук: %v", err)
	}

	actor := AuditActor{ID: uuid.New(), Role: "admin"}
	if _, err := service.RefundPayment(ctx, actor, payment.ID, 1500, "по запросу"); err != nil {
		t.Fatalf("возврат: %v", err)
	}
	sub, err := repo.GetCurrentSubscription(ctx, nil, userID, examID)
	if err != nil {
		t.Fatalf("подписка не найдена: %v", err)
	}
	if sub.Status != SubscriptionCanceled {
		t.Fatalf("после полного возврата статус = %s", sub.Status)
	}
	found := false
	for _, entry := range audit.entries {
		if entry.Action == "billing.payment.refund" {
			found = true
		}
	}
	if !found {
		t.Fatal("возврат должен попадать в аудит")
	}
}

func TestRefundPartialKeepsSubscription(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	userID := uuid.New()
	repo := newFakeRepo()
	plan := publishedPlan(t, repo, examID, 1500)
	provider := &fakeProvider{payment: &yookassa.Payment{
		ID: "pay-1", Status: "succeeded", Paid: true, AmountKopecks: 1500, Currency: "RUB", RawJSON: []byte(`{}`),
	}}
	service, _ := newTestService(t, repo, provider, config.BillingConfig{Enabled: true, ReturnURL: "https://example.ru/return"})

	order, _ := service.CreateOrder(ctx, userID, plan.ID, "key")
	payment, _, _ := service.PayOrder(ctx, userID, order.ID, "pay-key")
	payload := []byte(`{"event":"payment.succeeded","object":{"id":"pay-1","metadata":{"order_id":"` + order.ID.String() + `"}}}`)
	if _, err := service.HandleWebhook(ctx, payload); err != nil {
		t.Fatalf("вебхук: %v", err)
	}
	actor := AuditActor{ID: uuid.New(), Role: "admin"}
	if _, err := service.RefundPayment(ctx, actor, payment.ID, 500, "частично"); err != nil {
		t.Fatalf("возврат: %v", err)
	}
	sub, _ := repo.GetCurrentSubscription(ctx, nil, userID, examID)
	if sub.Status != SubscriptionActive {
		t.Fatalf("частичный возврат не должен отменять подписку: %s", sub.Status)
	}
}

func TestRefundUnpaidRejected(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	userID := uuid.New()
	repo := newFakeRepo()
	plan := publishedPlan(t, repo, examID, 1500)
	provider := &fakeProvider{payment: &yookassa.Payment{ID: "pay-1", Status: "pending", AmountKopecks: 1500, Currency: "RUB", RawJSON: []byte(`{}`)}}
	service, _ := newTestService(t, repo, provider, config.BillingConfig{Enabled: true, ReturnURL: "https://example.ru/return"})
	order, _ := service.CreateOrder(ctx, userID, plan.ID, "key")
	payment, _, _ := service.PayOrder(ctx, userID, order.ID, "pay-key")

	actor := AuditActor{ID: uuid.New(), Role: "admin"}
	if _, err := service.RefundPayment(ctx, actor, payment.ID, 1500, "нет"); !errors.Is(err, ErrPaymentNotPaid) {
		t.Fatalf("ожидался отказ для неоплаченного платежа, получено %v", err)
	}
}

func TestAuditDoesNotContainSecrets(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	repo := newFakeRepo()
	plan := publishedPlan(t, repo, examID, 1500, FeatureForecast)
	audit := &fakeAudit{}
	service, _ := newTestService(t, repo, &fakeProvider{}, config.BillingConfig{Enabled: true, SecretKey: "super-secret-key"})
	service.SetAudit(audit)

	actor := AuditActor{ID: uuid.New(), Role: "admin"}
	price := int64(2000)
	if _, err := service.UpdatePlan(ctx, actor, plan.ID, PlanInput{PriceKopecks: &price}); err != nil {
		t.Fatalf("изменить тариф: %v", err)
	}
	raw, err := json.Marshal(audit.entries)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(raw), "super-secret-key") {
		t.Fatal("аудит не должен содержать секретный ключ провайдера")
	}
}

func TestErasePIIIdempotent(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	userID := uuid.New()
	repo := newFakeRepo()
	plan := publishedPlan(t, repo, examID, 1500)
	service, _ := newTestService(t, repo, &fakeProvider{}, config.BillingConfig{Enabled: true})
	order, _ := service.CreateOrder(ctx, userID, plan.ID, "key")
	sub := activeSub(userID, examID)
	sub.PlanID = plan.ID
	if err := repo.CreateSubscription(ctx, nil, sub); err != nil {
		t.Fatalf("создать подписку: %v", err)
	}
	_, _ = service.Consume(ctx, userID, FeaturePracticeCheck, 10)

	if err := service.ErasePII(ctx, userID); err != nil {
		t.Fatalf("ErasePII: %v", err)
	}
	if err := service.ErasePII(ctx, userID); err != nil {
		t.Fatalf("повторный ErasePII: %v", err)
	}
	storedOrder, _ := repo.GetOrder(ctx, nil, order.ID)
	if storedOrder.UserID != nil {
		t.Fatal("заказ должен быть обезличен")
	}
	storedSub, _ := repo.GetSubscription(ctx, nil, sub.ID)
	if storedSub.UserID != nil || storedSub.Status != SubscriptionCanceled {
		t.Fatal("подписка должна быть обезличена и отменена")
	}
}

func TestManualActivationAndAudit(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	userID := uuid.New()
	repo := newFakeRepo()
	plan := publishedPlan(t, repo, examID, 1500)
	audit := &fakeAudit{}
	service, _ := newTestService(t, repo, &fakeProvider{}, config.BillingConfig{Enabled: true})
	service.SetAudit(audit)

	actor := AuditActor{ID: uuid.New(), Role: "admin"}
	sub, err := service.ActivateSubscriptionManual(ctx, actor, userID, &plan.ID)
	if err != nil {
		t.Fatalf("активация: %v", err)
	}
	if sub.Status != SubscriptionActive {
		t.Fatalf("статус = %s", sub.Status)
	}
	if len(audit.entries) != 1 || audit.entries[0].Action != "billing.subscription.activate_manual" {
		t.Fatalf("аудит активации = %+v", audit.entries)
	}

	methodist := AuditActor{ID: uuid.New(), Role: "methodist"}
	if _, err := service.ActivateSubscriptionManual(ctx, methodist, userID, &plan.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("методист не должен активировать подписку, получено %v", err)
	}
}

func TestPaymentRecordsProviderNameAndWebhookFindsIt(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	userID := uuid.New()
	repo := newFakeRepo()
	plan := publishedPlan(t, repo, examID, 1500)
	provider := &fakeProvider{payment: &yookassa.Payment{
		ID: "pay-1", Status: "succeeded", Paid: true, AmountKopecks: 1500, Currency: "RUB", RawJSON: []byte(`{}`),
	}}
	service, _ := newTestServiceNamed(t, repo, provider, config.BillingConfig{Enabled: true, ReturnURL: "https://example.ru/return"}, "offline")
	if service.ProviderName() != "offline" {
		t.Fatalf("имя провайдера = %q", service.ProviderName())
	}

	order, err := service.CreateOrder(ctx, userID, plan.ID, "key")
	if err != nil {
		t.Fatalf("создать заказ: %v", err)
	}
	payment, _, err := service.PayOrder(ctx, userID, order.ID, "pay-key")
	if err != nil {
		t.Fatalf("оплатить: %v", err)
	}
	if payment.Provider != "offline" {
		t.Fatalf("провайдер платежа = %q", payment.Provider)
	}

	payload := []byte(`{"event":"payment.succeeded","object":{"id":"pay-1","status":"succeeded","paid":true,"metadata":{"order_id":"` + order.ID.String() + `"}}}`)
	if _, err := service.HandleWebhook(ctx, payload); err != nil {
		t.Fatalf("уведомление от выбранного провайдера: %v", err)
	}
	if _, err := repo.GetActiveSubscription(ctx, nil, userID, examID, time.Date(2026, time.December, 9, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("подписка не активирована: %v", err)
	}
}
