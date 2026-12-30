package admin

import (
	"encoding/base64"
	"encoding/hex"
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

	"oge-ege/internal/ai"
	"oge-ege/internal/auth"
	"oge-ege/internal/content"
	"oge-ege/internal/learning"
	"oge-ege/internal/review"
	"oge-ege/internal/shared/httpserver"
	"oge-ege/internal/shared/storage"
)

// Handler обслуживает маршруты /api/admin.
type Handler struct {
	content ContentAdmin
	service *Service
	store   storage.Store
	logger  *slog.Logger
}

// NewHandler создаёт административный HTTP-обработчик.
func NewHandler(contentAdmin ContentAdmin, service *Service, store storage.Store, logger *slog.Logger) *Handler {
	return &Handler{content: contentAdmin, service: service, store: store, logger: logger}
}

// Register регистрирует маршруты управления контентом.
func (h *Handler) Register(group *gin.RouterGroup) {
	group.GET("/subjects", h.listSubjects)
	group.GET("/exams", h.listExams)
	group.POST("/exams", h.createExam)
	group.GET("/exams/:id", h.getExam)
	group.PATCH("/exams/:id", h.updateExam)
	group.POST("/exams/:id/publish", h.publishExam)
	group.DELETE("/exams/:id", h.deleteExam)

	group.GET("/exam-years", h.listExamYears)
	group.POST("/exam-years", h.createExamYear)
	group.GET("/exam-years/:id", h.getExamYear)
	group.PATCH("/exam-years/:id", h.updateExamYear)
	group.POST("/exam-years/:id/publish", h.publishExamYear)
	group.DELETE("/exam-years/:id", h.deleteExamYear)

	group.GET("/kim-numbers", h.listKimNumbers)
	group.POST("/kim-numbers", h.createKimNumber)
	group.GET("/kim-numbers/:id", h.getKimNumber)
	group.PATCH("/kim-numbers/:id", h.updateKimNumber)
	group.PATCH("/kim-numbers/:id/description", h.updateKimNumberDescription)
	group.DELETE("/kim-numbers/:id", h.deleteKimNumber)
	group.GET("/kim-numbers/:id/topics", h.listKimTopics)
	group.PUT("/kim-numbers/:id/topics", h.setKimTopics)
	group.POST("/kim-numbers/:id/topics/from-fop", h.attachKimTopicsFromFop)
	group.POST("/kim-numbers/:id/topics/transfer", h.transferKimTopics)

	group.GET("/topics", h.listTopics)
	group.POST("/topics", h.createTopic)
	group.GET("/topics/:id", h.getTopic)
	group.PATCH("/topics/:id", h.updateTopic)
	group.DELETE("/topics/:id", h.deleteTopic)
	group.POST("/topics/:id/subtopics/prompt", h.prepareSubtopicPrompt)
	group.POST("/topics/:id/subtopics/generate", h.generateSubtopics)
	group.POST("/topics/:id/subtopics/apply", h.applySubtopics)
	group.POST("/topics/:id/theory/prompt", h.prepareTheoryPrompt)
	group.POST("/topics/:id/theory/generate", h.generateTheory)
	group.POST("/topics/:id/theory/subtopics/start", h.startSubtopicsTheoryGeneration)
	group.GET("/topics/:id/theory/subtopics/status", h.getSubtopicsTheoryStatus)

	group.GET("/theory", h.listTheory)
	group.GET("/theory/active", h.getActiveTheory)
	group.POST("/theory", h.createTheory)
	group.PATCH("/theory/:id", h.updateTheory)
	group.DELETE("/theory/:id", h.deleteTheory)
	group.POST("/theory/:id/publish", h.publishTheory)
	group.POST("/theory/:id/illustrations", h.generateTheoryIllustration)
	group.POST("/theory/:id/illustrations/confirm", h.confirmTheoryIllustration)

	group.GET("/tasks", h.listTasks)
	group.POST("/tasks", h.createTask)
	group.POST("/tasks/import", h.importTasks)
	group.POST("/tasks/reassign", h.reassignTasks)
	group.POST("/tasks/images", h.uploadTaskImage)
	group.DELETE("/tasks/images", h.deleteTaskImage)
	group.POST("/tasks/determine-topic", h.determineTaskTopicForm)
	group.POST("/tasks/solution", h.generateTaskSolution)
	group.POST("/tasks/solution/illustrations", h.generateTaskSolutionIllustration)
	group.POST("/tasks/solution/illustrations/confirm", h.confirmTaskSolutionIllustration)
	group.GET("/tasks/ai-fill/stats", h.getTaskAIFillStats)
	group.POST("/tasks/ai-fill/start", h.startTaskAIFill)
	group.GET("/tasks/ai-fill/status", h.getTaskAIFillStatus)
	group.POST("/tasks/ai-fill/abort", h.abortTaskAIFill)
	group.GET("/tasks/:id", h.getTask)
	group.PATCH("/tasks/:id", h.updateTask)
	group.DELETE("/tasks/:id", h.deleteTask)
	group.POST("/tasks/:id/publish", h.publishTask)
	group.POST("/tasks/:id/archive", h.archiveTask)
	group.POST("/tasks/:id/draft", h.draftTask)
	group.POST("/tasks/:id/determine-topic", h.determineTaskTopic)
	group.PUT("/tasks/:id/topic", h.acceptTaskTopic)
	group.GET("/tasks/:id/versions", h.listTaskVersions)
	group.GET("/tasks/:id/changes", h.listTaskChanges)
	group.GET("/tasks/:id/attachments", h.listTaskAttachments)
	group.POST("/tasks/:id/attachments", h.uploadTaskAttachment)

	group.GET("/variants", h.listVariants)
	group.POST("/variants", h.createVariant)
	group.POST("/variants/generate", h.generateVariant)
	group.POST("/variants/generate-full", h.generateFullMockVariant)
	group.GET("/variants/:id", h.getVariant)
	group.DELETE("/variants/:id", h.deleteVariant)
	group.POST("/variants/:id/publish", h.publishVariant)
	group.POST("/variants/:id/draft", h.draftVariant)

	group.GET("/rubrics", h.listRubrics)
	group.POST("/rubrics", h.createRubric)
	group.GET("/rubrics/:id", h.getRubric)
	group.PUT("/rubrics/:id", h.updateRubric)
	group.POST("/rubrics/:id/publish", h.publishRubric)

	group.GET("/import/jobs", h.listImportJobs)
	group.POST("/import/jobs", h.createImportJob)
	group.GET("/import/presets", h.getImportPreset)
	group.POST("/import/clone-year", h.cloneExamYear)
	group.GET("/import/jobs/:id", h.getImportJob)
	group.POST("/import/jobs/:id/start", h.startImportJob)
	group.POST("/import/jobs/:id/pause", h.pauseImportJob)
	group.POST("/import/jobs/:id/resume", h.resumeImportJob)
	group.POST("/import/jobs/:id/cancel", h.cancelImportJob)
	group.DELETE("/import/jobs/:id", h.deleteImportJob)
	group.GET("/import/jobs/:id/items", h.listImportItems)
	group.GET("/import/items/:id", h.getImportItem)
	group.POST("/import/items/:id/retry", h.retryImportItem)
	group.PUT("/import/items/:id/mapping", h.updateImportItemMapping)
	group.POST("/import/items/:id/confirm", h.confirmImportItemAnswer)
	group.POST("/import/items/:id/draft", h.createImportItemDraft)
	group.POST("/import/matches/:id/decide", h.decideImportMatch)

	group.GET("/kes-codifier", h.getKesSnapshot)
	group.POST("/kes-codifier/preview", h.previewKesImport)
	group.POST("/kes-codifier/apply", h.applyKesImport)
	group.POST("/kes-codifier/topics/preview", h.previewKesTopicGeneration)
	group.POST("/kes-codifier/topics/apply", h.applyKesTopicGeneration)
	group.PUT("/kes-codifier/elements/:id/topic", h.bindKesTopic)

	group.GET("/fop/documents", h.listFopDocuments)
	group.GET("/fop/documents/:id/chapters", h.listFopChapters)
	group.GET("/fop/documents/:id/chapters/:code/tree", h.getFopChapterTree)
	group.PATCH("/fop/nodes/:id", h.updateFopNode)
	group.PATCH("/fop/rows/:id", h.updateFopTableRow)
	group.POST("/fop/import/preview", h.previewFopImport)
	group.POST("/fop/import/apply", h.applyFopImport)

	group.GET("/kim-fop-links", h.getKimFopLinks)
	group.POST("/kim-fop-links/preview", h.previewKimFopLinksImport)
	group.POST("/kim-fop-links/apply", h.applyKimFopLinksImport)

	group.GET("/score-scales", h.listScoreScales)
	group.PUT("/score-scales/:examYearId", h.replaceScoreScales)

	group.GET("/prompts", h.listPrompts)
	group.POST("/prompts", h.createPrompt)
	group.GET("/prompts/:id", h.getPrompt)
	group.POST("/prompts/:id/activate", h.activatePrompt)
	group.POST("/prompts/:id/test", h.testPrompt)

	group.GET("/ai/requests", h.listAIRequests)
	group.GET("/ai/usage", h.aiUsageHistory)

	group.GET("/reviews", h.listReviews)
	group.GET("/reviews/:id", h.getReview)
	group.GET("/reviews/:id/session", h.getReviewSession)
	group.POST("/reviews/:id/assign", h.assignReview)
	group.POST("/reviews/:id/return", h.returnReview)
	group.POST("/reviews/:id/decide", h.decideReview)

	group.GET("/sessions/:id", h.getSession)

	group.GET("/metrics", h.platformMetrics)
}

// platformMetrics возвращает показатели платформы за период.
func (h *Handler) platformMetrics(c *gin.Context) {
	from, to, err := parseMetricsRange(c)
	if err != nil {
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте период: даты в формате ГГГГ-ММ-ДД")
		return
	}

	metrics, err := h.service.Metrics(c.Request.Context(), from, to)
	if err != nil {
		h.logger.Error("не удалось собрать метрики платформы", "error", err)
		httpserver.AbortWithError(c, http.StatusInternalServerError, "internal_error", "Не удалось получить метрики")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"metrics": gin.H{
			"users":          metrics.Users,
			"sessions":       metrics.Sessions,
			"pending_review": metrics.PendingReview,
			"ai_cost":        metrics.AICost,
			"from":           metrics.From.Format("2006-01-02"),
			"to":             metrics.To.AddDate(0, 0, -1).Format("2006-01-02"),
		},
	})
}

func parseMetricsRange(c *gin.Context) (time.Time, time.Time, error) {
	now := time.Now().UTC()
	from := now.AddDate(0, 0, -29)
	to := now
	if value := strings.TrimSpace(c.Query("from")); value != "" {
		parsed, err := time.Parse("2006-01-02", value)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		from = parsed
	}
	if value := strings.TrimSpace(c.Query("to")); value != "" {
		parsed, err := time.Parse("2006-01-02", value)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		to = parsed
	}
	if to.Before(from) {
		return time.Time{}, time.Time{}, errors.New("конец периода раньше начала")
	}

	return from, to.AddDate(0, 0, 1), nil
}

// RegisterAdminOnly регистрирует маршруты, доступные только администратору.
// searchLimit ограничивает поиск пользователей.
func (h *Handler) RegisterAdminOnly(group *gin.RouterGroup, searchLimit ...gin.HandlerFunc) {
	group.GET("/users", append(append([]gin.HandlerFunc{}, searchLimit...), h.listUsers)...)
	group.PATCH("/users/:id", h.patchUser)
	group.GET("/users/:id/sessions", h.listUserSessions)
	group.GET("/audit", h.listAudit)

	group.GET("/ai/providers", h.listAIProviders)
	group.POST("/ai/providers", h.createAIProvider)
	group.GET("/ai/providers/:id", h.getAIProvider)
	group.PATCH("/ai/providers/:id", h.updateAIProvider)
	group.POST("/ai/providers/:id/status", h.setAIProviderStatus)
	group.DELETE("/ai/providers/:id", h.deleteAIProvider)

	group.GET("/ai/models", h.listAIModels)
	group.POST("/ai/models", h.createAIModel)
	group.GET("/ai/models/:id", h.getAIModel)
	group.PATCH("/ai/models/:id", h.updateAIModel)
	group.POST("/ai/models/:id/status", h.setAIModelStatus)
	group.DELETE("/ai/models/:id", h.deleteAIModel)

	group.GET("/ai/model-routes", h.listAIModelRoutes)
	group.PUT("/ai/model-routes", h.saveAIModelRoutes)
	group.GET("/ai/operation-routes", h.listAIOperationRoutes)
	group.PUT("/ai/operation-routes/:operation", h.setAIOperationRoute)
}

