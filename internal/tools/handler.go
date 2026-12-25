package tools

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/shared/httpserver"
)

// Handler обслуживает маршруты инструмента рисунков.
type Handler struct {
	service *Service
	logger  *slog.Logger
}

// NewHandler создаёт HTTP-обработчик инструмента рисунков.
func NewHandler(service *Service, logger *slog.Logger) *Handler {
	return &Handler{service: service, logger: logger}
}

// Register регистрирует административные маршруты раздела.
//
// Группа уже защищена ролями методиста и администратора: проверка прав
// остаётся в сборке маршрутов, а не внутри обработчика.
func (h *Handler) Register(group *gin.RouterGroup) {
	group.GET("/tools/drawings", h.list)
	group.GET("/tools/drawings/:id", h.get)
	group.POST("/tools/drawings", h.generate)
	group.POST("/tools/drawings/manual", h.createManual)
	group.DELETE("/tools/drawings/:id", h.remove)
}

// RegisterPublic регистрирует публичную выдачу рисунка.
//
// Рисунок вставляется в текст задания и должен открываться у ученика,
// поэтому маршрут без аутентификации; содержимое уже прошло allowlist.
func (h *Handler) RegisterPublic(router *gin.Engine) {
	router.GET("/drawings/:file", h.serveDrawing)
}

type generateRequest struct {
	TaskText string `json:"task_text"`
}

type manualDrawingRequest struct {
	SVG     string          `json:"svg"`
	Caption string          `json:"caption"`
	Scene   json.RawMessage `json:"scene"`
	Kind    string          `json:"kind"`
}

type drawingResponse struct {
	ID       string `json:"id"`
	URL      string `json:"url"`
	Markdown string `json:"markdown"`
	Kind     string `json:"kind"`
	Caption  string `json:"caption"`
	Source   string `json:"source"`
}

type drawingUsageResponse struct {
	Kind    string   `json:"kind"`
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Version int      `json:"version"`
	Status  string   `json:"status"`
	Fields  []string `json:"fields"`
}

type drawingListItem struct {
	ID           string                 `json:"id"`
	URL          string                 `json:"url"`
	Markdown     string                 `json:"markdown"`
	TaskText     string                 `json:"task_text"`
	Kind         string                 `json:"kind"`
	Caption      string                 `json:"caption"`
	Source       string                 `json:"source"`
	CreatedAt    time.Time              `json:"created_at"`
	Usage        []drawingUsageResponse `json:"usage"`
	SessionUsage int                    `json:"session_usage"`
}

