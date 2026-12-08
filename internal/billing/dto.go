package billing

import (
	"time"

	"github.com/google/uuid"
)

// PlanResponse — JSON-представление тарифа.
type PlanResponse struct {
	ID           uuid.UUID      `json:"id"`
	Code         string         `json:"code"`
	Title        string         `json:"title"`
	ExamID       *uuid.UUID     `json:"exam_id,omitempty"`
	Period       string         `json:"period"`
	PriceKopecks int64          `json:"price_kopecks"`
	Features     []string       `json:"features"`
	Limits       map[string]int `json:"limits"`
	Status       string         `json:"status"`
	Current      bool           `json:"current,omitempty"`
}

// SubscriptionResponse — JSON-представление подписки.
type SubscriptionResponse struct {
	ID               uuid.UUID `json:"id"`
	PlanID           uuid.UUID `json:"plan_id"`
	PlanTitle        string    `json:"plan_title,omitempty"`
	ExamID           uuid.UUID `json:"exam_id"`
	Status           string    `json:"status"`
	StartedAt        time.Time `json:"started_at"`
	CurrentPeriodEnd time.Time `json:"current_period_end"`
	AutoRenew        bool      `json:"auto_renew"`
}

// PaymentResponse — JSON-представление платежа.
type PaymentResponse struct {
	ID                  uuid.UUID  `json:"id"`
	OrderID             uuid.UUID  `json:"order_id"`
	PlanTitle           string     `json:"plan_title,omitempty"`
	Status              string     `json:"status"`
	AmountKopecks       int64      `json:"amount_kopecks"`
	Currency            string     `json:"currency"`
	PaidAt              *time.Time `json:"paid_at,omitempty"`
	ReceiptRegistration string     `json:"receipt_registration"`
	ReceiptEmail        string     `json:"receipt_email"`
	CreatedAt           time.Time  `json:"created_at"`
}

// OrderResponse — JSON-представление заказа.
type OrderResponse struct {
	ID            uuid.UUID `json:"id"`
	PlanID        uuid.UUID `json:"plan_id"`
	AmountKopecks int64     `json:"amount_kopecks"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
}

// CreateOrderRequest — тело POST /api/billing/orders.
type CreateOrderRequest struct {
	PlanID uuid.UUID `json:"plan_id"`
}

// CreateOrderResponse — ответ на создание заказа.
type CreateOrderResponse struct {
	Order OrderResponse `json:"order"`
}

// PayOrderResponse — ответ на создание платежа.
type PayOrderResponse struct {
	Payment         PaymentResponse `json:"payment"`
	ConfirmationURL string          `json:"confirmation_url"`
}

// UpdatePlanRequest — тело PATCH /api/admin/plans/{id}.
type UpdatePlanRequest struct {
	Title        *string         `json:"title"`
	Period       *string         `json:"period"`
	PriceKopecks *int64          `json:"price_kopecks"`
	Features     *[]string       `json:"features"`
	Limits       *map[string]int `json:"limits"`
	Status       *string         `json:"status"`
}

// ActivateSubscriptionRequest — тело ручной активации.
type ActivateSubscriptionRequest struct {
	PlanID *uuid.UUID `json:"plan_id"`
}

// RefundRequest — тело возврата.
type RefundRequest struct {
	AmountKopecks int64  `json:"amount_kopecks"`
	Reason        string `json:"reason"`
}

// RefundResponse — ответ на возврат.
type RefundResponse struct {
	ID            uuid.UUID `json:"id"`
	PaymentID     uuid.UUID `json:"payment_id"`
	AmountKopecks int64     `json:"amount_kopecks"`
	Reason        string    `json:"reason"`
	CreatedAt     time.Time `json:"created_at"`
}

// toPlanResponse преобразует тариф в JSON-представление.
func toPlanResponse(plan Plan, current bool) PlanResponse {
	features := plan.Features
	if features == nil {
		features = []string{}
	}
	limits := plan.Limits
	if limits == nil {
		limits = map[string]int{}
	}

	return PlanResponse{
		ID: plan.ID, Code: plan.Code, Title: plan.Title, ExamID: plan.ExamID,
		Period: string(plan.Period), PriceKopecks: plan.PriceKopecks,
		Features: features, Limits: limits, Status: string(plan.Status), Current: current,
	}
}

func toSubscriptionResponse(view SubscriptionView) SubscriptionResponse {
	return SubscriptionResponse{
		ID: view.ID, PlanID: view.PlanID, PlanTitle: view.PlanTitle, ExamID: view.ExamID,
		Status: string(view.Status), StartedAt: view.StartedAt,
		CurrentPeriodEnd: view.CurrentPeriodEnd, AutoRenew: view.AutoRenew,
	}
}

func toPaymentResponse(view PaymentView) PaymentResponse {
	return PaymentResponse{
		ID: view.ID, OrderID: view.OrderID, PlanTitle: view.PlanTitle,
		Status: string(view.Status), AmountKopecks: view.AmountKopecks,
		Currency: view.Currency, PaidAt: view.PaidAt,
		ReceiptRegistration: view.ReceiptRegistration, ReceiptEmail: view.ReceiptEmail,
		CreatedAt: view.CreatedAt,
	}
}

func toOrderResponse(order *Order) OrderResponse {
	return OrderResponse{
		ID: order.ID, PlanID: order.PlanID, AmountKopecks: order.AmountKopecks,
		Status: string(order.Status), CreatedAt: order.CreatedAt,
	}
}
