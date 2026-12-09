package notify

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/shared/httpserver"
)

// ServiceAPI описывает сценарии ленты, нужные HTTP-слою.
type ServiceAPI interface {
	ListInApp(ctx context.Context, userID uuid.UUID, cursor *InAppCursor, limit int) ([]InAppNotification, *InAppCursor, error)
	UnreadInAppCount(ctx context.Context, userID uuid.UUID) (int, error)
	MarkInAppRead(ctx context.Context, userID, id uuid.UUID) error
	MarkAllInAppRead(ctx context.Context, userID uuid.UUID) (int, error)
}

// CurrentUser возвращает идентификатор авторизованного пользователя.
type CurrentUser func(c *gin.Context) (uuid.UUID, bool)

// Handler обслуживает ленту in-app уведомлений.
type Handler struct {
	service     ServiceAPI
	csrf        *httpserver.CSRF
	currentUser CurrentUser
	logger      *slog.Logger
	brand       string
}

// NewHandler создаёт HTTP-обработчик notify.
func NewHandler(service ServiceAPI, csrf *httpserver.CSRF, currentUser CurrentUser, logger *slog.Logger, brand string) *Handler {
	return &Handler{service: service, csrf: csrf, currentUser: currentUser, logger: logger, brand: brand}
}

// RegisterHTML регистрирует HTML-маршруты ленты ученика.
func (h *Handler) RegisterHTML(router gin.IRoutes) {
	router.GET("/app/notifications", h.ShowInApp)
	router.POST("/app/notifications/read-all", h.SubmitMarkAll)
	router.POST("/app/notifications/:id/read", h.SubmitMarkOne)

	router.GET("/hx/notifications", h.FragmentList)
	router.POST("/hx/notifications/read-all", h.FragmentMarkAll)
	router.POST("/hx/notifications/:id/read", h.FragmentMarkOne)
}

// ShowInApp обрабатывает GET /app/notifications.
func (h *Handler) ShowInApp(c *gin.Context) {
	userID, ok := h.user(c)
	if !ok {
		c.Redirect(http.StatusSeeOther, "/login")
		return
	}

	cursor := decodeCursor(c.Query("cursor"))
	data, err := h.loadFeed(c, userID, cursor)
	if err != nil {
		h.logger.Error("ошибка ленты уведомлений", "error", err)
		data = InAppPageData{Brand: h.brand, CSRF: h.csrfToken(c), Error: "Попробуйте обновить страницу позже."}
		h.render(c, http.StatusInternalServerError, NotificationsPage(data))
		return
	}

	h.render(c, http.StatusOK, NotificationsPage(data))
}

// SubmitMarkOne обрабатывает полный POST отметки одного уведомления.
func (h *Handler) SubmitMarkOne(c *gin.Context) {
	userID, ok := h.user(c)
	if !ok {
		c.Redirect(http.StatusSeeOther, "/login")
		return
	}

	if !h.markOne(c, userID) {
		return
	}

	c.Redirect(http.StatusSeeOther, "/app/notifications")
}

// SubmitMarkAll обрабатывает полный POST отметки всех уведомлений.
func (h *Handler) SubmitMarkAll(c *gin.Context) {
	userID, ok := h.user(c)
	if !ok {
		c.Redirect(http.StatusSeeOther, "/login")
		return
	}

	if _, err := h.service.MarkAllInAppRead(c.Request.Context(), userID); err != nil {
		h.logger.Error("не удалось отметить уведомления прочитанными", "error", err)
	}

	c.Redirect(http.StatusSeeOther, "/app/notifications")
}

// FragmentList отдаёт фрагмент ленты для HTMX.
func (h *Handler) FragmentList(c *gin.Context) {
	userID, ok := h.user(c)
	if !ok {
		c.Status(http.StatusUnauthorized)
		return
	}

	data, err := h.loadFeed(c, userID, decodeCursor(c.Query("cursor")))
	if err != nil {
		h.logger.Error("ошибка фрагмента уведомлений", "error", err)
		c.Status(http.StatusInternalServerError)
		return
	}

	h.render(c, http.StatusOK, NotificationsFeed(data))
}

