package maintenance

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/shared/httpserver"
)

const (
	defaultRunsLimit = 50
	maxRunsLimit     = 100
)

// Handler обслуживает маршруты служебных действий.
type Handler struct {
	service *Service
	logger  *slog.Logger
}

// NewHandler создаёт HTTP-обработчик служебных действий.
func NewHandler(service *Service, logger *slog.Logger) *Handler {
	return &Handler{service: service, logger: logger}
}

// Register регистрирует маршруты резервного копирования.
func (h *Handler) Register(group *gin.RouterGroup) {
	backup := group.Group("/maintenance/backup")
	backup.GET("", h.getSettings(KindDatabase))
	backup.PUT("", h.updateSettings(KindDatabase))
	backup.GET("/runs", h.listRuns(KindDatabase))
	backup.POST("/runs", h.startRun(KindDatabase))
	backup.GET("/runs/:id", h.getRun(KindDatabase))
	backup.GET("/runs/:id/file", h.downloadFile(KindDatabase))
	backup.DELETE("/runs/:id/file", h.deleteFile(KindDatabase))

	files := group.Group("/maintenance/files")
	files.GET("", h.getSettings(KindFiles))
	files.PUT("", h.updateSettings(KindFiles))
	files.GET("/runs", h.listRuns(KindFiles))
	files.POST("/runs", h.startRun(KindFiles))
	files.GET("/runs/:id", h.getRun(KindFiles))
	files.GET("/runs/:id/file", h.downloadFile(KindFiles))
	files.DELETE("/runs/:id/file", h.deleteFile(KindFiles))
}

func (h *Handler) getSettings(kind BackupKind) gin.HandlerFunc {
	return func(c *gin.Context) {
		settings, err := h.service.GetSettings(c.Request.Context(), kind)
		if err != nil {
			h.writeError(c, err)
			return
		}

		available, reason := h.service.Availability(c.Request.Context(), kind)
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, toSettingsResponse(settings, available, reason))
	}
}

func (h *Handler) updateSettings(kind BackupKind) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req settingsRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей")
			return
		}

		actor, ok := actorFrom(c)
		if !ok {
			return
		}

		settings, err := h.service.UpdateSettings(c.Request.Context(), actor, kind, SettingsInput(req))
		if err != nil {
			h.writeError(c, err)
			return
		}

		available, reason := h.service.Availability(c.Request.Context(), kind)
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, toSettingsResponse(settings, available, reason))
	}
}

func (h *Handler) startRun(kind BackupKind) gin.HandlerFunc {
	return func(c *gin.Context) {
		actor, ok := actorFrom(c)
		if !ok {
			return
		}

		run, err := h.service.StartManual(c.Request.Context(), actor, kind)
		if err != nil {
			h.writeError(c, err)
			return
		}

		c.JSON(http.StatusAccepted, toRunResponse(*run))
	}
}

func (h *Handler) listRuns(kind BackupKind) gin.HandlerFunc {
	return func(c *gin.Context) {
		var cursor *uuid.UUID
		if value := strings.TrimSpace(c.Query("cursor")); value != "" {
			id, err := uuid.Parse(value)
			if err != nil {
				httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "validation_failed", "Некорректный курсор")
				return
			}
			cursor = &id
		}

		limit := parseLimit(c.Query("limit"))
		runs, err := h.service.ListRuns(c.Request.Context(), kind, cursor, limit)
		if err != nil {
			h.writeError(c, err)
			return
		}

		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, runListResponse{Items: toRunResponses(runs), NextCursor: nextRunCursor(runs)})
	}
}

func (h *Handler) getRun(kind BackupKind) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := pathID(c)
		if !ok {
			return
		}

		run, err := h.service.GetRun(c.Request.Context(), id)
		if err != nil {
			h.writeError(c, err)
			return
		}
		if run.Kind != kind {
			h.writeError(c, ErrNotFound)
			return
		}

		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, toRunResponse(*run))
	}
}

func (h *Handler) downloadFile(kind BackupKind) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := pathID(c)
		if !ok {
			return
		}

		path, fileName, err := h.service.BackupFilePath(c.Request.Context(), kind, id)
		if err != nil {
			h.writeError(c, err)
			return
		}

		file, err := os.Open(path)
		if err != nil {
			h.writeError(c, ErrFileUnavailable)
			return
		}
		defer func() {
			_ = file.Close()
		}()

		info, err := file.Stat()
		if err != nil || info.IsDir() {
			h.writeError(c, ErrFileUnavailable)
			return
		}

		c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileName))
		c.Header("Content-Type", "application/octet-stream")
		c.Header("Cache-Control", "no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		http.ServeContent(c.Writer, c.Request, fileName, info.ModTime(), file)
	}
}

func (h *Handler) deleteFile(kind BackupKind) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := pathID(c)
		if !ok {
			return
		}

		actor, ok := actorFrom(c)
		if !ok {
			return
		}

		if err := h.service.DeleteFile(c.Request.Context(), actor, kind, id); err != nil {
			h.writeError(c, err)
			return
		}

		c.Status(http.StatusNoContent)
	}
}

func (h *Handler) writeError(c *gin.Context, err error) {
	var validationErr *ValidationError
	switch {
	case errors.As(err, &validationErr):
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", validationErr.Message, map[string]string{validationErr.Field: validationErr.Message})
	case errors.Is(err, ErrUnavailable):
		httpserver.AbortWithError(c, http.StatusServiceUnavailable, "unavailable", err.Error())
	case errors.Is(err, ErrActiveRun):
		httpserver.AbortWithError(c, http.StatusConflict, "conflict", "Резервное копирование уже выполняется")
	case errors.Is(err, ErrFileUnavailable):
		httpserver.AbortWithError(c, http.StatusNotFound, "file_unavailable", "Файл резервной копии недоступен")
	case errors.Is(err, ErrNotFound):
		httpserver.AbortWithError(c, http.StatusNotFound, "not_found", "Объект не найден")
	default:
		if h.logger != nil {
			h.logger.Error("ошибка служебного действия", "error", err)
		}
		httpserver.AbortWithError(c, http.StatusInternalServerError, "internal_error", "Внутренняя ошибка")
	}
}

func actorFrom(c *gin.Context) (Actor, bool) {
	principal, ok := auth.PrincipalFrom(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return Actor{}, false
	}

	return Actor{ID: principal.ID, Role: string(principal.Role), IP: c.ClientIP()}, true
}

func pathID(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		httpserver.AbortWithError(c, http.StatusNotFound, "not_found", "Объект не найден")
		return uuid.Nil, false
	}

	return id, true
}

func parseLimit(value string) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return defaultRunsLimit
	}

	limit, err := strconv.Atoi(value)
	if err != nil || limit <= 0 {
		return defaultRunsLimit
	}
	if limit > maxRunsLimit {
		return maxRunsLimit
	}

	return limit
}
