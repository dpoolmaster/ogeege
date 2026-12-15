package billing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/billing/yookassa"
	"oge-ege/internal/content"
	"oge-ege/internal/notify"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/config"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
)

// TxManager выполняет функцию в транзакции.
type TxManager interface {
	WithTx(ctx context.Context, fn func(q db.Querier) error) error
}

// Service содержит сценарии модуля billing.
type Service struct {
	repo         Repository
	db           db.Querier
	tx           TxManager
	clock        clock.Clock
	provider     yookassa.Provider
	providerName string
	content      ContentProvider
	account      AccountProvider
	profile      ProfileProvider
	notifier     Notifier
	audit        AuditRecorder
	unlocker     ExtendedReviewUnlocker
	offline      OfflinePaymentController
	config       config.BillingConfig
	logger       *slog.Logger
}

// Options содержит зависимости сервиса billing.
type Options struct {
	Repository   Repository
	DB           db.Querier
	Tx           TxManager
	Clock        clock.Clock
	Provider     yookassa.Provider
	ProviderName string
	Content      ContentProvider
	Account      AccountProvider
	Profile      ProfileProvider
	Notifier     Notifier
	Audit        AuditRecorder
	Unlocker     ExtendedReviewUnlocker
	Offline      OfflinePaymentController
	Config       config.BillingConfig
	Logger       *slog.Logger
}

// NewService создаёт сервис billing.
func NewService(options Options) *Service {
	providerName := strings.TrimSpace(options.ProviderName)
	if providerName == "" {
		providerName = ProviderYooKassa
	}

	return &Service{
		repo:         options.Repository,
		db:           options.DB,
		tx:           options.Tx,
		clock:        options.Clock,
		provider:     options.Provider,
		providerName: providerName,
		content:      options.Content,
		account:      options.Account,
		profile:      options.Profile,
		notifier:     options.Notifier,
		audit:        options.Audit,
		unlocker:     options.Unlocker,
		offline:      options.Offline,
		config:       options.Config,
		logger:       options.Logger,
	}
}

// ProviderName возвращает имя платёжного провайдера сервиса.
func (s *Service) ProviderName() string {
	return s.providerName
}

// SetAudit подключает запись административного аудита.
func (s *Service) SetAudit(recorder AuditRecorder) {
	s.audit = recorder
}

// SetUnlocker подключает разблокировку ответов части 2.
func (s *Service) SetUnlocker(unlocker ExtendedReviewUnlocker) {
	s.unlocker = unlocker
}

// SetOfflineController подключает управление офлайн-платежами.
// Нужен только при офлайн-провайдере; при реальном провайдере остаётся nil.
func (s *Service) SetOfflineController(controller OfflinePaymentController) {
	s.offline = controller
}

// OfflineEnabled сообщает, что сервис работает с офлайн-провайдером.
func (s *Service) OfflineEnabled() bool {
	return s.providerName == ProviderOffline && s.offline != nil
}

// ConfirmOfflinePayment подтверждает офлайн-оплату заказа.
// Оплата проходит тем же путём, что и уведомление реального провайдера:
// формируется тело уведомления и вызывается HandleWebhook.
func (s *Service) ConfirmOfflinePayment(ctx context.Context, userID, orderID uuid.UUID) (*ConfirmationView, error) {
	view, err := s.offlineOrder(ctx, userID, orderID)
	if err != nil {
		return nil, err
	}
	if err := s.offline.MarkPaid(view.Payment.ProviderPaymentID, view.Order.AmountKopecks); err != nil {
		return nil, fmt.Errorf("подтвердить офлайн-платёж: %w", err)
	}
	if _, err := s.HandleWebhook(ctx, offlineNotification("payment.succeeded", view.Payment.ProviderPaymentID, view.Order.ID)); err != nil {
		return nil, err
	}

	return s.offlineOrder(ctx, userID, orderID)
}

// CancelOfflinePayment отменяет офлайн-оплату заказа.
func (s *Service) CancelOfflinePayment(ctx context.Context, userID, orderID uuid.UUID) (*ConfirmationView, error) {
	view, err := s.offlineOrder(ctx, userID, orderID)
	if err != nil {
		return nil, err
	}
	if err := s.offline.MarkCanceled(view.Payment.ProviderPaymentID); err != nil {
		return nil, fmt.Errorf("отменить офлайн-платёж: %w", err)
	}
	if _, err := s.HandleWebhook(ctx, offlineNotification("payment.canceled", view.Payment.ProviderPaymentID, view.Order.ID)); err != nil {
		return nil, err
	}

	return s.offlineOrder(ctx, userID, orderID)
}

func (s *Service) offlineOrder(ctx context.Context, userID, orderID uuid.UUID) (*ConfirmationView, error) {
	if !s.OfflineEnabled() {
		return nil, ErrForbidden
	}
	view, err := s.GetOrderPayment(ctx, userID, orderID)
	if err != nil {
		return nil, err
	}
	if view.Payment == nil {
		return nil, ErrNotFound
	}

	return view, nil
}