func (h *Handler) listSubjects(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"items": content.Subjects()})
}

func (h *Handler) listExams(c *gin.Context) {
	filter := content.ExamFilter{Cursor: parseCursor(c), Limit: parseLimit(c), Query: c.Query("query")}
	if status := parseStatus(c.Query("status")); status != nil {
		filter.Status = status
	}

	items, err := h.content.ListExams(c.Request.Context(), filter)
	if err != nil {
		h.writeError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"items": toExamResponses(items), "next_cursor": nextCursor(len(items), filter.Limit, examIDs(items))})
}

func (h *Handler) getExam(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	exam, err := h.content.GetExam(c.Request.Context(), id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toExamResponse(exam))
}

func (h *Handler) createExam(c *gin.Context) {
	var req examRequest
	if !h.bind(c, &req) {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}

	exam, err := h.service.CreateExam(c.Request.Context(), actor, req.input())
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toExamResponse(exam))
}

func (h *Handler) updateExam(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req examRequest
	if !h.bind(c, &req) {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}

	exam, err := h.service.UpdateExam(c.Request.Context(), actor, id, req.input())
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toExamResponse(exam))
}

func (h *Handler) publishExam(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	exam, err := h.service.PublishExam(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toExamResponse(exam))
}

func (h *Handler) deleteExam(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	if err := h.service.DeleteExam(c.Request.Context(), actor, id); err != nil {
		h.writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) listExamYears(c *gin.Context) {
	filter := content.ExamYearFilter{Cursor: parseCursor(c), Limit: parseLimit(c)}
	if examID, ok := optionalUUID(c.Query("exam_id")); ok {
		filter.ExamID = examID
	}
	if status := parseStatus(c.Query("status")); status != nil {
		filter.Status = status
	}

	items, err := h.content.ListExamYears(c.Request.Context(), filter)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toExamYearResponses(items), "next_cursor": nextCursor(len(items), filter.Limit, examYearIDs(items))})
}

func (h *Handler) getExamYear(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	year, err := h.content.GetExamYear(c.Request.Context(), id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toExamYearResponse(year))
}

func (h *Handler) createExamYear(c *gin.Context) {
	var req examYearRequest
	if !h.bind(c, &req) {
		return
	}
	examID, ok := h.parseUUIDField(c, "exam_id", req.ExamID)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	year, err := h.service.CreateExamYear(c.Request.Context(), actor, content.ExamYearInput{
		ExamID: examID, Year: req.Year, DurationMinutes: req.DurationMinutes,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toExamYearResponse(year))
}

func (h *Handler) updateExamYear(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req examYearRequest
	if !h.bind(c, &req) {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	year, err := h.service.UpdateExamYear(c.Request.Context(), actor, id, content.ExamYearInput{
		Year: req.Year, DurationMinutes: req.DurationMinutes,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toExamYearResponse(year))
}

func (h *Handler) publishExamYear(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	year, err := h.service.PublishExamYear(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toExamYearResponse(year))
}

func (h *Handler) deleteExamYear(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	if err := h.service.DeleteExamYear(c.Request.Context(), actor, id); err != nil {
		h.writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) listKimNumbers(c *gin.Context) {
	filter := content.KimNumberFilter{Cursor: parseCursor(c), Limit: parseLimit(c)}
	if examYearID, ok := optionalUUID(c.Query("exam_year_id")); ok {
		filter.ExamYearID = examYearID
	}

	items, err := h.content.ListKimNumbers(c.Request.Context(), filter)
	if err != nil {
		h.writeError(c, err)
		return
	}
	codes, err := h.content.ListKimTopicCodes(c.Request.Context(), filter.ExamYearID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	fopCodes, err := h.content.ListKimFopCodes(c.Request.Context(), filter.ExamYearID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	responses := toKimNumberResponses(items)
	attachKimTopicLinks(responses, codes)
	attachKimFopCodes(responses, fopCodes)
	c.JSON(http.StatusOK, gin.H{"items": responses, "next_cursor": nextCursor(len(items), filter.Limit, kimNumberIDs(items))})
}

func (h *Handler) getKimNumber(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	number, err := h.content.GetKimNumber(c.Request.Context(), id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toKimNumberResponse(number))
}

func (h *Handler) createKimNumber(c *gin.Context) {
	var req kimNumberRequest
	if !h.bind(c, &req) {
		return
	}
	input, ok := h.kimNumberInput(c, req)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	number, err := h.service.CreateKimNumber(c.Request.Context(), actor, input)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toKimNumberResponse(number))
}

func (h *Handler) updateKimNumber(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req kimNumberRequest
	if !h.bind(c, &req) {
		return
	}
	input, ok := h.kimNumberInput(c, req)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	number, err := h.service.UpdateKimNumber(c.Request.Context(), actor, id, input)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toKimNumberResponse(number))
}

func (h *Handler) updateKimNumberDescription(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req kimNumberDescriptionRequest
	if !h.bind(c, &req) {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	number, err := h.service.UpdateKimNumberDescription(c.Request.Context(), actor, id, req.Description)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toKimNumberResponse(number))
}

func (h *Handler) deleteKimNumber(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	if err := h.service.DeleteKimNumber(c.Request.Context(), actor, id); err != nil {
		h.writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) listKimTopics(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	topics, err := h.content.ListKimTopics(c.Request.Context(), id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toKimTopicResponses(topics)})
}

func (h *Handler) setKimTopics(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req kimTopicsRequest
	if !h.bind(c, &req) {
		return
	}
	topics := make([]content.KimTopicInput, 0, len(req.Topics))
	for _, item := range req.Topics {
		topicID, err := uuid.Parse(strings.TrimSpace(item.TopicID))
		if err != nil {
			httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"topic_id": "некорректный идентификатор"})
			return
		}
		topics = append(topics, content.KimTopicInput{TopicID: topicID, Weight: item.Weight})
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	links, err := h.service.SetKimTopics(c.Request.Context(), actor, id, topics)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toKimTopicResponses(links)})
}

func (h *Handler) attachKimTopicsFromFop(c *gin.Context) {
	kimNumberID, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	result, links, err := h.service.AttachKimTopicsFromFop(c.Request.Context(), actor, kimNumberID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, kimTopicsFromFopResponse{
		Items:    toKimTopicResponses(links),
		Added:    result.Added,
		Existing: result.Existing,
	})
}

func (h *Handler) transferKimTopics(c *gin.Context) {
	kimNumberID, ok := h.pathID(c)
	if !ok {
		return
	}
	var req kimTopicTransferRequest
	if !h.bind(c, &req) {
		return
	}
	topicID, ok := h.parseUUIDField(c, "topic_id", req.TopicID)
	if !ok {
		return
	}
	weights := make(map[uuid.UUID]float64, len(req.Weights))
	for _, item := range req.Weights {
		targetID, ok := h.parseUUIDField(c, "weights", item.TopicID)
		if !ok {
			return
		}
		weights[targetID] = item.Weight
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	links, err := h.service.TransferKimTopicsToSubtopics(c.Request.Context(), actor, content.KimTopicTransferInput{
		TopicID:     topicID,
		KimNumberID: kimNumberID,
		Weights:     weights,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toKimTopicResponses(links)})
}

func (h *Handler) listTopics(c *gin.Context) {
	filter := content.TopicFilter{Cursor: parseCursor(c), Limit: parseLimit(c)}
	if examID, ok := optionalUUID(c.Query("exam_id")); ok {
		filter.ExamID = examID
	}
	if parentID, ok := optionalUUID(c.Query("parent_id")); ok {
		filter.ParentID = parentID
	}
	filter.Code = c.Query("code")

	items, err := h.content.ListTopics(c.Request.Context(), filter)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toTopicResponses(items), "next_cursor": nextCursor(len(items), filter.Limit, topicIDs(items))})
}

func (h *Handler) getTopic(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	topic, err := h.content.GetTopic(c.Request.Context(), id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toTopicResponse(topic))
}

func (h *Handler) createTopic(c *gin.Context) {
	var req topicRequest
	if !h.bind(c, &req) {
		return
	}
	input, ok := h.topicInput(c, req)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	topic, err := h.service.CreateTopic(c.Request.Context(), actor, input)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toTopicResponse(topic))
}

func (h *Handler) updateTopic(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req topicRequest
	if !h.bind(c, &req) {
		return
	}
	input, ok := h.topicInput(c, req)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	topic, err := h.service.UpdateTopic(c.Request.Context(), actor, id, input)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toTopicResponse(topic))
}

func (h *Handler) deleteTopic(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	if err := h.service.DeleteTopic(c.Request.Context(), actor, id); err != nil {
		h.writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) prepareSubtopicPrompt(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	prompt, err := h.service.PrepareSubtopicPrompt(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, subtopicPromptResponse{PromptFile: prompt.PromptFile, Prompt: prompt.Text})
}

func (h *Handler) generateSubtopics(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	result, err := h.service.GenerateSubtopics(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, subtopicGenerationResponse{Model: result.Model, Answer: result.Content})
}

func (h *Handler) applySubtopics(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req subtopicApplyRequest
	if !h.bind(c, &req) {
		return
	}
	if strings.TrimSpace(req.Answer) == "" {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"answer": "ответ модели пуст"})
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	replacement, err := h.service.ApplySubtopics(c.Request.Context(), actor, id, req.Answer)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, subtopicApplyResponse{
		Created:          replacement.Created,
		Updated:          replacement.Updated,
		Deleted:          replacement.Deleted,
		ReleasedKimLinks: replacement.ReleasedKimLinks,
		ReleasedKesLinks: replacement.ReleasedKesLinks,
		ReleasedLinks:    replacement.ReleasedLinks(),
	})
}

func (h *Handler) prepareTheoryPrompt(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	prompt, err := h.service.PrepareTheoryPrompt(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, theoryPromptResponse{PromptFile: prompt.PromptFile, Prompt: prompt.Text})
}

func (h *Handler) generateTheory(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	result, err := h.service.GenerateTheory(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, theoryGenerationResponse{Model: result.Model, Answer: result.Content})
}

func (h *Handler) startSubtopicsTheoryGeneration(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	if err != nil {
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей")
		return
	}
	var request subtopicsTheoryStartRequest
	if len(strings.TrimSpace(string(body))) > 0 {
		if err := json.Unmarshal(body, &request); err != nil {
			httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей",
				map[string]string{"regenerate": "ожидается логическое значение"})
			return
		}
	}
	run, err := h.service.StartSubtopicsTheoryGeneration(c.Request.Context(), actor, id, request.Regenerate)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toTheoryBatchRunResponse(run))
}

func (h *Handler) getSubtopicsTheoryStatus(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	status, err := h.service.SubtopicsTheoryStatus(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, toSubtopicsTheoryStatusResponse(status))
}

func (h *Handler) listTheory(c *gin.Context) {
	topicID, ok := h.parseUUIDField(c, "topic_id", c.Query("topic_id"))
	if !ok {
		return
	}
	versions, err := h.content.ListTheoryVersions(c.Request.Context(), topicID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toTheoryResponses(versions)})
}

func (h *Handler) getActiveTheory(c *gin.Context) {
	topicID, ok := h.parseUUIDField(c, "topic_id", c.Query("topic_id"))
	if !ok {
		return
	}
	theory, err := h.content.GetActiveTheory(c.Request.Context(), topicID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toTheoryResponse(theory))
}

