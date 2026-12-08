package billing

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/billing/yookassa"
	"oge-ege/internal/content"
	"oge-ege/internal/profile"
	"oge-ege/internal/shared/db"
)

// fakeRepo хранит данные billing в памяти для unit-тестов.
type fakeRepo struct {
	Repository

	mu       sync.Mutex
	plans    map[uuid.UUID]*Plan
	subs     map[uuid.UUID]*Subscription
	orders   map[uuid.UUID]*Order
	payments map[uuid.UUID]*Payment
	webhooks map[string]bool
	usage    map[string]int
	refunds  []*Refund
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		plans:    make(map[uuid.UUID]*Plan),
		subs:     make(map[uuid.UUID]*Subscription),
		orders:   make(map[uuid.UUID]*Order),
		payments: make(map[uuid.UUID]*Payment),
		webhooks: make(map[string]bool),
		usage:    make(map[string]int),
	}
}

func (r *fakeRepo) snapshotUsage() map[string]int {
	copied := make(map[string]int, len(r.usage))
	for key, value := range r.usage {
		copied[key] = value
	}

	return copied
}

func (r *fakeRepo) restoreUsage(snapshot map[string]int) {
	r.usage = snapshot
}

func (r *fakeRepo) GetFreePlan(context.Context, db.Querier) (*Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, plan := range r.plans {
		if plan.Code == FreePlanCode && plan.ExamID == nil {
			copied := *plan

			return &copied, nil
		}
	}

	return nil, ErrNotFound
}

func (r *fakeRepo) GetPlan(_ context.Context, _ db.Querier, id uuid.UUID) (*Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	plan, ok := r.plans[id]
	if !ok {
		return nil, ErrNotFound
	}
	copied := *plan

	return &copied, nil
}

func (r *fakeRepo) ListPurchasePlans(_ context.Context, _ db.Querier, examID uuid.UUID) ([]Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var items []Plan
	for _, plan := range r.plans {
		if plan.ExamID != nil && *plan.ExamID == examID && plan.Status == PlanPublished && plan.PriceKopecks > 0 {
			items = append(items, *plan)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].PriceKopecks < items[j].PriceKopecks })

	return items, nil
}

func (r *fakeRepo) ListPlans(_ context.Context, _ db.Querier, filter PlanFilter) ([]Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var items []Plan
	for _, plan := range r.plans {
		if filter.ExamID != nil && (plan.ExamID == nil || *plan.ExamID != *filter.ExamID) {
			continue
		}
		if filter.Status != nil && plan.Status != *filter.Status {
			continue
		}
		items = append(items, *plan)
	}

	return items, nil
}

func (r *fakeRepo) CreatePlan(_ context.Context, _ db.Querier, plan *Plan) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, existing := range r.plans {
		if existing.Code == plan.Code {
			if plan.ExamID == nil && existing.ExamID == nil {
				return ErrConflict
			}
			if plan.ExamID != nil && existing.ExamID != nil && *existing.ExamID == *plan.ExamID {
				return ErrConflict
			}
		}
	}
	copied := *plan
	r.plans[plan.ID] = &copied

	return nil
}

func (r *fakeRepo) UpdatePlan(_ context.Context, _ db.Querier, plan *Plan) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	copied := *plan
	r.plans[plan.ID] = &copied

	return nil
}

func (r *fakeRepo) GetActiveSubscription(_ context.Context, _ db.Querier, userID, examID uuid.UUID, now time.Time) (*Subscription, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, sub := range r.subs {
		if sub.UserID != nil && *sub.UserID == userID && sub.ExamID == examID && sub.ActiveAt(now) {
			copied := *sub

			return &copied, nil
		}
	}

	return nil, ErrNotFound
}

func (r *fakeRepo) GetCurrentSubscription(_ context.Context, _ db.Querier, userID, examID uuid.UUID) (*Subscription, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, sub := range r.subs {
		if sub.UserID != nil && *sub.UserID == userID && sub.ExamID == examID {
			copied := *sub

			return &copied, nil
		}
	}

	return nil, ErrNotFound
}

func (r *fakeRepo) GetSubscription(_ context.Context, _ db.Querier, id uuid.UUID) (*Subscription, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	sub, ok := r.subs[id]
	if !ok {
		return nil, ErrNotFound
	}
	copied := *sub

	return &copied, nil
}

