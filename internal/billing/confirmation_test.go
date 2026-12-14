package billing

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/billing/offline"
	"oge-ege/internal/billing/yookassa"
	"oge-ege/internal/shared/config"
	"oge-ege/internal/shared/httpserver"
)

func newOfflineService(t *testing.T, repo *fakeRepo) (*Service, *offline.Provider) {
	t.Helper()
	provider := offline.NewProvider(offline.Options{ConfirmationURL: "http://localhost/app/billing/offline"})
	now := time.Date(2026, time.December, 9, 10, 0, 0, 0, time.UTC)
	service := NewService(Options{
		Repository:   repo,
		Tx:           fakeTx{repo: repo},
		Clock:        &fakeClock{now: now},
		Provider:     provider,
		ProviderName: ProviderOffline,
		Content:      fakeContent{},
		Profile:      fakeProfile{timezone: "UTC"},
		Account:      fakeAccount{email: "student@example.ru"},
		Config:       config.BillingConfig{Enabled: true, ReturnURL: "https://example.ru/return"},
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	service.SetOfflineController(provider)

	return service, provider
}

func TestGetOrderPaymentRejectsForeignOrder(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	owner := uuid.New()
	stranger := uuid.New()
	repo := newFakeRepo()
	plan := publishedPlan(t, repo, examID, 1500)
	service, _ := newOfflineService(t, repo)

	order, err := service.CreateOrder(ctx, owner, plan.ID, "key")
	if err != nil {
		t.Fatalf("создать заказ: %v", err)
	}
	if _, _, err := service.PayOrder(ctx, owner, order.ID, "pay-key"); err != nil {
		t.Fatalf("оплатить: %v", err)
	}

	view, err := service.GetOrderPayment(ctx, stranger, order.ID)
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("ожидался отказ, получено %v", err)
	}
	if view != nil {
		t.Fatalf("данные чужого заказа раскрыты: %+v", view)
	}

	if _, err := service.ConfirmOfflinePayment(ctx, stranger, order.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("подтверждение чужого заказа, получено %v", err)
	}
}

func TestConfirmOfflinePaymentActivatesOnce(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	userID := uuid.New()
	repo := newFakeRepo()
	plan := publishedPlan(t, repo, examID, 1500)
	notifier := &fakeNotifier{}
	service, _ := newOfflineService(t, repo)
	service.notifier = notifier

	order, err := service.CreateOrder(ctx, userID, plan.ID, "key")
	if err != nil {
		t.Fatalf("создать заказ: %v", err)
	}
	if _, _, err := service.PayOrder(ctx, userID, order.ID, "pay-key"); err != nil {
		t.Fatalf("оплатить: %v", err)
	}

	view, err := service.ConfirmOfflinePayment(ctx, userID, order.ID)
	if err != nil {
		t.Fatalf("подтвердить: %v", err)
	}
	if view.Order.Status != OrderPaid {
		t.Fatalf("статус заказа = %s", view.Order.Status)
	}
	if view.Payment == nil || view.Payment.Status != PaymentSucceeded {
		t.Fatalf("статус платежа = %+v", view.Payment)
	}
	now := time.Date(2026, time.December, 9, 10, 0, 0, 0, time.UTC)
	sub, err := repo.GetActiveSubscription(ctx, nil, userID, examID, now)
	if err != nil {
		t.Fatalf("подписка не активирована: %v", err)
	}
	firstEnd := sub.CurrentPeriodEnd
	if len(notifier.messages) != 1 {
		t.Fatalf("писем об оплате = %d, ожидалось 1", len(notifier.messages))
	}

	if _, err := service.ConfirmOfflinePayment(ctx, userID, order.ID); err != nil {
		t.Fatalf("повторное подтверждение: %v", err)
	}
	again, err := repo.GetActiveSubscription(ctx, nil, userID, examID, now)
	if err != nil {
		t.Fatalf("подписка пропала: %v", err)
	}
	if !again.CurrentPeriodEnd.Equal(firstEnd) {
		t.Fatalf("подписка продлена второй раз: %s -> %s", firstEnd, again.CurrentPeriodEnd)
	}
	if len(notifier.messages) != 1 {
		t.Fatalf("второе письмо об оплате: %d", len(notifier.messages))
	}
}

func TestCancelOfflinePaymentCancelsOrder(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	userID := uuid.New()
	repo := newFakeRepo()
	plan := publishedPlan(t, repo, examID, 1500)
	service, _ := newOfflineService(t, repo)

	order, _ := service.CreateOrder(ctx, userID, plan.ID, "key")
	if _, _, err := service.PayOrder(ctx, userID, order.ID, "pay-key"); err != nil {
		t.Fatalf("оплатить: %v", err)
	}

	view, err := service.CancelOfflinePayment(ctx, userID, order.ID)
	if err != nil {
		t.Fatalf("отменить: %v", err)
	}
	if view.Order.Status != OrderCanceled {
		t.Fatalf("статус заказа = %s", view.Order.Status)
	}
	if view.Payment == nil || view.Payment.Status != PaymentCanceled {
		t.Fatalf("статус платежа = %+v", view.Payment)
	}
	if _, err := repo.GetActiveSubscription(ctx, nil, userID, examID, time.Now()); !errors.Is(err, ErrNotFound) {
		t.Fatal("подписка не должна активироваться при отмене")
	}
}

func TestOfflineAmountMismatchDoesNotActivate(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	userID := uuid.New()
	repo := newFakeRepo()
	plan := publishedPlan(t, repo, examID, 1500)
	service, provider := newOfflineService(t, repo)

	order, err := service.CreateOrder(ctx, userID, plan.ID, "key")
	if err != nil {
		t.Fatalf("создать заказ: %v", err)
	}
	payment, _, err := service.PayOrder(ctx, userID, order.ID, "pay-key")
	if err != nil {
		t.Fatalf("оплатить: %v", err)
	}

	// Провайдер сообщает сумму, отличную от суммы заказа.
	if err := provider.MarkPaid(payment.ProviderPaymentID, 999); err != nil {
		t.Fatalf("MarkPaid: %v", err)
	}
	payload := offlineNotification("payment.succeeded", payment.ProviderPaymentID, order.ID)
	result, err := service.HandleWebhook(ctx, payload)
	if err != nil {
		t.Fatalf("вебхук: %v", err)
	}
	if !result.Ignored {
		t.Fatal("расхождение суммы должно игнорироваться")
	}
	stored, err := repo.GetPayment(ctx, nil, payment.ID)
	if err != nil {
		t.Fatalf("прочитать платёж: %v", err)
	}
	if stored.Status != PaymentPending {
		t.Fatalf("платёж подтверждён при расхождении суммы: %s", stored.Status)
	}
	if _, err := repo.GetActiveSubscription(ctx, nil, userID, examID, time.Date(2026, time.December, 9, 10, 0, 0, 0, time.UTC)); !errors.Is(err, ErrNotFound) {
		t.Fatal("подписка не должна активироваться при расхождении суммы")
	}
}

func TestOfflineUnknownPaymentWebhookIsNotProviderError(t *testing.T) {
	ctx := context.Background()
	examID := uuid.New()
	userID := uuid.New()
	repo := newFakeRepo()
	plan := publishedPlan(t, repo, examID, 1500)
	service, _ := newOfflineService(t, repo)

	order, err := service.CreateOrder(ctx, userID, plan.ID, "key")
	if err != nil {
		t.Fatalf("создать заказ: %v", err)
	}
	// Платёж есть в базе, но офлайн-провайдер его не знает: так выглядит потеря
	// состояния при перезапуске процесса.
	payment := &Payment{
		ID: uuid.New(), OrderID: order.ID, Provider: ProviderOffline, ProviderPaymentID: "lost-payment",
		Status: PaymentPending, AmountKopecks: 1500, Currency: "RUB", IdempotencyKey: "pay-key",
		RawJSON: []byte(`{}`),
	}
	if err := repo.InsertPayment(ctx, nil, payment); err != nil {
		t.Fatalf("сохранить платёж: %v", err)
	}

	payload := offlineNotification("payment.succeeded", "lost-payment", order.ID)
	result, err := service.HandleWebhook(ctx, payload)
	if err != nil {
		t.Fatalf("неизвестный провайдеру платёж не должен давать ошибку провайдера: %v", err)
	}
	if !result.Ignored {
		t.Fatal("неизвестный провайдеру платёж должен игнорироваться")
	}
	stored, err := repo.GetPayment(ctx, nil, payment.ID)
	if err != nil {
		t.Fatalf("прочитать платёж: %v", err)
	}
	if stored.Status != PaymentPending {
		t.Fatalf("платёж подтверждён без данных провайдера: %s", stored.Status)
	}
}

func TestOfflineRoutesRegisteredOnlyForOfflineProvider(t *testing.T) {
	tests := []struct {
		name      string
		offline   bool
		wantFound bool
	}{
		{name: "офлайн-провайдер", offline: true, wantFound: true},
		{name: "реальный провайдер", offline: false, wantFound: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			_, router := newConfirmationRouter(tt.offline)
			found := false
			for _, route := range router.Routes() {
				if route.Method == http.MethodGet && route.Path == "/app/billing/offline/:id" {
					found = true
				}
			}
			if found != tt.wantFound {
				t.Fatalf("маршрут найден = %t, ожидалось %t", found, tt.wantFound)
			}
		})
	}
}

