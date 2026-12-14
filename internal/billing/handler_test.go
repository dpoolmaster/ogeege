package billing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/shared/httpserver"
)

// stubService подменяет нужные методы ServiceAPI.
type stubService struct {
	ServiceAPI
	handle      func(ctx context.Context, raw []byte) (WebhookResult, error)
	getPay      func(ctx context.Context, userID, paymentID uuid.UUID) (*PaymentView, error)
	listPlans   func(ctx context.Context, userID uuid.UUID, examCode string) ([]PlanView, error)
	createOrder func(ctx context.Context, userID, planID uuid.UUID, idempotencyKey string) (*Order, error)
	payOrder    func(ctx context.Context, userID, orderID uuid.UUID, idempotencyKey string) (*Payment, string, error)
}

func (s stubService) HandleWebhook(ctx context.Context, raw []byte) (WebhookResult, error) {
	return s.handle(ctx, raw)
}

func (s stubService) GetPayment(ctx context.Context, userID, paymentID uuid.UUID) (*PaymentView, error) {
	return s.getPay(ctx, userID, paymentID)
}

func (s stubService) ListPlans(ctx context.Context, userID uuid.UUID, examCode string) ([]PlanView, error) {
	return s.listPlans(ctx, userID, examCode)
}

func (s stubService) CreateOrder(ctx context.Context, userID, planID uuid.UUID, idempotencyKey string) (*Order, error) {
	return s.createOrder(ctx, userID, planID, idempotencyKey)
}

func (s stubService) PayOrder(ctx context.Context, userID, orderID uuid.UUID, idempotencyKey string) (*Payment, string, error) {
	return s.payOrder(ctx, userID, orderID, idempotencyKey)
}

func testHandler(service ServiceAPI) (*gin.Engine, *Handler) {
	gin.SetMode(gin.TestMode)
	csrf := httpserver.NewCSRF("test-secret", false, func(*gin.Context) string { return "billing" })
	handler := NewHandler(service, csrf, slog.New(slog.NewTextHandler(io.Discard, nil)), "Верно", true, false)
	router := gin.New()
	return router, handler
}

func TestWebhookMethodAndSize(t *testing.T) {
	router, handler := testHandler(stubService{handle: func(context.Context, []byte) (WebhookResult, error) {
		return WebhookResult{}, nil
	}})
	handler.RegisterWebhook(router)

	t.Run("GET отклоняется", func(t *testing.T) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/webhooks/yookassa", nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("статус = %d", rec.Code)
		}
	})

	t.Run("превышение размера", func(t *testing.T) {
		body := strings.Repeat("x", maxWebhookBytes+10)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/webhooks/yookassa", strings.NewReader(body)))
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("статус = %d", rec.Code)
		}
	})
}

func TestWebhookStatusCodes(t *testing.T) {
	t.Run("неизвестный заказ", func(t *testing.T) {
		router, handler := testHandler(stubService{handle: func(context.Context, []byte) (WebhookResult, error) {
			return WebhookResult{}, ErrUnknownEvent
		}})
		handler.RegisterWebhook(router)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/webhooks/yookassa", strings.NewReader("{}")))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("статус = %d", rec.Code)
		}
	})

	t.Run("ошибка обработки", func(t *testing.T) {
		router, handler := testHandler(stubService{handle: func(context.Context, []byte) (WebhookResult, error) {
			return WebhookResult{}, errors.New("boom")
		}})
		handler.RegisterWebhook(router)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/webhooks/yookassa", strings.NewReader("{}")))
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("статус = %d", rec.Code)
		}
	})

	t.Run("повтор", func(t *testing.T) {
		router, handler := testHandler(stubService{handle: func(context.Context, []byte) (WebhookResult, error) {
			return WebhookResult{Duplicate: true}, nil
		}})
		handler.RegisterWebhook(router)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/webhooks/yookassa", strings.NewReader("{}")))
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d", rec.Code)
		}
	})
}

func TestGetPaymentForbiddenForForeign(t *testing.T) {
	router, handler := testHandler(stubService{getPay: func(context.Context, uuid.UUID, uuid.UUID) (*PaymentView, error) {
		return nil, ErrForbidden
	}})
	router.GET("/billing/payments/:id", func(c *gin.Context) {
		c.Set("auth_user", &auth.User{ID: uuid.New(), Role: auth.RoleStudent})
		handler.getPayment(c)
	})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/billing/payments/"+uuid.NewString(), nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("статус = %d", rec.Code)
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("разобрать ответ: %v", err)
	}
	if _, ok := payload["error"]; !ok {
		t.Fatalf("ответ не содержит ошибку: %s", rec.Body.String())
	}
}