type drawingListResponse struct {
	Items    []drawingListItem `json:"items"`
	Total    int               `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
}

type drawingDetailResponse struct {
	ID           string                 `json:"id"`
	URL          string                 `json:"url"`
	Markdown     string                 `json:"markdown"`
	TaskText     string                 `json:"task_text"`
	Kind         string                 `json:"kind"`
	Caption      string                 `json:"caption"`
	Source       string                 `json:"source"`
	Scene        *Scene                 `json:"scene,omitempty"`
	Usage        []drawingUsageResponse `json:"usage"`
	SessionUsage int                    `json:"session_usage"`
}

func (h *Handler) get(c *gin.Context) {
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
			"id": "некорректный идентификатор рисунка",
		})
		return
	}

	result, err := h.service.GetDrawing(c.Request.Context(), id)
	if err != nil {
		h.writeError(c, err)
		return
	}

	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, drawingDetailResponse{
		ID:           result.ID.String(),
		URL:          result.URL,
		Markdown:     result.Markdown,
		TaskText:     result.Brief,
		Kind:         result.Kind,
		Caption:      result.Caption,
		Source:       result.Source,
		Scene:        result.Scene,
		Usage:        usageResponses(result.Usage),
		SessionUsage: result.SessionUsage,
	})
}

func (h *Handler) list(c *gin.Context) {
	page, ok := parseIntQuery(c, "page", 1)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "validation_failed", "Некорректный номер страницы")
		return
	}
	pageSize, ok := parseIntQuery(c, "page_size", DefaultPageSize)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "validation_failed", "Некорректный размер страницы")
		return
	}

	source := strings.TrimSpace(c.Query("source"))
	if source != "" && !ValidSource(source) {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
			"source": "допустимые значения: task, theory, manual",
		})
		return
	}

	result, err := h.service.ListDrawings(c.Request.Context(), page, pageSize, source)
	if err != nil {
		h.writeError(c, err)
		return
	}

	items := make([]drawingListItem, 0, len(result.Items))
	for _, drawing := range result.Items {
		items = append(items, drawingListItem{
			ID:           drawing.ID.String(),
			URL:          DrawingURL(drawing.ID),
			Markdown:     DrawingMarkdownFor(drawing.ID, drawing.Caption),
			TaskText:     drawing.TaskText,
			Kind:         drawing.Kind,
			Caption:      drawing.Caption,
			Source:       drawing.Source,
			CreatedAt:    drawing.CreatedAt,
			Usage:        usageResponses(drawing.Usage),
			SessionUsage: drawing.SessionUsage,
		})
	}

	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, drawingListResponse{
		Items:    items,
		Total:    result.Total,
		Page:     result.Page,
		PageSize: result.PageSize,
	})
}

func usageResponses(items []DrawingUsage) []drawingUsageResponse {
	result := make([]drawingUsageResponse, 0, len(items))
	for _, item := range items {
		fields := make([]string, len(item.Fields))
		copy(fields, item.Fields)
		result = append(result, drawingUsageResponse{
			Kind:    item.Kind,
			ID:      item.ID.String(),
			Title:   item.Title,
			Version: item.Version,
			Status:  item.Status,
			Fields:  fields,
		})
	}

	return result
}

func parseIntQuery(c *gin.Context, key string, fallback int) (int, bool) {
	value := strings.TrimSpace(c.Query(key))
	if value == "" {
		return fallback, true
	}

	number, err := strconv.Atoi(value)
	if err != nil {
		return 0, false
	}

	return number, true
}

func (h *Handler) generate(c *gin.Context) {
	var req generateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
			"task_text": "введите условие задачи",
		})
		return
	}

	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return
	}

	result, err := h.service.Generate(c.Request.Context(), req.TaskText, user.ID)
	if err != nil {
		h.writeError(c, err)
		return
	}

	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusCreated, drawingResponse{
		ID:       result.ID.String(),
		URL:      result.URL,
		Markdown: result.Markdown,
		Kind:     result.Kind,
		Caption:  result.Caption,
		Source:   result.Source,
	})
}

func (h *Handler) createManual(c *gin.Context) {
	var req manualDrawingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
			"svg":     "введите SVG рисунка",
			"caption": "некорректная подпись",
		})
		return
	}

	user, ok := auth.CurrentUser(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return
	}

	result, err := h.service.CreateManualDrawing(c.Request.Context(), ManualDrawingInput{
		SVG:     []byte(req.SVG),
		Caption: req.Caption,
		Scene:   req.Scene,
		Kind:    req.Kind,
	}, user.ID)
	if err != nil {
		h.writeManualError(c, err)
		return
	}

	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusCreated, drawingResponse{
		ID:       result.ID.String(),
		URL:      result.URL,
		Markdown: result.Markdown,
		Kind:     result.Kind,
		Caption:  result.Caption,
		Source:   result.Source,
	})
}

func (h *Handler) remove(c *gin.Context) {
	if err := h.service.Delete(c.Request.Context(), c.Param("id")); err != nil {
		h.writeError(c, err)
		return
	}

	c.Status(http.StatusNoContent)
}

func (h *Handler) serveDrawing(c *gin.Context) {
	object, err := h.service.OpenDrawing(c.Request.Context(), strings.TrimSpace(c.Param("file")))
	if err != nil {
		if errors.Is(err, ErrInvalid) {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	defer func() {
		_ = object.Close()
	}()

	c.Header("Content-Type", SVGContentType)
	c.Header("Cache-Control", "public, max-age=86400")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Status(http.StatusOK)
	if _, err := io.Copy(c.Writer, object); err != nil {
		c.Abort()
	}
}

// writeManualError переводит ошибки полей ручного рисунка в ошибки
// соответствующих полей, а остальные причины обрабатывает общим маппингом.
func (h *Handler) writeManualError(c *gin.Context, err error) {
	var fieldErr *FieldError
	if errors.As(err, &fieldErr) {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
			fieldErr.Field: fieldErr.Message,
		})
		return
	}
	if errors.Is(err, ErrInvalid) {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
			"svg": err.Error(),
		})
		return
	}
	h.writeError(c, err)
}

// writeError переводит ошибки сервиса в единый формат API.
//
// Тексты ошибок сервиса уже безопасны для пользователя; внутренние причины
// остаются в журнале и не попадают в ответ.
func (h *Handler) writeError(c *gin.Context, err error) {
	var conflict *ReferenceConflictError
	switch {
	case errors.As(err, &conflict):
		details := make([]httpserver.ErrorDetail, 0, len(conflict.References))
		for _, reference := range conflict.References {
			details = append(details, httpserver.ErrorDetail{
				Kind: reference.Kind, Filter: reference.Field, Count: reference.Count,
			})
		}
		httpserver.AbortWithDetails(c, http.StatusConflict, "conflict", conflict.Error(), details)
	case errors.Is(err, ErrConflict):
		httpserver.AbortWithError(c, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, ErrInvalid):
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
			"task_text": err.Error(),
		})
	case errors.Is(err, ErrNotFound):
		httpserver.AbortWithError(c, http.StatusNotFound, "not_found", "Рисунок не найден")
	case errors.Is(err, ErrAIUnavailable):
		httpserver.AbortWithError(c, http.StatusServiceUnavailable, "ai_unavailable", err.Error())
	case errors.Is(err, ErrAITimeout):
		httpserver.AbortWithError(c, http.StatusGatewayTimeout, "ai_timeout", err.Error())
	case errors.Is(err, ErrAIBudget):
		httpserver.AbortWithError(c, http.StatusServiceUnavailable, "ai_budget_exhausted", err.Error())
	case errors.Is(err, ErrRender):
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "render_failed", err.Error())
	case errors.Is(err, ErrStorage):
		httpserver.AbortWithError(c, http.StatusServiceUnavailable, "storage_unavailable", err.Error())
	default:
		if h.logger != nil {
			h.logger.Error("ошибка инструмента рисунков", "error", err)
		}
		httpserver.AbortWithError(c, http.StatusInternalServerError, "internal_error", "Внутренняя ошибка")
	}
}