func TestConfirmationPageStates(t *testing.T) {
	orderID := uuid.New()
	tests := []struct {
		name  string
		data  ConfirmationPageData
		check string
	}{
		{
			name:  "ожидание подтверждения",
			data:  ConfirmationPageData{Brand: "Верно", State: statePending, OrderID: orderID, PlanTitle: "Месяц", Amount: 149000, CSRF: "token"},
			check: "Подтвердить оплату",
		},
		{
			name:  "успех",
			data:  ConfirmationPageData{Brand: "Верно", State: stateSuccess, Message: "Подписка активирована"},
			check: "Подписка активирована",
		},
		{
			name:  "ошибка",
			data:  ConfirmationPageData{Brand: "Верно", State: stateError, Message: "Заказ не найден."},
			check: "Не удалось открыть оплату",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buffer strings.Builder
			if err := ConfirmationPage(tt.data).Render(context.Background(), &buffer); err != nil {
				t.Fatalf("render: %v", err)
			}
			html := buffer.String()
			if !strings.Contains(html, tt.check) {
				t.Fatalf("нет %q в выводе", tt.check)
			}
			if strings.Count(html, "<h1") != 1 {
				t.Fatalf("ожидался один H1, найдено %d", strings.Count(html, "<h1"))
			}
			if tt.data.State == statePending {
				if !strings.Contains(html, `name="csrf_token" value="token"`) {
					t.Fatal("форма подтверждения без CSRF-токена")
				}
				if !strings.Contains(html, "/confirm") || !strings.Contains(html, "/cancel") {
					t.Fatal("нет кнопок подтверждения и отмены")
				}
			}
		})
	}
}

