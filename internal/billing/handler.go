package billing

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/a-h/templ"
	"oge-ege/internal/auth"
	"oge-ege/internal/shared/httpserver"
)

const maxWebhookBytes = 64 * 1024

// ServiceAPI описывает сценарии billing, нужные HTTP-слою.
type ServiceAPI interface {
	ListPlans(ctx context.Context, userID uuid.UUID, examCode string) ([]PlanView, error)
	CreateOrder(ctx context.Context, userID, planID uuid.UUID, idempotencyKey string) (*Order, error)
	PayOrder(ctx context.Context, userID, orderID uuid.UUID, idempotencyKey string) (*Payment, string, error)
	ListSubscriptions(ctx context.Context, userID uuid.UUID) ([]SubscriptionView, error)
	ListPayments(ctx context.Context, userID uuid.UUID) ([]PaymentView, error)
	GetPayment(ctx context.Context, userID, paymentID uuid.UUID) (*PaymentView, error)
	GetOrderPayment(ctx context.Context, userID, orderID uuid.UUID) (*ConfirmationView, error)
	ConfirmOfflinePayment(ctx context.Context, userID, orderID uuid.UUID) (*ConfirmationView, error)
	CancelOfflinePayment(ctx context.Context, userID, orderID uuid.UUID) (*ConfirmationView, error)
	HandleWebhook(ctx context.Context, raw []byte) (WebhookResult, error)
	ListPlansAdmin(ctx context.Context, actor AuditActor, filter PlanFilter) ([]Plan, error)
	UpdatePlan(ctx context.Context, actor AuditActor, id uuid.UUID, in PlanInput) (*Plan, error)
	ListSubscriptionsAdmin(ctx context.Context, actor AuditActor, filter SubscriptionFilter) ([]SubscriptionView, error)
	ActivateSubscriptionManual(ctx context.Context, actor AuditActor, targetID uuid.UUID, planID *uuid.UUID) (*Subscription, error)
	ListPaymentsAdmin(ctx context.Context, actor AuditActor, filter PaymentFilter) ([]PaymentView, error)
	RefundPayment(ctx context.Context, actor AuditActor, paymentID uuid.UUID, amount int64, reason string) (*Refund, error)
}

// Handler обслуживает HTTP-маршруты billing.
type Handler struct {
	service  ServiceAPI
	csrf     *httpserver.CSRF
	logger   *slog.Logger
	brand    string
	enabled  bool
	testMode bool
	offline  bool
}

// NewHandler создаёт HTTP-обработчик billing.
func NewHandler(service ServiceAPI, csrf *httpserver.CSRF, logger *slog.Logger, brand string, enabled, testMode bool) *Handler {
	return &Handler{service: service, csrf: csrf, logger: logger, brand: brand, enabled: enabled, testMode: testMode}
}

// EnableOffline включает экран подтверждения офлайн-оплаты.
// Вызывается только при офлайн-провайдере; при реальном провайдере маршруты
// не регистрируются.
func (h *Handler) EnableOffline() *Handler {
	h.offline = true

	return h
}

// RegisterHTML регистрирует экраны кабинета.
func (h *Handler) RegisterHTML(router gin.IRoutes) {
	router.GET("/app/billing", h.ShowBilling)
	router.POST("/app/billing/orders", h.createOrderForm)
	router.GET("/app/billing/history", h.ShowHistory)
}

// RegisterOfflineHTML регистрирует экран подтверждения офлайн-оплаты.
// Маршруты существуют только при офлайн-провайдере: при реальном провайдере
// экран недоступен, а не просто скрыт.
func (h *Handler) RegisterOfflineHTML(router gin.IRoutes) {
	if !h.offline {
		return
	}
	router.GET("/app/billing/offline/:id", h.showOfflineConfirmation)
	router.POST("/app/billing/offline/:id/confirm", h.confirmOffline)
	router.POST("/app/billing/offline/:id/cancel", h.cancelOffline)
}

// RegisterJSON регистрирует ученические JSON-маршруты.
func (h *Handler) RegisterJSON(router gin.IRoutes) {
	router.GET("/billing/plans", h.listPlans)
	router.POST("/billing/orders", h.createOrder)
	router.POST("/billing/orders/:id/pay", h.payOrder)
	router.GET("/billing/subscriptions", h.listSubscriptions)
	router.GET("/billing/payments", h.listPayments)
	router.GET("/billing/payments/:id", h.getPayment)
}