func (h *Handler) createTheory(c *gin.Context) {
	var req theoryRequest
	if !h.bind(c, &req) {
		return
	}
	topicID, ok := h.parseUUIDField(c, "topic_id", req.TopicID)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	theory, err := h.service.CreateTheoryVersion(c.Request.Context(), actor, content.TheoryInput{
		TopicID: topicID, ContentMD: req.ContentMD, UpdatedBy: &actor.ID,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toTheoryResponse(theory))
}

func (h *Handler) updateTheory(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req theoryRequest
	if !h.bind(c, &req) {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	theory, err := h.service.UpdateTheory(c.Request.Context(), actor, id, content.TheoryInput{
		ContentMD: req.ContentMD, UpdatedBy: &actor.ID,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toTheoryResponse(theory))
}

func (h *Handler) deleteTheory(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	if err := h.service.DeleteTheoryVersion(c.Request.Context(), actor, id); err != nil {
		h.writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) publishTheory(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	theory, err := h.service.PublishTheory(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toTheoryResponse(theory))
}

func (h *Handler) generateTheoryIllustration(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req theoryIllustrationRequest
	if !h.bind(c, &req) {
		return
	}
	sourceDrawingID, hasSource := parseOptionalUUIDField(req.SourceDrawingID)
	if req.SourceDrawingID != nil && strings.TrimSpace(*req.SourceDrawingID) != "" && !hasSource {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
			"source_drawing_id": "некорректный идентификатор рисунка",
		})
		return
	}
	if req.Index == nil && !hasSource {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
			"index": "укажите индекс маркера иллюстрации или исходный рисунок",
		})
		return
	}
	if req.Index != nil && hasSource {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
			"index": "укажите либо индекс маркера, либо исходный рисунок",
		})
		return
	}
	var replaceDrawingID *uuid.UUID
	if req.ReplaceDrawingID != nil && strings.TrimSpace(*req.ReplaceDrawingID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(*req.ReplaceDrawingID))
		if err != nil {
			httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
				"replace_drawing_id": "некорректный идентификатор рисунка",
			})
			return
		}
		replaceDrawingID = &parsed
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	var (
		result *TheoryIllustrationResult
		err    error
	)
	if hasSource {
		result, err = h.service.GenerateTheoryIllustrationForImage(c.Request.Context(), actor, id, sourceDrawingID,
			IllustrationInput{Kind: req.Kind, Caption: req.Caption, Brief: req.Brief}, replaceDrawingID)
	} else {
		result, err = h.service.GenerateTheoryIllustration(c.Request.Context(), actor, id, *req.Index, replaceDrawingID)
	}
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, theoryIllustrationGenerateResponse{
		DrawingID: result.DrawingID,
		URL:       result.URL,
		Kind:      result.Kind,
		Caption:   result.Caption,
	})
}

func (h *Handler) confirmTheoryIllustration(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req theoryIllustrationConfirmRequest
	if !h.bind(c, &req) {
		return
	}
	sourceDrawingID, hasSource := parseOptionalUUIDField(req.SourceDrawingID)
	if req.SourceDrawingID != nil && strings.TrimSpace(*req.SourceDrawingID) != "" && !hasSource {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
			"source_drawing_id": "некорректный идентификатор рисунка",
		})
		return
	}
	if req.Index == nil && !hasSource {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
			"index": "укажите индекс маркера иллюстрации или исходный рисунок",
		})
		return
	}
	if req.Index != nil && hasSource {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
			"index": "укажите либо индекс маркера, либо исходный рисунок",
		})
		return
	}
	drawingID, err := uuid.Parse(strings.TrimSpace(req.DrawingID))
	if err != nil {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
			"drawing_id": "некорректный идентификатор рисунка",
		})
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	var result *TheoryIllustrationConfirmResult
	if hasSource {
		result, err = h.service.ConfirmTheoryIllustrationImage(c.Request.Context(), actor, id, sourceDrawingID, drawingID)
	} else {
		result, err = h.service.ConfirmTheoryIllustration(c.Request.Context(), actor, id, *req.Index, drawingID)
	}
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, theoryIllustrationResponse{
		theoryResponse: toTheoryResponse(result.Theory),
		Remaining:      result.Remaining,
	})
}

func (h *Handler) getTaskAIFillStats(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	filter := content.TaskFilter{Query: c.Query("query")}
	if taskID, ok := optionalUUID(c.Query("id")); ok {
		filter.TaskID = taskID
	}
	if examYearID, ok := optionalUUID(c.Query("exam_year_id")); ok {
		filter.ExamYearID = examYearID
	}
	if kimNumberID, ok := optionalUUID(c.Query("kim_number_id")); ok {
		filter.KimNumberID = kimNumberID
	}
	if topicID, ok := optionalUUID(c.Query("topic_id")); ok {
		filter.TopicID = topicID
	}
	if status := parseStatus(c.Query("status")); status != nil {
		filter.Status = status
	}
	stats, err := h.service.TaskAIFillStats(c.Request.Context(), actor, filter)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, toTaskAIFillStatsResponse(stats))
}

func (h *Handler) startTaskAIFill(c *gin.Context) {
	var req taskAIFillStartRequest
	if !h.bind(c, &req) {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	filter := content.TaskFilter{Query: req.Query}
	if strings.TrimSpace(req.TaskID) != "" {
		value, ok := h.parseUUIDField(c, "id", req.TaskID)
		if !ok {
			return
		}
		filter.TaskID = &value
	}
	if strings.TrimSpace(req.ExamYearID) != "" {
		value, ok := h.parseUUIDField(c, "exam_year_id", req.ExamYearID)
		if !ok {
			return
		}
		filter.ExamYearID = &value
	}
	if strings.TrimSpace(req.KimNumberID) != "" {
		value, ok := h.parseUUIDField(c, "kim_number_id", req.KimNumberID)
		if !ok {
			return
		}
		filter.KimNumberID = &value
	}
	if strings.TrimSpace(req.TopicID) != "" {
		value, ok := h.parseUUIDField(c, "topic_id", req.TopicID)
		if !ok {
			return
		}
		filter.TopicID = &value
	}
	if strings.TrimSpace(req.Status) != "" {
		status := parseStatus(req.Status)
		if status == nil {
			httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей",
				map[string]string{"status": "неизвестный статус"})
			return
		}
		filter.Status = status
	}
	view, err := h.service.StartTaskAIFill(c.Request.Context(), actor, filter, req.Limit)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, toTaskAIFillStatusResponse(view))
}

func (h *Handler) getTaskAIFillStatus(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	afterSeq := int64(0)
	if raw := strings.TrimSpace(c.Query("after_seq")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed < 0 {
			httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей",
				map[string]string{"after_seq": "ожидается неотрицательное целое число"})
			return
		}
		afterSeq = parsed
	}
	view, err := h.service.TaskAIFillStatus(c.Request.Context(), actor, afterSeq)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, toTaskAIFillStatusResponse(view))
}

func (h *Handler) abortTaskAIFill(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	view, err := h.service.AbortTaskAIFill(c.Request.Context(), actor)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, toTaskAIFillStatusResponse(view))
}

func (h *Handler) listTasks(c *gin.Context) {
	filter := content.TaskFilter{
		Cursor: parseCursor(c), Limit: parseLimit(c), Query: c.Query("query"),
		Incomplete: c.Query("incomplete") == "true",
	}
	if taskID, ok := optionalUUID(c.Query("id")); ok {
		filter.TaskID = taskID
	}
	if examYearID, ok := optionalUUID(c.Query("exam_year_id")); ok {
		filter.ExamYearID = examYearID
	}
	if kimNumberID, ok := optionalUUID(c.Query("kim_number_id")); ok {
		filter.KimNumberID = kimNumberID
	}
	if topicID, ok := optionalUUID(c.Query("topic_id")); ok {
		filter.TopicID = topicID
	}
	if status := parseStatus(c.Query("status")); status != nil {
		filter.Status = status
	}

	if c.Query("page") != "" || c.Query("page_size") != "" {
		filter.Page = content.NormalizePage(parseIntQuery(c, "page", 1))
		filter.PageSize = content.NormalizePageSize(parseIntQuery(c, "page_size", 20))
		items, total, err := h.content.ListTasksPage(c.Request.Context(), filter)
		if err != nil {
			h.writeError(c, err)
			return
		}
		c.JSON(http.StatusOK, taskPageResponse{
			Items: toTaskResponses(items), Total: total, Page: filter.Page, PageSize: filter.PageSize,
		})
		return
	}

	items, err := h.content.ListTasks(c.Request.Context(), filter)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toTaskResponses(items), "next_cursor": nextCursor(len(items), filter.Limit, taskIDs(items))})
}

func (h *Handler) reassignTasks(c *gin.Context) {
	var req reassignTasksRequest
	if !h.bind(c, &req) {
		return
	}
	targetID, ok := h.parseUUIDField(c, "target_topic_id", req.TargetTopicID)
	if !ok {
		return
	}

	filter := content.TaskFilter{Query: req.Query}
	if req.ExamYearID != nil {
		value, ok := h.parseUUIDField(c, "exam_year_id", *req.ExamYearID)
		if !ok {
			return
		}
		filter.ExamYearID = &value
	}
	if req.KimNumberID != nil {
		value, ok := h.parseUUIDField(c, "kim_number_id", *req.KimNumberID)
		if !ok {
			return
		}
		filter.KimNumberID = &value
	}
	if req.TopicID != nil {
		value, ok := h.parseUUIDField(c, "topic_id", *req.TopicID)
		if !ok {
			return
		}
		filter.TopicID = &value
	}
	if req.Status != nil {
		status := parseStatus(*req.Status)
		if status == nil {
			httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"status": "неизвестный статус"})
			return
		}
		filter.Status = status
	}

	actor, ok := h.actor(c)
	if !ok {
		return
	}
	result, err := h.service.ReassignTasksTopic(c.Request.Context(), actor, content.ReassignTasksInput{
		Filter:        filter,
		TargetTopicID: targetID,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}

	rejected := make([]reassignTaskRejectionResponse, 0, len(result.Rejected))
	for _, item := range result.Rejected {
		rejected = append(rejected, reassignTaskRejectionResponse{TaskID: item.TaskID, Reason: item.Reason})
	}
	c.JSON(http.StatusOK, reassignTasksResponse{
		Updated:  result.Updated,
		Skipped:  result.Skipped,
		Rejected: rejected,
	})
}

func (h *Handler) getTask(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	task, err := h.content.GetTask(c.Request.Context(), id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toTaskResponse(task))
}

func (h *Handler) createTask(c *gin.Context) {
	var req taskRequest
	if !h.bind(c, &req) {
		return
	}
	input, ok := h.taskInput(c, req)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	input.CreatedBy = &actor.ID
	task, err := h.service.CreateTask(c.Request.Context(), actor, input)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toTaskResponse(task))
}

func (h *Handler) updateTask(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req taskRequest
	if !h.bind(c, &req) {
		return
	}
	input, ok := h.taskInput(c, req)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	task, err := h.service.UpdateTask(c.Request.Context(), actor, id, input)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toTaskResponse(task))
}