// offlineNotification собирает тело уведомления того же вида, что приходит от
// реального провайдера, чтобы разбор, сверка суммы и идемпотентность остались
// боевым кодом.
func offlineNotification(event, paymentID string, orderID uuid.UUID) []byte {
	raw, err := json.Marshal(map[string]any{
		"event": event,
		"object": map[string]any{
			"id":       paymentID,
			"status":   strings.TrimPrefix(event, "payment."),
			"paid":     event == "payment.succeeded",
			"metadata": map[string]string{"order_id": orderID.String()},
		},
	})
	if err != nil {
		return []byte(`{}`)
	}

	return raw
}

// HasFeature сообщает, доступна ли возможность для трека.
func (s *Service) HasFeature(ctx context.Context, userID uuid.UUID, examID uuid.UUID, feature string) (bool, error) {
	entitlements, err := s.Entitlements(ctx, userID, examID)
	if err != nil {
		return false, err
	}

	for _, item := range entitlements.Features {
		if item == feature {
			return true, nil
		}
	}

	return false, nil
}

// Consume увеличивает суточный счётчик и сообщает, уложилось ли действие в лимит.
func (s *Service) Consume(ctx context.Context, userID uuid.UUID, feature string, limit int) (bool, error) {
	if limit <= 0 {
		return true, nil
	}

	date := s.localDate(ctx, userID, s.clock.Now())
	allowed := false
	err := s.tx.WithTx(ctx, func(q db.Querier) error {
		count, err := s.repo.IncrementUsage(ctx, q, userID, date, feature)
		if err != nil {
			return err
		}
		if count > limit {
			return errLimitExceededRollback
		}
		allowed = true

		return nil
	})
	if errors.Is(err, errLimitExceededRollback) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("учесть использование возможности: %w", err)
	}

	return allowed, nil
}

var errLimitExceededRollback = errors.New("лимит исчерпан, счётчик откатывается")

// Usage возвращает текущее значение суточного счётчика возможности.
func (s *Service) Usage(ctx context.Context, userID uuid.UUID, feature string) (int, error) {
	date := s.localDate(ctx, userID, s.clock.Now())

	return s.repo.GetUsage(ctx, s.db, userID, date, feature)
}

// Entitlements возвращает доступные возможности и лимиты пользователя.
func (s *Service) Entitlements(ctx context.Context, userID, examID uuid.UUID) (EntitlementView, error) {
	free, err := s.repo.GetFreePlan(ctx, s.db)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return EntitlementView{}, fmt.Errorf("получить бесплатный тариф: %w", err)
	}

	view := EntitlementView{BillingEnabled: s.config.Enabled}
	if free != nil {
		view.Features = append(view.Features, free.Features...)
		view.Limits = copyLimits(free.Limits)
	}
	if !s.config.Enabled {
		return view, nil
	}

	subscription, err := s.repo.GetActiveSubscription(ctx, s.db, userID, examID, s.clock.Now())
	if errors.Is(err, ErrNotFound) {
		return view, nil
	}
	if err != nil {
		return EntitlementView{}, fmt.Errorf("получить активную подписку: %w", err)
	}

	plan, err := s.repo.GetPlan(ctx, s.db, subscription.PlanID)
	if err != nil {
		return EntitlementView{}, fmt.Errorf("получить тариф подписки: %w", err)
	}

	view.Features = appendUnique(view.Features, plan.Features...)
	view.Limits = mergeLimits(view.Limits, plan.Limits)
	view.Subscription = subscription
	end := subscription.CurrentPeriodEnd
	view.PeriodEnd = &end

	return view, nil
}

// ListPlans возвращает доступные тарифы трека ученика.
func (s *Service) ListPlans(ctx context.Context, userID uuid.UUID, examCode string) ([]PlanView, error) {
	exam, err := s.resolveExam(ctx, userID, examCode)
	if err != nil {
		return nil, err
	}
	if exam.Status != content.StatusPublished {
		return nil, ErrPlanUnavailable
	}

	plans, err := s.repo.ListPurchasePlans(ctx, s.db, exam.ID)
	if err != nil {
		return nil, err
	}

	var currentPlanID uuid.UUID
	if s.config.Enabled {
		if subscription, err := s.repo.GetActiveSubscription(ctx, s.db, userID, exam.ID, s.clock.Now()); err == nil {
			currentPlanID = subscription.PlanID
		} else if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}

	views := make([]PlanView, 0, len(plans))
	for _, plan := range plans {
		views = append(views, PlanView{Plan: plan, Current: plan.ID == currentPlanID})
	}

	return views, nil
}

