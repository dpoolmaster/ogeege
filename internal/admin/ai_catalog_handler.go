package admin

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/shared/httpserver"
)

func (h *Handler) aiCatalogActor(c *gin.Context) (Actor, bool) {
	actor, ok := h.actor(c)
	if !ok {
		return Actor{}, false
	}
	if err := requireAdmin(actor); err != nil {
		h.writeError(c, err)
		return Actor{}, false
	}

	return actor, true
}

func (h *Handler) listAIProviders(c *gin.Context) {
	actor, ok := h.aiCatalogActor(c)
	if !ok {
		return
	}
	items, err := h.service.ListAIProviders(c.Request.Context(), actor)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toAIProviderResponses(items)})
}

func (h *Handler) getAIProvider(c *gin.Context) {
	actor, ok := h.aiCatalogActor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	provider, err := h.service.GetAIProvider(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toAIProviderResponse(provider))
}

func (h *Handler) createAIProvider(c *gin.Context) {
	actor, ok := h.aiCatalogActor(c)
	if !ok {
		return
	}
	var req aiProviderRequest
	if !h.bind(c, &req) {
		return
	}
	provider, err := h.service.CreateAIProvider(c.Request.Context(), actor, ai.ProviderInput{
		Name: req.Name, BaseURL: req.BaseURL, APIKey: req.APIKey,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toAIProviderResponse(provider))
}

func (h *Handler) updateAIProvider(c *gin.Context) {
	actor, ok := h.aiCatalogActor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req aiProviderRequest
	if !h.bind(c, &req) {
		return
	}
	provider, err := h.service.UpdateAIProvider(c.Request.Context(), actor, id, ai.ProviderInput{
		Name: req.Name, BaseURL: req.BaseURL, APIKey: req.APIKey,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toAIProviderResponse(provider))
}

func (h *Handler) setAIProviderStatus(c *gin.Context) {
	actor, ok := h.aiCatalogActor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req aiStatusRequest
	if !h.bind(c, &req) {
		return
	}
	status := ai.Status(strings.TrimSpace(req.Status))
	if !status.Valid() {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Некорректный статус", map[string]string{"status": "неизвестный статус"})
		return
	}
	provider, err := h.service.SetAIProviderStatus(c.Request.Context(), actor, id, status)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toAIProviderResponse(provider))
}

func (h *Handler) deleteAIProvider(c *gin.Context) {
	actor, ok := h.aiCatalogActor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	if err := h.service.DeleteAIProvider(c.Request.Context(), actor, id); err != nil {
		h.writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) listAIModels(c *gin.Context) {
	actor, ok := h.aiCatalogActor(c)
	if !ok {
		return
	}
	items, err := h.service.ListAIModels(c.Request.Context(), actor)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toAIModelResponses(items)})
}

func (h *Handler) getAIModel(c *gin.Context) {
	actor, ok := h.aiCatalogActor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	model, err := h.service.GetAIModel(c.Request.Context(), actor, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toAIModelResponse(model))
}

func (h *Handler) createAIModel(c *gin.Context) {
	actor, ok := h.aiCatalogActor(c)
	if !ok {
		return
	}
	var req aiModelRequest
	if !h.bind(c, &req) {
		return
	}
	providerID, ok := h.parseUUIDField(c, "provider_id", req.ProviderID)
	if !ok {
		return
	}
	model, err := h.service.CreateAIModel(c.Request.Context(), actor, ai.ModelInput{
		ProviderID: providerID, DisplayName: req.DisplayName, ModelName: req.ModelName,
		Temperature: req.Temperature, MaxTokens: req.MaxTokens, CostPer1KTokens: req.CostPer1KTokens,
		SupportsImages: req.SupportsImages,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toAIModelResponse(model))
}

func (h *Handler) updateAIModel(c *gin.Context) {
	actor, ok := h.aiCatalogActor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req aiModelRequest
	if !h.bind(c, &req) {
		return
	}
	providerID, ok := h.parseUUIDField(c, "provider_id", req.ProviderID)
	if !ok {
		return
	}
	model, err := h.service.UpdateAIModel(c.Request.Context(), actor, id, ai.ModelInput{
		ProviderID: providerID, DisplayName: req.DisplayName, ModelName: req.ModelName,
		Temperature: req.Temperature, MaxTokens: req.MaxTokens, CostPer1KTokens: req.CostPer1KTokens,
		SupportsImages: req.SupportsImages,
	})
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toAIModelResponse(model))
}

func (h *Handler) setAIModelStatus(c *gin.Context) {
	actor, ok := h.aiCatalogActor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	var req aiStatusRequest
	if !h.bind(c, &req) {
		return
	}
	status := ai.Status(strings.TrimSpace(req.Status))
	if !status.Valid() {
		httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Некорректный статус", map[string]string{"status": "неизвестный статус"})
		return
	}
	model, err := h.service.SetAIModelStatus(c.Request.Context(), actor, id, status)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, toAIModelResponse(model))
}

func (h *Handler) deleteAIModel(c *gin.Context) {
	actor, ok := h.aiCatalogActor(c)
	if !ok {
		return
	}
	id, ok := h.pathID(c)
	if !ok {
		return
	}
	if err := h.service.DeleteAIModel(c.Request.Context(), actor, id); err != nil {
		h.writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) listAIModelRoutes(c *gin.Context) {
	actor, ok := h.aiCatalogActor(c)
	if !ok {
		return
	}
	routes, err := h.service.ListAIModelRoutes(c.Request.Context(), actor)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toAIModelRouteResponses(routes)})
}

func (h *Handler) saveAIModelRoutes(c *gin.Context) {
	actor, ok := h.aiCatalogActor(c)
	if !ok {
		return
	}
	var req aiModelRoutesRequest
	if !h.bind(c, &req) {
		return
	}
	routes := make([]ai.ModelRoute, 0, len(req.Roles))
	for _, item := range req.Roles {
		var modelID *uuid.UUID
		if item.ModelID != nil && strings.TrimSpace(*item.ModelID) != "" {
			parsed, err := uuid.Parse(strings.TrimSpace(*item.ModelID))
			if err != nil {
				httpserver.AbortWithFields(c, http.StatusUnprocessableEntity, "validation_failed", "Проверьте заполнение полей", map[string]string{"model_id": "некорректный идентификатор"})
				return
			}
			modelID = &parsed
		}
		routes = append(routes, ai.ModelRoute{Role: ai.RouteRole(strings.TrimSpace(item.Role)), ModelID: modelID})
	}
	saved, err := h.service.SaveAIModelRoutes(c.Request.Context(), actor, routes)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toAIModelRouteResponses(saved)})
}

func (h *Handler) listAIOperationRoutes(c *gin.Context) {
	actor, ok := h.aiCatalogActor(c)
	if !ok {
		return
	}
	routes, err := h.service.ListAIOperationRoutes(c.Request.Context(), actor)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": toAIOperationRouteResponses(routes)})
}

func (h *Handler) setAIOperationRoute(c *gin.Context) {
	actor, ok := h.aiCatalogActor(c)
	if !ok {
		return
	}
	var req aiOperationRouteRequest
	if !h.bind(c, &req) {
		return
	}
	route, err := h.service.SetAIOperationRoute(c.Request.Context(), actor, strings.TrimSpace(c.Param("operation")), ai.RouteRole(strings.TrimSpace(req.Role)))
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, aiOperationRouteResponse{Operation: route.Operation, Role: string(route.Role)})
}