// RegisterAdmin регистрирует административные маршруты.
func (h *Handler) RegisterAdmin(group *gin.RouterGroup) {
	group.GET("/plans", h.listPlansAdmin)
	group.PATCH("/plans/:id", h.updatePlan)
	group.GET("/subscriptions", h.listSubscriptionsAdmin)
	group.POST("/subscriptions/:id/activate", h.activateSubscription)
	group.GET("/payments", h.listPaymentsAdmin)
	group.POST("/payments/:id/refund", h.refundPayment)
}

// RegisterWebhook регистрирует приём уведомлений провайдера.
func (h *Handler) RegisterWebhook(router gin.IRoutes) {
	router.POST("/webhooks/yookassa", h.webhook)
}

// ShowBilling обрабатывает GET /app/billing.
func (h *Handler) ShowBilling(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		c.Redirect(http.StatusSeeOther, "/login")
		return
	}
	if user.Role != auth.RoleStudent {
		h.render(c, http.StatusForbidden, BillingPage(PageData{
			Brand: h.brand, State: stateError, Message: "Раздел доступен только ученику.",
		}))
		return
	}
	if !h.enabled {
		h.render(c, http.StatusOK, BillingPage(PageData{
			Brand: h.brand, State: stateUnavailable, BillingEnabled: false, TestMode: h.testMode, CSRF: h.csrfToken(c),
			Message: "Платежи временно отключены. Бесплатные возможности остаются доступными.",
		}))
		return
	}

	plans, err := h.service.ListPlans(c.Request.Context(), user.ID, c.Query("exam"))
	if err != nil {
		h.renderBillingError(c, err)
		return
	}
	state := stateOK
	if len(plans) == 0 {
		state = stateEmpty
	}
	keys := make(map[uuid.UUID]string, len(plans))
	for _, plan := range plans {
		keys[plan.ID] = uuid.NewString()
	}
	h.render(c, http.StatusOK, BillingPage(PageData{
		Brand: h.brand, State: state, Plans: plans, PurchaseKeys: keys, CSRF: h.csrfToken(c),
		BillingEnabled: true, TestMode: h.testMode,
		Notice: c.Query("notice"),
		Error:  c.Query("error"),
	}))
}

func (h *Handler) createOrderForm(c *gin.Context) {
	user, ok := h.requireStudent(c)
	if !ok {
		return
	}
	planID, err := uuid.Parse(strings.TrimSpace(c.PostForm("plan_id")))
	if err != nil {
		c.Redirect(http.StatusSeeOther, "/app/billing?error="+url.QueryEscape("Выберите тариф"))
		return
	}
	key := strings.TrimSpace(c.PostForm("idempotency_key"))
	if key == "" {
		key = uuid.NewString()
	}
	order, err := h.service.CreateOrder(c.Request.Context(), user.ID, planID, key)
	if err != nil {
		h.logger.Error("не удалось создать заказ", "error", err)
		c.Redirect(http.StatusSeeOther, "/app/billing?error="+url.QueryEscape("Не удалось создать заказ. Повторите позже."))
		return
	}
	_, confirmationURL, err := h.service.PayOrder(c.Request.Context(), user.ID, order.ID, key)
	if err != nil {
		h.logger.Error("не удалось создать платёж", "error", err)
		c.Redirect(http.StatusSeeOther, "/app/billing?error="+url.QueryEscape("Платёж временно недоступен. Повторите позже."))
		return
	}
	if confirmationURL == "" {
		c.Redirect(http.StatusSeeOther, "/app/billing/history")
		return
	}
	c.Redirect(http.StatusSeeOther, confirmationURL)
}

// showOfflineConfirmation обрабатывает GET /app/billing/offline/:id.
func (h *Handler) showOfflineConfirmation(c *gin.Context) {
	user, ok := h.requireStudent(c)
	if !ok {
		return
	}
	orderID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		h.renderConfirmation(c, http.StatusBadRequest, ConfirmationPageData{
			Brand: h.brand, State: stateError, Message: "Некорректный заказ.",
		})
		return
	}
	view, err := h.service.GetOrderPayment(c.Request.Context(), user.ID, orderID)
	if err != nil {
		h.renderConfirmationError(c, err)
		return
	}

	h.renderConfirmation(c, http.StatusOK, h.confirmationData(c, view, ""))
}

