package ai

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/config"
)

func newRoutingService(repo *fakeRepo, cfg config.AIConfig) *Service {
	client := NewClient(ClientOptions{Timeout: time.Second, MaxRetries: 0, HTTPClient: &http.Client{}})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	return NewService(repo, nil, fakeTx{}, clock.New(), client, cfg, logger)
}

func addTestProvider(repo *fakeRepo, name, baseURL, key string, status Status) uuid.UUID {
	id := uuid.Must(uuid.NewV7())
	repo.providers[id] = &Provider{
		ID: id, Name: name, BaseURL: baseURL, HasAPIKey: key != "", Status: status,
	}
	repo.apiKeys[id] = key
	return id
}

func addTestModel(repo *fakeRepo, providerID uuid.UUID, name string, cost float64, status Status) uuid.UUID {
	id := uuid.Must(uuid.NewV7())
	repo.models[id] = &Model{
		ID: id, ProviderID: providerID, DisplayName: name, ModelName: name,
		Temperature: 0.2, MaxTokens: 1000, CostPer1KTokens: cost, Status: status,
	}
	return id
}

func TestResolveModelForOperation(t *testing.T) {
	buildRepo := func(configure func(repo *fakeRepo, standardID, complexID uuid.UUID)) *fakeRepo {
		repo := newFakeRepo()
		repo.resolved = nil
		providerID := addTestProvider(repo, "Провайдер", "https://provider.test/v1", "secret", StatusActive)
		standardID := addTestModel(repo, providerID, "standard-model", 1, StatusActive)
		complexID := addTestModel(repo, providerID, "complex-model", 2, StatusActive)
		for _, role := range RouteRoles() {
			repo.modelRoutes[role] = ModelRoute{Role: role}
		}
		standard := standardID
		repo.modelRoutes[RoleStandard] = ModelRoute{Role: RoleStandard, ModelID: &standard}
		repo.operationRoutes[TemplateCheckExtended] = OperationRoute{Operation: TemplateCheckExtended, Role: RoleComplex}
		configure(repo, standardID, complexID)

		return repo
	}

	tests := []struct {
		name        string
		operation   string
		configure   func(repo *fakeRepo, standardID, complexID uuid.UUID)
		wantModel   string
		wantRole    RouteRole
		wantNotConf bool
	}{
		{
			name:      "обычная операция использует standard",
			operation: TemplateExplainError,
			configure: func(repo *fakeRepo, standardID, complexID uuid.UUID) {
				repo.operationRoutes[TemplateExplainError] = OperationRoute{Operation: TemplateExplainError, Role: RoleStandard}
			},
			wantModel: "standard-model",
			wantRole:  RoleStandard,
		},
		{
			name:      "complex использует свою модель",
			operation: TemplateCheckExtended,
			configure: func(repo *fakeRepo, standardID, complexID uuid.UUID) {
				complex := complexID
				repo.modelRoutes[RoleComplex] = ModelRoute{Role: RoleComplex, ModelID: &complex}
			},
			wantModel: "complex-model",
			wantRole:  RoleComplex,
		},
		{
			name:      "пустая роль complex использует standard",
			operation: TemplateCheckExtended,
			configure: func(repo *fakeRepo, standardID, complexID uuid.UUID) {},
			wantModel: "standard-model",
			wantRole:  RoleStandard,
		},
		{
			name:      "отключённая модель complex использует standard",
			operation: TemplateCheckExtended,
			configure: func(repo *fakeRepo, standardID, complexID uuid.UUID) {
				complex := complexID
				repo.modelRoutes[RoleComplex] = ModelRoute{Role: RoleComplex, ModelID: &complex}
				repo.models[complexID].Status = StatusDisabled
			},
			wantModel: "standard-model",
			wantRole:  RoleStandard,
		},
		{
			name:      "отключённый провайдер complex использует standard",
			operation: TemplateCheckExtended,
			configure: func(repo *fakeRepo, standardID, complexID uuid.UUID) {
				complexProvider := addTestProvider(repo, "Выключенный", "https://off.test/v1", "secret", StatusDisabled)
				disabledModel := addTestModel(repo, complexProvider, "disabled-provider-model", 2, StatusActive)
				repo.modelRoutes[RoleComplex] = ModelRoute{Role: RoleComplex, ModelID: &disabledModel}
			},
			wantModel: "standard-model",
			wantRole:  RoleStandard,
		},
		{
			name:      "роль image без модели использует standard",
			operation: TemplateGenerateIllustration,
			configure: func(repo *fakeRepo, standardID, complexID uuid.UUID) {
				repo.operationRoutes[TemplateGenerateIllustration] = OperationRoute{Operation: TemplateGenerateIllustration, Role: RoleImage}
			},
			wantModel: "standard-model",
			wantRole:  RoleStandard,
		},
		{
			name:      "отсутствие строки операции использует standard",
			operation: TemplateGenerateTheory,
			configure: func(repo *fakeRepo, standardID, complexID uuid.UUID) {},
			wantModel: "standard-model",
			wantRole:  RoleStandard,
		},
		{
			name:      "нет активной модели standard — не настроен",
			operation: TemplateExplainError,
			configure: func(repo *fakeRepo, standardID, complexID uuid.UUID) {
				repo.models[standardID].Status = StatusDisabled
			},
			wantNotConf: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := buildRepo(tt.configure)
			service := newRoutingService(repo, config.AIConfig{Enabled: true})

			resolved, err := service.resolveModel(context.Background(), tt.operation)
			if tt.wantNotConf {
				if !errors.Is(err, ErrNotConfigured) {
					t.Fatalf("ошибка = %v, ожидалась ErrNotConfigured", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ошибка: %v", err)
			}
			if resolved.Model.ModelName != tt.wantModel || resolved.Role != tt.wantRole {
				t.Fatalf("модель = %q/%s, ожидалось %q/%s", resolved.Model.ModelName, resolved.Role, tt.wantModel, tt.wantRole)
			}
		})
	}
}

func TestResolveModelUsesChangedRouteWithoutRestart(t *testing.T) {
	repo := newFakeRepo()
	repo.resolved = nil
	providerID := addTestProvider(repo, "Провайдер", "https://provider.test/v1", "secret", StatusActive)
	standardID := addTestModel(repo, providerID, "standard-model", 1, StatusActive)
	complexID := addTestModel(repo, providerID, "complex-model", 2, StatusActive)
	standard := standardID
	complex := complexID
	repo.modelRoutes[RoleStandard] = ModelRoute{Role: RoleStandard, ModelID: &standard}
	repo.modelRoutes[RoleComplex] = ModelRoute{Role: RoleComplex, ModelID: &complex}
	repo.operationRoutes[TemplateCheckExtended] = OperationRoute{Operation: TemplateCheckExtended, Role: RoleComplex}
	service := newRoutingService(repo, config.AIConfig{Enabled: true})

	first, err := service.resolveModel(context.Background(), TemplateCheckExtended)
	if err != nil || first.Model.ModelName != "complex-model" {
		t.Fatalf("первый резолв = %+v, ошибка = %v", first, err)
	}
	repo.operationRoutes[TemplateCheckExtended] = OperationRoute{Operation: TemplateCheckExtended, Role: RoleStandard}
	second, err := service.resolveModel(context.Background(), TemplateCheckExtended)
	if err != nil || second.Model.ModelName != "standard-model" {
		t.Fatalf("второй резолв = %+v, ошибка = %v", second, err)
	}
}

func TestGenerateTextUsesRoutedModelAndCost(t *testing.T) {
	repo := newFakeRepo()
	repo.resolved = nil
	providerID := addTestProvider(repo, "Провайдер", "https://provider.test/v1", "secret", StatusActive)
	standardID := addTestModel(repo, providerID, "standard-model", 1, StatusActive)
	imageID := addTestModel(repo, providerID, "image-model", 5, StatusActive)
	standard := standardID
	image := imageID
	repo.modelRoutes[RoleStandard] = ModelRoute{Role: RoleStandard, ModelID: &standard}
	repo.modelRoutes[RoleImage] = ModelRoute{Role: RoleImage, ModelID: &image}
	repo.operationRoutes[TemplateGenerateTheory] = OperationRoute{Operation: TemplateGenerateTheory, Role: RoleStandard}
	repo.operationRoutes[TemplateGenerateIllustration] = OperationRoute{Operation: TemplateGenerateIllustration, Role: RoleImage}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":1000,"completion_tokens":500}}`)
	}))
	defer server.Close()
	repo.providers[providerID].BaseURL = server.URL

	service := newRoutingService(repo, config.AIConfig{Enabled: true})
	result, err := service.GenerateText(context.Background(), TemplateGenerateIllustration, "промпт", uuid.Must(uuid.NewV7()))
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if result.Model != "image-model" {
		t.Fatalf("модель результата = %q", result.Model)
	}
	if len(repo.requests) != 1 {
		t.Fatalf("запросов = %d", len(repo.requests))
	}
	request := repo.requests[0]
	if request.Kind != TemplateGenerateIllustration || request.Model != "image-model" {
		t.Fatalf("запись журнала = %+v", request)
	}
	if request.Cost != 7.5 {
		t.Fatalf("стоимость = %v, ожидалось 7.5", request.Cost)
	}
	if repo.usage.Cost != 7.5 {
		t.Fatalf("суточная стоимость = %v", repo.usage.Cost)
	}

	standardResult, err := service.GenerateText(context.Background(), TemplateGenerateTheory, "промпт", uuid.Must(uuid.NewV7()))
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if standardResult.Model != "standard-model" {
		t.Fatalf("модель результата standard = %q", standardResult.Model)
	}
	if len(repo.requests) != 2 {
		t.Fatalf("запросов = %d", len(repo.requests))
	}
	if repo.requests[1].Kind != TemplateGenerateTheory || repo.requests[1].Cost != 1.5 {
		t.Fatalf("запись standard = %+v", repo.requests[1])
	}
	if repo.usage.Cost != 9 {
		t.Fatalf("суточная стоимость после двух моделей = %v, ожидалось 9", repo.usage.Cost)
	}

	// Снимок имени модели сохраняется после удаления модели из каталога.
	delete(repo.models, imageID)
	if repo.requests[0].Model != "image-model" {
		t.Fatalf("снимок модели изменился после удаления: %q", repo.requests[0].Model)
	}
}