// newConfirmationRouter регистрирует маршруты экрана подтверждения.
func newConfirmationRouter(offlineEnabled bool) (*Handler, *gin.Engine) {
	csrf := httpserver.NewCSRF("test-secret", false, func(*gin.Context) string { return "billing" })
	service := offlineStubService{}
	handler := NewHandler(service, csrf, slog.New(slog.NewTextHandler(io.Discard, nil)), "Верно", true, false)
	if offlineEnabled {
		handler.EnableOffline()
	}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		auth.WithUser(c, &auth.User{ID: uuid.New(), Role: auth.RoleStudent, Status: auth.StatusActive})
		c.Next()
	})
	handler.RegisterOfflineHTML(router)

	return handler, router
}

// offlineStubService отдаёт заранее заданный платёж.
type offlineStubService struct {
	ServiceAPI
}

func (s offlineStubService) GetOrderPayment(context.Context, uuid.UUID, uuid.UUID) (*ConfirmationView, error) {
	return nil, ErrNotFound
}

func (s offlineStubService) ConfirmOfflinePayment(context.Context, uuid.UUID, uuid.UUID) (*ConfirmationView, error) {
	return nil, ErrNotFound
}

func (s offlineStubService) CancelOfflinePayment(context.Context, uuid.UUID, uuid.UUID) (*ConfirmationView, error) {
	return nil, ErrNotFound
}

var _ yookassa.Provider = (*offline.Provider)(nil)

func TestConfirmationPageNotFoundForForeignOrder(t *testing.T) {
	var buffer strings.Builder
	data := ConfirmationPageData{Brand: "Верно", State: stateError, Message: "Заказ не найден."}
	if err := ConfirmationPage(data).Render(context.Background(), &buffer); err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.Contains(buffer.String(), "Подтвердить оплату") {
		t.Fatal("ошибочное состояние не должно показывать кнопку подтверждения")
	}
}

func TestOfflineConfirmationHTTPRejectsForeignOrder(t *testing.T) {
	gin.SetMode(gin.TestMode)
	csrf := httpserver.NewCSRF("test-secret", false, func(*gin.Context) string { return "billing" })
	handler := NewHandler(offlineStubService{}, csrf, slog.New(slog.NewTextHandler(io.Discard, nil)), "Верно", true, false).EnableOffline()
	router := gin.New()
	router.Use(func(c *gin.Context) {
		auth.WithUser(c, &auth.User{ID: uuid.New(), Role: auth.RoleStudent, Status: auth.StatusActive})
		c.Next()
	})
	handler.RegisterOfflineHTML(router)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/billing/offline/"+uuid.NewString(), nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("статус = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "Подтвердить оплату") {
		t.Fatal("чужой заказ не должен показывать кнопку подтверждения")
	}
}