// confirmOffline обрабатывает POST /app/billing/offline/:id/confirm.
func (h *Handler) confirmOffline(c *gin.Context) {
	user, ok := h.requireStudent(c)
	if !ok {
		return
	}
	orderID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		h.renderConfirmation(c, http.StatusBadRequest, ConfirmationPageData{
			Brand: h.brand, State: stateError, Message: "Некорректный заказ.",
		})
		return
	}
	view, err := h.service.ConfirmOfflinePayment(c.Request.Context(), user.ID, orderID)
	if err != nil {
		h.renderConfirmationError(c, err)
		return
	}
	data := h.confirmationData(c, view, "")
	if view.Order.Status == OrderPaid {
		data.State = stateSuccess
		data.Message = "Подписка активирована. Оплата проведена демонстрационным провайдером."
	}
	h.renderConfirmation(c, http.StatusOK, data)
}

// cancelOffline обрабатывает POST /app/billing/offline/:id/cancel.
func (h *Handler) cancelOffline(c *gin.Context) {
	user, ok := h.requireStudent(c)
	if !ok {
		return
	}
	orderID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		h.renderConfirmation(c, http.StatusBadRequest, ConfirmationPageData{
			Brand: h.brand, State: stateError, Message: "Некорректный заказ.",
		})
		return
	}
	view, err := h.service.CancelOfflinePayment(c.Request.Context(), user.ID, orderID)
	if err != nil {
		h.renderConfirmationError(c, err)
		return
	}
	data := h.confirmationData(c, view, "")
	if view.Order.Status == OrderCanceled {
		data.State = stateSuccess
		data.Message = "Оплата отменена. Заказ завершён без списания."
	}
	h.renderConfirmation(c, http.StatusOK, data)
}

func (h *Handler) confirmationData(c *gin.Context, view *ConfirmationView, message string) ConfirmationPageData {
	state := statePending
	paymentPaid := false
	if view.Payment != nil && view.Payment.Status == PaymentSucceeded {
		state = stateSuccess
		paymentPaid = true
	}
	if view.Order.Status == OrderCanceled {
		state = stateSuccess
	}

	return ConfirmationPageData{
		Brand:       h.brand,
		State:       state,
		Message:     message,
		CSRF:        h.csrfToken(c),
		OrderID:     view.Order.ID,
		PlanTitle:   view.PlanTitle,
		Amount:      view.Order.AmountKopecks,
		PaymentPaid: paymentPaid,
	}
}

func (h *Handler) renderConfirmationError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrForbidden), errors.Is(err, ErrNotFound):
		h.renderConfirmation(c, http.StatusNotFound, ConfirmationPageData{
			Brand: h.brand, State: stateError, Message: "Заказ не найден.",
		})
	case errors.Is(err, ErrBillingDisabled):
		h.renderConfirmation(c, http.StatusOK, ConfirmationPageData{
			Brand: h.brand, State: stateError, Message: "Платежи временно отключены.",
		})
	default:
		h.logger.Error("ошибка офлайн-подтверждения оплаты", "path", c.Request.URL.Path, "error", err)
		h.renderConfirmation(c, http.StatusInternalServerError, ConfirmationPageData{
			Brand: h.brand, State: stateError, Message: "Не удалось обработать оплату. Повторите позже.",
		})
	}
}

func (h *Handler) renderConfirmation(c *gin.Context, status int, data ConfirmationPageData) {
	h.render(c, status, ConfirmationPage(data))
}

// ShowHistory обрабатывает GET /app/billing/history.
func (h *Handler) ShowHistory(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		c.Redirect(http.StatusSeeOther, "/login")
		return
	}
	if user.Role != auth.RoleStudent {
		h.render(c, http.StatusForbidden, HistoryPage(PageData{
			Brand: h.brand, State: stateError, Message: "Раздел доступен только ученику.",
		}))
		return
	}

	subscriptions, err := h.service.ListSubscriptions(c.Request.Context(), user.ID)
	if err != nil {
		h.renderHistoryError(c, err)
		return
	}
	payments, err := h.service.ListPayments(c.Request.Context(), user.ID)
	if err != nil {
		h.renderHistoryError(c, err)
		return
	}
	state := stateOK
	if len(subscriptions) == 0 && len(payments) == 0 {
		state = stateEmpty
	}
	h.render(c, http.StatusOK, HistoryPage(PageData{
		Brand: h.brand, State: state, Subscriptions: subscriptions, Payments: payments,
		BillingEnabled: h.enabled,
	}))
}

