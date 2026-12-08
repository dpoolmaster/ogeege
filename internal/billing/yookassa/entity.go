// Package yookassa реализует HTTP-клиент платёжного провайдера YooKassa.
package yookassa

import (
	"context"
	"errors"
	"fmt"
)

// Provider описывает методы платёжного провайдера, нужные модулю billing.
type Provider interface {
	CreatePayment(ctx context.Context, in CreatePaymentInput) (*Payment, error)
	GetPayment(ctx context.Context, id string) (*Payment, error)
	CreateRefund(ctx context.Context, in CreateRefundInput) (*Refund, error)
}

// CreatePaymentInput — запрос создания платежа.
type CreatePaymentInput struct {
	IdempotencyKey string
	AmountKopecks  int64
	Currency       string
	Description    string
	ReturnURL      string
	OrderID        string
	UserID         string
	ReceiptEmail   string
}

// CreateRefundInput — запрос возврата.
type CreateRefundInput struct {
	IdempotencyKey string
	PaymentID      string
	AmountKopecks  int64
	Currency       string
}

// Payment — ответ провайдера по платежу.
type Payment struct {
	ID                  string
	Status              string
	Paid                bool
	AmountKopecks       int64
	Currency            string
	ConfirmationURL     string
	ReceiptRegistration string
	RawJSON             []byte
}

// Refund — ответ провайдера по возврату.
type Refund struct {
	ID            string
	Status        string
	AmountKopecks int64
	Currency      string
	RawJSON       []byte
}

// Error — ошибка ответа провайдера.
type Error struct {
	StatusCode int
	Message    string
}

// Error возвращает текст ошибки.
func (e *Error) Error() string {
	return fmt.Sprintf("yookassa: статус %d: %s", e.StatusCode, e.Message)
}

// IsTemporary сообщает, что запрос можно повторить.
func (e *Error) IsTemporary() bool {
	return e.StatusCode == 429 || e.StatusCode >= 500
}

// ErrInvalidResponse — провайдер вернул некорректный ответ.
var ErrInvalidResponse = errors.New("yookassa: некорректный ответ провайдера")