func (h *Handler) deleteTask(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	if err := h.service.DeleteTask(c.Request.Context(), actor, id); err != nil {
		h.writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) publishTask(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	task, err := h.service.PublishTask(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toTaskResponse(task))
}

func (h *Handler) archiveTask(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	task, err := h.service.ArchiveTask(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toTaskResponse(task))
}

func (h *Handler) draftTask(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	task, err := h.service.DraftTask(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toTaskResponse(task))
}

func (h *Handler) determineTaskTopic(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	suggestion, err := h.service.DetermineTaskTopic(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, determineTaskTopicResponse{
		TopicID: suggestion.TopicID, Code: suggestion.Code, Title: suggestion.Title, Model: suggestion.Model,
	})
}

func (h *Handler) determineTaskTopicForm(c *gin.Context) {
	var req taskTopicFormRequest
	if !h.bind(c, &req) {
		return
	}
	examYearID, ok := h.parseUUIDField(c, "exam_year_id", req.ExamYearID)
	if !ok {
		return
	}
	var kimNumberID *uuid.UUID
	if strings.TrimSpace(req.KimNumberID) != "" {
		parsed, ok := h.parseUUIDField(c, "kim_number_id", req.KimNumberID)
		if !ok {
			return
		}
		kimNumberID = &parsed
	}
	if strings.TrimSpace(req.StatementMD) == "" {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"statement_md": "условие задания обязательно"})
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	suggestion, err := h.service.DetermineTaskTopicForm(c.Request.Context(), actor, TaskTopicFormInput{
		ExamYearID:          examYearID,
		KimNumberID:         kimNumberID,
		AnswerKind:          req.AnswerKind,
		StatementMD:         req.StatementMD,
		Options:             req.Options,
		AnswerDisplay:       req.AnswerDisplay,
		ReferenceSolutionMD: req.ReferenceSolutionMD,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, determineTaskTopicResponse{
		TopicID: suggestion.TopicID, Code: suggestion.Code, Title: suggestion.Title, Model: suggestion.Model,
		KimNumberID: suggestion.KimNumberID, KimNumber: suggestion.KimNumber,
	})
}

func (h *Handler) generateTaskSolution(c *gin.Context) {
	var req taskSolutionRequest
	if !h.bind(c, &req) {
		return
	}
	examYearID, ok := h.parseUUIDField(c, "exam_year_id", req.ExamYearID)
	if !ok {
		return
	}
	if strings.TrimSpace(req.KimNumberID) == "" {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"kim_number_id": "номер КИМ обязателен"})
		return
	}
	kimNumberID, ok := h.parseUUIDField(c, "kim_number_id", req.KimNumberID)
	if !ok {
		return
	}
	if req.TopicID == nil || strings.TrimSpace(*req.TopicID) == "" {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"topic_id": "тема обязательна"})
		return
	}
	topicID, ok := h.parseUUIDField(c, "topic_id", *req.TopicID)
	if !ok {
		return
	}
	if strings.TrimSpace(req.StatementMD) == "" {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"statement_md": "условие задания обязательно"})
		return
	}
	options, ok := h.taskOptions(c, req.Options, false)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	result, err := h.service.GenerateTaskSolution(c.Request.Context(), actor, TaskSolutionFormInput{
		ExamYearID:    examYearID,
		KimNumberID:   kimNumberID,
		TopicID:       &topicID,
		Difficulty:    content.Difficulty(req.Difficulty),
		StatementMD:   req.StatementMD,
		AnswerSpec:    req.AnswerSpec,
		AnswerDisplay: req.AnswerDisplay,
		Options:       options,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, taskSolutionResponse{Answer: result.Answer, Content: result.Content, Model: result.Model})
}

func (h *Handler) generateTaskSolutionIllustration(c *gin.Context) {
	var req taskSolutionIllustrationRequest
	if !h.bind(c, &req) {
		return
	}
	var replaceDrawingID *uuid.UUID
	if req.ReplaceDrawingID != nil && strings.TrimSpace(*req.ReplaceDrawingID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(*req.ReplaceDrawingID))
		if err != nil {
			httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
				"replace_drawing_id": "некорректный идентификатор рисунка",
			})
			return
		}
		replaceDrawingID = &parsed
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	result, err := h.service.GenerateTaskSolutionIllustration(c.Request.Context(), actor, TaskSolutionIllustrationInput{
		Kind: req.Kind, Caption: req.Caption, Brief: req.Brief,
	}, replaceDrawingID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, theoryIllustrationGenerateResponse{
		DrawingID: result.DrawingID,
		URL:       result.URL,
		Kind:      result.Kind,
		Caption:   result.Caption,
	})
}

func (h *Handler) confirmTaskSolutionIllustration(c *gin.Context) {
	var req taskSolutionIllustrationConfirmRequest
	if !h.bind(c, &req) {
		return
	}
	sourceDrawingID, hasSource := parseOptionalUUIDField(req.SourceDrawingID)
	if req.SourceDrawingID != nil && strings.TrimSpace(*req.SourceDrawingID) != "" && !hasSource {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
			"source_drawing_id": "некорректный идентификатор рисунка",
		})
		return
	}
	if req.Index == nil && !hasSource {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
			"index": "укажите индекс маркера иллюстрации или исходный рисунок",
		})
		return
	}
	if req.Index != nil && hasSource {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
			"index": "укажите либо индекс маркера, либо исходный рисунок",
		})
		return
	}
	drawingID, err := uuid.Parse(strings.TrimSpace(req.DrawingID))
	if err != nil {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{
			"drawing_id": "некорректный идентификатор рисунка",
		})
		return
	}
	var sourcePtr *uuid.UUID
	if hasSource {
		sourcePtr = &sourceDrawingID
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	result, err := h.service.ConfirmTaskSolutionIllustration(
		c.Request.Context(), actor, req.ContentMD, req.Index, sourcePtr, drawingID,
	)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, taskSolutionIllustrationConfirmResponse{ContentMD: result.ContentMD})
}

func (h *Handler) acceptTaskTopic(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req taskTopicRequest
	if !h.bind(c, &req) {
		return
	}
	topicID, ok := h.parseUUIDField(c, "topic_id", req.TopicID)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	task, err := h.service.AcceptTaskTopic(c.Request.Context(), actor, id, topicID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toTaskResponse(task))
}

func (h *Handler) listTaskVersions(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	versions, err := h.content.ListTaskVersions(c.Request.Context(), id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toTaskVersionResponses(versions)})
}

func (h *Handler) listTaskChanges(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	cursor, ok := parseTaskChangeCursor(c)
	if !ok {
		return
	}
	limit := parseTaskChangesLimit(c)
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	items, err := h.service.ListTaskChanges(c.Request.Context(), actor, id, cursor, limit)
	if err != nil {
		h.writeError(c, err)
		return
	}
	var next any
	if len(items) > 0 && len(items) == limit {
		last := items[len(items)-1]
		next = encodeTaskChangeCursor(content.TaskChangeCursor{CreatedAt: last.CreatedAt, ID: last.ID})
	}
	c.JSON(http.StatusOK, gin.H{"items": toTaskChangeResponses(items), "next_cursor": next})
}

func (h *Handler) listTaskAttachments(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	attachments, err := h.content.ListTaskAttachments(c.Request.Context(), id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toTaskAttachmentResponses(attachments)})
}

func (h *Handler) importTasks(c *gin.Context) {
	var req importRequest
	if !h.bind(c, &req) {
		return
	}
	items := make([]content.ImportItem, 0, len(req.Items))
	for _, item := range req.Items {
		examYearID, err := uuid.Parse(strings.TrimSpace(item.ExamYearID))
		if err != nil {
			httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"exam_year_id": "некорректный идентификатор"})
			return
		}
		kimNumberID, err := uuid.Parse(strings.TrimSpace(item.KimNumberID))
		if err != nil {
			httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"kim_number_id": "некорректный идентификатор"})
			return
		}
		var topicID *uuid.UUID
		if item.TopicID != nil && strings.TrimSpace(*item.TopicID) != "" {
			parsed, err := uuid.Parse(strings.TrimSpace(*item.TopicID))
			if err != nil {
				httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"topic_id": "некорректный идентификатор"})
				return
			}
			topicID = &parsed
		}
		options, ok := h.taskOptions(c, item.Options, true)
		if !ok {
			return
		}
		items = append(items, content.ImportItem{
			ExamYearID: examYearID, KimNumberID: kimNumberID, TopicID: topicID,
			Difficulty: content.Difficulty(item.Difficulty), StatementMD: item.StatementMD,
			AnswerSpec: item.AnswerSpec, AnswerDisplay: item.AnswerDisplay,
			ReferenceSolutionMD: item.ReferenceSolutionMD,
			Source:              item.Source, SourceRef: item.SourceRef, Options: options,
		})
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	for i := range items {
		items[i].CreatedBy = &actor.ID
	}
	report, err := h.service.ImportTasks(c.Request.Context(), actor, items)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toImportReportResponse(report))
}

func (h *Handler) uploadTaskAttachment(c *gin.Context) {
	taskID, ok := h.pathID(c)
	if !ok {
		return
	}
	alt := strings.TrimSpace(c.PostForm("alt"))
	if alt == "" {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"alt": "описание изображения обязательно"})
		return
	}
	image, ok := h.uploadImage(c, taskID)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	attachment, err := h.service.AddTaskAttachment(c.Request.Context(), actor, taskID, content.TaskAttachmentInput{
		Kind: "image", StorageKey: image.Key, Alt: alt,
	})
	if err != nil {
		_ = h.store.Delete(c.Request.Context(), image.Key)
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toTaskAttachmentResponse(attachment))
}

func (h *Handler) uploadTaskImage(c *gin.Context) {
	ownerID, err := uuid.NewV7()
	if err != nil {
		h.logger.Error("не удалось сгенерировать идентификатор изображения", "error", err)
		httpserver.AbortWithError(c, http.StatusInternalServerError, "internal_error", "Внутренняя ошибка")
		return
	}
	image, ok := h.uploadImage(c, ownerID)
	if !ok {
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"url":          "/media/" + image.Key,
		"storage_key":  image.Key,
		"content_type": image.ContentType,
	})
}

func (h *Handler) deleteTaskImage(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	if err := h.service.DeleteTaskImage(c.Request.Context(), actor, c.Query("key")); err != nil {
		h.writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

type uploadedImage struct {
	Key         string
	ContentType string
}

func (h *Handler) uploadImage(c *gin.Context, ownerID uuid.UUID) (uploadedImage, bool) {
	header, err := c.FormFile("file")
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			httpserver.AbortWithError(c, http.StatusRequestEntityTooLarge, "bad_request", "Файл слишком большой")
			return uploadedImage{}, false
		}
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Файл обязателен", map[string]string{"file": "выберите файл"})
		return uploadedImage{}, false
	}
	file, err := header.Open()
	if err != nil {
		h.logger.Error("не удалось открыть загруженный файл", "error", err)
		httpserver.AbortWithError(c, http.StatusInternalServerError, "internal_error", "Внутренняя ошибка")
		return uploadedImage{}, false
	}
	defer func() {
		_ = file.Close()
	}()

	headerBytes := make([]byte, 512)
	n, _ := file.Read(headerBytes)
	contentType, err := storage.DetectImageType(headerBytes[:n])
	if err != nil {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", err.Error(), map[string]string{"file": err.Error()})
		return uploadedImage{}, false
	}
	if err := storage.ValidateImage(contentType, header.Size); err != nil {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", err.Error(), map[string]string{"file": err.Error()})
		return uploadedImage{}, false
	}
	if _, err := file.Seek(0, 0); err != nil {
		h.logger.Error("не удалось вернуть файл в начало", "error", err)
		httpserver.AbortWithError(c, http.StatusInternalServerError, "internal_error", "Внутренняя ошибка")
		return uploadedImage{}, false
	}

	key, err := storage.ImageKey(ownerID, contentType)
	if err != nil {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", err.Error(), map[string]string{"file": err.Error()})
		return uploadedImage{}, false
	}
	if err := h.store.Put(c.Request.Context(), key, contentType, file, header.Size); err != nil {
		h.logger.Error("не удалось сохранить изображение", "error", err)
		httpserver.AbortWithError(c, http.StatusBadGateway, "upstream_error", "Хранилище недоступно")
		return uploadedImage{}, false
	}

	return uploadedImage{Key: key, ContentType: contentType}, true
}

func (h *Handler) listVariants(c *gin.Context) {
	filter := content.VariantFilter{Cursor: parseCursor(c), Limit: parseLimit(c)}
	if examYearID, ok := optionalUUID(c.Query("exam_year_id")); ok {
		filter.ExamYearID = examYearID
	}
	if status := parseStatus(c.Query("status")); status != nil {
		filter.Status = status
	}
	if kind := strings.TrimSpace(c.Query("kind")); kind != "" {
		value := content.VariantKind(kind)
		filter.Kind = &value
	}

	items, err := h.content.ListVariants(c.Request.Context(), filter)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toVariantResponses(items), "next_cursor": nextCursor(len(items), filter.Limit, variantIDs(items))})
}

