package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"oge-ege/internal/shared/db"
)

// Repository описывает доступ к таблицам схемы billing.
type Repository interface {
	ListPurchasePlans(ctx context.Context, q db.Querier, examID uuid.UUID) ([]Plan, error)
	ListPlans(ctx context.Context, q db.Querier, filter PlanFilter) ([]Plan, error)
	GetPlan(ctx context.Context, q db.Querier, id uuid.UUID) (*Plan, error)
	GetFreePlan(ctx context.Context, q db.Querier) (*Plan, error)
	CreatePlan(ctx context.Context, q db.Querier, plan *Plan) error
	UpdatePlan(ctx context.Context, q db.Querier, plan *Plan) error

	GetActiveSubscription(ctx context.Context, q db.Querier, userID, examID uuid.UUID, now time.Time) (*Subscription, error)
	GetCurrentSubscription(ctx context.Context, q db.Querier, userID, examID uuid.UUID) (*Subscription, error)
	GetSubscription(ctx context.Context, q db.Querier, id uuid.UUID) (*Subscription, error)
	ListSubscriptionsByUser(ctx context.Context, q db.Querier, userID uuid.UUID) ([]Subscription, error)
	ListSubscriptions(ctx context.Context, q db.Querier, filter SubscriptionFilter) ([]Subscription, error)
	CreateSubscription(ctx context.Context, q db.Querier, subscription *Subscription) error
	UpdateSubscriptionPeriod(ctx context.Context, q db.Querier, id uuid.UUID, startedAt, periodEnd time.Time) error
	SetSubscriptionStatus(ctx context.Context, q db.Querier, id uuid.UUID, status SubscriptionStatus, now time.Time) error
	CancelSubscriptionsByUser(ctx context.Context, q db.Querier, userID uuid.UUID, now time.Time) error
	EraseSubscriptionsUser(ctx context.Context, q db.Querier, userID uuid.UUID, now time.Time) error
	CountExamSubscriptions(ctx context.Context, q db.Querier, examID uuid.UUID, now time.Time) (int, error)

	CreateOrder(ctx context.Context, q db.Querier, order *Order) error
	GetOrderByKey(ctx context.Context, q db.Querier, userID uuid.UUID, key string) (*Order, error)
	GetOrder(ctx context.Context, q db.Querier, id uuid.UUID) (*Order, error)
	LockOrder(ctx context.Context, q db.Querier, id uuid.UUID) (*Order, error)
	SetOrderStatus(ctx context.Context, q db.Querier, id uuid.UUID, status OrderStatus, now time.Time) error
	EraseOrdersUser(ctx context.Context, q db.Querier, userID uuid.UUID) error

	InsertPayment(ctx context.Context, q db.Querier, payment *Payment) error
	GetPayment(ctx context.Context, q db.Querier, id uuid.UUID) (*Payment, error)
	GetPaymentByProviderID(ctx context.Context, q db.Querier, provider, providerPaymentID string) (*Payment, error)
	GetPaymentByOrder(ctx context.Context, q db.Querier, orderID uuid.UUID) (*Payment, error)
	GetPaymentByKey(ctx context.Context, q db.Querier, orderID uuid.UUID, key string) (*Payment, error)
	SetPaymentStatus(ctx context.Context, q db.Querier, id uuid.UUID, status PaymentStatus, paidAt *time.Time, raw []byte, receiptRegistration, receiptEmail string, now time.Time) error
	ListPaymentsByUser(ctx context.Context, q db.Querier, userID uuid.UUID) ([]PaymentView, error)
	ListPayments(ctx context.Context, q db.Querier, filter PaymentFilter) ([]PaymentView, error)

	InsertWebhookEvent(ctx context.Context, q db.Querier, event *WebhookEvent) (bool, error)
	MarkWebhookProcessed(ctx context.Context, q db.Querier, id uuid.UUID, now time.Time) error
	MarkWebhookFailed(ctx context.Context, q db.Querier, id uuid.UUID, message string, now time.Time) error

	IncrementUsage(ctx context.Context, q db.Querier, userID uuid.UUID, date time.Time, feature string) (int, error)
	GetUsage(ctx context.Context, q db.Querier, userID uuid.UUID, date time.Time, feature string) (int, error)
	DeleteUsageByUser(ctx context.Context, q db.Querier, userID uuid.UUID) error

	InsertRefund(ctx context.Context, q db.Querier, refund *Refund) error
	ListRefundsByPayment(ctx context.Context, q db.Querier, paymentID uuid.UUID) ([]Refund, error)
	SumRefunds(ctx context.Context, q db.Querier, paymentID uuid.UUID) (int64, error)
}

