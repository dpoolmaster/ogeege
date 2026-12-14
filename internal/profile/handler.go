package profile

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"
	"github.com/gin-gonic/gin"

	"oge-ege/internal/auth"
	"oge-ege/internal/shared/httpserver"
)

// Handler обслуживает маршруты /api/me и экран настроек.
type Handler struct {
	service *Service
	csrf    *httpserver.CSRF
	logger  *slog.Logger
	brand   string
}

// NewHandler создаёт HTTP-обработчик profile.
func NewHandler(service *Service, csrf *httpserver.CSRF, logger *slog.Logger, brand string) *Handler {
	return &Handler{service: service, csrf: csrf, logger: logger, brand: brand}
}

// RegisterHTML регистрирует HTML-экран настроек уведомлений.
func (h *Handler) RegisterHTML(router gin.IRoutes) {
	router.GET("/app/settings", h.ShowSettings)
	router.POST("/app/settings", h.SubmitSettings)
}

// ShowSettings обрабатывает GET /app/settings.
func (h *Handler) ShowSettings(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		c.Redirect(http.StatusSeeOther, "/login")
		return
	}

	settings, err := h.service.GetSettings(c.Request.Context(), user.ID)
	if err != nil {
		h.logger.Error("не удалось прочитать настройки", "error", err)
		h.renderHTML(c, http.StatusInternalServerError, SettingsPage(settingsPageData{
			Brand: h.brand,
			CSRF:  h.csrfToken(c),
			Error: "Не удалось загрузить настройки.",
		}))
		return
	}

	h.renderHTML(c, http.StatusOK, SettingsPage(settingsPageData{
		Brand:           h.brand,
		CSRF:            h.csrfToken(c),
		Settings:        settings,
		Saved:           c.Query("saved") == "1",
		CanInviteParent: user.Role == auth.RoleStudent,
		InviteNotice:    inviteNotice(c.Query("invite")),
		InviteError:     inviteError(c.Query("invite_error")),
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

// SubmitSettings обрабатывает POST /app/settings.
func (h *Handler) SubmitSettings(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		c.Redirect(http.StatusSeeOther, "/login")
		return
	}

	_, err := h.service.SaveSettings(
		c.Request.Context(),
		user.ID,
		formBool(c.PostForm("email_notifications")),
		formBool(c.PostForm("weekly_report")),
		formBool(c.PostForm("session_reminders")),
	)
	if err != nil {
		h.logger.Error("не удалось сохранить настройки", "error", err)
		h.renderHTML(c, http.StatusUnprocessableEntity, SettingsPage(settingsPageData{
			Brand: h.brand,
			CSRF:  h.csrfToken(c),
			Error: "Не удалось сохранить настройки.",
		}))
		return
	}

	c.Redirect(http.StatusSeeOther, "/app/settings?saved=1")
}

func formBool(value string) bool {
	switch value {
	case "on", "true", "1":
		return true
	default:
		return false
	}
}

func (h *Handler) renderHTML(c *gin.Context, status int, component templ.Component) {
	var buf bytes.Buffer
	if err := component.Render(c.Request.Context(), &buf); err != nil {
		h.logger.Error("не удалось отрендерить настройки", "error", err)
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

// Me обрабатывает GET /api/me.
func (h *Handler) Me(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return
	}

	profile, err := h.service.GetProfile(c.Request.Context(), user.ID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		h.writeError(c, err)
		return
	}

	response := gin.H{
		"user_id": user.ID,
		"email":   user.Email,
		"role":    user.Role,
		"status":  user.Status,
		"profile": nil,
	}
	if profile != nil {
		response["profile"] = profileResponse(profile)
	}

	c.JSON(http.StatusOK, response)
}

// GetProfile обрабатывает GET /api/me/profile.
func (h *Handler) GetProfile(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return
	}

	profile, err := h.service.GetProfile(c.Request.Context(), user.ID)
	if errors.Is(err, ErrNotFound) {
		c.JSON(http.StatusOK, gin.H{"profile": nil})
		return
	}
	if err != nil {
		h.writeError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"profile": profileResponse(profile)})
}

// UpdateProfile обрабатывает PATCH /api/me/profile.
func (h *Handler) UpdateProfile(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return
	}

	var req profileRequest
	if err := c.ShouldBind(&req); err != nil {
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей")
		return
	}

	profile, err := h.service.SaveProfile(c.Request.Context(), user.ID, user.Role, ProfileInput(req))
	if err != nil {
		h.writeError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"profile": profileResponse(profile)})
}