// FragmentMarkOne отмечает уведомление и отдаёт обновлённый фрагмент ленты.
func (h *Handler) FragmentMarkOne(c *gin.Context) {
	userID, ok := h.user(c)
	if !ok {
		c.Status(http.StatusUnauthorized)
		return
	}

	if !h.markOne(c, userID) {
		return
	}

	h.renderFragment(c, userID)
}

// FragmentMarkAll отмечает все уведомления и отдаёт обновлённый фрагмент ленты.
func (h *Handler) FragmentMarkAll(c *gin.Context) {
	userID, ok := h.user(c)
	if !ok {
		c.Status(http.StatusUnauthorized)
		return
	}

	if _, err := h.service.MarkAllInAppRead(c.Request.Context(), userID); err != nil {
		h.logger.Error("не удалось отметить уведомления прочитанными", "error", err)
		c.Status(http.StatusInternalServerError)
		return
	}

	h.renderFragment(c, userID)
}

func (h *Handler) markOne(c *gin.Context, userID uuid.UUID) bool {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		h.renderNotFound(c)
		return false
	}

	switch err := h.service.MarkInAppRead(c.Request.Context(), userID, id); {
	case err == nil:
		return true
	case errors.Is(err, ErrInAppNotFound):
		h.renderNotFound(c)
		return false
	default:
		h.logger.Error("не удалось отметить уведомление прочитанным", "error", err)
		h.render(c, http.StatusInternalServerError, NotificationsPage(InAppPageData{
			Brand: h.brand,
			CSRF:  h.csrfToken(c),
			Error: "Не удалось обновить уведомление.",
		}))
		return false
	}
}

func (h *Handler) renderNotFound(c *gin.Context) {
	h.render(c, http.StatusNotFound, NotificationsPage(InAppPageData{
		Brand: h.brand,
		CSRF:  h.csrfToken(c),
		Error: "Уведомление не найдено.",
	}))
}

func (h *Handler) renderFragment(c *gin.Context, userID uuid.UUID) {
	data, err := h.loadFeed(c, userID, nil)
	if err != nil {
		h.logger.Error("ошибка фрагмента уведомлений", "error", err)
		c.Status(http.StatusInternalServerError)
		return
	}

	h.render(c, http.StatusOK, NotificationsFeed(data))
}

func (h *Handler) loadFeed(c *gin.Context, userID uuid.UUID, cursor *InAppCursor) (InAppPageData, error) {
	ctx := c.Request.Context()
	items, next, err := h.service.ListInApp(ctx, userID, cursor, InAppPageSize)
	if err != nil {
		return InAppPageData{}, err
	}

	unread, err := h.service.UnreadInAppCount(ctx, userID)
	if err != nil {
		return InAppPageData{}, err
	}

	return newInAppPageData(h.brand, items, unread, next, h.csrfToken(c)), nil
}

func (h *Handler) render(c *gin.Context, status int, component templ.Component) {
	var buf bytes.Buffer
	if err := component.Render(c.Request.Context(), &buf); err != nil {
		h.logger.Error("не удалось отрендерить уведомления", "path", c.Request.URL.Path, "error", err)
		c.Status(http.StatusInternalServerError)
		return
	}

	c.Header("Cache-Control", "no-store")
	c.Data(status, "text/html; charset=utf-8", buf.Bytes())
}

func (h *Handler) csrfToken(c *gin.Context) string {
	if h.csrf == nil {
		return ""
	}

	return h.csrf.Token(c)
}

func (h *Handler) user(c *gin.Context) (uuid.UUID, bool) {
	if h.currentUser == nil {
		return uuid.Nil, false
	}

	return h.currentUser(c)
}