func (r *fakeRepo) ListSubscriptionsByUser(_ context.Context, _ db.Querier, userID uuid.UUID) ([]Subscription, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var items []Subscription
	for _, sub := range r.subs {
		if sub.UserID != nil && *sub.UserID == userID {
			items = append(items, *sub)
		}
	}

	return items, nil
}

func (r *fakeRepo) ListSubscriptions(_ context.Context, _ db.Querier, filter SubscriptionFilter) ([]Subscription, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var items []Subscription
	for _, sub := range r.subs {
		if filter.UserID != nil && (sub.UserID == nil || *sub.UserID != *filter.UserID) {
			continue
		}
		if filter.ExamID != nil && sub.ExamID != *filter.ExamID {
			continue
		}
		if filter.Status != nil && sub.Status != *filter.Status {
			continue
		}
		items = append(items, *sub)
	}

	return items, nil
}

func (r *fakeRepo) CreateSubscription(_ context.Context, _ db.Querier, sub *Subscription) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	copied := *sub
	r.subs[sub.ID] = &copied

	return nil
}

func (r *fakeRepo) UpdateSubscriptionPeriod(_ context.Context, _ db.Querier, id uuid.UUID, startedAt, periodEnd time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	sub, ok := r.subs[id]
	if !ok {
		return ErrNotFound
	}
	sub.StartedAt = startedAt
	sub.CurrentPeriodEnd = periodEnd

	return nil
}

func (r *fakeRepo) SetSubscriptionStatus(_ context.Context, _ db.Querier, id uuid.UUID, status SubscriptionStatus, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	sub, ok := r.subs[id]
	if !ok {
		return ErrNotFound
	}
	sub.Status = status
	sub.UpdatedAt = now

	return nil
}

func (r *fakeRepo) CancelSubscriptionsByUser(_ context.Context, _ db.Querier, userID uuid.UUID, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, sub := range r.subs {
		if sub.UserID != nil && *sub.UserID == userID && sub.Status == SubscriptionActive {
			sub.Status = SubscriptionCanceled
			sub.UpdatedAt = now
		}
	}

	return nil
}

func (r *fakeRepo) EraseSubscriptionsUser(_ context.Context, _ db.Querier, userID uuid.UUID, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, sub := range r.subs {
		if sub.UserID != nil && *sub.UserID == userID {
			sub.UserID = nil
			sub.Status = SubscriptionCanceled
			sub.UpdatedAt = now
		}
	}

	return nil
}

func (r *fakeRepo) CountExamSubscriptions(_ context.Context, _ db.Querier, examID uuid.UUID, now time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	count := 0
	for _, sub := range r.subs {
		if sub.ExamID == examID && sub.ActiveAt(now) {
			count++
		}
	}

	return count, nil
}

func (r *fakeRepo) CreateOrder(_ context.Context, _ db.Querier, order *Order) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, existing := range r.orders {
		if existing.UserID != nil && order.UserID != nil && *existing.UserID == *order.UserID && existing.IdempotencyKey == order.IdempotencyKey {
			return ErrConflict
		}
	}
	copied := *order
	r.orders[order.ID] = &copied

	return nil
}

func (r *fakeRepo) GetOrderByKey(_ context.Context, _ db.Querier, userID uuid.UUID, key string) (*Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, order := range r.orders {
		if order.UserID != nil && *order.UserID == userID && order.IdempotencyKey == key {
			copied := *order

			return &copied, nil
		}
	}

	return nil, ErrNotFound
}

func (r *fakeRepo) GetOrder(_ context.Context, _ db.Querier, id uuid.UUID) (*Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	order, ok := r.orders[id]
	if !ok {
		return nil, ErrNotFound
	}
	copied := *order

	return &copied, nil
}

func (r *fakeRepo) LockOrder(ctx context.Context, q db.Querier, id uuid.UUID) (*Order, error) {
	return r.GetOrder(ctx, q, id)
}

func (r *fakeRepo) SetOrderStatus(_ context.Context, _ db.Querier, id uuid.UUID, status OrderStatus, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	order, ok := r.orders[id]
	if !ok {
		return ErrNotFound
	}
	order.Status = status
	order.UpdatedAt = now

	return nil
}

func (r *fakeRepo) EraseOrdersUser(_ context.Context, _ db.Querier, userID uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, order := range r.orders {
		if order.UserID != nil && *order.UserID == userID {
			order.UserID = nil
		}
	}

	return nil
}