func (h *Handler) getVariant(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	variant, err := h.content.GetVariant(c.Request.Context(), id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toVariantResponse(variant))
}

func (h *Handler) createVariant(c *gin.Context) {
	var req variantRequest
	if !h.bind(c, &req) {
		return
	}
	input, ok := h.variantInput(c, req)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	variant, err := h.service.CreateVariant(c.Request.Context(), actor, input)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toVariantResponse(variant))
}

func (h *Handler) generateVariant(c *gin.Context) {
	var req generateVariantRequest
	if !h.bind(c, &req) {
		return
	}
	examYearID, ok := h.parseUUIDField(c, "exam_year_id", req.ExamYearID)
	if !ok {
		return
	}
	rules := make([]content.GenerationRule, 0, len(req.Rules))
	for _, rule := range req.Rules {
		kimNumberID, err := uuid.Parse(strings.TrimSpace(rule.KimNumberID))
		if err != nil {
			httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"kim_number_id": "некорректный идентификатор"})
			return
		}
		var difficulty *content.Difficulty
		if rule.Difficulty != nil {
			value := content.Difficulty(*rule.Difficulty)
			difficulty = &value
		}
		var topicID *uuid.UUID
		if rule.TopicID != nil && strings.TrimSpace(*rule.TopicID) != "" {
			parsed, err := uuid.Parse(strings.TrimSpace(*rule.TopicID))
			if err != nil {
				httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"topic_id": "некорректный идентификатор"})
				return
			}
			topicID = &parsed
		}
		rules = append(rules, content.GenerationRule{
			KimNumberID: kimNumberID, Count: rule.Count, Difficulty: difficulty, TopicID: topicID,
		})
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	variant, err := h.service.GenerateVariant(c.Request.Context(), actor, content.GenerateVariantInput{
		ExamYearID: examYearID, Title: req.Title, Kind: content.VariantKind(req.Kind),
		DurationMinutes: req.DurationMinutes, Rules: rules,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toVariantResponse(variant))
}

func (h *Handler) generateFullMockVariant(c *gin.Context) {
	var req generateFullMockVariantRequest
	if !h.bind(c, &req) {
		return
	}
	examYearID, ok := h.parseUUIDField(c, "exam_year_id", req.ExamYearID)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	variant, err := h.service.GenerateFullMockVariant(c.Request.Context(), actor, content.FullMockVariantInput{
		ExamYearID: examYearID, Title: req.Title,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toVariantResponse(variant))
}

func (h *Handler) publishVariant(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	variant, err := h.service.PublishVariant(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toVariantResponse(variant))
}

func (h *Handler) deleteVariant(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	if err := h.service.DeleteVariant(c.Request.Context(), actor, id); err != nil {
		h.writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) draftVariant(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	variant, err := h.service.DraftVariant(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toVariantResponse(variant))
}

func (h *Handler) listRubrics(c *gin.Context) {
	filter := content.RubricFilter{Cursor: parseCursor(c), Limit: parseLimit(c)}
	if kimNumberID, ok := optionalUUID(c.Query("kim_number_id")); ok {
		filter.KimNumberID = kimNumberID
	}
	if examYearID, ok := optionalUUID(c.Query("exam_year_id")); ok {
		filter.ExamYearID = examYearID
	}
	if status := parseStatus(c.Query("status")); status != nil {
		filter.Status = status
	}

	items, err := h.content.ListRubrics(c.Request.Context(), filter)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toRubricResponses(items), "next_cursor": nextCursor(len(items), filter.Limit, rubricIDs(items))})
}

func (h *Handler) getRubric(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	rubric, err := h.content.GetRubric(c.Request.Context(), id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toRubricResponse(rubric))
}

func (h *Handler) createRubric(c *gin.Context) {
	var req rubricRequest
	if !h.bind(c, &req) {
		return
	}
	kimNumberID, ok := h.parseUUIDField(c, "kim_number_id", req.KimNumberID)
	if !ok {
		return
	}
	examYearID, ok := h.parseUUIDField(c, "exam_year_id", req.ExamYearID)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	rubric, err := h.service.CreateRubric(c.Request.Context(), actor, content.RubricInput{
		KimNumberID: kimNumberID, ExamYearID: examYearID, Criteria: req.Criteria,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toRubricResponse(rubric))
}

func (h *Handler) updateRubric(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req rubricUpdateRequest
	if !h.bind(c, &req) {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	rubric, err := h.service.UpdateRubric(c.Request.Context(), actor, id, req.Criteria)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toRubricResponse(rubric))
}

func (h *Handler) publishRubric(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	rubric, err := h.service.PublishRubric(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toRubricResponse(rubric))
}

func (h *Handler) listScoreScales(c *gin.Context) {
	examYearID, ok := h.parseUUIDField(c, "exam_year_id", c.Query("exam_year_id"))
	if !ok {
		return
	}
	scales, err := h.content.ListScoreScales(c.Request.Context(), examYearID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toScoreScaleResponses(scales)})
}

func (h *Handler) replaceScoreScales(c *gin.Context) {
	examYearID, ok := h.pathID(c)
	if !ok {
		return
	}
	var req scoreScaleRequest
	if !h.bind(c, &req) {
		return
	}
	entries := make([]content.ScoreScaleEntry, 0, len(req.Entries))
	for _, entry := range req.Entries {
		entries = append(entries, content.ScoreScaleEntry{
			PrimaryScore: entry.PrimaryScore, TestScore: entry.TestScore,
			Grade: entry.Grade, MinThreshold: entry.MinThreshold,
		})
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	scales, err := h.service.ReplaceScoreScales(c.Request.Context(), actor, content.ScoreScaleInput{
		ExamYearID: examYearID, Entries: entries,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toScoreScaleResponses(scales)})
}

func (h *Handler) listUsers(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	limit := parseLimit(c)
	users, err := h.service.SearchUsers(c.Request.Context(), actor, c.Query("query"), parseCursor(c), limit)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toUserResponses(users), "next_cursor": nextCursor(len(users), limit, userSummaryIDs(users))})
}

func (h *Handler) patchUser(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req userPatchRequest
	if !h.bind(c, &req) {
		return
	}
	if req.Role == nil && req.Status == nil {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Укажите роль или статус", map[string]string{"role": "изменение не задано"})
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}

	if req.Role != nil {
		role := auth.Role(strings.TrimSpace(*req.Role))
		if !role.Valid() {
			httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Некорректная роль", map[string]string{"role": "неизвестная роль"})
			return
		}
		summary, err := h.service.SetUserRole(c.Request.Context(), actor, id, role)
		if err != nil {
			h.writeError(c, err)
			return
		}
		c.JSON(http.StatusOK, toUserResponse(*summary))
		return
	}

	status := auth.Status(strings.TrimSpace(*req.Status))
	if !status.Valid() {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Некорректный статус", map[string]string{"status": "неизвестный статус"})
		return
	}
	summary, err := h.service.SetUserStatus(c.Request.Context(), actor, id, status)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toUserResponse(*summary))
}

func (h *Handler) listAudit(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	filter := AuditFilter{
		Cursor: parseCursor(c), Limit: parseLimit(c),
		Action: c.Query("action"), Entity: c.Query("entity"),
	}
	if actorID, ok := optionalUUID(c.Query("actor_id")); ok {
		filter.ActorID = actorID
	}
	if from, ok := parseTime(c.Query("from")); ok {
		filter.From = from
	}
	if to, ok := parseTime(c.Query("to")); ok {
		filter.To = to
	}

	entries, err := h.service.ListAudit(c.Request.Context(), actor, filter)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toAuditResponses(entries), "next_cursor": nextCursor(len(entries), filter.Limit, auditIDs(entries))})
}

func (h *Handler) getSession(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	inspection, err := h.service.InspectSession(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, toSessionInspectionResponse(inspection))
}

func (h *Handler) getReviewSession(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	inspection, err := h.service.InspectReviewSession(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, toSessionInspectionResponse(inspection))
}

func (h *Handler) listUserSessions(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	items, err := h.service.ListUserSessions(c.Request.Context(), actor, id, parseLimit(c))
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"items": toSessionSummaryResponses(items)})
}

func (h *Handler) actor(c *gin.Context) (Actor, bool) {
	principal, ok := auth.PrincipalFrom(c)
	if !ok {
		httpserver.AbortWithError(c, http.StatusUnauthorized, "unauthorized", "Требуется вход в систему")
		return Actor{}, false
	}

	return Actor{ID: principal.ID, Role: principal.Role, IP: c.ClientIP()}, true
}

func (h *Handler) bind(c *gin.Context, target any) bool {
	if err := c.ShouldBind(target); err != nil {
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей")
		return false
	}

	return true
}

func (h *Handler) pathID(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil {
		httpserver.AbortWithError(c, http.StatusNotFound, "not_found", "Объект не найден")
		return uuid.Nil, false
	}

	return id, true
}

func (h *Handler) parseUUIDField(c *gin.Context, field, value string) (uuid.UUID, bool) {
	id, err := uuid.Parse(strings.TrimSpace(value))
	if err != nil {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{field: "некорректный идентификатор"})
		return uuid.Nil, false
	}

	return id, true
}

func (h *Handler) kimNumberInput(c *gin.Context, req kimNumberRequest) (content.KimNumberInput, bool) {
	examYearID, ok := h.parseUUIDField(c, "exam_year_id", req.ExamYearID)
	if !ok {
		return content.KimNumberInput{}, false
	}

	return content.KimNumberInput{
		ExamYearID: examYearID, Number: req.Number, Part: req.Part,
		AnswerType: content.AnswerType(req.AnswerType), MaxPrimaryScore: req.MaxPrimaryScore, Title: req.Title,
		Description: req.Description,
	}, true
}

func (h *Handler) topicInput(c *gin.Context, req topicRequest) (content.TopicInput, bool) {
	examID, ok := h.parseUUIDField(c, "exam_id", req.ExamID)
	if !ok {
		return content.TopicInput{}, false
	}
	var parentID *uuid.UUID
	if req.ParentID != nil && strings.TrimSpace(*req.ParentID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(*req.ParentID))
		if err != nil {
			httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"parent_id": "некорректный идентификатор"})
			return content.TopicInput{}, false
		}
		parentID = &parsed
	}

	return content.TopicInput{
		ExamID: examID, ParentID: parentID, Code: req.Code, Title: req.Title, OrderIndex: req.OrderIndex,
		Description: req.Description, TargetGrade: req.TargetGrade, IntroducedInGrade: req.IntroducedInGrade,
		RecommendedGrades: req.RecommendedGrades, Content: req.Content, LearningOutcomes: req.LearningOutcomes,
		OgeSignificance: req.OgeSignificance, OgeRelevance: req.OgeRelevance,
		MethodologicalRecommendations: req.MethodologicalRecommendations,
	}, true
}

func (h *Handler) taskInput(c *gin.Context, req taskRequest) (content.TaskInput, bool) {
	examYearID, ok := h.parseUUIDField(c, "exam_year_id", req.ExamYearID)
	if !ok {
		return content.TaskInput{}, false
	}
	kimNumberID, ok := h.parseUUIDField(c, "kim_number_id", req.KimNumberID)
	if !ok {
		return content.TaskInput{}, false
	}
	var topicID *uuid.UUID
	if req.TopicID != nil && strings.TrimSpace(*req.TopicID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(*req.TopicID))
		if err != nil {
			httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"topic_id": "некорректный идентификатор"})
			return content.TaskInput{}, false
		}
		topicID = &parsed
	}

	options, ok := h.taskOptions(c, req.Options, false)
	if !ok {
		return content.TaskInput{}, false
	}

	return content.TaskInput{
		ExamYearID: examYearID, KimNumberID: kimNumberID, TopicID: topicID,
		Difficulty: content.Difficulty(req.Difficulty), StatementMD: req.StatementMD,
		AnswerSpec: req.AnswerSpec, AnswerDisplay: req.AnswerDisplay,
		ReferenceSolutionMD: req.ReferenceSolutionMD,
		Source:              req.Source, SourceRef: req.SourceRef, Options: options,
	}, true
}