// PlanFilter — фильтр административного списка тарифов.
type PlanFilter struct {
	ExamID *uuid.UUID
	Status *PlanStatus
}

// SubscriptionFilter — фильтр административного списка подписок.
type SubscriptionFilter struct {
	UserID *uuid.UUID
	ExamID *uuid.UUID
	Status *SubscriptionStatus
	From   *time.Time
	To     *time.Time
}

// PaymentFilter — фильтр административного списка платежей.
type PaymentFilter struct {
	UserID *uuid.UUID
	ExamID *uuid.UUID
	Status *PaymentStatus
	From   *time.Time
	To     *time.Time
}

// PgRepository работает с PostgreSQL.
type PgRepository struct{}

// NewPgRepository создаёт репозиторий billing.
func NewPgRepository() *PgRepository {
	return &PgRepository{}
}

const planColumns = `
    id,
    code,
    title,
    exam_id,
    period,
    price_kopecks,
    features_json,
    status,
    created_at,
    updated_at
`

const listPurchasePlansQuery = `
SELECT ` + planColumns + `
FROM billing.plans
WHERE exam_id = $1 AND status = 'published' AND price_kopecks > 0
ORDER BY price_kopecks, code
`

const listPlansQuery = `
SELECT ` + planColumns + `
FROM billing.plans
WHERE ($1::uuid IS NULL OR exam_id = $1)
  AND ($2::text IS NULL OR status = $2)
ORDER BY exam_id NULLS FIRST, price_kopecks, code
`

const getPlanQuery = `
SELECT ` + planColumns + `
FROM billing.plans
WHERE id = $1
`

const getFreePlanQuery = `
SELECT ` + planColumns + `
FROM billing.plans
WHERE code = 'free' AND exam_id IS NULL AND status = 'published'
LIMIT 1
`

const createPlanQuery = `
INSERT INTO billing.plans (
    id, code, title, exam_id, period, price_kopecks, features_json, status, created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9, $10)
`

const updatePlanQuery = `
UPDATE billing.plans
SET code = $2, title = $3, exam_id = $4, period = $5, price_kopecks = $6,
    features_json = $7::jsonb, status = $8, updated_at = $9
WHERE id = $1
`

// ListPurchasePlans возвращает опубликованные платные тарифы трека.
func (r *PgRepository) ListPurchasePlans(ctx context.Context, q db.Querier, examID uuid.UUID) ([]Plan, error) {
	rows, err := q.Query(ctx, listPurchasePlansQuery, examID)
	if err != nil {
		return nil, fmt.Errorf("получить тарифы трека: %w", err)
	}
	defer rows.Close()

	return scanPlans(rows)
}

// ListPlans возвращает тарифы по фильтру.
func (r *PgRepository) ListPlans(ctx context.Context, q db.Querier, filter PlanFilter) ([]Plan, error) {
	var status *string
	if filter.Status != nil {
		value := string(*filter.Status)
		status = &value
	}
	rows, err := q.Query(ctx, listPlansQuery, filter.ExamID, status)
	if err != nil {
		return nil, fmt.Errorf("получить тарифы: %w", err)
	}
	defer rows.Close()

	return scanPlans(rows)
}

// GetPlan возвращает тариф по идентификатору.
func (r *PgRepository) GetPlan(ctx context.Context, q db.Querier, id uuid.UUID) (*Plan, error) {
	row := q.QueryRow(ctx, getPlanQuery, id)
	plan, err := scanPlan(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("получить тариф: %w", err)
	}

	return plan, nil
}

// GetFreePlan возвращает опубликованный бесплатный тариф.
func (r *PgRepository) GetFreePlan(ctx context.Context, q db.Querier) (*Plan, error) {
	row := q.QueryRow(ctx, getFreePlanQuery)
	plan, err := scanPlan(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("получить бесплатный тариф: %w", err)
	}

	return plan, nil
}

// CreatePlan сохраняет тариф.
func (r *PgRepository) CreatePlan(ctx context.Context, q db.Querier, plan *Plan) error {
	features, err := marshalPlanFeatures(plan)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, createPlanQuery,
		plan.ID, plan.Code, plan.Title, plan.ExamID, plan.Period, plan.PriceKopecks,
		features, plan.Status, plan.CreatedAt, plan.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("создать тариф: %w", err)
	}

	return nil
}

// UpdatePlan изменяет тариф.
func (r *PgRepository) UpdatePlan(ctx context.Context, q db.Querier, plan *Plan) error {
	features, err := marshalPlanFeatures(plan)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, updatePlanQuery,
		plan.ID, plan.Code, plan.Title, plan.ExamID, plan.Period, plan.PriceKopecks,
		features, plan.Status, plan.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("изменить тариф: %w", err)
	}

	return nil
}