func TestBillingPageStates(t *testing.T) {
	tests := []struct {
		name  string
		data  PageData
		check string
	}{
		{
			name:  "недоступность при выключенных платежах",
			data:  PageData{Brand: "Верно", State: stateUnavailable, Message: "Платежи временно отключены"},
			check: "Платежи временно недоступны",
		},
		{
			name:  "пустой список",
			data:  PageData{Brand: "Верно", State: stateEmpty, Message: "Нет тарифов"},
			check: "Тарифы пока не опубликованы",
		},
		{
			name: "успех",
			data: PageData{Brand: "Верно", State: stateOK, Plans: []PlanView{{
				Plan: Plan{ID: uuid.New(), Title: "Месяц", PriceKopecks: 149000, Period: PeriodMonth, Features: []string{FeatureForecast}},
			}}},
			check: "1\u00a0490 ₽",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buffer bytes.Buffer
			if err := BillingPage(tt.data).Render(context.Background(), &buffer); err != nil {
				t.Fatalf("render: %v", err)
			}
			html := buffer.String()
			if !strings.Contains(html, tt.check) {
				t.Fatalf("нет %q в выводе", tt.check)
			}
			if strings.Count(html, "<h1") != 1 {
				t.Fatalf("ожидался один H1, найдено %d", strings.Count(html, "<h1"))
			}
		})
	}
}

func TestHistoryPageEmpty(t *testing.T) {
	var buffer bytes.Buffer
	if err := HistoryPage(PageData{Brand: "Верно", State: stateEmpty}).Render(context.Background(), &buffer); err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(buffer.String(), "Пока нет подписок и платежей") {
		t.Fatal("нет пустого состояния истории")
	}
}

func TestShowBillingRequiresStudentRole(t *testing.T) {
	router, handler := testHandler(stubService{listPlans: func(context.Context, uuid.UUID, string) ([]PlanView, error) {
		return nil, nil
	}})
	router.GET("/app/billing", func(c *gin.Context) {
		c.Set("auth_user", &auth.User{ID: uuid.New(), Role: auth.RoleMethodist})
		handler.ShowBilling(c)
	})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/billing", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("статус = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "только ученику") {
		t.Fatalf("нет объяснения доступа: %s", rec.Body.String())
	}
}

func TestPlanCardRendersCSRFToken(t *testing.T) {
	planID := uuid.New()
	var buffer bytes.Buffer
	data := PageData{
		Brand:        "Верно",
		State:        stateOK,
		CSRF:         "test-token",
		Plans:        []PlanView{{Plan: Plan{ID: planID, Title: "Месяц", PriceKopecks: 149000, Period: PeriodMonth}}},
		PurchaseKeys: map[uuid.UUID]string{planID: "purchase-key"},
	}
	if err := BillingPage(data).Render(context.Background(), &buffer); err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(buffer.String(), `name="csrf_token" value="test-token"`) {
		t.Fatalf("форма заказа не содержит CSRF-токен: %s", buffer.String())
	}
}

func TestCreateOrderFormRequiresCSRF(t *testing.T) {
	tests := []struct {
		name         string
		withToken    bool
		wantCalled   bool
		wantRedirect string
	}{
		{name: "без токена запрос отклоняется", withToken: false, wantCalled: false},
		{name: "с токеном запрос доходит до сервиса", withToken: true, wantCalled: true, wantRedirect: "/app/billing/history"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			planID := uuid.New()
			service := stubService{
				createOrder: func(context.Context, uuid.UUID, uuid.UUID, string) (*Order, error) {
					calls++

					return &Order{ID: uuid.New(), PlanID: planID}, nil
				},
				payOrder: func(context.Context, uuid.UUID, uuid.UUID, string) (*Payment, string, error) {
					return &Payment{ID: uuid.New()}, "", nil
				},
			}
			_, router, _ := newFormRouter(service)

			req := httptest.NewRequest(http.MethodPost, "/app/billing/orders",
				strings.NewReader("plan_id="+planID.String()+"&idempotency_key=key"))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if tt.withToken {
				token, cookie := issueToken(t, router)
				req.AddCookie(cookie)
				req.Header.Set("X-CSRF-Token", token)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if tt.withToken {
				if calls != 1 {
					t.Fatalf("сервис вызван %d раз, ожидался 1", calls)
				}
				if rec.Code != http.StatusSeeOther {
					t.Fatalf("статус = %d", rec.Code)
				}
				if location := rec.Header().Get("Location"); location != tt.wantRedirect {
					t.Fatalf("redirect = %q", location)
				}

				return
			}
			if calls != 0 {
				t.Fatalf("сервис вызван %d раз, ожидалось 0", calls)
			}
			if rec.Code != http.StatusForbidden {
				t.Fatalf("статус = %d", rec.Code)
			}
		})
	}
}

func newFormRouter(service ServiceAPI) (*Handler, *gin.Engine, *httpserver.CSRF) {
	gin.SetMode(gin.TestMode)
	csrf := httpserver.NewCSRF("test-secret", false, func(*gin.Context) string { return "billing" })
	handler := NewHandler(service, csrf, slog.New(slog.NewTextHandler(io.Discard, nil)), "Верно", true, false)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		auth.WithUser(c, &auth.User{ID: uuid.New(), Role: auth.RoleStudent, Status: auth.StatusActive})
		c.Next()
	})
	router.Use(csrf.Middleware())
	router.GET("/token", func(c *gin.Context) { c.String(http.StatusOK, csrf.Token(c)) })
	handler.RegisterHTML(router)

	return handler, router, csrf
}

func issueToken(t *testing.T, router *gin.Engine) (string, *http.Cookie) {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/token", nil))
	token := strings.TrimSpace(rec.Body.String())
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "csrf_token" {
			return token, cookie
		}
	}
	t.Fatal("cookie CSRF не установлена")

	return "", nil
}