func (h *Handler) taskOptions(c *gin.Context, req []taskOptionRequest, requireIDs bool) ([]content.TaskOptionInput, bool) {
	options := make([]content.TaskOptionInput, 0, len(req))
	for _, item := range req {
		var id uuid.UUID
		if strings.TrimSpace(item.ID) != "" {
			parsed, err := uuid.Parse(strings.TrimSpace(item.ID))
			if err != nil {
				httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"options": "некорректный идентификатор варианта"})
				return nil, false
			}
			id = parsed
		} else if requireIDs {
			httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"options": "для импорта нужны идентификаторы вариантов"})
			return nil, false
		}
		options = append(options, content.TaskOptionInput{
			ID: id, Position: item.Position, ContentMD: item.ContentMD, IsCorrect: item.IsCorrect,
		})
	}

	return options, true
}

func (h *Handler) variantInput(c *gin.Context, req variantRequest) (content.VariantInput, bool) {
	examYearID, ok := h.parseUUIDField(c, "exam_year_id", req.ExamYearID)
	if !ok {
		return content.VariantInput{}, false
	}
	tasks := make([]content.VariantTaskInput, 0, len(req.Tasks))
	for _, item := range req.Tasks {
		taskID, err := uuid.Parse(strings.TrimSpace(item.TaskID))
		if err != nil {
			httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"task_id": "некорректный идентификатор"})
			return content.VariantInput{}, false
		}
		tasks = append(tasks, content.VariantTaskInput{TaskID: taskID, Points: item.Points})
	}

	return content.VariantInput{
		ExamYearID: examYearID, Title: req.Title, Kind: content.VariantKind(req.Kind),
		DurationMinutes: req.DurationMinutes, Tasks: tasks,
	}, true
}

func (h *Handler) listPrompts(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	filter := ai.TemplateFilter{Code: c.Query("code"), Limit: parseLimit(c)}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		value := ai.TemplateStatus(status)
		filter.Status = &value
	}
	items, err := h.service.ListPrompts(c.Request.Context(), actor, filter)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toPromptResponses(items)})
}

func (h *Handler) getPrompt(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	template, err := h.service.GetPrompt(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toPromptResponse(template))
}

func (h *Handler) createPrompt(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	var req promptRequest
	if !h.bind(c, &req) {
		return
	}
	template, err := h.service.CreatePromptVersion(c.Request.Context(), actor, ai.TemplateInput{
		Code: req.Code, Subject: req.Subject, AnswerKind: req.AnswerKind,
		SystemPrompt: req.SystemPrompt, UserPrompt: req.UserPrompt, ResponseSchema: req.ResponseSchema,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toPromptResponse(template))
}

func (h *Handler) activatePrompt(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	template, err := h.service.ActivatePrompt(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toPromptResponse(template))
}

func (h *Handler) testPrompt(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req promptTestRequest
	if !h.bind(c, &req) {
		return
	}
	criteria := make([]ai.RubricCriterion, 0, len(req.Criteria))
	for _, criterion := range req.Criteria {
		criteria = append(criteria, ai.RubricCriterion{
			Code: criterion.Code, Description: criterion.Description, MaxPoints: criterion.MaxPoints,
		})
	}
	result, err := h.service.TestPrompt(c.Request.Context(), actor, id, ai.TestTemplateInput{
		StatementMD: req.StatementMD, ReferenceSolutionMD: req.ReferenceSolutionMD,
		Answer: req.Answer, MaxPoints: req.MaxPoints, Criteria: criteria,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toPromptTestResponse(result))
}

func (h *Handler) listReviews(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	filter := review.ListFilter{Overdue: c.Query("overdue") == "true", Limit: parseLimit(c)}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		value := review.Status(status)
		filter.Status = &value
	}
	if kind := strings.TrimSpace(c.Query("kind")); kind != "" {
		value := review.Kind(kind)
		filter.Kind = &value
	}
	if assignee, ok := optionalUUID(c.Query("assignee_id")); ok {
		filter.AssigneeID = assignee
	}
	items, err := h.service.ListReviews(c.Request.Context(), actor, filter)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toReviewResponses(items)})
}

func (h *Handler) getReview(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	item, err := h.service.GetReview(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toReviewResponse(item))
}

func (h *Handler) assignReview(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	item, err := h.service.AssignReview(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toReviewResponse(item))
}

func (h *Handler) decideReview(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req reviewDecideRequest
	if !h.bind(c, &req) {
		return
	}
	criteria := make([]learning.CriterionAward, 0, len(req.Criteria))
	for _, criterion := range req.Criteria {
		criteria = append(criteria, learning.CriterionAward{Code: criterion.Code, Points: criterion.Points})
	}
	decision, err := h.service.DecideReview(c.Request.Context(), actor, id, req.AwardedPoints, req.Comment, criteria)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"id": decision.ID, "queue_id": decision.QueueID, "awarded_points": decision.AwardedPoints,
		"comment": decision.Comment, "changed_from_ai": decision.ChangedFromAI, "ai_points": decision.AIPoints,
	})
}

func (h *Handler) returnReview(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	item, err := h.service.ReturnReview(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toReviewResponse(item))
}

func (h *Handler) getKesSnapshot(c *gin.Context) {
	examYearID, ok := parseUUID(c.Query("exam_year_id"))
	if !ok {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Укажите учебный год", map[string]string{"exam_year_id": "обязательное поле"})
		return
	}

	view, err := h.content.GetKesSnapshot(c.Request.Context(), examYearID)
	if errors.Is(err, content.ErrNotFound) {
		c.JSON(http.StatusOK, toKesSnapshotResponse(nil))
		return
	}
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toKesSnapshotResponse(view))
}

func (h *Handler) previewKesImport(c *gin.Context) {
	var req kesPreviewRequest
	if !h.bind(c, &req) {
		return
	}
	examYearID, ok := parseUUID(req.ExamYearID)
	if !ok {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Укажите учебный год", map[string]string{"exam_year_id": "обязательное поле"})
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}

	preview, err := h.service.PreviewKesImport(c.Request.Context(), actor, examYearID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toKesPreviewResponse(preview))
}

func (h *Handler) applyKesImport(c *gin.Context) {
	var req kesApplyRequest
	if !h.bind(c, &req) {
		return
	}
	examYearID, ok := parseUUID(req.ExamYearID)
	if !ok {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Укажите учебный год", map[string]string{"exam_year_id": "обязательное поле"})
		return
	}
	sourceHash, err := hex.DecodeString(strings.TrimSpace(req.SourceHash))
	if err != nil || len(sourceHash) == 0 {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Некорректный хеш снимка", map[string]string{"source_hash": "ожидается hex-строка"})
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}

	result, err := h.service.ApplyKesImport(c.Request.Context(), actor, examYearID, sourceHash)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toKesApplyResponse(result))
}

func (h *Handler) previewKesTopicGeneration(c *gin.Context) {
	var req kesTopicGenerationRequest
	if !h.bind(c, &req) {
		return
	}
	examYearID, ok := parseUUID(req.ExamYearID)
	if !ok {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Укажите учебный год", map[string]string{"exam_year_id": "обязательное поле"})
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}

	preview, err := h.service.PreviewKesTopicGeneration(c.Request.Context(), actor, examYearID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toKesTopicGenerationPreviewResponse(preview))
}

func (h *Handler) applyKesTopicGeneration(c *gin.Context) {
	var req kesTopicGenerationRequest
	if !h.bind(c, &req) {
		return
	}
	examYearID, ok := parseUUID(req.ExamYearID)
	if !ok {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Укажите учебный год", map[string]string{"exam_year_id": "обязательное поле"})
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}

	result, err := h.service.ApplyKesTopicGeneration(c.Request.Context(), actor, examYearID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toKesTopicGenerationApplyResponse(result))
}

func (h *Handler) bindKesTopic(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req kesBindTopicRequest
	if !h.bind(c, &req) {
		return
	}
	var topicID *uuid.UUID
	if req.TopicID != nil && strings.TrimSpace(*req.TopicID) != "" {
		parsed, ok := parseUUID(*req.TopicID)
		if !ok {
			httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Некорректная тема", map[string]string{"topic_id": "некорректный идентификатор"})
			return
		}
		topicID = &parsed
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}

	element, err := h.service.BindKesElementTopic(c.Request.Context(), actor, id, topicID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toKesElementResponse(*element, nil))
}

func (h *Handler) listFopDocuments(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	documents, err := h.service.ListFopDocuments(c.Request.Context(), actor)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toFopDocumentResponses(documents)})
}

func (h *Handler) listFopChapters(c *gin.Context) {
	documentID, ok := h.pathID(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	chapters, err := h.service.ListFopChapters(c.Request.Context(), actor, documentID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toFopChapterResponses(chapters)})
}

func (h *Handler) getFopChapterTree(c *gin.Context) {
	documentID, ok := h.pathID(c)
	if !ok {
		return
	}
	chapterCode := strings.TrimSpace(c.Param("code"))
	if chapterCode == "" {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Укажите код главы", map[string]string{"code": "обязательное поле"})
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	tree, err := h.service.GetFopChapterTree(c.Request.Context(), actor, documentID, chapterCode)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toFopChapterTreeResponse(tree))
}

func (h *Handler) updateFopNode(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	fields, ok := h.fopPatch(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	node, err := h.service.UpdateFopNode(c.Request.Context(), actor, id, content.FopNodePatch{Fields: fields})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toFopNodeResponse(*node))
}

func (h *Handler) updateFopTableRow(c *gin.Context) {
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	fields, ok := h.fopPatch(c)
	if !ok {
		return
	}
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	row, err := h.service.UpdateFopTableRow(c.Request.Context(), actor, id, content.FopTableRowPatch{Fields: fields})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toFopTableRowResponse(*row))
}

func (h *Handler) previewFopImport(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	filename, data, ok := h.fopUpload(c)
	if !ok {
		return
	}
	preview, err := h.service.PreviewFopImport(c.Request.Context(), actor, filename, data)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toFopImportPreviewResponse(preview))
}

func (h *Handler) applyFopImport(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	filename, data, ok := h.fopUpload(c)
	if !ok {
		return
	}
	sourceHashValue := strings.TrimSpace(c.PostForm("source_hash"))
	sourceHash, err := hex.DecodeString(sourceHashValue)
	if err != nil || len(sourceHash) == 0 {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Некорректный хеш файла", map[string]string{"source_hash": "ожидается hex-строка"})
		return
	}
	confirmOverwrite := false
	if raw := strings.TrimSpace(c.PostForm("confirm_overwrite")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Некорректный признак подтверждения", map[string]string{"confirm_overwrite": "ожидается true или false"})
			return
		}
		confirmOverwrite = parsed
	}

	result, err := h.service.ApplyFopImport(c.Request.Context(), actor, filename, data, sourceHash, confirmOverwrite)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toFopImportResultResponse(result))
}

func (h *Handler) getKimFopLinks(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	examYearID, ok := parseUUID(c.Query("exam_year_id"))
	if !ok {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Укажите учебный год", map[string]string{"exam_year_id": "обязательное поле"})
		return
	}
	view, err := h.service.GetKimFopLinks(c.Request.Context(), actor, examYearID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toKimFopLinksViewResponse(view))
}

func (h *Handler) previewKimFopLinksImport(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	filename, data, ok := h.kimFopUpload(c)
	if !ok {
		return
	}
	examYearID, ok := parseUUID(c.PostForm("exam_year_id"))
	if !ok {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Укажите учебный год", map[string]string{"exam_year_id": "обязательное поле"})
		return
	}
	preview, err := h.service.PreviewKimFopLinksImport(c.Request.Context(), actor, examYearID, filename, data)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toKimFopPreviewResponse(preview))
}