func (h *Handler) listPlans(c *gin.Context) {
	user, ok := h.requireStudent(c)
	if !ok {
		return
	}
	plans, err := h.service.ListPlans(c.Request.Context(), user.ID, c.Query("exam"))
	if err != nil {
		h.writeError(c, err)
		return
	}
	items := make([]PlanResponse, 0, len(plans))
	for _, plan := range plans {
		items = append(items, toPlanResponse(plan.Plan, plan.Current))
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) createOrder(c *gin.Context) {
	user, ok := h.requireStudent(c)
	if !ok {
		return
	}
	var req CreateOrderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpserver.AbortWithError(c, http.StatusBadRequest, "invalid", "Некорректный запрос")
		return
	}
	if req.PlanID == uuid.Nil {
		httpserver.AbortWithError(c, http.StatusBadRequest, "invalid", "Выберите тариф")
		return
	}
	order, err := h.service.CreateOrder(c.Request.Context(), user.ID, req.PlanID, c.GetHeader("Idempotency-Key"))
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, CreateOrderResponse{Order: toOrderResponse(order)})
}

func (h *Handler) payOrder(c *gin.Context) {
	user, ok := h.requireStudent(c)
	if !ok {
		return
	}
	orderID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpserver.AbortWithError(c, http.StatusBadRequest, "invalid", "Некорректный заказ")
		return
	}
	payment, confirmationURL, err := h.service.PayOrder(c.Request.Context(), user.ID, orderID, c.GetHeader("Idempotency-Key"))
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, PayOrderResponse{
		Payment:         toPaymentResponse(PaymentView{Payment: *payment}),
		ConfirmationURL: confirmationURL,
	})
}

