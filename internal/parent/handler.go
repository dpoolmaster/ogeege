package parent

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/shared/httpserver"
)

// ServiceAPI описывает сценарии parent, нужные HTTP-слою.
type ServiceAPI interface {
	CreateInvite(ctx context.Context, studentID uuid.UUID, role auth.Role, email string) (*Invite, error)
	AcceptInvite(ctx context.Context, parentID uuid.UUID, role auth.Role, token string) (*Link, error)
	InviteState(ctx context.Context, token string) (InviteStatus, error)
	ListChildren(ctx context.Context, parentID uuid.UUID) ([]ChildSummary, error)
	ChildProgress(ctx context.Context, parentID, studentID uuid.UUID) (*ChildProgress, error)
	RevokeLink(ctx context.Context, actorID, linkID uuid.UUID) error
	GetReportSettings(ctx context.Context, parentID, linkID uuid.UUID) (*ReportSettings, error)
	UpdateReportSettings(ctx context.Context, parentID, linkID uuid.UUID, weeklyEmail bool) (*ReportSettings, error)
}

// Handler обслуживает кабинет родителя и API привязок.
type Handler struct {
	service ServiceAPI
	logger  *slog.Logger
	brand   string
}

// NewHandler создаёт HTTP-обработчик parent.
func NewHandler(service ServiceAPI, logger *slog.Logger, brand string) *Handler {
	return &Handler{service: service, logger: logger, brand: brand}
}

// RegisterHTML регистрирует HTML-маршруты кабинета родителя.
func (h *Handler) RegisterHTML(router gin.IRoutes) {
	router.GET("/parent", h.ShowCabinet)
	router.POST("/parent/invites/:token/accept", h.SubmitAccept)
	router.POST("/parent/links/:id/revoke", h.SubmitRevoke)
	router.GET("/parent/children/:id", h.ShowChild)
	router.POST("/parent/reports", h.SubmitReports)
}

// RegisterStudentHTML регистрирует HTML-маршрут приглашения, доступный ученику.
func (h *Handler) RegisterStudentHTML(router gin.IRoutes) {
	router.POST("/app/parent-invites", h.SubmitInvite)
}

// RegisterJSON регистрирует JSON-маршруты привязок.
func (h *Handler) RegisterJSON(router gin.IRoutes) {
	router.POST("/parent/invites", h.APICreateInvite)
	router.POST("/parent/invites/:token/accept", h.APIAcceptInvite)
	router.GET("/parent/children", h.APIChildren)
	router.GET("/parent/children/:id/progress", h.APIChildProgress)
	router.DELETE("/parent/links/:id", h.APIDeleteLink)
	router.PATCH("/parent/reports", h.APIUpdateReports)
}

// ShowCabinet обрабатывает GET /parent.
func (h *Handler) ShowCabinet(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		c.Redirect(http.StatusSeeOther, "/login")
		return
	}
	if user.Role != auth.RoleParent {
		h.render(c, http.StatusForbidden, ParentPage(CabinetPageData{Brand: h.brand, Error: "Раздел доступен только родителю."}))
		return
	}

	children, err := h.service.ListChildren(c.Request.Context(), user.ID)
	if err != nil {
		h.logger.Error("ошибка кабинета родителя", "error", err)
		h.render(c, http.StatusInternalServerError, ParentPage(CabinetPageData{Brand: h.brand, Error: "Не удалось загрузить список детей."}))
		return
	}
	h.render(c, http.StatusOK, ParentPage(CabinetPageData{Brand: h.brand, Children: children}))
}

// SubmitInvite обрабатывает POST /app/parent-invites: ученик приглашает родителя.
func (h *Handler) SubmitInvite(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		c.Redirect(http.StatusSeeOther, "/login")
		return
	}

	email := c.PostForm("email")
	redirect := "/app/progress"
	switch _, err := h.service.CreateInvite(c.Request.Context(), user.ID, user.Role, email); {
	case err == nil:
		redirect += "?invite=sent"
	case errors.Is(err, ErrInvalidEmail):
		redirect += "?invite_error=email"
	case errors.Is(err, ErrForbidden):
		redirect += "?invite_error=forbidden"
	default:
		h.logger.Error("не удалось создать приглашение", "error", err)
		redirect += "?invite_error=failed"
	}

	c.Redirect(http.StatusSeeOther, redirect)
}