// GetGoals обрабатывает GET /api/me/goals.
func (h *Handler) GetGoals(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return
	}

	goal, err := h.service.GetCurrentGoal(c.Request.Context(), user.ID)
	if errors.Is(err, ErrNotFound) {
		c.JSON(http.StatusOK, gin.H{"goal": nil})
		return
	}
	if err != nil {
		h.writeError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"goal": goalResponse(goal)})
}

// SaveGoals обрабатывает PUT /api/me/goals.
func (h *Handler) SaveGoals(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return
	}

	var req goalRequest
	if err := c.ShouldBind(&req); err != nil {
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей")
		return
	}

	goal, err := h.service.SaveGoal(c.Request.Context(), user.ID, GoalInput(req))
	if err != nil {
		h.writeError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"goal": goalResponse(goal)})
}

// GetSettings обрабатывает GET /api/me/settings.
func (h *Handler) GetSettings(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return
	}

	settings, err := h.service.GetSettings(c.Request.Context(), user.ID)
	if err != nil {
		h.writeError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"settings": settingsResponse(settings)})
}

// UpdateSettings обрабатывает PATCH /api/me/settings.
func (h *Handler) UpdateSettings(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return
	}

	var req settingsRequest
	if err := c.ShouldBind(&req); err != nil {
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей")
		return
	}

	current, err := h.service.GetSettings(c.Request.Context(), user.ID)
	if err != nil {
		h.writeError(c, err)
		return
	}

	emailNotifications := current.EmailNotifications
	if req.EmailNotifications != nil {
		emailNotifications = *req.EmailNotifications
	}
	weeklyReport := current.WeeklyReport
	if req.WeeklyReport != nil {
		weeklyReport = *req.WeeklyReport
	}
	sessionReminders := current.SessionReminders
	if req.SessionReminders != nil {
		sessionReminders = *req.SessionReminders
	}

	settings, err := h.service.SaveSettings(c.Request.Context(), user.ID, emailNotifications, weeklyReport, sessionReminders)
	if err != nil {
		h.writeError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"settings": settingsResponse(settings)})
}

// DeleteRequest обрабатывает POST /api/me/delete-request.
func (h *Handler) DeleteRequest(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return
	}

	if err := h.service.DeleteAccount(c.Request.Context(), user.ID); err != nil {
		h.writeError(c, err)
		return
	}

	auth.ClearSessionCookie(c)
	c.JSON(http.StatusOK, gin.H{"status": "deleted"})
}

func (h *Handler) writeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrBirthDateRequired):
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", err.Error(), map[string]string{"birth_date": err.Error()})
	case errors.Is(err, ErrInvalidBirthDate):
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", err.Error(), map[string]string{"birth_date": err.Error()})
	case errors.Is(err, ErrInvalidTimezone):
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", err.Error(), map[string]string{"timezone": err.Error()})
	case errors.Is(err, ErrInvalidGrade):
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", err.Error(), map[string]string{"grade": err.Error()})
	case errors.Is(err, ErrInvalidExamID):
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", err.Error(), map[string]string{"exam_id": err.Error()})
	case errors.Is(err, ErrExamUnavailable):
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", err.Error(), map[string]string{"exam_id": err.Error()})
	case errors.Is(err, ErrInvalidExamDate):
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", err.Error(), map[string]string{"exam_date": err.Error()})
	case errors.Is(err, ErrInvalidTargetScore):
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", err.Error(), map[string]string{"target_score": err.Error()})
	case errors.Is(err, ErrInvalidWeeklyMinutes):
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", err.Error(), map[string]string{"weekly_minutes": err.Error()})
	default:
		h.logger.Error("ошибка обработки запроса профиля", "error", err)
		httpserver.AbortWithError(c, http.StatusInternalServerError, "internal_error", "Внутренняя ошибка")
	}
}

func profileResponse(profile *Profile) gin.H {
	var birthDate any
	if profile.BirthDate != nil {
		birthDate = profile.BirthDate.Format(dateLayout)
	}

	return gin.H{
		"first_name": profile.FirstName,
		"last_name":  profile.LastName,
		"birth_date": birthDate,
		"grade":      profile.Grade,
		"timezone":   profile.Timezone,
		"contacts":   profile.Contacts,
	}
}

func goalResponse(goal *StudyGoal) gin.H {
	return gin.H{
		"exam_id":        goal.ExamID,
		"exam_date":      goal.ExamDate.Format(dateLayout),
		"target_score":   goal.TargetScore,
		"weekly_minutes": goal.WeeklyMinutes,
	}
}

func settingsResponse(settings *Settings) gin.H {
	return gin.H{
		"email_notifications": settings.EmailNotifications,
		"weekly_report":       settings.WeeklyReport,
		"session_reminders":   settings.SessionReminders,
	}
}
