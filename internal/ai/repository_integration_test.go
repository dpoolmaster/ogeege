package ai

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

func TestRepositoryIntegration(t *testing.T) {
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL, 0, 2)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(pool.Close)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("начать транзакцию: %v", err)
	}
	defer func() {
		_ = tx.Rollback(context.Background())
	}()

	repo := NewPgRepository()
	now := time.Now().UTC()
	template := &Template{
		ID: uuid.Must(uuid.NewV7()), Code: "it_" + uuid.Must(uuid.NewV7()).String(),
		Version: 1, SystemPrompt: "system", UserPrompt: "user",
		ResponseSchema: json.RawMessage(`{}`), Status: TemplateDraft, CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.CreateTemplate(ctx, tx, template); err != nil {
		t.Fatalf("создать шаблон: %v", err)
	}
	if err := repo.SetTemplateStatus(ctx, tx, template.ID, TemplateActive, now); err != nil {
		t.Fatalf("активировать шаблон: %v", err)
	}
	active, err := repo.GetActiveTemplate(ctx, tx, template.Code, "", "")
	if err != nil || active.ID != template.ID {
		t.Fatalf("активный шаблон = %+v, ошибка = %v", active, err)
	}

	kind := "it_" + uuid.Must(uuid.NewV7()).String()
	request := &Request{
		ID: uuid.Must(uuid.NewV7()), Kind: kind, TemplateID: &template.ID,
		TemplateVersion: 1, Model: "test", Payload: json.RawMessage(`[]`), Status: RequestSuccess,
		CreatedAt: now,
	}
	if err := repo.CreateRequest(ctx, tx, request); err != nil {
		t.Fatalf("создать запрос: %v", err)
	}
	older := &Request{
		ID: uuid.Must(uuid.NewV7()), Kind: kind, Model: "test",
		Payload: json.RawMessage(`[]`), Status: RequestSuccess, CreatedAt: now.Add(-time.Minute),
	}
	if err := repo.CreateRequest(ctx, tx, older); err != nil {
		t.Fatalf("создать старый запрос: %v", err)
	}
	newer := &Request{
		ID: uuid.Must(uuid.NewV7()), Kind: kind, Model: "test",
		Payload: json.RawMessage(`[]`), Status: RequestSuccess, CreatedAt: now.Add(time.Minute),
	}
	if err := repo.CreateRequest(ctx, tx, newer); err != nil {
		t.Fatalf("создать новый запрос: %v", err)
	}
	firstPage, err := repo.ListRequests(ctx, tx, RequestFilter{Kind: kind, Page: 1, PageSize: 2})
	if err != nil {
		t.Fatalf("выбрать первую страницу: %v", err)
	}
	if len(firstPage) != 2 || firstPage[0].ID != newer.ID || firstPage[1].ID != request.ID {
		t.Fatalf("первая страница = %+v", firstPage)
	}
	secondPage, err := repo.ListRequests(ctx, tx, RequestFilter{Kind: kind, Page: 2, PageSize: 2})
	if err != nil {
		t.Fatalf("выбрать вторую страницу: %v", err)
	}
	if len(secondPage) != 1 || secondPage[0].ID != older.ID {
		t.Fatalf("вторая страница = %+v", secondPage)
	}
	total, err := repo.CountRequests(ctx, tx, RequestFilter{Kind: kind})
	if err != nil || total != 3 {
		t.Fatalf("количество запросов = %d, ошибка = %v", total, err)
	}

	answerID := uuid.Must(uuid.NewV7())
	review := &Review{
		ID: uuid.Must(uuid.NewV7()), AnswerID: answerID, RequestID: &request.ID,
		TemplateID: &template.ID, TemplateVersion: 1, Model: "test", Verdict: "correct",
		AwardedPoints: 2, MaxPoints: 2, Confidence: 0.9, Criteria: []CriterionScore{{Code: "C1", Points: 2}},
		CreatedAt: now,
	}
	if err := repo.CreateReview(ctx, tx, review); err != nil {
		t.Fatalf("создать черновик: %v", err)
	}
	loaded, err := repo.GetReviewByAnswer(ctx, tx, answerID)
	if err != nil || loaded.ID != review.ID || len(loaded.Criteria) != 1 {
		t.Fatalf("черновик = %+v, ошибка = %v", loaded, err)
	}

	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	// Статистика накапливается вне транзакции теста, поэтому проверяется
	// приращение, а не абсолютное значение за сутки.
	before, err := repo.GetUsage(ctx, tx, day)
	if err != nil {
		t.Fatalf("прочитать статистику до записи: %v", err)
	}
	if err := repo.UpsertUsage(ctx, tx, day, 10, 5, 0.5, false); err != nil {
		t.Fatalf("обновить статистику: %v", err)
	}
	usage, err := repo.GetUsage(ctx, tx, day)
	if err != nil {
		t.Fatalf("прочитать статистику: %v", err)
	}
	if usage.Requests != before.Requests+1 {
		t.Fatalf("число запросов = %d, ожидалось %d", usage.Requests, before.Requests+1)
	}
	if usage.TokensIn != before.TokensIn+10 || usage.TokensOut != before.TokensOut+5 {
		t.Fatalf("токены = %d/%d, ожидалось %d/%d", usage.TokensIn, usage.TokensOut, before.TokensIn+10, before.TokensOut+5)
	}
	if usage.Cost != before.Cost+0.5 {
		t.Fatalf("стоимость = %v, ожидалось %v", usage.Cost, before.Cost+0.5)
	}

	initialRoutes, err := repo.ListModelRoutes(ctx, tx)
	if err != nil || len(initialRoutes) != 3 {
		t.Fatalf("начальные роли = %+v, ошибка = %v", initialRoutes, err)
	}
	operationRoutes, err := repo.ListOperationRoutes(ctx, tx)
	if err != nil || len(operationRoutes) != len(Operations()) {
		t.Fatalf("начальные операции = %d, ошибка = %v", len(operationRoutes), err)
	}

	provider := &Provider{
		ID: uuid.Must(uuid.NewV7()), Name: "it-provider-" + uuid.Must(uuid.NewV7()).String(),
		BaseURL: "https://api.example.test/v1", Status: StatusActive, CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.CreateProvider(ctx, tx, provider, "integration-secret"); err != nil {
		t.Fatalf("создать провайдера: %v", err)
	}
	loadedProvider, err := repo.GetProvider(ctx, tx, provider.ID)
	if err != nil || !loadedProvider.HasAPIKey {
		t.Fatalf("провайдер = %+v, ошибка = %v", loadedProvider, err)
	}
	providers, err := repo.ListProviders(ctx, tx)
	if err != nil {
		t.Fatalf("список провайдеров: %v", err)
	}
	foundProvider := false
	for _, item := range providers {
		if item.ID == provider.ID {
			foundProvider = true
		}
	}
	if !foundProvider {
		t.Fatalf("провайдер не найден в списке: %+v", providers)
	}

	provider.Name = "it-provider-updated"
	provider.UpdatedAt = now.Add(time.Minute)
	if err := repo.UpdateProvider(ctx, tx, provider, ""); err != nil {
		t.Fatalf("изменить провайдера: %v", err)
	}
	if err := repo.SetProviderStatus(ctx, tx, provider.ID, StatusDisabled, now); err != nil {
		t.Fatalf("отключить провайдера: %v", err)
	}
	if err := repo.SetProviderStatus(ctx, tx, provider.ID, StatusActive, now); err != nil {
		t.Fatalf("включить провайдера: %v", err)
	}

	model := &Model{
		ID: uuid.Must(uuid.NewV7()), ProviderID: provider.ID, DisplayName: "Интеграционная модель",
		ModelName: "it-model", Temperature: 0.3, MaxTokens: 2048, CostPer1KTokens: 1.5,
		SupportsImages: true, Status: StatusActive, CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.CreateModel(ctx, tx, model); err != nil {
		t.Fatalf("создать модель: %v", err)
	}
	loadedModel, err := repo.GetModel(ctx, tx, model.ID)
	if err != nil || loadedModel.ModelName != model.ModelName || loadedModel.CostPer1KTokens != 1.5 {
		t.Fatalf("модель = %+v, ошибка = %v", loadedModel, err)
	}
	models, err := repo.ListModels(ctx, tx, &provider.ID)
	if err != nil || len(models) != 1 {
		t.Fatalf("модели провайдера = %+v, ошибка = %v", models, err)
	}
	model.DisplayName = "Обновлённая модель"
	model.Temperature = 0.7
	model.MaxTokens = 4096
	model.UpdatedAt = now.Add(time.Minute)
	if err := repo.UpdateModel(ctx, tx, model); err != nil {
		t.Fatalf("изменить модель: %v", err)
	}
	if err := repo.SetModelStatus(ctx, tx, model.ID, StatusDisabled, now); err != nil {
		t.Fatalf("отключить модель: %v", err)
	}
	if err := repo.SetModelStatus(ctx, tx, model.ID, StatusActive, now); err != nil {
		t.Fatalf("включить модель: %v", err)
	}

	standardRoute := ModelRoute{Role: RoleStandard, ModelID: &model.ID}
	if err := repo.UpsertModelRoute(ctx, tx, standardRoute); err != nil {
		t.Fatalf("назначить роль standard: %v", err)
	}
	if err := repo.UpsertOperationRoute(ctx, tx, OperationRoute{Operation: TemplateCheckExtended, Role: RoleComplex}); err != nil {
		t.Fatalf("назначить роль операции: %v", err)
	}
	resolved, err := repo.ResolveModelForOperation(ctx, tx, TemplateCheckExtended)
	if err != nil {
		t.Fatalf("выбрать модель: %v", err)
	}
	if resolved.Model.ID != model.ID || resolved.Provider.ID != provider.ID {
		t.Fatalf("выбранная модель = %+v", resolved)
	}
	if resolved.APIKey != "integration-secret" {
		t.Fatalf("ключ после изменения с пустым значением = %q", resolved.APIKey)
	}
	if resolved.Model.Temperature != 0.7 || resolved.Model.MaxTokens != 4096 || !resolved.Model.SupportsImages {
		t.Fatalf("параметры модели = %+v", resolved.Model)
	}

	// Отключённая модель complex должна привести к резервной standard.
	complexModel := &Model{
		ID: uuid.Must(uuid.NewV7()), ProviderID: provider.ID, DisplayName: "Сложная модель",
		ModelName: "it-complex", MaxTokens: 1024, Status: StatusDisabled, CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.CreateModel(ctx, tx, complexModel); err != nil {
		t.Fatalf("создать отключённую модель: %v", err)
	}
	complexRoute := ModelRoute{Role: RoleComplex, ModelID: &complexModel.ID}
	if err := repo.UpsertModelRoute(ctx, tx, complexRoute); err != nil {
		t.Fatalf("назначить роль complex: %v", err)
	}
	resolved, err = repo.ResolveModelForOperation(ctx, tx, TemplateCheckExtended)
	if err != nil || resolved.Model.ID != model.ID || resolved.Role != RoleStandard {
		t.Fatalf("резервная модель = %+v, ошибка = %v", resolved, err)
	}

	// Без активной модели standard резолв сообщает, что AI не настроен.
	if err := repo.UpsertModelRoute(ctx, tx, ModelRoute{Role: RoleStandard}); err != nil {
		t.Fatalf("снять роль standard: %v", err)
	}
	if _, err := repo.ResolveModelForOperation(ctx, tx, TemplateCheckExtended); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("ошибка резолва = %v, ожидалась ErrNotConfigured", err)
	}

	if err := repo.UpsertModelRoute(ctx, tx, ModelRoute{Role: RoleComplex}); err != nil {
		t.Fatalf("снять роль complex: %v", err)
	}
	if err := repo.DeleteModel(ctx, tx, complexModel.ID); err != nil {
		t.Fatalf("удалить модель: %v", err)
	}
	if err := repo.DeleteModel(ctx, tx, model.ID); err != nil {
		t.Fatalf("удалить модель: %v", err)
	}
	if err := repo.DeleteProvider(ctx, tx, provider.ID); err != nil {
		t.Fatalf("удалить провайдера: %v", err)
	}
}