func (h *Handler) listSubscriptions(c *gin.Context) {
	user, ok := h.requireStudent(c)
	if !ok {
		return
	}
	subscriptions, err := h.service.ListSubscriptions(c.Request.Context(), user.ID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	items := make([]SubscriptionResponse, 0, len(subscriptions))
	for _, subscription := range subscriptions {
		items = append(items, toSubscriptionResponse(subscription))
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) listPayments(c *gin.Context) {
	user, ok := h.requireStudent(c)
	if !ok {
		return
	}
	payments, err := h.service.ListPayments(c.Request.Context(), user.ID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	items := make([]PaymentResponse, 0, len(payments))
	for _, payment := range payments {
		items = append(items, toPaymentResponse(payment))
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) getPayment(c *gin.Context) {
	user, ok := h.requireStudent(c)
	if !ok {
		return
	}
	paymentID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpserver.AbortWithError(c, http.StatusBadRequest, "invalid", "Некорректный платёж")
		return
	}
	payment, err := h.service.GetPayment(c.Request.Context(), user.ID, paymentID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toPaymentResponse(*payment))
}

func (h *Handler) webhook(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxWebhookBytes)
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		httpserver.AbortWithError(c, http.StatusRequestEntityTooLarge, "too_large", "Уведомление слишком велико")
		return
	}
	result, err := h.service.HandleWebhook(c.Request.Context(), raw)
	if err != nil {
		h.logger.Error("ошибка обработки уведомления YooKassa", "error", err)
		status := http.StatusInternalServerError
		if errors.Is(err, ErrUnknownEvent) {
			status = http.StatusBadRequest
		}
		if errors.Is(err, ErrBillingDisabled) {
			status = http.StatusServiceUnavailable
		}
		httpserver.AbortWithError(c, status, "webhook_error", "Не удалось обработать уведомление")
		return
	}
	if result.Duplicate {
		c.JSON(http.StatusOK, gin.H{"status": "duplicate"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

func (h *Handler) listPlansAdmin(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	filter := PlanFilter{}
	if examID, ok := parseOptionalUUID(c.Query("exam_id")); ok {
		filter.ExamID = examID
	}
	if status := PlanStatus(strings.TrimSpace(c.Query("status"))); status != "" {
		filter.Status = &status
	}
	plans, err := h.service.ListPlansAdmin(c.Request.Context(), actor, filter)
	if err != nil {
		h.writeError(c, err)
		return
	}
	items := make([]PlanResponse, 0, len(plans))
	for _, plan := range plans {
		items = append(items, toPlanResponse(plan, false))
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) updatePlan(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpserver.AbortWithError(c, http.StatusBadRequest, "invalid", "Некорректный тариф")
		return
	}
	var req UpdatePlanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpserver.AbortWithError(c, http.StatusBadRequest, "invalid", "Некорректный запрос")
		return
	}
	in := PlanInput{
		Title: req.Title, PriceKopecks: req.PriceKopecks, Features: req.Features, Limits: req.Limits,
	}
	if req.Period != nil {
		period := Period(*req.Period)
		if period != PeriodNone && period != PeriodMonth && period != PeriodYear {
			httpserver.AbortWithError(c, http.StatusBadRequest, "invalid", "Некорректный период")
			return
		}
		in.Period = &period
	}
	if req.Status != nil {
		status := PlanStatus(*req.Status)
		if !validPlanStatus(status) {
			httpserver.AbortWithError(c, http.StatusBadRequest, "invalid", "Некорректный статус")
			return
		}
		in.Status = &status
	}
	plan, err := h.service.UpdatePlan(c.Request.Context(), actor, id, in)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toPlanResponse(*plan, false))
}

func (h *Handler) listSubscriptionsAdmin(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	filter := SubscriptionFilter{}
	if userID, ok := parseOptionalUUID(c.Query("user_id")); ok {
		filter.UserID = userID
	}
	if examID, ok := parseOptionalUUID(c.Query("exam_id")); ok {
		filter.ExamID = examID
	}
	if status := SubscriptionStatus(strings.TrimSpace(c.Query("status"))); status != "" {
		filter.Status = &status
	}
	subscriptions, err := h.service.ListSubscriptionsAdmin(c.Request.Context(), actor, filter)
	if err != nil {
		h.writeError(c, err)
		return
	}
	items := make([]SubscriptionResponse, 0, len(subscriptions))
	for _, subscription := range subscriptions {
		items = append(items, toSubscriptionResponse(subscription))
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) activateSubscription(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	targetID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpserver.AbortWithError(c, http.StatusBadRequest, "invalid", "Некорректный идентификатор")
		return
	}
	var req ActivateSubscriptionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpserver.AbortWithError(c, http.StatusBadRequest, "invalid", "Некорректный запрос")
		return
	}
	subscription, err := h.service.ActivateSubscriptionManual(c.Request.Context(), actor, targetID, req.PlanID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toSubscriptionResponse(SubscriptionView{Subscription: *subscription}))
}

func (h *Handler) listPaymentsAdmin(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	filter := PaymentFilter{}
	if userID, ok := parseOptionalUUID(c.Query("user_id")); ok {
		filter.UserID = userID
	}
	if examID, ok := parseOptionalUUID(c.Query("exam_id")); ok {
		filter.ExamID = examID
	}
	if status := PaymentStatus(strings.TrimSpace(c.Query("status"))); status != "" {
		filter.Status = &status
	}
	payments, err := h.service.ListPaymentsAdmin(c.Request.Context(), actor, filter)
	if err != nil {
		h.writeError(c, err)
		return
	}
	items := make([]PaymentResponse, 0, len(payments))
	for _, payment := range payments {
		items = append(items, toPaymentResponse(payment))
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) refundPayment(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	paymentID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpserver.AbortWithError(c, http.StatusBadRequest, "invalid", "Некорректный платёж")
		return
	}
	var req RefundRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpserver.AbortWithError(c, http.StatusBadRequest, "invalid", "Некорректный запрос")
		return
	}
	refund, err := h.service.RefundPayment(c.Request.Context(), actor, paymentID, req.AmountKopecks, req.Reason)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, RefundResponse{
		ID: refund.ID, PaymentID: refund.PaymentID, AmountKopecks: refund.AmountKopecks,
		Reason: refund.Reason, CreatedAt: refund.CreatedAt,
	})
}