// ShowInvite обрабатывает GET /parent/invites/:token.
func (h *Handler) ShowInvite(c *gin.Context) {
	token := c.Param("token")
	data := InvitePageData{Brand: h.brand, Token: token}
	state, err := h.service.InviteState(c.Request.Context(), token)
	if err != nil {
		data.State = string(InviteExpired)
		data.Message = "Приглашение не найдено или уже недействительно."
	} else {
		data.State = string(state)
	}

	if user, ok := auth.CurrentUser(c); ok {
		data.Authenticated = true
		data.CanAccept = user.Role == auth.RoleParent && state == InviteActive
	}
	h.render(c, http.StatusOK, InvitePage(data))
}

// SubmitAccept обрабатывает POST /parent/invites/:token/accept.
func (h *Handler) SubmitAccept(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		c.Redirect(http.StatusSeeOther, "/login")
		return
	}
	link, err := h.service.AcceptInvite(c.Request.Context(), user.ID, user.Role, c.Param("token"))
	if err != nil {
		data := InvitePageData{Brand: h.brand, Token: c.Param("token"), Authenticated: true, State: string(InviteExpired)}
		switch {
		case errors.Is(err, ErrInviteUsed):
			data.Message = "Приглашение уже использовано."
		case errors.Is(err, ErrInviteExpired):
			data.Message = "Срок приглашения истёк. Попросите ученика отправить новое."
		case errors.Is(err, ErrEmailMismatch):
			data.Message = "Email аккаунта не совпадает с приглашением."
		case errors.Is(err, ErrForbidden):
			data.Message = "Приглашение принимает только родитель."
		default:
			h.logger.Error("не удалось принять приглашение", "error", err)
			data.Message = "Не удалось подтвердить привязку."
		}
		h.render(c, http.StatusUnprocessableEntity, InvitePage(data))
		return
	}

	c.Redirect(http.StatusSeeOther, "/parent/children/"+link.StudentUserID.String())
}

// SubmitRevoke обрабатывает POST /parent/links/:id/revoke.
func (h *Handler) SubmitRevoke(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		c.Redirect(http.StatusSeeOther, "/login")
		return
	}
	linkID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		h.render(c, http.StatusNotFound, ParentPage(CabinetPageData{Brand: h.brand, Error: "Привязка не найдена."}))
		return
	}
	if err := h.service.RevokeLink(c.Request.Context(), user.ID, linkID); err != nil {
		h.logger.Error("не удалось отозвать привязку", "error", err)
		h.render(c, http.StatusUnprocessableEntity, ParentPage(CabinetPageData{Brand: h.brand, Error: "Не удалось отозвать привязку."}))
		return
	}

	c.Redirect(http.StatusSeeOther, "/parent")
}

// ShowChild обрабатывает GET /parent/children/:id.
func (h *Handler) ShowChild(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		c.Redirect(http.StatusSeeOther, "/login")
		return
	}
	studentID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		h.render(c, http.StatusNotFound, ChildPage(ChildPageData{Brand: h.brand, State: "error", Message: "Ученик не найден."}))
		return
	}
	child, err := h.service.ChildProgress(c.Request.Context(), user.ID, studentID)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrForbidden) {
			status = http.StatusForbidden
		}
		h.render(c, status, ChildPage(ChildPageData{Brand: h.brand, State: "error", Message: "Нет доступа к прогрессу ребёнка."}))
		return
	}

	settings, err := h.service.GetReportSettings(c.Request.Context(), user.ID, child.LinkID)
	if err != nil {
		settings = &ReportSettings{LinkID: child.LinkID, ParentUserID: user.ID, WeeklyEmail: true}
	}
	state := "ok"
	if !child.HasData {
		state = "empty"
	}
	h.render(c, http.StatusOK, ChildPage(ChildPageData{Brand: h.brand, Child: child, Settings: settings, State: state}))
}

// SubmitReports обрабатывает POST /parent/reports.
func (h *Handler) SubmitReports(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		c.Redirect(http.StatusSeeOther, "/login")
		return
	}
	linkID, err := uuid.Parse(c.PostForm("link_id"))
	if err != nil {
		h.render(c, http.StatusNotFound, ParentPage(CabinetPageData{Brand: h.brand, Error: "Привязка не найдена."}))
		return
	}
	weekly := c.PostForm("weekly_email") == "on" || c.PostForm("weekly_email") == "true"
	if _, err := h.service.UpdateReportSettings(c.Request.Context(), user.ID, linkID, weekly); err != nil {
		h.logger.Error("не удалось сохранить настройки отчётов", "error", err)
		h.render(c, http.StatusUnprocessableEntity, ParentPage(CabinetPageData{Brand: h.brand, Error: "Не удалось сохранить настройки."}))
		return
	}

	c.Redirect(http.StatusSeeOther, "/parent")
}