// CreateOrder создаёт заказ идемпотентно по ключу.
func (s *Service) CreateOrder(ctx context.Context, userID uuid.UUID, planID uuid.UUID, idempotencyKey string) (*Order, error) {
	if !s.config.Enabled {
		return nil, ErrBillingDisabled
	}
	key := strings.TrimSpace(idempotencyKey)
	if key == "" {
		return nil, fmt.Errorf("%w: не задан ключ идемпотентности", ErrConflict)
	}

	existing, err := s.repo.GetOrderByKey(ctx, s.db, userID, key)
	if err == nil {
		if existing.PlanID != planID {
			return nil, ErrIdempotencyReuse
		}

		return existing, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	plan, err := s.repo.GetPlan(ctx, s.db, planID)
	if err != nil {
		return nil, ErrPlanUnavailable
	}
	if plan.Status != PlanPublished || plan.PriceKopecks <= 0 || plan.ExamID == nil {
		return nil, ErrPlanUnavailable
	}
	exam, err := s.content.GetExam(ctx, *plan.ExamID)
	if err != nil || exam.Status != content.StatusPublished {
		return nil, ErrPlanUnavailable
	}

	id, err := ids.New()
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	owner := userID
	order := &Order{
		ID:             id,
		UserID:         &owner,
		PlanID:         plan.ID,
		AmountKopecks:  plan.PriceKopecks,
		Status:         OrderPending,
		IdempotencyKey: key,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.repo.CreateOrder(ctx, s.db, order); err != nil {
		if errors.Is(err, ErrConflict) {
			existing, lookupErr := s.repo.GetOrderByKey(ctx, s.db, userID, key)
			if lookupErr != nil {
				return nil, lookupErr
			}
			if existing.PlanID != planID {
				return nil, ErrIdempotencyReuse
			}

			return existing, nil
		}

		return nil, err
	}

	return order, nil
}

// PayOrder создаёт платёж в провайдере и возвращает ссылку подтверждения.
func (s *Service) PayOrder(ctx context.Context, userID, orderID uuid.UUID, idempotencyKey string) (*Payment, string, error) {
	if !s.config.Enabled {
		return nil, "", ErrBillingDisabled
	}
	key := strings.TrimSpace(idempotencyKey)
	if key == "" {
		return nil, "", fmt.Errorf("%w: не задан ключ идемпотентности", ErrConflict)
	}

	order, err := s.repo.GetOrder(ctx, s.db, orderID)
	if err != nil {
		return nil, "", err
	}
	if order.UserID == nil || *order.UserID != userID {
		return nil, "", ErrForbidden
	}

	existing, err := s.repo.GetPaymentByKey(ctx, s.db, order.ID, key)
	if err == nil {
		return existing, confirmationURL(existing), nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, "", err
	}
	if order.Status == OrderPaid {
		return nil, "", ErrConflict
	}

	plan, err := s.repo.GetPlan(ctx, s.db, order.PlanID)
	if err != nil {
		return nil, "", err
	}

	email := s.userEmail(ctx, userID)
	providerPayment, err := s.provider.CreatePayment(ctx, yookassa.CreatePaymentInput{
		IdempotencyKey: providerIdempotencyKey(order.ID, key),
		AmountKopecks:  order.AmountKopecks,
		Currency:       "RUB",
		Description:    "Подписка «" + plan.Title + "»",
		ReturnURL:      s.config.ReturnURL,
		OrderID:        order.ID.String(),
		UserID:         userID.String(),
		ReceiptEmail:   email,
	})
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrProviderUnavailable, err)
	}
	if providerPayment.AmountKopecks != order.AmountKopecks || providerPayment.Currency != "RUB" {
		return nil, "", ErrAmountMismatch
	}

	id, err := ids.New()
	if err != nil {
		return nil, "", err
	}
	now := s.clock.Now()
	payment := &Payment{
		ID:                  id,
		OrderID:             order.ID,
		Provider:            s.providerName,
		ProviderPaymentID:   providerPayment.ID,
		Status:              PaymentPending,
		AmountKopecks:       providerPayment.AmountKopecks,
		Currency:            providerPayment.Currency,
		IdempotencyKey:      key,
		RawJSON:             providerPayment.RawJSON,
		ReceiptRegistration: providerPayment.ReceiptRegistration,
		ReceiptEmail:        email,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	if err := s.repo.InsertPayment(ctx, s.db, payment); err != nil {
		if errors.Is(err, ErrConflict) {
			existing, lookupErr := s.repo.GetPaymentByKey(ctx, s.db, order.ID, key)
			if lookupErr != nil {
				return nil, "", lookupErr
			}

			return existing, confirmationURL(existing), nil
		}

		return nil, "", err
	}

	return payment, providerPayment.ConfirmationURL, nil
}

// WebhookResult описывает результат обработки уведомления.
type WebhookResult struct {
	Duplicate bool
	Ignored   bool
}

// HandleWebhook принимает уведомление провайдера и подтверждает платёж через API.
func (s *Service) HandleWebhook(ctx context.Context, raw []byte) (WebhookResult, error) {
	if !s.config.Enabled || s.provider == nil {
		return WebhookResult{}, ErrBillingDisabled
	}
	notification, err := parseNotification(raw)
	if err != nil {
		return WebhookResult{}, err
	}
	if notification.OrderID == uuid.Nil {
		return WebhookResult{}, ErrUnknownEvent
	}

	order, err := s.repo.GetOrder(ctx, s.db, notification.OrderID)
	if errors.Is(err, ErrNotFound) {
		return WebhookResult{}, ErrUnknownEvent
	}
	if err != nil {
		return WebhookResult{}, err
	}

	eventID := notification.Event + ":" + notification.PaymentID
	if strings.TrimSpace(notification.PaymentID) == "" {
		return WebhookResult{}, ErrUnknownEvent
	}

	if notification.Event != "payment.succeeded" && notification.Event != "payment.canceled" {
		return WebhookResult{}, nil
	}

	var providerPayment *yookassa.Payment
	if notification.Event == "payment.succeeded" {
		providerPayment, err = s.provider.GetPayment(ctx, notification.PaymentID)
		if err != nil {
			return WebhookResult{}, fmt.Errorf("%w: %v", ErrProviderUnavailable, err)
		}
	}

	result := WebhookResult{}
	err = s.tx.WithTx(ctx, func(q db.Querier) error {
		id, err := ids.New()
		if err != nil {
			return err
		}
		now := s.clock.Now()
		inserted, err := s.repo.InsertWebhookEvent(ctx, q, &WebhookEvent{
			ID: id, Provider: s.providerName, EventID: eventID, PayloadJSON: raw,
			Status: WebhookReceived, CreatedAt: now,
		})
		if err != nil {
			return err
		}
		if !inserted {
			result.Duplicate = true
			return nil
		}

		lockedOrder, err := s.repo.LockOrder(ctx, q, order.ID)
		if err != nil {
			return err
		}
		payment, err := s.repo.GetPaymentByProviderID(ctx, q, s.providerName, notification.PaymentID)
		if err != nil {
			return fmt.Errorf("найти платёж уведомления: %w", err)
		}

		if notification.Event == "payment.canceled" {
			if err := s.repo.SetPaymentStatus(ctx, q, payment.ID, PaymentCanceled, nil, payment.RawJSON, payment.ReceiptRegistration, payment.ReceiptEmail, now); err != nil {
				return err
			}
			if err := s.repo.SetOrderStatus(ctx, q, lockedOrder.ID, OrderCanceled, now); err != nil {
				return err
			}

			return s.repo.MarkWebhookProcessed(ctx, q, id, now)
		}

		if providerPayment.Status != "succeeded" || !providerPayment.Paid {
			result.Ignored = true

			return s.repo.MarkWebhookFailed(ctx, q, id, "платёж не подтверждён провайдером", now)
		}
		if providerPayment.AmountKopecks != lockedOrder.AmountKopecks || providerPayment.Currency != "RUB" {
			result.Ignored = true

			return s.repo.MarkWebhookFailed(ctx, q, id, "сумма или валюта не совпадает с заказом", now)
		}

		paidAt := now
		if err := s.repo.SetPaymentStatus(ctx, q, payment.ID, PaymentSucceeded, &paidAt, providerPayment.RawJSON, providerPayment.ReceiptRegistration, payment.ReceiptEmail, now); err != nil {
			return err
		}
		if err := s.repo.SetOrderStatus(ctx, q, lockedOrder.ID, OrderPaid, now); err != nil {
			return err
		}
		if _, err := s.activateSubscription(ctx, q, lockedOrder, now); err != nil {
			return err
		}

		return s.repo.MarkWebhookProcessed(ctx, q, id, now)
	})
	if err != nil {
		return WebhookResult{}, err
	}
	if result.Duplicate {
		return result, nil
	}
	if result.Ignored {
		return result, nil
	}

	// Активация уже зафиксирована; письмо и разблокировка идемпотентны и
	// выполняются после транзакции, чтобы их сбой не откатывал оплату.
	s.afterActivation(ctx, order, notification.PaymentID)

	return result, nil
}

func (s *Service) afterActivation(ctx context.Context, order *Order, providerPaymentID string) {
	if order.UserID == nil {
		return
	}
	payment, err := s.repo.GetPaymentByProviderID(ctx, s.db, s.providerName, providerPaymentID)
	if err == nil {
		s.enqueuePaymentEmail(ctx, *order, *payment)
	}
	if s.unlocker != nil {
		plan, planErr := s.repo.GetPlan(ctx, s.db, order.PlanID)
		if planErr == nil && plan.ExamID != nil {
			if _, unlockErr := s.unlocker.UnlockExtendedReview(ctx, *order.UserID, *plan.ExamID); unlockErr != nil {
				s.logger.Error("не удалось разблокировать ответы части 2", "user_id", *order.UserID, "error", unlockErr)
			}
		}
	}
}

func (s *Service) enqueuePaymentEmail(ctx context.Context, order Order, payment Payment) {
	if s.notifier == nil || order.UserID == nil {
		return
	}
	plan, err := s.repo.GetPlan(ctx, s.db, order.PlanID)
	if err != nil {
		s.logger.Error("не удалось получить тариф для письма", "order_id", order.ID, "error", err)
		return
	}
	recipient := s.userEmail(ctx, *order.UserID)
	if recipient == "" {
		return
	}
	subscription, _ := s.repo.GetCurrentSubscription(ctx, s.db, *order.UserID, *plan.ExamID)
	period := ""
	if subscription != nil {
		period = formatPeriod(subscription.StartedAt, subscription.CurrentPeriodEnd)
	}
	err = s.notifier.Enqueue(ctx, s.db, notify.Message{
		UserID:    *order.UserID,
		Channel:   notify.ChannelEmail,
		Recipient: recipient,
		Template:  notify.TemplateCodePaymentSucceeded,
		Payload: map[string]any{
			"plan_title": plan.Title,
			"period":     period,
			"amount":     formatMoney(payment.AmountKopecks),
			"order_id":   order.ID.String(),
		},
		DedupKey: "payment:" + payment.ID.String(),
	})
	if err != nil {
		s.logger.Error("не удалось поставить письмо об оплате", "payment_id", payment.ID, "error", err)
	}
}

func (s *Service) activateSubscription(ctx context.Context, q db.Querier, order *Order, now time.Time) (*Subscription, error) {
	plan, err := s.repo.GetPlan(ctx, q, order.PlanID)
	if err != nil {
		return nil, err
	}
	if plan.ExamID == nil || order.UserID == nil {
		return nil, ErrPlanUnavailable
	}

	current, err := s.repo.GetActiveSubscription(ctx, q, *order.UserID, *plan.ExamID, now)
	if err == nil {
		end := current.CurrentPeriodEnd
		if now.After(end) {
			end = now
		}
		end = addPeriod(end, plan.Period)
		if err := s.repo.UpdateSubscriptionPeriod(ctx, q, current.ID, current.StartedAt, end); err != nil {
			return nil, err
		}
		current.CurrentPeriodEnd = end
		current.UpdatedAt = now

		return current, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	id, err := ids.New()
	if err != nil {
		return nil, err
	}
	owner := *order.UserID
	subscription := &Subscription{
		ID:               id,
		UserID:           &owner,
		PlanID:           plan.ID,
		ExamID:           *plan.ExamID,
		Status:           SubscriptionActive,
		StartedAt:        now,
		CurrentPeriodEnd: addPeriod(now, plan.Period),
		AutoRenew:        false,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := s.repo.CreateSubscription(ctx, q, subscription); err != nil {
		return nil, err
	}

	return subscription, nil
}

// ListSubscriptions возвращает подписки ученика.
func (s *Service) ListSubscriptions(ctx context.Context, userID uuid.UUID) ([]SubscriptionView, error) {
	subscriptions, err := s.repo.ListSubscriptionsByUser(ctx, s.db, userID)
	if err != nil {
		return nil, err
	}
	views := make([]SubscriptionView, 0, len(subscriptions))
	for _, subscription := range subscriptions {
		view := SubscriptionView{Subscription: subscription}
		if plan, err := s.repo.GetPlan(ctx, s.db, subscription.PlanID); err == nil {
			view.PlanTitle = plan.Title
		}
		views = append(views, view)
	}

	return views, nil
}

// ListPayments возвращает платежи ученика.
func (s *Service) ListPayments(ctx context.Context, userID uuid.UUID) ([]PaymentView, error) {
	return s.repo.ListPaymentsByUser(ctx, s.db, userID)
}

// GetPayment возвращает платёж ученика с проверкой владельца.
func (s *Service) GetPayment(ctx context.Context, userID, paymentID uuid.UUID) (*PaymentView, error) {
	payment, err := s.repo.GetPayment(ctx, s.db, paymentID)
	if err != nil {
		return nil, err
	}
	order, err := s.repo.GetOrder(ctx, s.db, payment.OrderID)
	if err != nil {
		return nil, err
	}
	if order.UserID == nil || *order.UserID != userID {
		return nil, ErrForbidden
	}
	view := PaymentView{Payment: *payment, OrderID: order.ID}
	if plan, err := s.repo.GetPlan(ctx, s.db, order.PlanID); err == nil {
		view.PlanTitle = plan.Title
	}

	return &view, nil
}

// GetOrderPayment возвращает заказ и его последний платёж для экрана
// подтверждения офлайн-оплаты. Чужой заказ отклоняется без раскрытия данных.
func (s *Service) GetOrderPayment(ctx context.Context, userID, orderID uuid.UUID) (*ConfirmationView, error) {
	order, err := s.repo.GetOrder(ctx, s.db, orderID)
	if err != nil {
		return nil, err
	}
	if order.UserID == nil || *order.UserID != userID {
		return nil, ErrForbidden
	}

	view := &ConfirmationView{Order: *order}
	if plan, planErr := s.repo.GetPlan(ctx, s.db, order.PlanID); planErr == nil {
		view.PlanTitle = plan.Title
	}
	payment, err := s.repo.GetPaymentByOrder(ctx, s.db, order.ID)
	if err == nil {
		view.Payment = payment
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	return view, nil
}

// PlanInput — изменения тарифа администратором.
type PlanInput struct {
	Title        *string
	Period       *Period
	PriceKopecks *int64
	Features     *[]string
	Limits       *map[string]int
	Status       *PlanStatus
}

// ListPlansAdmin возвращает тарифы для админки.
func (s *Service) ListPlansAdmin(ctx context.Context, actor AuditActor, filter PlanFilter) ([]Plan, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}

	return s.repo.ListPlans(ctx, s.db, filter)
}

// UpdatePlan изменяет тариф и пишет аудит.
func (s *Service) UpdatePlan(ctx context.Context, actor AuditActor, id uuid.UUID, in PlanInput) (*Plan, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	before, err := s.repo.GetPlan(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	updated := *before
	if in.Title != nil {
		updated.Title = strings.TrimSpace(*in.Title)
	}
	if in.Period != nil {
		updated.Period = *in.Period
	}
	if in.PriceKopecks != nil {
		if *in.PriceKopecks < 0 {
			return nil, fmt.Errorf("цена тарифа не может быть отрицательной")
		}
		updated.PriceKopecks = *in.PriceKopecks
	}
	if in.Features != nil {
		updated.Features = append([]string{}, (*in.Features)...)
	}
	if in.Limits != nil {
		updated.Limits = copyLimits(*in.Limits)
	}
	if in.Status != nil {
		if !validPlanStatus(*in.Status) {
			return nil, fmt.Errorf("неизвестный статус тарифа")
		}
		updated.Status = *in.Status
	}
	if strings.TrimSpace(updated.Title) == "" {
		return nil, fmt.Errorf("название тарифа обязательно")
	}
	updated.UpdatedAt = s.clock.Now()

	if err := s.repo.UpdatePlan(ctx, s.db, &updated); err != nil {
		return nil, err
	}
	if err := s.recordAudit(ctx, actor, "billing.plan.update", "plan", &updated.ID, before, &updated); err != nil {
		return &updated, err
	}

	return &updated, nil
}

// ListSubscriptionsAdmin возвращает подписки для админки.
func (s *Service) ListSubscriptionsAdmin(ctx context.Context, actor AuditActor, filter SubscriptionFilter) ([]SubscriptionView, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	subscriptions, err := s.repo.ListSubscriptions(ctx, s.db, filter)
	if err != nil {
		return nil, err
	}
	views := make([]SubscriptionView, 0, len(subscriptions))
	for _, subscription := range subscriptions {
		view := SubscriptionView{Subscription: subscription}
		if plan, err := s.repo.GetPlan(ctx, s.db, subscription.PlanID); err == nil {
			view.PlanTitle = plan.Title
		}
		views = append(views, view)
	}

	return views, nil
}

// ActivateSubscriptionManual вручную активирует или продлевает подписку.
// targetID — идентификатор подписки; если подписка не найдена, targetID
// считается идентификатором пользователя и planID обязателен.
func (s *Service) ActivateSubscriptionManual(ctx context.Context, actor AuditActor, targetID uuid.UUID, planID *uuid.UUID) (*Subscription, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}

	userID := targetID
	selectedPlanID := uuid.Nil
	if planID != nil {
		selectedPlanID = *planID
	}
	if existing, err := s.repo.GetSubscription(ctx, s.db, targetID); err == nil {
		if existing.UserID != nil {
			userID = *existing.UserID
		}
		if selectedPlanID == uuid.Nil {
			selectedPlanID = existing.PlanID
		}
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if selectedPlanID == uuid.Nil {
		return nil, fmt.Errorf("не задан тариф для активации")
	}

	plan, err := s.repo.GetPlan(ctx, s.db, selectedPlanID)
	if err != nil {
		return nil, err
	}
	if plan.ExamID == nil {
		return nil, ErrPlanUnavailable
	}
	owner := userID
	now := s.clock.Now()
	order := &Order{PlanID: plan.ID, UserID: &owner}
	var subscription *Subscription
	err = s.tx.WithTx(ctx, func(q db.Querier) error {
		activated, err := s.activateSubscription(ctx, q, order, now)
		if err != nil {
			return err
		}
		subscription = activated

		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := s.recordAudit(ctx, actor, "billing.subscription.activate_manual", "subscription", &subscription.ID, nil, subscription); err != nil {
		return subscription, err
	}

	return subscription, nil
}

// ListPaymentsAdmin возвращает платежи для админки.
func (s *Service) ListPaymentsAdmin(ctx context.Context, actor AuditActor, filter PaymentFilter) ([]PaymentView, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}

	return s.repo.ListPayments(ctx, s.db, filter)
}

// RefundPayment оформляет возврат и при полном возврате отменяет подписку.
func (s *Service) RefundPayment(ctx context.Context, actor AuditActor, paymentID uuid.UUID, amount int64, reason string) (*Refund, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	if amount <= 0 {
		return nil, fmt.Errorf("сумма возврата должна быть положительной")
	}
	payment, err := s.repo.GetPayment(ctx, s.db, paymentID)
	if err != nil {
		return nil, err
	}
	if payment.Status != PaymentSucceeded {
		return nil, ErrPaymentNotPaid
	}
	refunded, err := s.repo.SumRefunds(ctx, s.db, payment.ID)
	if err != nil {
		return nil, err
	}
	if refunded+amount > payment.AmountKopecks {
		return nil, fmt.Errorf("сумма возврата превышает остаток платежа")
	}
	if s.provider == nil {
		return nil, ErrProviderUnavailable
	}
	idempotencyKey, err := ids.New()
	if err != nil {
		return nil, err
	}
	if _, err := s.provider.CreateRefund(ctx, yookassa.CreateRefundInput{
		IdempotencyKey: idempotencyKey.String(),
		PaymentID:      payment.ProviderPaymentID,
		AmountKopecks:  amount,
		Currency:       payment.Currency,
	}); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProviderUnavailable, err)
	}

	id, err := ids.New()
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	author := actor.ID
	refund := &Refund{
		ID:            id,
		PaymentID:     payment.ID,
		AmountKopecks: amount,
		Reason:        strings.TrimSpace(reason),
		AuthorID:      &author,
		CreatedAt:     now,
	}
	full := refunded+amount == payment.AmountKopecks
	err = s.tx.WithTx(ctx, func(q db.Querier) error {
		if err := s.repo.InsertRefund(ctx, q, refund); err != nil {
			return err
		}
		if !full {
			return nil
		}
		order, err := s.repo.GetOrder(ctx, q, payment.OrderID)
		if err != nil {
			return err
		}
		plan, err := s.repo.GetPlan(ctx, q, order.PlanID)
		if err != nil {
			return err
		}
		if order.UserID == nil || plan.ExamID == nil {
			return nil
		}
		subscription, err := s.repo.GetActiveSubscription(ctx, q, *order.UserID, *plan.ExamID, now)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}

		return s.repo.SetSubscriptionStatus(ctx, q, subscription.ID, SubscriptionCanceled, now)
	})
	if err != nil {
		return nil, err
	}
	if err := s.recordAudit(ctx, actor, "billing.payment.refund", "payment", &payment.ID, nil, refund); err != nil {
		return refund, err
	}

	return refund, nil
}

// ErasePII обезличивает платёжные записи пользователя.
func (s *Service) ErasePII(ctx context.Context, userID uuid.UUID) error {
	return s.tx.WithTx(ctx, func(q db.Querier) error {
		now := s.clock.Now()
		if err := s.repo.CancelSubscriptionsByUser(ctx, q, userID, now); err != nil {
			return err
		}
		if err := s.repo.EraseSubscriptionsUser(ctx, q, userID, now); err != nil {
			return err
		}
		if err := s.repo.EraseOrdersUser(ctx, q, userID); err != nil {
			return err
		}

		return s.repo.DeleteUsageByUser(ctx, q, userID)
	})
}

// ExamBillingUsage возвращает тарифы и действующие подписки трека.
func (s *Service) ExamBillingUsage(ctx context.Context, examID uuid.UUID) (content.BillingUsage, error) {
	plans, err := s.repo.ListPlans(ctx, s.db, PlanFilter{ExamID: &examID})
	if err != nil {
		return content.BillingUsage{}, err
	}
	subscriptions, err := s.repo.CountExamSubscriptions(ctx, s.db, examID, s.clock.Now())
	if err != nil {
		return content.BillingUsage{}, err
	}

	return content.BillingUsage{Plans: len(plans), ActiveSubscriptions: subscriptions}, nil
}

func (s *Service) resolveExam(ctx context.Context, userID uuid.UUID, examCode string) (*content.Exam, error) {
	code := strings.TrimSpace(examCode)
	if code != "" {
		return s.content.GetExamByCode(ctx, code)
	}
	if s.profile == nil {
		return nil, ErrPlanUnavailable
	}
	goal, err := s.profile.GetCurrentGoal(ctx, userID)
	if err != nil {
		return nil, ErrPlanUnavailable
	}

	return s.content.GetExam(ctx, goal.ExamID)
}

func (s *Service) localDate(ctx context.Context, userID uuid.UUID, now time.Time) time.Time {
	location := time.UTC
	if s.profile != nil {
		if profile, err := s.profile.GetProfile(ctx, userID); err == nil && profile.Timezone != "" {
			if loaded, err := time.LoadLocation(profile.Timezone); err == nil {
				location = loaded
			}
		}
	}
	local := now.In(location)

	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
}

func (s *Service) userEmail(ctx context.Context, userID uuid.UUID) string {
	if s.account == nil {
		return ""
	}
	user, err := s.account.GetUser(ctx, userID)
	if err != nil {
		return ""
	}

	return user.Email
}

func (s *Service) recordAudit(ctx context.Context, actor AuditActor, action, entity string, entityID *uuid.UUID, before, after any) error {
	if s.audit == nil {
		return nil
	}
	if err := s.audit.RecordAudit(ctx, actor, action, entity, entityID, before, after); err != nil {
		s.logger.Error("не удалось записать аудит billing", "action", action, "entity", entity, "error", err)
		return fmt.Errorf("записать аудит: %w", err)
	}

	return nil
}

func requireAdmin(actor AuditActor) error {
	if actor.Role != string(auth.RoleAdmin) {
		return ErrForbidden
	}

	return nil
}

func addPeriod(from time.Time, period Period) time.Time {
	switch period {
	case PeriodMonth:
		return from.AddDate(0, 1, 0)
	case PeriodYear:
		return from.AddDate(1, 0, 0)
	default:
		return from
	}
}

func copyLimits(source map[string]int) map[string]int {
	result := make(map[string]int, len(source))
	for key, value := range source {
		result[key] = value
	}

	return result
}

func mergeLimits(base, extra map[string]int) map[string]int {
	result := copyLimits(base)
	for key, value := range extra {
		result[key] = value
	}

	return result
}

func appendUnique(base []string, extra ...string) []string {
	seen := make(map[string]struct{}, len(base))
	for _, item := range base {
		seen[item] = struct{}{}
	}
	for _, item := range extra {
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		base = append(base, item)
	}
	sort.Strings(base)

	return base
}

func validPlanStatus(status PlanStatus) bool {
	return status == PlanDraft || status == PlanPublished || status == PlanArchived
}

// providerIdempotencyKey возвращает ключ для провайдера длиной не более 64 символов:
// YooKassa отклоняет более длинные значения, а склейка двух UUID даёт 73.
func providerIdempotencyKey(orderID uuid.UUID, key string) string {
	sum := sha256.Sum256([]byte(orderID.String() + ":" + key))
	return hex.EncodeToString(sum[:])
}

func confirmationURL(payment *Payment) string {
	if len(payment.RawJSON) == 0 {
		return ""
	}
	var payload struct {
		Confirmation struct {
			URL string `json:"confirmation_url"`
		} `json:"confirmation"`
	}
	if err := json.Unmarshal(payment.RawJSON, &payload); err != nil {
		return ""
	}

	return payload.Confirmation.URL
}

func formatPeriod(start, end time.Time) string {
	return start.Format("02.01.2006") + " — " + end.Format("02.01.2006")
}

func formatMoney(kopecks int64) string {
	sign := ""
	if kopecks < 0 {
		sign = "-"
		kopecks = -kopecks
	}
	rubles := kopecks / 100
	remainder := kopecks % 100
	text := fmt.Sprintf("%d", rubles)
	if remainder != 0 {
		text += fmt.Sprintf(",%02d", remainder)
	}

	return sign + text + " ₽"
}

type notificationPayload struct {
	Event  string `json:"event"`
	Object struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Paid   bool   `json:"paid"`
		Amount struct {
			Value    string `json:"value"`
			Currency string `json:"currency"`
		} `json:"amount"`
		Metadata struct {
			OrderID string `json:"order_id"`
		} `json:"metadata"`
	} `json:"object"`
}

type parsedNotification struct {
	Event     string
	PaymentID string
	OrderID   uuid.UUID
}

func parseNotification(raw []byte) (parsedNotification, error) {
	var payload notificationPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return parsedNotification{}, fmt.Errorf("разобрать уведомление провайдера: %w", err)
	}
	orderID, err := uuid.Parse(strings.TrimSpace(payload.Object.Metadata.OrderID))
	if err != nil {
		return parsedNotification{}, ErrUnknownEvent
	}

	return parsedNotification{
		Event:     payload.Event,
		PaymentID: payload.Object.ID,
		OrderID:   orderID,
	}, nil
}