func (r *fakeRepo) InsertPayment(_ context.Context, _ db.Querier, payment *Payment) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, existing := range r.payments {
		if existing.OrderID == payment.OrderID && existing.IdempotencyKey == payment.IdempotencyKey {
			return ErrConflict
		}
	}
	copied := *payment
	r.payments[payment.ID] = &copied

	return nil
}

func (r *fakeRepo) GetPayment(_ context.Context, _ db.Querier, id uuid.UUID) (*Payment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	payment, ok := r.payments[id]
	if !ok {
		return nil, ErrNotFound
	}
	copied := *payment

	return &copied, nil
}

func (r *fakeRepo) GetPaymentByProviderID(_ context.Context, _ db.Querier, provider, providerPaymentID string) (*Payment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, payment := range r.payments {
		if payment.Provider == provider && payment.ProviderPaymentID == providerPaymentID {
			copied := *payment

			return &copied, nil
		}
	}

	return nil, ErrNotFound
}

func (r *fakeRepo) GetPaymentByOrder(_ context.Context, _ db.Querier, orderID uuid.UUID) (*Payment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, payment := range r.payments {
		if payment.OrderID == orderID {
			copied := *payment

			return &copied, nil
		}
	}

	return nil, ErrNotFound
}

func (r *fakeRepo) GetPaymentByKey(_ context.Context, _ db.Querier, orderID uuid.UUID, key string) (*Payment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, payment := range r.payments {
		if payment.OrderID == orderID && payment.IdempotencyKey == key {
			copied := *payment

			return &copied, nil
		}
	}

	return nil, ErrNotFound
}

func (r *fakeRepo) SetPaymentStatus(_ context.Context, _ db.Querier, id uuid.UUID, status PaymentStatus, paidAt *time.Time, raw []byte, receiptRegistration, receiptEmail string, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	payment, ok := r.payments[id]
	if !ok {
		return ErrNotFound
	}
	payment.Status = status
	payment.PaidAt = paidAt
	payment.RawJSON = raw
	payment.ReceiptRegistration = receiptRegistration
	payment.ReceiptEmail = receiptEmail
	payment.UpdatedAt = now

	return nil
}

func (r *fakeRepo) ListPaymentsByUser(_ context.Context, _ db.Querier, userID uuid.UUID) ([]PaymentView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var items []PaymentView
	for _, payment := range r.payments {
		order, ok := r.orders[payment.OrderID]
		if !ok || order.UserID == nil || *order.UserID != userID {
			continue
		}
		items = append(items, PaymentView{Payment: *payment, OrderID: order.ID})
	}

	return items, nil
}

func (r *fakeRepo) ListPayments(_ context.Context, _ db.Querier, filter PaymentFilter) ([]PaymentView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var items []PaymentView
	for _, payment := range r.payments {
		order, ok := r.orders[payment.OrderID]
		if !ok {
			continue
		}
		if filter.UserID != nil && (order.UserID == nil || *order.UserID != *filter.UserID) {
			continue
		}
		if filter.Status != nil && payment.Status != *filter.Status {
			continue
		}
		items = append(items, PaymentView{Payment: *payment, OrderID: order.ID})
	}

	return items, nil
}

func (r *fakeRepo) InsertWebhookEvent(_ context.Context, _ db.Querier, event *WebhookEvent) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := event.Provider + ":" + event.EventID
	if r.webhooks[key] {
		return false, nil
	}
	r.webhooks[key] = true

	return true, nil
}

func (r *fakeRepo) MarkWebhookProcessed(context.Context, db.Querier, uuid.UUID, time.Time) error {
	return nil
}

func (r *fakeRepo) MarkWebhookFailed(context.Context, db.Querier, uuid.UUID, string, time.Time) error {
	return nil
}

func (r *fakeRepo) IncrementUsage(_ context.Context, _ db.Querier, userID uuid.UUID, date time.Time, feature string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := usageKey(userID, date, feature)
	r.usage[key]++

	return r.usage[key], nil
}

func (r *fakeRepo) GetUsage(_ context.Context, _ db.Querier, userID uuid.UUID, date time.Time, feature string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.usage[usageKey(userID, date, feature)], nil
}

func (r *fakeRepo) DeleteUsageByUser(_ context.Context, _ db.Querier, userID uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key := range r.usage {
		if len(key) >= 36 && key[:36] == userID.String() {
			delete(r.usage, key)
		}
	}

	return nil
}

func (r *fakeRepo) InsertRefund(_ context.Context, _ db.Querier, refund *Refund) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	copied := *refund
	r.refunds = append(r.refunds, &copied)

	return nil
}