func (h *Handler) requireStudent(c *gin.Context) (*auth.User, bool) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return nil, false
	}
	if user.Role != auth.RoleStudent {
		httpserver.AbortWithError(c, http.StatusForbidden, "forbidden", "Недостаточно прав")
		return nil, false
	}

	return user, true
}

func (h *Handler) actor(c *gin.Context) (AuditActor, bool) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return AuditActor{}, false
	}
	if user.Role != auth.RoleAdmin {
		httpserver.AbortWithError(c, http.StatusForbidden, "forbidden", "Доступ только для администратора")
		return AuditActor{}, false
	}

	return AuditActor{ID: user.ID, Role: string(user.Role), IP: c.ClientIP()}, true
}

func (h *Handler) writeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrBillingDisabled):
		httpserver.AbortWithError(c, http.StatusServiceUnavailable, "billing_disabled", "Платежи временно отключены")
	case errors.Is(err, ErrForbidden):
		httpserver.AbortWithError(c, http.StatusForbidden, "forbidden", "Недостаточно прав")
	case errors.Is(err, ErrNotFound):
		httpserver.AbortWithError(c, http.StatusNotFound, "not_found", "Запись не найдена")
	case errors.Is(err, ErrPlanUnavailable):
		httpserver.AbortWithError(c, http.StatusConflict, "plan_unavailable", "Тариф недоступен для покупки")
	case errors.Is(err, ErrIdempotencyReuse):
		httpserver.AbortWithError(c, http.StatusConflict, "idempotency_conflict", "Ключ идемпотентности уже использован с другим тарифом")
	case errors.Is(err, ErrConflict):
		httpserver.AbortWithError(c, http.StatusConflict, "conflict", "Конфликт данных")
	case errors.Is(err, ErrPaymentNotPaid):
		httpserver.AbortWithError(c, http.StatusConflict, "payment_not_paid", "Платёж не оплачен")
	case errors.Is(err, ErrAmountMismatch):
		httpserver.AbortWithError(c, http.StatusConflict, "amount_mismatch", "Сумма платежа не совпадает")
	case errors.Is(err, ErrProviderUnavailable):
		httpserver.AbortWithError(c, http.StatusBadGateway, "provider_unavailable", "Провайдер платежей недоступен")
	default:
		h.logger.Error("ошибка billing", "path", c.Request.URL.Path, "error", err)
		httpserver.AbortWithError(c, http.StatusInternalServerError, "internal", "Не удалось выполнить операцию")
	}
}

func (h *Handler) renderBillingError(c *gin.Context, err error) {
	if errors.Is(err, ErrPlanUnavailable) {
		h.render(c, http.StatusOK, BillingPage(PageData{
			Brand: h.brand, State: stateEmpty, BillingEnabled: h.enabled, TestMode: h.testMode, CSRF: h.csrfToken(c),
			Message: "Для вашего трека пока нет доступных тарифов.",
		}))
		return
	}
	h.logger.Error("ошибка загрузки тарифов", "error", err)
	h.render(c, http.StatusInternalServerError, BillingPage(PageData{
		Brand: h.brand, State: stateError, BillingEnabled: h.enabled, TestMode: h.testMode, CSRF: h.csrfToken(c),
		Message: "Не удалось загрузить тарифы. Повторите запрос позже.",
	}))
}

func (h *Handler) csrfToken(c *gin.Context) string {
	if h.csrf == nil {
		return ""
	}

	return h.csrf.Token(c)
}

func (h *Handler) renderHistoryError(c *gin.Context, err error) {
	h.logger.Error("ошибка загрузки истории платежей", "error", err)
	h.render(c, http.StatusInternalServerError, HistoryPage(PageData{
		Brand: h.brand, State: stateError, BillingEnabled: h.enabled,
		Message: "Не удалось загрузить историю. Повторите запрос позже.",
	}))
}

func (h *Handler) render(c *gin.Context, status int, component templ.Component) {
	c.Status(status)
	if err := component.Render(c.Request.Context(), c.Writer); err != nil {
		h.logger.Error("не удалось отрисовать страницу billing", "error", err)
	}
}

func parseOptionalUUID(value string) (*uuid.UUID, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, false
	}
	parsed, err := uuid.Parse(value)
	if err != nil {
		return nil, false
	}

	return &parsed, true
}