func scanPlans(rows pgx.Rows) ([]Plan, error) {
	plans := make([]Plan, 0)
	for rows.Next() {
		plan, err := scanPlan(rows)
		if err != nil {
			return nil, fmt.Errorf("прочитать тариф: %w", err)
		}
		plans = append(plans, *plan)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать тарифы: %w", err)
	}

	return plans, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanPlan(row rowScanner) (*Plan, error) {
	var (
		plan     Plan
		features []byte
	)
	err := row.Scan(
		&plan.ID, &plan.Code, &plan.Title, &plan.ExamID, &plan.Period,
		&plan.PriceKopecks, &features, &plan.Status, &plan.CreatedAt, &plan.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	plan.Features, plan.Limits, err = unmarshalPlanFeatures(features)
	if err != nil {
		return nil, err
	}

	return &plan, nil
}

type planFeaturesJSON struct {
	Features []string       `json:"features"`
	Limits   map[string]int `json:"limits"`
}

func marshalPlanFeatures(plan *Plan) ([]byte, error) {
	payload := planFeaturesJSON{Features: plan.Features, Limits: plan.Limits}
	if payload.Features == nil {
		payload.Features = []string{}
	}
	if payload.Limits == nil {
		payload.Limits = map[string]int{}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("сериализовать возможности тарифа: %w", err)
	}

	return raw, nil
}

func unmarshalPlanFeatures(raw []byte) ([]string, map[string]int, error) {
	var payload planFeaturesJSON
	if len(raw) == 0 {
		return []string{}, map[string]int{}, nil
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, nil, fmt.Errorf("разобрать возможности тарифа: %w", err)
	}
	if payload.Features == nil {
		payload.Features = []string{}
	}
	if payload.Limits == nil {
		payload.Limits = map[string]int{}
	}

	return payload.Features, payload.Limits, nil
}

const subscriptionColumns = `
    id,
    user_id,
    plan_id,
    exam_id,
    status,
    started_at,
    current_period_end,
    auto_renew,
    created_at,
    updated_at
`

const getActiveSubscriptionQuery = `
SELECT ` + subscriptionColumns + `
FROM billing.subscriptions
WHERE user_id = $1 AND exam_id = $2 AND status = 'active' AND current_period_end > $3
ORDER BY current_period_end DESC
LIMIT 1
`

const getCurrentSubscriptionQuery = `
SELECT ` + subscriptionColumns + `
FROM billing.subscriptions
WHERE user_id = $1 AND exam_id = $2
ORDER BY current_period_end DESC
LIMIT 1
`

const getSubscriptionQuery = `
SELECT ` + subscriptionColumns + `
FROM billing.subscriptions
WHERE id = $1
`

const listSubscriptionsByUserQuery = `
SELECT ` + subscriptionColumns + `
FROM billing.subscriptions
WHERE user_id = $1
ORDER BY created_at DESC
`

const listSubscriptionsQuery = `
SELECT ` + subscriptionColumns + `
FROM billing.subscriptions
WHERE ($1::uuid IS NULL OR user_id = $1)
  AND ($2::uuid IS NULL OR exam_id = $2)
  AND ($3::text IS NULL OR status = $3)
  AND ($4::timestamptz IS NULL OR created_at >= $4)
  AND ($5::timestamptz IS NULL OR created_at <= $5)
ORDER BY created_at DESC
LIMIT 500
`

const createSubscriptionQuery = `
INSERT INTO billing.subscriptions (
    id, user_id, plan_id, exam_id, status, started_at, current_period_end, auto_renew, created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
`

const updateSubscriptionPeriodQuery = `
UPDATE billing.subscriptions
SET started_at = $2, current_period_end = $3, updated_at = now()
WHERE id = $1
`

const setSubscriptionStatusQuery = `
UPDATE billing.subscriptions
SET status = $2, updated_at = $3
WHERE id = $1
`

const cancelSubscriptionsByUserQuery = `
UPDATE billing.subscriptions
SET status = 'canceled', updated_at = $2
WHERE user_id = $1 AND status = 'active'
`

const eraseSubscriptionsUserQuery = `
UPDATE billing.subscriptions
SET user_id = NULL, status = 'canceled', updated_at = $2
WHERE user_id = $1
`

const countExamSubscriptionsQuery = `
SELECT count(*)
FROM billing.subscriptions
WHERE exam_id = $1 AND status = 'active' AND current_period_end > $2
`

// GetActiveSubscription возвращает действующую подписку пользователя на трек.
func (r *PgRepository) GetActiveSubscription(ctx context.Context, q db.Querier, userID, examID uuid.UUID, now time.Time) (*Subscription, error) {
	row := q.QueryRow(ctx, getActiveSubscriptionQuery, userID, examID, now)
	subscription, err := scanSubscription(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("получить активную подписку: %w", err)
	}

	return subscription, nil
}

// GetCurrentSubscription возвращает последнюю подписку пользователя на трек.
func (r *PgRepository) GetCurrentSubscription(ctx context.Context, q db.Querier, userID, examID uuid.UUID) (*Subscription, error) {
	row := q.QueryRow(ctx, getCurrentSubscriptionQuery, userID, examID)
	subscription, err := scanSubscription(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("получить подписку: %w", err)
	}

	return subscription, nil
}

// GetSubscription возвращает подписку по идентификатору.
func (r *PgRepository) GetSubscription(ctx context.Context, q db.Querier, id uuid.UUID) (*Subscription, error) {
	subscription, err := scanSubscription(q.QueryRow(ctx, getSubscriptionQuery, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("получить подписку: %w", err)
	}

	return subscription, nil
}

// ListSubscriptionsByUser возвращает подписки пользователя.
func (r *PgRepository) ListSubscriptionsByUser(ctx context.Context, q db.Querier, userID uuid.UUID) ([]Subscription, error) {
	rows, err := q.Query(ctx, listSubscriptionsByUserQuery, userID)
	if err != nil {
		return nil, fmt.Errorf("получить подписки пользователя: %w", err)
	}
	defer rows.Close()

	return scanSubscriptions(rows)
}

// ListSubscriptions возвращает подписки по фильтру.
func (r *PgRepository) ListSubscriptions(ctx context.Context, q db.Querier, filter SubscriptionFilter) ([]Subscription, error) {
	var status *string
	if filter.Status != nil {
		value := string(*filter.Status)
		status = &value
	}
	rows, err := q.Query(ctx, listSubscriptionsQuery, filter.UserID, filter.ExamID, status, filter.From, filter.To)
	if err != nil {
		return nil, fmt.Errorf("получить подписки: %w", err)
	}
	defer rows.Close()

	return scanSubscriptions(rows)
}

// CreateSubscription сохраняет подписку.
func (r *PgRepository) CreateSubscription(ctx context.Context, q db.Querier, subscription *Subscription) error {
	_, err := q.Exec(ctx, createSubscriptionQuery,
		subscription.ID, subscription.UserID, subscription.PlanID, subscription.ExamID,
		subscription.Status, subscription.StartedAt, subscription.CurrentPeriodEnd,
		subscription.AutoRenew, subscription.CreatedAt, subscription.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("создать подписку: %w", err)
	}

	return nil
}

// UpdateSubscriptionPeriod продлевает подписку.
func (r *PgRepository) UpdateSubscriptionPeriod(ctx context.Context, q db.Querier, id uuid.UUID, startedAt, periodEnd time.Time) error {
	if _, err := q.Exec(ctx, updateSubscriptionPeriodQuery, id, startedAt, periodEnd); err != nil {
		return fmt.Errorf("продлить подписку: %w", err)
	}

	return nil
}

// SetSubscriptionStatus меняет состояние подписки.
func (r *PgRepository) SetSubscriptionStatus(ctx context.Context, q db.Querier, id uuid.UUID, status SubscriptionStatus, now time.Time) error {
	if _, err := q.Exec(ctx, setSubscriptionStatusQuery, id, status, now); err != nil {
		return fmt.Errorf("изменить состояние подписки: %w", err)
	}

	return nil
}

// CancelSubscriptionsByUser отменяет действующие подписки пользователя.
func (r *PgRepository) CancelSubscriptionsByUser(ctx context.Context, q db.Querier, userID uuid.UUID, now time.Time) error {
	if _, err := q.Exec(ctx, cancelSubscriptionsByUserQuery, userID, now); err != nil {
		return fmt.Errorf("отменить подписки пользователя: %w", err)
	}

	return nil
}

// EraseSubscriptionsUser удаляет идентификатор пользователя из подписок.
func (r *PgRepository) EraseSubscriptionsUser(ctx context.Context, q db.Querier, userID uuid.UUID, now time.Time) error {
	if _, err := q.Exec(ctx, eraseSubscriptionsUserQuery, userID, now); err != nil {
		return fmt.Errorf("обезличить подписки: %w", err)
	}

	return nil
}

// CountExamSubscriptions считает действующие подписки трека.
func (r *PgRepository) CountExamSubscriptions(ctx context.Context, q db.Querier, examID uuid.UUID, now time.Time) (int, error) {
	var count int
	if err := q.QueryRow(ctx, countExamSubscriptionsQuery, examID, now).Scan(&count); err != nil {
		return 0, fmt.Errorf("посчитать подписки трека: %w", err)
	}

	return count, nil
}

func scanSubscriptions(rows pgx.Rows) ([]Subscription, error) {
	subscriptions := make([]Subscription, 0)
	for rows.Next() {
		subscription, err := scanSubscription(rows)
		if err != nil {
			return nil, fmt.Errorf("прочитать подписку: %w", err)
		}
		subscriptions = append(subscriptions, *subscription)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать подписки: %w", err)
	}

	return subscriptions, nil
}

func scanSubscription(row rowScanner) (*Subscription, error) {
	var subscription Subscription
	err := row.Scan(
		&subscription.ID, &subscription.UserID, &subscription.PlanID, &subscription.ExamID,
		&subscription.Status, &subscription.StartedAt, &subscription.CurrentPeriodEnd,
		&subscription.AutoRenew, &subscription.CreatedAt, &subscription.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	return &subscription, nil
}

const orderColumns = `
    id,
    user_id,
    plan_id,
    amount_kopecks,
    status,
    idempotency_key,
    created_at,
    updated_at
`

const createOrderQuery = `
INSERT INTO billing.orders (
    id, user_id, plan_id, amount_kopecks, status, idempotency_key, created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (user_id, idempotency_key) DO NOTHING
`

const getOrderByKeyQuery = `
SELECT ` + orderColumns + `
FROM billing.orders
WHERE user_id = $1 AND idempotency_key = $2
`

const getOrderQuery = `
SELECT ` + orderColumns + `
FROM billing.orders
WHERE id = $1
`

const lockOrderQuery = `
SELECT ` + orderColumns + `
FROM billing.orders
WHERE id = $1
FOR UPDATE
`

const setOrderStatusQuery = `
UPDATE billing.orders
SET status = $2, updated_at = $3
WHERE id = $1
`

const eraseOrdersUserQuery = `
UPDATE billing.orders
SET user_id = NULL, updated_at = now()
WHERE user_id = $1
`

// CreateOrder сохраняет заказ; дубликат по ключу идемпотентности игнорируется.
func (r *PgRepository) CreateOrder(ctx context.Context, q db.Querier, order *Order) error {
	tag, err := q.Exec(ctx, createOrderQuery,
		order.ID, order.UserID, order.PlanID, order.AmountKopecks, order.Status,
		order.IdempotencyKey, order.CreatedAt, order.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("создать заказ: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}

	return nil
}

// GetOrderByKey возвращает заказ по ключу идемпотентности.
func (r *PgRepository) GetOrderByKey(ctx context.Context, q db.Querier, userID uuid.UUID, key string) (*Order, error) {
	order, err := scanOrder(q.QueryRow(ctx, getOrderByKeyQuery, userID, key))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("получить заказ по ключу: %w", err)
	}

	return order, nil
}

// GetOrder возвращает заказ по идентификатору.
func (r *PgRepository) GetOrder(ctx context.Context, q db.Querier, id uuid.UUID) (*Order, error) {
	order, err := scanOrder(q.QueryRow(ctx, getOrderQuery, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("получить заказ: %w", err)
	}

	return order, nil
}

// LockOrder блокирует заказ до конца транзакции.
func (r *PgRepository) LockOrder(ctx context.Context, q db.Querier, id uuid.UUID) (*Order, error) {
	order, err := scanOrder(q.QueryRow(ctx, lockOrderQuery, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("заблокировать заказ: %w", err)
	}

	return order, nil
}

// SetOrderStatus меняет состояние заказа.
func (r *PgRepository) SetOrderStatus(ctx context.Context, q db.Querier, id uuid.UUID, status OrderStatus, now time.Time) error {
	if _, err := q.Exec(ctx, setOrderStatusQuery, id, status, now); err != nil {
		return fmt.Errorf("изменить состояние заказа: %w", err)
	}

	return nil
}

// EraseOrdersUser удаляет идентификатор пользователя из заказов.
func (r *PgRepository) EraseOrdersUser(ctx context.Context, q db.Querier, userID uuid.UUID) error {
	if _, err := q.Exec(ctx, eraseOrdersUserQuery, userID); err != nil {
		return fmt.Errorf("обезличить заказы: %w", err)
	}

	return nil
}

func scanOrder(row rowScanner) (*Order, error) {
	var order Order
	err := row.Scan(
		&order.ID, &order.UserID, &order.PlanID, &order.AmountKopecks,
		&order.Status, &order.IdempotencyKey, &order.CreatedAt, &order.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	return &order, nil
}

const paymentColumns = `
    id,
    order_id,
    provider,
    provider_payment_id,
    status,
    amount_kopecks,
    currency,
    idempotency_key,
    paid_at,
    raw_json,
    receipt_registration,
    receipt_email,
    created_at,
    updated_at
`

const insertPaymentQuery = `
INSERT INTO billing.payments (
    id, order_id, provider, provider_payment_id, status, amount_kopecks, currency,
    idempotency_key, paid_at, raw_json, receipt_registration, receipt_email, created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::jsonb, $11, $12, $13, $14)
ON CONFLICT (order_id, idempotency_key) DO NOTHING
`

const getPaymentQuery = `
SELECT ` + paymentColumns + `
FROM billing.payments
WHERE id = $1
`

const getPaymentByProviderIDQuery = `
SELECT ` + paymentColumns + `
FROM billing.payments
WHERE provider = $1 AND provider_payment_id = $2
`

const getPaymentByOrderQuery = `
SELECT ` + paymentColumns + `
FROM billing.payments
WHERE order_id = $1
ORDER BY created_at DESC
LIMIT 1
`

const getPaymentByKeyQuery = `
SELECT ` + paymentColumns + `
FROM billing.payments
WHERE order_id = $1 AND idempotency_key = $2
`

const setPaymentStatusQuery = `
UPDATE billing.payments
SET status = $2, paid_at = $3, raw_json = $4::jsonb,
    receipt_registration = $5, receipt_email = $6, updated_at = $7
WHERE id = $1
`

const listPaymentsByUserQuery = `
SELECT p.id, p.order_id, p.provider, p.provider_payment_id, p.status, p.amount_kopecks,
       p.currency, p.idempotency_key, p.paid_at, p.raw_json, p.receipt_registration,
       p.receipt_email, p.created_at, p.updated_at, pl.title
FROM billing.payments p
JOIN billing.orders o ON o.id = p.order_id
JOIN billing.plans pl ON pl.id = o.plan_id
WHERE o.user_id = $1
ORDER BY p.created_at DESC
LIMIT 500
`

const listPaymentsQuery = `
SELECT p.id, p.order_id, p.provider, p.provider_payment_id, p.status, p.amount_kopecks,
       p.currency, p.idempotency_key, p.paid_at, p.raw_json, p.receipt_registration,
       p.receipt_email, p.created_at, p.updated_at, pl.title
FROM billing.payments p
JOIN billing.orders o ON o.id = p.order_id
JOIN billing.plans pl ON pl.id = o.plan_id
WHERE ($1::uuid IS NULL OR o.user_id = $1)
  AND ($2::uuid IS NULL OR pl.exam_id = $2)
  AND ($3::text IS NULL OR p.status = $3)
  AND ($4::timestamptz IS NULL OR p.created_at >= $4)
  AND ($5::timestamptz IS NULL OR p.created_at <= $5)
ORDER BY p.created_at DESC
LIMIT 500
`

// InsertPayment сохраняет платёж; дубликат по ключу идемпотентности игнорируется.
func (r *PgRepository) InsertPayment(ctx context.Context, q db.Querier, payment *Payment) error {
	raw := payment.RawJSON
	if len(raw) == 0 {
		raw = []byte(`{}`)
	}
	tag, err := q.Exec(ctx, insertPaymentQuery,
		payment.ID, payment.OrderID, payment.Provider, payment.ProviderPaymentID,
		payment.Status, payment.AmountKopecks, payment.Currency, payment.IdempotencyKey,
		payment.PaidAt, raw, payment.ReceiptRegistration, payment.ReceiptEmail,
		payment.CreatedAt, payment.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("создать платёж: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}

	return nil
}

// GetPayment возвращает платёж по идентификатору.
func (r *PgRepository) GetPayment(ctx context.Context, q db.Querier, id uuid.UUID) (*Payment, error) {
	payment, err := scanPayment(q.QueryRow(ctx, getPaymentQuery, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("получить платёж: %w", err)
	}

	return payment, nil
}

// GetPaymentByProviderID возвращает платёж по идентификатору провайдера.
func (r *PgRepository) GetPaymentByProviderID(ctx context.Context, q db.Querier, provider, providerPaymentID string) (*Payment, error) {
	payment, err := scanPayment(q.QueryRow(ctx, getPaymentByProviderIDQuery, provider, providerPaymentID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("получить платёж провайдера: %w", err)
	}

	return payment, nil
}

// GetPaymentByOrder возвращает последний платёж заказа.
func (r *PgRepository) GetPaymentByOrder(ctx context.Context, q db.Querier, orderID uuid.UUID) (*Payment, error) {
	payment, err := scanPayment(q.QueryRow(ctx, getPaymentByOrderQuery, orderID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("получить платёж заказа: %w", err)
	}

	return payment, nil
}

// GetPaymentByKey возвращает платёж по ключу идемпотентности заказа.
func (r *PgRepository) GetPaymentByKey(ctx context.Context, q db.Querier, orderID uuid.UUID, key string) (*Payment, error) {
	payment, err := scanPayment(q.QueryRow(ctx, getPaymentByKeyQuery, orderID, key))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("получить платёж по ключу: %w", err)
	}

	return payment, nil
}

// SetPaymentStatus меняет состояние платежа.
func (r *PgRepository) SetPaymentStatus(ctx context.Context, q db.Querier, id uuid.UUID, status PaymentStatus, paidAt *time.Time, raw []byte, receiptRegistration, receiptEmail string, now time.Time) error {
	if len(raw) == 0 {
		raw = []byte(`{}`)
	}
	if _, err := q.Exec(ctx, setPaymentStatusQuery, id, status, paidAt, raw, receiptRegistration, receiptEmail, now); err != nil {
		return fmt.Errorf("изменить состояние платежа: %w", err)
	}

	return nil
}

// ListPaymentsByUser возвращает платежи пользователя.
func (r *PgRepository) ListPaymentsByUser(ctx context.Context, q db.Querier, userID uuid.UUID) ([]PaymentView, error) {
	rows, err := q.Query(ctx, listPaymentsByUserQuery, userID)
	if err != nil {
		return nil, fmt.Errorf("получить платежи пользователя: %w", err)
	}
	defer rows.Close()

	return scanPaymentViews(rows)
}

// ListPayments возвращает платежи по фильтру.
func (r *PgRepository) ListPayments(ctx context.Context, q db.Querier, filter PaymentFilter) ([]PaymentView, error) {
	var status *string
	if filter.Status != nil {
		value := string(*filter.Status)
		status = &value
	}
	rows, err := q.Query(ctx, listPaymentsQuery, filter.UserID, filter.ExamID, status, filter.From, filter.To)
	if err != nil {
		return nil, fmt.Errorf("получить платежи: %w", err)
	}
	defer rows.Close()

	return scanPaymentViews(rows)
}

func scanPayment(row rowScanner) (*Payment, error) {
	var payment Payment
	err := row.Scan(
		&payment.ID, &payment.OrderID, &payment.Provider, &payment.ProviderPaymentID,
		&payment.Status, &payment.AmountKopecks, &payment.Currency, &payment.IdempotencyKey,
		&payment.PaidAt, &payment.RawJSON, &payment.ReceiptRegistration, &payment.ReceiptEmail,
		&payment.CreatedAt, &payment.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	return &payment, nil
}

func scanPaymentViews(rows pgx.Rows) ([]PaymentView, error) {
	items := make([]PaymentView, 0)
	for rows.Next() {
		var (
			view PaymentView
			raw  []byte
		)
		err := rows.Scan(
			&view.ID, &view.OrderID, &view.Provider, &view.ProviderPaymentID,
			&view.Status, &view.AmountKopecks, &view.Currency, &view.IdempotencyKey,
			&view.PaidAt, &raw, &view.ReceiptRegistration, &view.ReceiptEmail,
			&view.CreatedAt, &view.UpdatedAt, &view.PlanTitle,
		)
		if err != nil {
			return nil, fmt.Errorf("прочитать платёж: %w", err)
		}
		view.RawJSON = raw
		items = append(items, view)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать платежи: %w", err)
	}

	return items, nil
}

const insertWebhookEventQuery = `
INSERT INTO billing.webhook_events (id, provider, event_id, payload_json, status, created_at)
VALUES ($1, $2, $3, $4::jsonb, $5, $6)
ON CONFLICT (provider, event_id) DO NOTHING
`

const markWebhookProcessedQuery = `
UPDATE billing.webhook_events
SET status = 'processed', processed_at = $2, error = ''
WHERE id = $1
`

const markWebhookFailedQuery = `
UPDATE billing.webhook_events
SET status = 'failed', processed_at = $2, error = $3
WHERE id = $1
`

// InsertWebhookEvent сохраняет событие; повторная вставка возвращает false.
func (r *PgRepository) InsertWebhookEvent(ctx context.Context, q db.Querier, event *WebhookEvent) (bool, error) {
	raw := event.PayloadJSON
	if len(raw) == 0 {
		raw = []byte(`{}`)
	}
	tag, err := q.Exec(ctx, insertWebhookEventQuery,
		event.ID, event.Provider, event.EventID, raw, event.Status, event.CreatedAt,
	)
	if err != nil {
		return false, fmt.Errorf("сохранить событие провайдера: %w", err)
	}

	return tag.RowsAffected() > 0, nil
}

// MarkWebhookProcessed отмечает событие обработанным.
func (r *PgRepository) MarkWebhookProcessed(ctx context.Context, q db.Querier, id uuid.UUID, now time.Time) error {
	if _, err := q.Exec(ctx, markWebhookProcessedQuery, id, now); err != nil {
		return fmt.Errorf("отметить событие обработанным: %w", err)
	}

	return nil
}

// MarkWebhookFailed отмечает событие ошибочным.
func (r *PgRepository) MarkWebhookFailed(ctx context.Context, q db.Querier, id uuid.UUID, message string, now time.Time) error {
	if _, err := q.Exec(ctx, markWebhookFailedQuery, id, now, message); err != nil {
		return fmt.Errorf("отметить событие ошибочным: %w", err)
	}

	return nil
}

const incrementUsageQuery = `
INSERT INTO billing.usage_daily (user_id, date, feature, count, updated_at)
VALUES ($1, $2, $3, 1, now())
ON CONFLICT (user_id, date, feature)
DO UPDATE SET count = billing.usage_daily.count + 1, updated_at = now()
RETURNING count
`

const getUsageQuery = `
SELECT count
FROM billing.usage_daily
WHERE user_id = $1 AND date = $2 AND feature = $3
`

const deleteUsageByUserQuery = `
DELETE FROM billing.usage_daily WHERE user_id = $1
`

// IncrementUsage атомарно увеличивает суточный счётчик.
func (r *PgRepository) IncrementUsage(ctx context.Context, q db.Querier, userID uuid.UUID, date time.Time, feature string) (int, error) {
	var count int
	if err := q.QueryRow(ctx, incrementUsageQuery, userID, date, feature).Scan(&count); err != nil {
		return 0, fmt.Errorf("увеличить счётчик использования: %w", err)
	}

	return count, nil
}

// GetUsage читает суточный счётчик.
func (r *PgRepository) GetUsage(ctx context.Context, q db.Querier, userID uuid.UUID, date time.Time, feature string) (int, error) {
	var count int
	err := q.QueryRow(ctx, getUsageQuery, userID, date, feature).Scan(&count)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("прочитать счётчик использования: %w", err)
	}

	return count, nil
}

// DeleteUsageByUser удаляет счётчики пользователя.
func (r *PgRepository) DeleteUsageByUser(ctx context.Context, q db.Querier, userID uuid.UUID) error {
	if _, err := q.Exec(ctx, deleteUsageByUserQuery, userID); err != nil {
		return fmt.Errorf("удалить счётчики пользователя: %w", err)
	}

	return nil
}

const insertRefundQuery = `
INSERT INTO billing.refunds (id, payment_id, amount_kopecks, reason, author_id, created_at)
VALUES ($1, $2, $3, $4, $5, $6)
`

const listRefundsByPaymentQuery = `
SELECT id, payment_id, amount_kopecks, reason, author_id, created_at
FROM billing.refunds
WHERE payment_id = $1
ORDER BY created_at
`

const sumRefundsQuery = `
SELECT coalesce(sum(amount_kopecks), 0)
FROM billing.refunds
WHERE payment_id = $1
`

// InsertRefund сохраняет возврат.
func (r *PgRepository) InsertRefund(ctx context.Context, q db.Querier, refund *Refund) error {
	if _, err := q.Exec(ctx, insertRefundQuery,
		refund.ID, refund.PaymentID, refund.AmountKopecks, refund.Reason,
		refund.AuthorID, refund.CreatedAt,
	); err != nil {
		return fmt.Errorf("создать возврат: %w", err)
	}

	return nil
}

// ListRefundsByPayment возвращает возвраты платежа.
func (r *PgRepository) ListRefundsByPayment(ctx context.Context, q db.Querier, paymentID uuid.UUID) ([]Refund, error) {
	rows, err := q.Query(ctx, listRefundsByPaymentQuery, paymentID)
	if err != nil {
		return nil, fmt.Errorf("получить возвраты: %w", err)
	}
	defer rows.Close()

	refunds := make([]Refund, 0)
	for rows.Next() {
		var refund Refund
		if err := rows.Scan(&refund.ID, &refund.PaymentID, &refund.AmountKopecks, &refund.Reason, &refund.AuthorID, &refund.CreatedAt); err != nil {
			return nil, fmt.Errorf("прочитать возврат: %w", err)
		}
		refunds = append(refunds, refund)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать возвраты: %w", err)
	}

	return refunds, nil
}

// SumRefunds возвращает сумму возвратов платежа.
func (r *PgRepository) SumRefunds(ctx context.Context, q db.Querier, paymentID uuid.UUID) (int64, error) {
	var sum int64
	if err := q.QueryRow(ctx, sumRefundsQuery, paymentID).Scan(&sum); err != nil {
		return 0, fmt.Errorf("посчитать возвраты: %w", err)
	}

	return sum, nil
}

// IsUniqueViolation сообщает, что ошибка вызвана уникальным ограничением.
func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
