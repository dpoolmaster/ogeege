// Package offline реализует платёжный провайдер без внешней сети.
//
// Провайдер подменяет только интерфейс yookassa.Provider: создание заказа,
// обработка уведомления, сверка суммы, идемпотентность и активация подписки
// остаются боевым кодом. Состояние платежей хранится в памяти процесса и
// теряется при перезапуске; незавершённый заказ при этом остаётся в базе и
// оплату можно повторить.
package offline

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/google/uuid"

	"oge-ege/internal/billing/yookassa"
	"oge-ege/internal/shared/ids"
)

// Состояния офлайн-платежа повторяют состояния провайдера.
const (
	statusPending   = "pending"
	statusSucceeded = "succeeded"
	statusCanceled  = "canceled"
	currencyRUB     = "RUB"
)

// Options содержит настройки офлайн-провайдера.
type Options struct {
	// ConfirmationURL — базовый адрес экрана подтверждения; к нему добавляется
	// идентификатор заказа.
	ConfirmationURL string
}

// Provider — офлайн-провайдер платежей.
type Provider struct {
	mu              sync.Mutex
	confirmationURL string
	payments        map[string]*yookassa.Payment
	refunds         map[string]*yookassa.Refund
}

// NewProvider создаёт офлайн-провайдер.
func NewProvider(options Options) *Provider {
	return &Provider{
		confirmationURL: strings.TrimRight(strings.TrimSpace(options.ConfirmationURL), "/"),
		payments:        make(map[string]*yookassa.Payment),
		refunds:         make(map[string]*yookassa.Refund),
	}
}

// ConfirmationURL возвращает адрес экрана подтверждения для заказа.
func (p *Provider) ConfirmationURL(orderID string) string {
	return p.confirmationURL + "/" + strings.TrimSpace(orderID)
}

// CreatePayment создаёт платёж в состоянии ожидания.
func (p *Provider) CreatePayment(_ context.Context, in yookassa.CreatePaymentInput) (*yookassa.Payment, error) {
	id, err := ids.New()
	if err != nil {
		return nil, fmt.Errorf("создать идентификатор офлайн-платежа: %w", err)
	}

	currency := in.Currency
	if currency == "" {
		currency = currencyRUB
	}
	payment := &yookassa.Payment{
		ID:            id.String(),
		Status:        statusPending,
		Paid:          false,
		AmountKopecks: in.AmountKopecks,
		Currency:      currency,
	}
	payment.ConfirmationURL = p.ConfirmationURL(in.OrderID)
	payment.RawJSON = rawPayment(payment)

	p.mu.Lock()
	p.payments[payment.ID] = payment
	p.mu.Unlock()

	return copyPayment(payment), nil
}

// GetPayment возвращает состояние платежа. Неизвестный платёж возвращает
// незавершённое состояние, а не ошибку: ошибка провайдера превратилась бы в
// «сервис недоступен» и заставила бы провайдера повторять уведомление.
func (p *Provider) GetPayment(_ context.Context, id string) (*yookassa.Payment, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	payment, ok := p.payments[strings.TrimSpace(id)]
	if !ok {
		return &yookassa.Payment{Status: statusPending, Currency: currencyRUB}, nil
	}

	return copyPayment(payment), nil
}

// CreateRefund фиксирует возврат по платежу.
func (p *Provider) CreateRefund(_ context.Context, in yookassa.CreateRefundInput) (*yookassa.Refund, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	payment, ok := p.payments[strings.TrimSpace(in.PaymentID)]
	if !ok {
		return nil, fmt.Errorf("офлайн-платёж %q не найден", in.PaymentID)
	}
	currency := in.Currency
	if currency == "" {
		currency = payment.Currency
	}
	refund := &yookassa.Refund{
		ID:            uuid.Must(uuid.NewV7()).String(),
		Status:        statusSucceeded,
		AmountKopecks: in.AmountKopecks,
		Currency:      currency,
	}
	p.refunds[refund.ID] = refund

	return refund, nil
}

// MarkPaid переводит платёж в успешное состояние. Сумма из аргумента позволяет
// воспроизвести расхождение суммы; нулевое значение оставляет созданную сумму.
func (p *Provider) MarkPaid(paymentID string, amountKopecks int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	payment, ok := p.payments[strings.TrimSpace(paymentID)]
	if !ok {
		return fmt.Errorf("офлайн-платёж %q не найден", paymentID)
	}
	if amountKopecks != 0 {
		payment.AmountKopecks = amountKopecks
	}
	payment.Status = statusSucceeded
	payment.Paid = true
	payment.RawJSON = rawPayment(payment)

	return nil
}

// MarkCanceled переводит платёж в отменённое состояние.
func (p *Provider) MarkCanceled(paymentID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	payment, ok := p.payments[strings.TrimSpace(paymentID)]
	if !ok {
		return fmt.Errorf("офлайн-платёж %q не найден", paymentID)
	}
	payment.Status = statusCanceled
	payment.Paid = false
	payment.RawJSON = rawPayment(payment)

	return nil
}

// rawPayment собирает тело ответа в том же виде, в каком его читает сервис:
// ссылка подтверждения лежит во вложенном объекте confirmation.
func rawPayment(payment *yookassa.Payment) []byte {
	raw, err := json.Marshal(struct {
		ID           string `json:"id"`
		Status       string `json:"status"`
		Paid         bool   `json:"paid"`
		Confirmation struct {
			Type            string `json:"type"`
			ConfirmationURL string `json:"confirmation_url"`
		} `json:"confirmation"`
		Amount struct {
			Value    string `json:"value"`
			Currency string `json:"currency"`
		} `json:"amount"`
	}{
		ID:     payment.ID,
		Status: payment.Status,
		Paid:   payment.Paid,
		Confirmation: struct {
			Type            string `json:"type"`
			ConfirmationURL string `json:"confirmation_url"`
		}{Type: "redirect", ConfirmationURL: payment.ConfirmationURL},
		Amount: struct {
			Value    string `json:"value"`
			Currency string `json:"currency"`
		}{Value: formatAmount(payment.AmountKopecks), Currency: payment.Currency},
	})
	if err != nil {
		return []byte(`{}`)
	}

	return raw
}

func formatAmount(kopecks int64) string {
	sign := ""
	if kopecks < 0 {
		sign = "-"
		kopecks = -kopecks
	}

	return fmt.Sprintf("%s%d.%02d", sign, kopecks/100, kopecks%100)
}

func copyPayment(payment *yookassa.Payment) *yookassa.Payment {
	copied := *payment
	copied.RawJSON = append([]byte(nil), payment.RawJSON...)

	return &copied
}