// APICreateInvite обрабатывает POST /api/parent/invites.
func (h *Handler) APICreateInvite(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return
	}
	var req createInviteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей")
		return
	}
	invite, err := h.service.CreateInvite(c.Request.Context(), user.ID, user.Role, req.Email)
	if err != nil {
		h.writeError(c, err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"id":         invite.ID,
		"email":      invite.Email,
		"expires_at": invite.ExpiresAt,
		"status":     invite.Status,
	})
}

// APIAcceptInvite обрабатывает POST /api/parent/invites/:token/accept.
func (h *Handler) APIAcceptInvite(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return
	}
	var req acceptInviteRequest
	_ = c.ShouldBindJSON(&req)
	token := req.Token
	if token == "" {
		token = c.Param("token")
	}
	link, err := h.service.AcceptInvite(c.Request.Context(), user.ID, user.Role, token)
	if err != nil {
		h.writeError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"link_id":         link.ID,
		"student_user_id": link.StudentUserID,
		"status":          link.Status,
	})
}

// APIChildren обрабатывает GET /api/parent/children.
func (h *Handler) APIChildren(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return
	}
	if user.Role != auth.RoleParent {
		httpserver.AbortWithError(c, http.StatusForbidden, "forbidden", "Недостаточно прав")
		return
	}
	children, err := h.service.ListChildren(c.Request.Context(), user.ID)
	if err != nil {
		h.writeError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"children": children})
}

// APIChildProgress обрабатывает GET /api/parent/children/:id/progress.
func (h *Handler) APIChildProgress(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return
	}
	if user.Role != auth.RoleParent {
		httpserver.AbortWithError(c, http.StatusForbidden, "forbidden", "Недостаточно прав")
		return
	}
	studentID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpserver.AbortWithError(c, http.StatusNotFound, "not_found", "Ученик не найден")
		return
	}
	child, err := h.service.ChildProgress(c.Request.Context(), user.ID, studentID)
	if err != nil {
		h.writeError(c, err)
		return
	}

	c.JSON(http.StatusOK, child)
}

// APIDeleteLink обрабатывает DELETE /api/parent/links/:id.
func (h *Handler) APIDeleteLink(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return
	}
	linkID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpserver.AbortWithError(c, http.StatusNotFound, "not_found", "Привязка не найдена")
		return
	}
	if err := h.service.RevokeLink(c.Request.Context(), user.ID, linkID); err != nil {
		h.writeError(c, err)
		return
	}

	c.Status(http.StatusNoContent)
}

// APIUpdateReports обрабатывает PATCH /api/parent/reports.
func (h *Handler) APIUpdateReports(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return
	}
	if user.Role != auth.RoleParent {
		httpserver.AbortWithError(c, http.StatusForbidden, "forbidden", "Недостаточно прав")
		return
	}
	var req updateReportsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей")
		return
	}
	linkID, err := uuid.Parse(strings.TrimSpace(req.LinkID))
	if err != nil {
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "validation_failed", "Некорректная привязка")
		return
	}
	settings, err := h.service.UpdateReportSettings(c.Request.Context(), user.ID, linkID, req.WeeklyEmail)
	if err != nil {
		h.writeError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"link_id":      settings.LinkID,
		"weekly_email": settings.WeeklyEmail,
	})
}

func (h *Handler) writeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrForbidden):
		httpserver.AbortWithError(c, http.StatusForbidden, "forbidden", "Недостаточно прав")
	case errors.Is(err, ErrInvalidEmail):
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Некорректный email", map[string]string{"email": "Некорректный адрес"})
	case errors.Is(err, ErrInviteExpired):
		httpserver.AbortWithError(c, http.StatusGone, "invite_expired", "Срок приглашения истёк")
	case errors.Is(err, ErrInviteUsed):
		httpserver.AbortWithError(c, http.StatusConflict, "invite_used", "Приглашение уже использовано")
	case errors.Is(err, ErrEmailMismatch):
		httpserver.AbortWithError(c, http.StatusForbidden, "email_mismatch", "Email не совпадает с приглашением")
	case errors.Is(err, ErrNotFound):
		httpserver.AbortWithError(c, http.StatusNotFound, "not_found", "Данные не найдены")
	default:
		h.logger.Error("ошибка API родителя", "path", c.Request.URL.Path, "error", err)
		httpserver.AbortWithError(c, http.StatusInternalServerError, "internal_error", "Внутренняя ошибка")
	}
}

func (h *Handler) render(c *gin.Context, status int, component templ.Component) {
	var buf bytes.Buffer
	if err := component.Render(c.Request.Context(), &buf); err != nil {
		h.logger.Error("не удалось отрендерить страницу родителя", "path", c.Request.URL.Path, "error", err)
		c.Status(http.StatusInternalServerError)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Data(status, "text/html; charset=utf-8", buf.Bytes())
}
