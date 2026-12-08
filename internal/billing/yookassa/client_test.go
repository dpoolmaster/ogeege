package yookassa

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// roundTripFunc подменяет транспорт HTTP-клиента в тестах.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func respond(status int, body string) roundTripFunc {
	return func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: status,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     make(http.Header),
		}, nil
	}
}

func newTestClient(transport http.RoundTripper) *Client {
	return NewClient(Options{
		BaseURL:   "https://api.example.ru",
		ShopID:    "shop",
		SecretKey: "secret",
		Timeout:   time.Second,
		Transport: transport,
	})
}

func TestCreatePaymentSuccess(t *testing.T) {
	var captured *http.Request
	client := newTestClient(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		captured = request

		return respond(http.StatusOK, `{"id":"pay-1","status":"pending","paid":false,"amount":{"value":"15.00","currency":"RUB"},"confirmation":{"confirmation_url":"https://pay"}}`)(request)
	}))

	payment, err := client.CreatePayment(context.Background(), CreatePaymentInput{
		IdempotencyKey: "key-1", AmountKopecks: 1500, Description: "Подписка",
		ReturnURL: "https://return", OrderID: "order-1", UserID: "user-1",
	})
	if err != nil {
		t.Fatalf("CreatePayment: %v", err)
	}
	if payment.ID != "pay-1" || payment.AmountKopecks != 1500 || payment.ConfirmationURL != "https://pay" {
		t.Fatalf("платёж = %+v", payment)
	}
	if captured.Header.Get("Idempotence-Key") != "key-1" {
		t.Fatal("не передан заголовок Idempotence-Key")
	}
	if !strings.HasPrefix(captured.Header.Get("Authorization"), "Basic ") {
		t.Fatal("не передана Basic-аутентификация")
	}
}

func TestProviderErrors(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		temporary bool
	}{
		{name: "400", status: http.StatusBadRequest, body: `{"description":"bad"}`},
		{name: "401", status: http.StatusUnauthorized, body: `{}`},
		{name: "429", status: http.StatusTooManyRequests, body: `{}`, temporary: true},
		{name: "500", status: http.StatusInternalServerError, body: `{}`, temporary: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := newTestClient(respond(tt.status, tt.body))
			_, err := client.GetPayment(context.Background(), "pay-1")
			var providerErr *Error
			if !errors.As(err, &providerErr) {
				t.Fatalf("ожидалась ошибка провайдера, получено %v", err)
			}
			if providerErr.StatusCode != tt.status {
				t.Fatalf("статус = %d", providerErr.StatusCode)
			}
			if providerErr.IsTemporary() != tt.temporary {
				t.Fatalf("temporary = %v", providerErr.IsTemporary())
			}
		})
	}
}

func TestInvalidJSON(t *testing.T) {
	client := newTestClient(respond(http.StatusOK, `not-json`))
	if _, err := client.GetPayment(context.Background(), "pay-1"); !errors.Is(err, ErrInvalidResponse) {
		t.Fatalf("ожидалась ошибка разбора, получено %v", err)
	}
}

func TestTimeout(t *testing.T) {
	client := NewClient(Options{
		BaseURL:   "https://api.example.ru",
		ShopID:    "shop",
		SecretKey: "secret",
		Timeout:   10 * time.Millisecond,
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			time.Sleep(50 * time.Millisecond)

			return respond(http.StatusOK, `{}`)(nil)
		}),
	})
	if _, err := client.GetPayment(context.Background(), "pay-1"); err == nil {
		t.Fatal("ожидалась ошибка таймаута")
	}
}

func TestCreateRefund(t *testing.T) {
	client := newTestClient(respond(http.StatusOK, `{"id":"refund-1","status":"succeeded","amount":{"value":"5.00","currency":"RUB"}}`))
	refund, err := client.CreateRefund(context.Background(), CreateRefundInput{
		IdempotencyKey: "refund-key", PaymentID: "pay-1", AmountKopecks: 500,
	})
	if err != nil {
		t.Fatalf("CreateRefund: %v", err)
	}
	if refund.ID != "refund-1" || refund.AmountKopecks != 500 {
		t.Fatalf("возврат = %+v", refund)
	}
}