func (h *Handler) applyKimFopLinksImport(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	filename, data, ok := h.kimFopUpload(c)
	if !ok {
		return
	}
	examYearID, ok := parseUUID(c.PostForm("exam_year_id"))
	if !ok {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Укажите учебный год", map[string]string{"exam_year_id": "обязательное поле"})
		return
	}
	sourceHash, err := hex.DecodeString(strings.TrimSpace(c.PostForm("source_hash")))
	if err != nil || len(sourceHash) == 0 {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Некорректный хеш файла", map[string]string{"source_hash": "ожидается hex-строка"})
		return
	}
	fopDocumentID, ok := parseUUID(c.PostForm("fop_document_id"))
	if !ok {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Укажите редакцию ФОП", map[string]string{"fop_document_id": "обязательное поле"})
		return
	}
	result, err := h.service.ApplyKimFopLinksImport(c.Request.Context(), actor, examYearID, filename, data, sourceHash, fopDocumentID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toKimFopApplyResponse(result))
}

func (h *Handler) fopPatch(c *gin.Context) (map[string]json.RawMessage, bool) {
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	if err != nil {
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей")
		return nil, false
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil || fields == nil {
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей")
		return nil, false
	}

	return fields, true
}

func (h *Handler) fopUpload(c *gin.Context) (string, []byte, bool) {
	return h.uploadJSONFile(c, MaxFopImportBytes, "выберите JSON-файл главы")
}

func (h *Handler) kimFopUpload(c *gin.Context) (string, []byte, bool) {
	return h.uploadJSONFile(c, MaxKimFopImportBytes, "выберите JSON-файл связей")
}

func (h *Handler) uploadJSONFile(c *gin.Context, maxBytes int64, fileHint string) (string, []byte, bool) {
	header, err := c.FormFile("file")
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			httpserver.AbortWithError(c, http.StatusRequestEntityTooLarge, "bad_request", "Файл слишком большой")
			return "", nil, false
		}
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Файл обязателен", map[string]string{"file": fileHint})
		return "", nil, false
	}
	if header.Size <= 0 {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Файл пуст", map[string]string{"file": "файл не должен быть пустым"})
		return "", nil, false
	}
	if header.Size > maxBytes {
		httpserver.AbortWithError(c, http.StatusRequestEntityTooLarge, "bad_request", "Файл слишком большой")
		return "", nil, false
	}
	file, err := header.Open()
	if err != nil {
		h.logger.Error("не удалось открыть загруженный файл", "error", err)
		httpserver.AbortWithError(c, http.StatusInternalServerError, "internal_error", "Внутренняя ошибка")
		return "", nil, false
	}
	defer func() {
		_ = file.Close()
	}()
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		h.logger.Error("не удалось прочитать загруженный файл", "error", err)
		httpserver.AbortWithError(c, http.StatusInternalServerError, "internal_error", "Внутренняя ошибка")
		return "", nil, false
	}
	if int64(len(data)) > maxBytes {
		httpserver.AbortWithError(c, http.StatusRequestEntityTooLarge, "bad_request", "Файл слишком большой")
		return "", nil, false
	}

	return header.Filename, data, true
}

func (h *Handler) writeError(c *gin.Context, err error) {
	var validationErr *content.ValidationError
	var deleteConflict *content.DeleteConflictError
	var codeConflict *content.CodeConflictError
	var fopLinkConflict *content.FopLinkConflictError
	var aiValidationErr *ai.ValidationError
	var aiDeleteConflict *ai.DeleteConflictError
	switch {
	case errors.As(err, &aiDeleteConflict):
		httpserver.AbortWithDetails(c, http.StatusConflict, "conflict", aiDeleteConflict.Message, aiRelatedDetails(aiDeleteConflict.Related))
	case errors.As(err, &deleteConflict):
		httpserver.AbortWithDetails(c, http.StatusConflict, "conflict", deleteConflict.Message, relatedDetails(deleteConflict.Related))
	case errors.As(err, &aiValidationErr):
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", aiValidationErr.Message, map[string]string{aiValidationErr.Field: aiValidationErr.Message})
	case errors.As(err, &codeConflict):
		httpserver.AbortWithFields(c, http.StatusConflict, "conflict", codeConflict.Message, map[string]string{codeConflict.Field: codeConflict.Message})
	case errors.As(err, &fopLinkConflict):
		httpserver.AbortWithFields(c, http.StatusConflict, "conflict", fopLinkConflict.Message, map[string]string{fopLinkConflict.Field: fopLinkConflict.Message})
	case errors.As(err, &validationErr):
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", validationErr.Message, map[string]string{validationErr.Field: validationErr.Message})
	case errors.Is(err, content.ErrConflict):
		httpserver.AbortWithError(c, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, content.ErrNotFound), errors.Is(err, ai.ErrNotFound), errors.Is(err, review.ErrNotFound), errors.Is(err, learning.ErrNotFound):
		httpserver.AbortWithError(c, http.StatusNotFound, "not_found", "Объект не найден")
	case errors.Is(err, ai.ErrImagesUnsupported):
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "images_unsupported", "Модель не поддерживает изображения: включите признак «Поддерживает изображения» у модели и назначьте её операции генерации решения")
	case errors.Is(err, ai.ErrConflict), errors.Is(err, review.ErrConflict):
		httpserver.AbortWithError(c, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, ai.ErrInvalid), errors.Is(err, review.ErrInvalid):
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "validation_failed", err.Error())
	case errors.Is(err, content.ErrInsufficient):
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "validation_failed", err.Error())
	case errors.Is(err, ErrIllustrationFailed):
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "illustration_failed", err.Error())
	case errors.Is(err, ErrDrawingNotFound):
		httpserver.AbortWithError(c, http.StatusNotFound, "not_found", "Рисунок не найден")
	case errors.Is(err, ErrNoTopicCandidates):
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "no_topic_candidates", err.Error())
	case errors.Is(err, ErrEmptyTopicCatalog):
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "empty_topic_catalog", err.Error())
	case errors.Is(err, ErrNoCompatibleTopics):
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "no_compatible_topics", err.Error())
	case errors.Is(err, ErrInvalidTopicSuggestion):
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "invalid_topic_suggestion", err.Error())
	case errors.Is(err, ErrInvalidKimSuggestion):
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "invalid_kim_suggestion", err.Error())
	case errors.Is(err, ErrTopicNotLinkedToKim):
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "topic_not_linked_to_kim", err.Error())
	case errors.Is(err, content.ErrSubtopicGenerationUnavailable):
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "generation_unavailable", "У трека не задан путь к файлу промпта: задайте его в разделе «Треки»")
	case errors.Is(err, content.ErrTheoryGenerationUnavailable):
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "generation_unavailable", "У трека не задан путь к файлу промпта теории: задайте его в разделе «Треки»")
	case errors.Is(err, ai.ErrDisabled):
		httpserver.AbortWithError(c, http.StatusServiceUnavailable, "ai_disabled", err.Error())
	case errors.Is(err, ai.ErrNotConfigured):
		httpserver.AbortWithError(c, http.StatusServiceUnavailable, "ai_not_configured", err.Error())
	case errors.Is(err, ai.ErrTimeout):
		httpserver.AbortWithError(c, http.StatusGatewayTimeout, "ai_timeout", "Модель не ответила за отведённое время: уменьшите промпт или увеличьте AI_TIMEOUT_SECONDS")
	case errors.Is(err, ai.ErrBudgetExhausted):
		httpserver.AbortWithError(c, http.StatusTooManyRequests, "ai_budget_exhausted", err.Error())
	case errors.Is(err, content.ErrKesConfig), errors.Is(err, content.ErrKesSnapshotMissing):
		httpserver.AbortWithError(c, http.StatusUnprocessableEntity, "validation_failed", err.Error())
	case errors.Is(err, content.ErrKesSource):
		httpserver.AbortWithError(c, http.StatusBadGateway, "source_error", err.Error())
	case errors.Is(err, ErrForbidden):
		httpserver.AbortWithError(c, http.StatusForbidden, "forbidden", "Недостаточно прав")
	default:
		h.logger.Error("ошибка административного запроса", "error", err)
		httpserver.AbortWithError(c, http.StatusInternalServerError, "internal_error", "Внутренняя ошибка")
	}
}

func aiRelatedDetails(items []ai.RelatedObject) []httpserver.ErrorDetail {
	details := make([]httpserver.ErrorDetail, 0, len(items))
	for _, item := range items {
		detail := httpserver.ErrorDetail{
			Kind:   item.Kind,
			Filter: item.Name,
			Count:  1,
		}
		if item.ID != uuid.Nil {
			detail.ID = item.ID.String()
		}
		details = append(details, detail)
	}

	return details
}

func relatedDetails(items []content.RelatedObject) []httpserver.ErrorDetail {
	details := make([]httpserver.ErrorDetail, 0, len(items))
	for _, item := range items {
		details = append(details, httpserver.ErrorDetail{
			Kind:   item.Kind,
			Filter: item.Filter,
			ID:     item.ID.String(),
			Count:  item.Count,
		})
	}

	return details
}

func parseUUID(value string) (uuid.UUID, bool) {
	id, err := uuid.Parse(strings.TrimSpace(value))
	if err != nil {
		return uuid.Nil, false
	}

	return id, true
}

func parseCursor(c *gin.Context) uuid.UUID {
	value := strings.TrimSpace(c.Query("cursor"))
	if value == "" {
		return uuid.Nil
	}
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil
	}

	return id
}

func parseTaskChangesLimit(c *gin.Context) int {
	const (
		defaultLimit = 10
		maxLimit     = 100
	)
	value := strings.TrimSpace(c.Query("limit"))
	if value == "" {
		return defaultLimit
	}
	limit, err := strconv.Atoi(value)
	if err != nil || limit <= 0 {
		return defaultLimit
	}
	if limit > maxLimit {
		return maxLimit
	}

	return limit
}

func encodeTaskChangeCursor(cursor content.TaskChangeCursor) string {
	raw := strconv.FormatInt(cursor.CreatedAt.UTC().UnixNano(), 10) + "|" + cursor.ID.String()

	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func parseTaskChangeCursor(c *gin.Context) (*content.TaskChangeCursor, bool) {
	raw := strings.TrimSpace(c.Query("cursor"))
	if raw == "" {
		return nil, true
	}
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"cursor": "некорректный курсор"})
		return nil, false
	}
	parts := strings.Split(string(data), "|")
	if len(parts) != 2 {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"cursor": "некорректный курсор"})
		return nil, false
	}
	nanoseconds, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"cursor": "некорректный курсор"})
		return nil, false
	}
	id, err := uuid.Parse(parts[1])
	if err != nil {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"cursor": "некорректный курсор"})
		return nil, false
	}

	return &content.TaskChangeCursor{CreatedAt: time.Unix(0, nanoseconds).UTC(), ID: id}, true
}

func encodeImportItemCursor(cursor content.ImportItemCursor) string {
	raw := strconv.FormatInt(cursor.UpdatedAt.UTC().UnixNano(), 10) + "|" + cursor.ID.String()

	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func parseImportItemCursor(c *gin.Context) (*content.ImportItemCursor, bool) {
	raw := strings.TrimSpace(c.Query("cursor"))
	if raw == "" {
		return nil, true
	}
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"cursor": "некорректный курсор"})
		return nil, false
	}
	parts := strings.Split(string(data), "|")
	if len(parts) != 2 {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"cursor": "некорректный курсор"})
		return nil, false
	}
	nanoseconds, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"cursor": "некорректный курсор"})
		return nil, false
	}
	id, err := uuid.Parse(parts[1])
	if err != nil {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"cursor": "некорректный курсор"})
		return nil, false
	}

	return &content.ImportItemCursor{UpdatedAt: time.Unix(0, nanoseconds).UTC(), ID: id}, true
}

func nextImportItemCursor(items []content.ImportQueueItem, limit int) any {
	if len(items) == 0 || len(items) < limit {
		return nil
	}
	last := items[len(items)-1]

	return encodeImportItemCursor(content.ImportItemCursor{UpdatedAt: last.UpdatedAt, ID: last.ID})
}

func parseLimit(c *gin.Context) int {
	value := strings.TrimSpace(c.Query("limit"))
	if value == "" {
		return 50
	}
	limit, err := strconv.Atoi(value)
	if err != nil {
		return 50
	}

	return limit
}