func TestGenerateTextNotConfiguredReturnsExplicitError(t *testing.T) {
	repo := newFakeRepo()
	repo.resolved = nil
	service := newRoutingService(repo, config.AIConfig{Enabled: true})

	_, err := service.GenerateText(context.Background(), TemplateGenerateTheory, "промпт", uuid.Must(uuid.NewV7()))
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("ошибка = %v, ожидалась ErrNotConfigured", err)
	}
	if len(repo.requests) != 0 {
		t.Fatal("при ненастроенном маршруте запрос не должен отправляться")
	}
}

func TestTestTemplateUsesCheckExtendedOperation(t *testing.T) {
	repo := newFakeRepo()
	template := activeTemplate()
	repo.templates[template.Code] = template
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, validResponse)
	}))
	defer server.Close()
	service := testService(t, repo, server.URL, config.AIConfig{Enabled: true})

	result, err := service.TestTemplate(context.Background(), template.ID, TestTemplateInput{
		StatementMD: "2+2", ReferenceSolutionMD: "4", Answer: "4", MaxPoints: 2,
		Criteria: []RubricCriterion{{Code: "C1", MaxPoints: 2}},
	})
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if result.Model != "test-model" {
		t.Fatalf("модель результата = %q", result.Model)
	}
	if len(repo.requests) != 1 || repo.requests[0].Kind != TemplateCheckExtended || repo.requests[0].Model != "test-model" {
		t.Fatalf("журнал = %+v", repo.requests)
	}
}

