package progress

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/shared/httpserver"
)

// ServiceAPI описывает сценарии progress, нужные HTTP-слою.
type ServiceAPI interface {
	Overview(ctx context.Context, userID uuid.UUID) (*Overview, error)
	Forecast(ctx context.Context, userID uuid.UUID) (*ForecastView, error)
}

// Handler обслуживает экран и API прогресса.
type Handler struct {
	service ServiceAPI
	logger  *slog.Logger
	brand   string
}

// NewHandler создаёт HTTP-обработчик progress.
func NewHandler(service ServiceAPI, logger *slog.Logger, brand string) *Handler {
	return &Handler{service: service, logger: logger, brand: brand}
}

// RegisterHTML регистрирует HTML-маршрут экрана прогресса.
func (h *Handler) RegisterHTML(router gin.IRoutes) {
	router.GET("/app/progress", h.ShowProgress)
}

// RegisterJSON регистрирует JSON-маршруты прогресса.
func (h *Handler) RegisterJSON(router gin.IRoutes) {
	router.GET("/progress", h.APIGetOverview)
	router.GET("/progress/forecast", h.APIGetForecast)
}

// ShowProgress обрабатывает GET /app/progress.
func (h *Handler) ShowProgress(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		c.Redirect(http.StatusSeeOther, "/login")
		return
	}
	if user.Role != auth.RoleStudent {
		h.render(c, http.StatusForbidden, ProgressPage(PageData{
			Brand: h.brand, State: stateError, Message: "Раздел доступен только ученику.",
		}))
		return
	}

	overview, err := h.service.Overview(c.Request.Context(), user.ID)
	if err != nil {
		h.renderOverviewError(c, err)
		return
	}

	state := stateOK
	if !overview.HasData {
		state = stateEmpty
	}
	h.render(c, http.StatusOK, ProgressPage(PageData{
		Brand: h.brand, Overview: overview, State: state,
		Notice: inviteNotice(c.Query("invite")),
		Error:  inviteError(c.Query("invite_error")),
	}))
}

func inviteNotice(value string) string {
	if value == "sent" {
		return "Приглашение отправлено родителю."
	}

	return ""
}

func inviteError(value string) string {
	switch value {
	case "email":
		return "Укажите корректный email родителя."
	case "forbidden":
		return "Приглашение может отправить только ученик."
	case "failed":
		return "Не удалось отправить приглашение. Попробуйте позже."
	default:
		return ""
	}
}

// APIGetOverview обрабатывает GET /api/progress.
func (h *Handler) APIGetOverview(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return
	}
	if user.Role != auth.RoleStudent {
		httpserver.AbortWithError(c, http.StatusForbidden, "forbidden", "Недостаточно прав")
		return
	}

	overview, err := h.service.Overview(c.Request.Context(), user.ID)
	if err != nil {
		h.writeError(c, err)
		return
	}

	c.JSON(http.StatusOK, OverviewResponse(*overview))
}

// APIGetForecast обрабатывает GET /api/progress/forecast.
func (h *Handler) APIGetForecast(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return
	}
	if user.Role != auth.RoleStudent {
		httpserver.AbortWithError(c, http.StatusForbidden, "forbidden", "Недостаточно прав")
		return
	}

	forecast, err := h.service.Forecast(c.Request.Context(), user.ID)
	if err != nil {
		h.writeError(c, err)
		return
	}

	c.JSON(http.StatusOK, ForecastResponse(*forecast))
}

func (h *Handler) renderOverviewError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrNoGoal):
		h.render(c, http.StatusOK, ProgressPage(PageData{Brand: h.brand, State: stateNoGoal}))
	case errors.Is(err, ErrExamUnavailable):
		h.render(c, http.StatusOK, ProgressPage(PageData{Brand: h.brand, State: stateUnavailable}))
	default:
		h.logger.Error("ошибка загрузки прогресса", "path", c.Request.URL.Path, "error", err)
		h.render(c, http.StatusInternalServerError, ProgressPage(PageData{
			Brand: h.brand, State: stateError, Message: "Не удалось загрузить данные. Повторите запрос позже.",
		}))
	}
}

func (h *Handler) writeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrNoGoal):
		httpserver.AbortWithError(c, http.StatusNotFound, "no_goal", "Учебная цель не задана")
	case errors.Is(err, ErrExamUnavailable):
		httpserver.AbortWithError(c, http.StatusNotFound, "exam_unavailable", "Учебный год недоступен")
	default:
		h.logger.Error("ошибка API прогресса", "path", c.Request.URL.Path, "error", err)
		httpserver.AbortWithError(c, http.StatusInternalServerError, "internal_error", "Внутренняя ошибка")
	}
}

func (h *Handler) render(c *gin.Context, status int, component templ.Component) {
	var buf bytes.Buffer
	if err := component.Render(c.Request.Context(), &buf); err != nil {
		h.logger.Error("не удалось отрендерить страницу прогресса", "path", c.Request.URL.Path, "error", err)
		c.Status(http.StatusInternalServerError)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Data(status, "text/html; charset=utf-8", buf.Bytes())
}
