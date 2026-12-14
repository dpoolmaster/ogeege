package offline

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"oge-ege/internal/billing/yookassa"
)

func newTestProvider() *Provider {
	return NewProvider(Options{ConfirmationURL: "http://localhost:8092/app/billing/confirm"})
}

func TestCreateGetPayment(t *testing.T) {
	ctx := context.Background()
	provider := newTestProvider()

	created, err := provider.CreatePayment(ctx, yookassa.CreatePaymentInput{
		AmountKopecks: 149000,
		Currency:      "RUB",
		OrderID:       "order-1",
	})
	if err != nil {
		t.Fatalf("CreatePayment: %v", err)
	}
	if created.ID == "" {
		t.Fatal("пустой идентификатор платежа")
	}
	if created.Status != statusPending || created.Paid {
		t.Fatalf("состояние = %q/%t", created.Status, created.Paid)
	}
	if created.AmountKopecks != 149000 || created.Currency != "RUB" {
		t.Fatalf("сумма = %d %q", created.AmountKopecks, created.Currency)
	}

	got, err := provider.GetPayment(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetPayment: %v", err)
	}
	if got.ID != created.ID || got.Status != statusPending {
		t.Fatalf("прочитан платёж %+v", got)
	}
}

func TestGetUnknownPaymentIsPending(t *testing.T) {
	payment, err := newTestProvider().GetPayment(context.Background(), "missing")
	if err != nil {
		t.Fatalf("ожидалось незавершённое состояние без ошибки, получено %v", err)
	}
	if payment.Status != statusPending || payment.Paid {
		t.Fatalf("состояние = %q/%t", payment.Status, payment.Paid)
	}
}

func TestCreateRefund(t *testing.T) {
	ctx := context.Background()
	provider := newTestProvider()
	created, err := provider.CreatePayment(ctx, yookassa.CreatePaymentInput{AmountKopecks: 99000, OrderID: "order-2"})
	if err != nil {
		t.Fatalf("CreatePayment: %v", err)
	}

	refund, err := provider.CreateRefund(ctx, yookassa.CreateRefundInput{
		PaymentID:     created.ID,
		AmountKopecks: 99000,
	})
	if err != nil {
		t.Fatalf("CreateRefund: %v", err)
	}
	if refund.Status != statusSucceeded || refund.AmountKopecks != 99000 {
		t.Fatalf("возврат = %+v", refund)
	}

	if _, err := provider.CreateRefund(ctx, yookassa.CreateRefundInput{PaymentID: "missing"}); err == nil {
		t.Fatal("возврат по неизвестному платежу должен отклоняться")
	}
}

// TestConfirmationURLReadableByService проверяет требование сервиса: ссылка
// подтверждения должна лежать во вложенном объекте confirmation, иначе повторный
// запрос оплаты вернёт пустую ссылку.
func TestConfirmationURLReadableByService(t *testing.T) {
	ctx := context.Background()
	provider := newTestProvider()
	created, err := provider.CreatePayment(ctx, yookassa.CreatePaymentInput{AmountKopecks: 1000, OrderID: "order-3"})
	if err != nil {
		t.Fatalf("CreatePayment: %v", err)
	}
	if created.ConfirmationURL == "" {
		t.Fatal("пустая ссылка в ответе создания")
	}

	got, err := provider.GetPayment(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetPayment: %v", err)
	}
	if got.ConfirmationURL != created.ConfirmationURL {
		t.Fatalf("ссылка при чтении = %q, ожидалась %q", got.ConfirmationURL, created.ConfirmationURL)
	}

	var payload struct {
		Confirmation struct {
			URL string `json:"confirmation_url"`
		} `json:"confirmation"`
	}
	if err := json.Unmarshal(got.RawJSON, &payload); err != nil {
		t.Fatalf("разобрать RawJSON: %v", err)
	}
	if payload.Confirmation.URL != created.ConfirmationURL {
		t.Fatalf("во вложенной ссылке %q, ожидалась %q", payload.Confirmation.URL, created.ConfirmationURL)
	}
	if !strings.Contains(payload.Confirmation.URL, "/order-3") {
		t.Fatalf("ссылка не содержит заказ: %q", payload.Confirmation.URL)
	}
}

func TestMarkPaidAndCanceled(t *testing.T) {
	ctx := context.Background()
	provider := newTestProvider()
	created, _ := provider.CreatePayment(ctx, yookassa.CreatePaymentInput{AmountKopecks: 5000, OrderID: "order-4"})

	if err := provider.MarkPaid(created.ID, 0); err != nil {
		t.Fatalf("MarkPaid: %v", err)
	}
	paid, _ := provider.GetPayment(ctx, created.ID)
	if paid.Status != statusSucceeded || !paid.Paid {
		t.Fatalf("состояние после оплаты = %q/%t", paid.Status, paid.Paid)
	}
	if paid.AmountKopecks != 5000 {
		t.Fatalf("сумма изменилась без указания: %d", paid.AmountKopecks)
	}

	if err := provider.MarkCanceled(created.ID); err != nil {
		t.Fatalf("MarkCanceled: %v", err)
	}
	canceled, _ := provider.GetPayment(ctx, created.ID)
	if canceled.Status != statusCanceled || canceled.Paid {
		t.Fatalf("состояние после отмены = %q/%t", canceled.Status, canceled.Paid)
	}
}

func TestMarkPaidReportsActualAmount(t *testing.T) {
	ctx := context.Background()
	provider := newTestProvider()
	created, _ := provider.CreatePayment(ctx, yookassa.CreatePaymentInput{AmountKopecks: 5000, OrderID: "order-5"})

	if err := provider.MarkPaid(created.ID, 1); err != nil {
		t.Fatalf("MarkPaid: %v", err)
	}
	paid, _ := provider.GetPayment(ctx, created.ID)
	if paid.AmountKopecks != 1 {
		t.Fatalf("сумма = %d, ожидалась подменённая 1", paid.AmountKopecks)
	}
}