func parseIntQuery(c *gin.Context, key string, fallback int) int {
	value := strings.TrimSpace(c.Query(key))
	if value == "" {
		return fallback
	}
	number, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}

	return number
}

func parseStatus(value string) *content.Status {
	status := content.Status(strings.TrimSpace(value))
	if !status.Valid() {
		return nil
	}

	return &status
}

func parseOptionalUUIDField(value *string) (uuid.UUID, bool) {
	if value == nil {
		return uuid.Nil, false
	}
	parsed, ok := optionalUUID(*value)
	if !ok {
		return uuid.Nil, false
	}

	return *parsed, true
}

func optionalUUID(value string) (*uuid.UUID, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, false
	}
	id, err := uuid.Parse(value)
	if err != nil {
		return nil, false
	}

	return &id, true
}

func parseTime(value string) (*time.Time, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, false
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil, false
	}

	return &parsed, true
}

func nextCursor[T any](count, limit int, ids []T) any {
	if count < limit || count == 0 {
		return nil
	}

	return ids[count-1]
}

func examIDs(items []content.Exam) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}

	return ids
}

func examYearIDs(items []content.ExamYear) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}

	return ids
}

func kimNumberIDs(items []content.KimNumber) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}

	return ids
}

func topicIDs(items []content.Topic) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}

	return ids
}

func taskIDs(items []content.Task) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}

	return ids
}

func variantIDs(items []content.Variant) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}

	return ids
}

func userSummaryIDs(items []UserSummary) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}

	return ids
}

func auditIDs(items []AuditEntry) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}

	return ids
}

func rubricIDs(items []content.Rubric) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}

	return ids
}

func (h *Handler) createImportJob(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	var req importJobRequest
	if !h.bind(c, &req) {
		return
	}
	examYearID, ok := h.parseUUIDField(c, "exam_year_id", req.ExamYearID)
	if !ok {
		return
	}
	job, err := h.service.CreateImportJob(c.Request.Context(), actor, content.ImportJobInput{
		Kind:       content.ImportJobKind(strings.TrimSpace(req.Kind)),
		ExamYearID: examYearID,
		Settings: content.ImportJobSettings{
			PageSize:          req.Settings.PageSize,
			DelayMS:           req.Settings.DelayMS,
			MaxAttempts:       req.Settings.MaxAttempts,
			MaxItemsPerDay:    req.Settings.MaxItemsPerDay,
			Concurrency:       req.Settings.Concurrency,
			UseExternalAnswer: req.Settings.UseExternalAnswer,
			SourceBank:        content.ImportBank(strings.ToLower(strings.TrimSpace(req.Settings.SourceBank))),
			ProjectGUID:       strings.TrimSpace(req.Settings.ProjectGUID),
			ListURL:           strings.TrimSpace(req.Settings.ListURL),
			SdamgiaURL:        strings.TrimSpace(req.Settings.SdamgiaURL),
			KesCodes:          req.Settings.KesCodes,
			PageFrom:          req.Settings.PageFrom,
			PageTo:            req.Settings.PageTo,
		},
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toImportJobResponse(job))
}

func (h *Handler) cloneExamYear(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	var req cloneExamYearRequest
	if !h.bind(c, &req) {
		return
	}
	sourceID, ok := h.parseUUIDField(c, "source_exam_year_id", req.SourceExamYearID)
	if !ok {
		return
	}
	targetID, ok := h.parseUUIDField(c, "target_exam_year_id", req.TargetExamYearID)
	if !ok {
		return
	}
	report, err := h.service.CloneExamYear(c.Request.Context(), actor, sourceID, targetID)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toCloneExamYearResponse(report))
}

func (h *Handler) getImportPreset(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	examYearID, ok := h.parseUUIDField(c, "exam_year_id", c.Query("exam_year_id"))
	if !ok {
		return
	}
	preset, err := h.service.GetImportPreset(c.Request.Context(), actor, examYearID)
	if errors.Is(err, content.ErrNotFound) {
		c.JSON(http.StatusOK, importPresetResponse{ExamYearID: examYearID})
		return
	}
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, importPresetResponse{
		ExamYearID:  examYearID,
		SourceBank:  string(preset.SourceBank),
		ProjectGUID: preset.ProjectGUID,
		ListURL:     preset.ListURL,
		SdamgiaURL:  preset.SdamgiaURL,
	})
}

func (h *Handler) listImportJobs(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	filter := content.ImportJobFilter{Cursor: parseCursor(c), Limit: parseLimit(c)}
	if status := parseImportJobStatus(c.Query("status")); status != nil {
		filter.Status = status
	}
	if kind := parseImportJobKind(c.Query("kind")); kind != nil {
		filter.Kind = kind
	}
	if examYearID, ok := optionalUUID(c.Query("exam_year_id")); ok {
		filter.ExamYearID = examYearID
	}
	filter.Unfinished = c.Query("unfinished") == "true"
	jobs, err := h.service.ListImportJobs(c.Request.Context(), actor, filter)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toImportJobResponses(jobs), "next_cursor": nextCursor(len(jobs), filter.Limit, importJobIDs(jobs))})
}

func (h *Handler) getImportJob(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	detail, err := h.service.GetImportJobDetail(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	counts := make(map[string]int, len(detail.Counts))
	for status, count := range detail.Counts {
		counts[string(status)] = count
	}
	reasons := make([]importReasonResponse, 0, len(detail.Reasons))
	for _, reason := range detail.Reasons {
		reasons = append(reasons, importReasonResponse{Reason: reason.Reason, Count: reason.Count})
	}
	c.JSON(http.StatusOK, importJobDetailResponse{
		importJobResponse: toImportJobResponse(detail.Job),
		Counts:            counts,
		Reasons:           reasons,
	})
}

func (h *Handler) startImportJob(c *gin.Context) {
	h.changeImportJob(c, "start")
}

func (h *Handler) pauseImportJob(c *gin.Context) {
	h.changeImportJob(c, "pause")
}

func (h *Handler) resumeImportJob(c *gin.Context) {
	h.changeImportJob(c, "resume")
}

func (h *Handler) cancelImportJob(c *gin.Context) {
	h.changeImportJob(c, "cancel")
}

func (h *Handler) deleteImportJob(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	if err := h.service.DeleteImportJob(c.Request.Context(), actor, id); err != nil {
		h.writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) changeImportJob(c *gin.Context, action string) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var (
		job *content.ImportJob
		err error
	)
	switch action {
	case "start":
		job, err = h.service.StartImportJob(c.Request.Context(), actor, id)
	case "pause":
		job, err = h.service.PauseImportJob(c.Request.Context(), actor, id)
	case "resume":
		job, err = h.service.ResumeImportJob(c.Request.Context(), actor, id)
	default:
		job, err = h.service.CancelImportJob(c.Request.Context(), actor, id)
	}
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toImportJobResponse(job))
}

func (h *Handler) listImportItems(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	jobID, ok := h.pathID(c)
	if !ok {
		return
	}
	cursor, ok := parseImportItemCursor(c)
	if !ok {
		return
	}
	filter := content.ImportItemFilter{
		JobID:      jobID,
		Cursor:     cursor,
		Limit:      parseLimit(c),
		Source:     strings.TrimSpace(c.Query("source")),
		Incomplete: c.Query("incomplete") == "true",
	}
	if status := parseImportItemStatus(c.Query("status")); status != nil {
		filter.Status = status
	}
	if score, ok := parseScore(c.Query("min_score")); ok {
		filter.MinMatchScore = &score
	}
	items, err := h.service.ListImportItems(c.Request.Context(), actor, filter)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toImportItemResponses(items), "next_cursor": nextImportItemCursor(items, filter.Limit)})
}

func (h *Handler) getImportItem(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	card, err := h.service.GetImportItemCard(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	matches := make([]externalMatchResponse, 0, len(card.Matches))
	for _, match := range card.Matches {
		matches = append(matches, toExternalMatchResponse(match, card.External[match.ExternalTaskID]))
	}
	c.JSON(http.StatusOK, importItemCardResponse{Item: toImportItemResponse(card.Item), Matches: matches})
}

func (h *Handler) retryImportItem(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	item, err := h.service.RetryImportItem(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toImportItemResponse(item))
}

func (h *Handler) updateImportItemMapping(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req importItemMappingRequest
	if !h.bind(c, &req) {
		return
	}
	kimNumberID, err := uuid.Parse(strings.TrimSpace(req.KimNumberID))
	if err != nil {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"kim_number_id": "некорректный идентификатор номера КИМ"})
		return
	}
	topicID, err := uuid.Parse(strings.TrimSpace(req.TopicID))
	if err != nil {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"topic_id": "некорректный идентификатор темы"})
		return
	}
	item, err := h.service.UpdateImportItemMapping(c.Request.Context(), actor, id, content.ImportItemMappingInput{
		AnswerType:  strings.TrimSpace(req.AnswerType),
		KimNumberID: kimNumberID,
		TopicID:     &topicID,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toImportItemResponse(item))
}

func (h *Handler) confirmImportItemAnswer(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req importItemConfirmRequest
	if !h.bind(c, &req) {
		return
	}
	item, err := h.service.ConfirmImportItemAnswer(c.Request.Context(), actor, id, req.Answer)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toImportItemResponse(item))
}

func (h *Handler) createImportItemDraft(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	item, err := h.service.CreateTaskDraftFromImportItem(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toImportItemResponse(item))
}

func (h *Handler) decideImportMatch(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req importMatchDecisionRequest
	if !h.bind(c, &req) {
		return
	}
	decision := content.ExternalMatchStatus(strings.TrimSpace(req.Status))
	if decision != content.ExternalMatchAccepted && decision != content.ExternalMatchRejected {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"status": "решение должно быть accepted или rejected"})
		return
	}
	match, err := h.service.DecideImportMatch(c.Request.Context(), actor, id, decision)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toExternalMatchResponse(*match, nil))
}

func parseImportJobStatus(value string) *content.ImportJobStatus {
	status := content.ImportJobStatus(strings.TrimSpace(value))
	if !status.Valid() {
		return nil
	}

	return &status
}

func parseImportJobKind(value string) *content.ImportJobKind {
	kind := content.ImportJobKind(strings.TrimSpace(value))
	if !kind.Valid() {
		return nil
	}

	return &kind
}

func parseImportItemStatus(value string) *content.ImportItemStatus {
	status := content.ImportItemStatus(strings.TrimSpace(value))
	if !status.Valid() {
		return nil
	}

	return &status
}

func parseScore(value string) (float64, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil || parsed < 0 || parsed > 1 {
		return 0, false
	}

	return parsed, true
}

func importJobIDs(items []content.ImportJob) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}

	return ids
}

const aiRequestsPageSize = 100

func (h *Handler) listAIRequests(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	page := parseIntQuery(c, "page", 1)
	if page < 1 {
		page = 1
	}
	filter := ai.RequestFilter{
		Page:     page,
		PageSize: aiRequestsPageSize,
		Kind:     strings.TrimSpace(c.Query("kind")),
	}
	if status := parseAIRequestStatus(c.Query("status")); status != nil {
		filter.Status = status
	}
	if from, ok := parseTime(c.Query("from")); ok {
		filter.From = from
	}
	if to, ok := parseTime(c.Query("to")); ok {
		filter.To = to
	}
	items, total, err := h.service.ListAIRequests(c.Request.Context(), actor, filter)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, aiRequestPageResponse{
		Items: toAIRequestResponses(items), Total: total, Page: page, PageSize: aiRequestsPageSize,
	})
}

func (h *Handler) aiUsageHistory(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	filter := ai.UsageFilter{}
	if from, ok := parseTime(c.Query("from")); ok {
		filter.From = *from
	}
	if to, ok := parseTime(c.Query("to")); ok {
		filter.To = *to
	}
	usage, err := h.service.AIUsageHistory(c.Request.Context(), actor, filter)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toAIUsageResponses(usage)})
}

func parseAIRequestStatus(value string) *ai.RequestStatus {
	status := ai.RequestStatus(strings.TrimSpace(value))
	if !status.Valid() {
		return nil
	}

	return &status
}