func TestNotConfiguredDegradesLearningScenarios(t *testing.T) {
	repo := newFakeRepo()
	repo.resolved = nil
	repo.templates[TemplateCheckExtended] = activeTemplate()
	repo.templates[TemplateExplainError] = &Template{
		ID: uuid.Must(uuid.NewV7()), Code: TemplateExplainError, Version: 1, Status: TemplateActive,
		SystemPrompt: "system", UserPrompt: "user {{statement}}",
	}
	repo.templates[TemplateForecastComment] = &Template{
		ID: uuid.Must(uuid.NewV7()), Code: TemplateForecastComment, Version: 1, Status: TemplateActive,
		SystemPrompt: "system", UserPrompt: "user {{forecast}}",
	}
	service := newRoutingService(repo, config.AIConfig{Enabled: true})

	result, err := service.CheckExtended(context.Background(), checkInput())
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if !result.Degraded || !result.NeedsHuman || result.DegradeReason != DegradeDisabled {
		t.Fatalf("результат проверки = %+v", result)
	}
	explanation, err := service.ExplainError(context.Background(), ExplainInput{
		UserID: uuid.Must(uuid.NewV7()), StatementMD: "2+2", Answer: "5", CorrectAnswer: "4",
	})
	if err != nil || explanation != "" {
		t.Fatalf("объяснение = %q, ошибка = %v", explanation, err)
	}
	comment, err := service.ForecastComment(context.Background(), ForecastCommentInput{
		ExpectedPrimary: 10, MaxPrimary: 32, IntervalLow: 8, IntervalHigh: 12,
	})
	if err != nil || comment != "" {
		t.Fatalf("комментарий = %q, ошибка = %v", comment, err)
	}
	answer, degraded, err := service.SuggestShortAnswer(context.Background(), "2+2")
	if err != nil || answer != "" || !degraded {
		t.Fatalf("предложение ответа = %q, degraded = %t, ошибка = %v", answer, degraded, err)
	}
	if len(repo.requests) != 0 {
		t.Fatalf("обращений к провайдеру быть не должно: %+v", repo.requests)
	}
}