func (r *fakeRepo) ListRefundsByPayment(_ context.Context, _ db.Querier, paymentID uuid.UUID) ([]Refund, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var items []Refund
	for _, refund := range r.refunds {
		if refund.PaymentID == paymentID {
			items = append(items, *refund)
		}
	}

	return items, nil
}

func (r *fakeRepo) SumRefunds(_ context.Context, _ db.Querier, paymentID uuid.UUID) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var sum int64
	for _, refund := range r.refunds {
		if refund.PaymentID == paymentID {
			sum += refund.AmountKopecks
		}
	}

	return sum, nil
}

func usageKey(userID uuid.UUID, date time.Time, feature string) string {
	return userID.String() + "|" + date.Format("2006-01-02") + "|" + feature
}

// fakeTx выполняет функцию и откатывает счётчики использования при ошибке.
type fakeTx struct {
	repo *fakeRepo
}

func (t fakeTx) WithTx(ctx context.Context, fn func(q db.Querier) error) error {
	snapshot := t.repo.snapshotUsage()
	if err := fn(nil); err != nil {
		t.repo.restoreUsage(snapshot)

		return err
	}

	return nil
}

// fakeClock возвращает заданное время.
type fakeClock struct {
	now time.Time
}

func (c fakeClock) Now() time.Time { return c.now }

// fakeProvider — платёжный провайдер для тестов.
type fakeProvider struct {
	payment    *yookassa.Payment
	err        error
	refundErr  error
	created    int
	refunded   int
	lastInput  yookassa.CreatePaymentInput
	lastRefund yookassa.CreateRefundInput
}

func (p *fakeProvider) CreatePayment(_ context.Context, in yookassa.CreatePaymentInput) (*yookassa.Payment, error) {
	p.created++
	p.lastInput = in
	if p.err != nil {
		return nil, p.err
	}

	return p.payment, nil
}

func (p *fakeProvider) GetPayment(context.Context, string) (*yookassa.Payment, error) {
	if p.err != nil {
		return nil, p.err
	}

	return p.payment, nil
}

func (p *fakeProvider) CreateRefund(_ context.Context, in yookassa.CreateRefundInput) (*yookassa.Refund, error) {
	p.refunded++
	p.lastRefund = in
	if p.refundErr != nil {
		return nil, p.refundErr
	}

	return &yookassa.Refund{ID: "refund-1", Status: "succeeded", AmountKopecks: in.AmountKopecks}, nil
}

// fakeContent возвращает трек из content.
type fakeContent struct {
	ContentProvider
	exam *contentExam
}

type contentExam struct {
	ID     uuid.UUID
	Code   string
	Status string
}

func (c fakeContent) GetExam(_ context.Context, id uuid.UUID) (*content.Exam, error) {
	if c.exam == nil {
		return &content.Exam{ID: id, Code: "math", Status: content.StatusPublished}, nil
	}

	return &content.Exam{ID: c.exam.ID, Code: c.exam.Code, Status: content.Status(c.exam.Status)}, nil
}

func (c fakeContent) GetExamByCode(_ context.Context, _ string) (*content.Exam, error) {
	if c.exam == nil {
		return &content.Exam{ID: uuid.New(), Code: "math", Status: content.StatusPublished}, nil
	}

	return &content.Exam{ID: c.exam.ID, Code: c.exam.Code, Status: content.Status(c.exam.Status)}, nil
}

// fakeProfile возвращает профиль и цель.
type fakeProfile struct {
	ProfileProvider
	timezone string
	goalExam uuid.UUID
}

func (p fakeProfile) GetProfile(_ context.Context, userID uuid.UUID) (*profile.Profile, error) {
	return &profile.Profile{UserID: userID, Timezone: p.timezone}, nil
}

func (p fakeProfile) GetCurrentGoal(_ context.Context, userID uuid.UUID) (*profile.StudyGoal, error) {
	return &profile.StudyGoal{UserID: userID, ExamID: p.goalExam}, nil
}

// fakeAudit запоминает записи аудита.
type fakeAudit struct {
	entries []auditEntry
	err     error
}

type auditEntry struct {
	Action string
	Before any
	After  any
}

func (a *fakeAudit) RecordAudit(_ context.Context, _ AuditActor, action, _ string, _ *uuid.UUID, before, after any) error {
	a.entries = append(a.entries, auditEntry{Action: action, Before: before, After: after})

	return a.err
}
