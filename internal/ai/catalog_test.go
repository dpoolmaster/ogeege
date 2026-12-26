package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/config"
	"oge-ege/internal/shared/db"
)

type fakeTx struct{}

func (fakeTx) WithTx(ctx context.Context, fn func(q db.Querier) error) error {
	return fn(nil)
}

func newCatalogService(repo *fakeRepo) *Service {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	return NewService(repo, nil, fakeTx{}, clock.New(), NewClient(ClientOptions{}), config.AIConfig{Enabled: true}, logger)
}

func TestProviderValidation(t *testing.T) {
	tests := []struct {
		name      string
		input     ProviderInput
		wantField string
	}{
		{name: "пустое имя", input: ProviderInput{Name: " ", BaseURL: "https://api.test/v1", APIKey: "secret"}, wantField: "name"},
		{name: "пустой URL", input: ProviderInput{Name: "Провайдер", BaseURL: "", APIKey: "secret"}, wantField: "base_url"},
		{name: "некорректный URL", input: ProviderInput{Name: "Провайдер", BaseURL: "not-a-url", APIKey: "secret"}, wantField: "base_url"},
		{name: "пустой ключ", input: ProviderInput{Name: "Провайдер", BaseURL: "https://api.test/v1", APIKey: " "}, wantField: "api_key"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := newCatalogService(newFakeRepo())
			_, err := service.CreateProvider(context.Background(), tt.input)
			var validation *ValidationError
			if !errors.As(err, &validation) || validation.Field != tt.wantField {
				t.Fatalf("ошибка = %v, ожидалось поле %q", err, tt.wantField)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatalf("ошибка раскрывает ключ: %v", err)
			}
		})
	}
}

func TestUpdateProviderKeepsKeyWhenEmpty(t *testing.T) {
	repo := newFakeRepo()
	service := newCatalogService(repo)
	created, err := service.CreateProvider(context.Background(), ProviderInput{
		Name: "Провайдер", BaseURL: "https://api.test/v1", APIKey: "super-secret-key",
	})
	if err != nil {
		t.Fatalf("создать провайдера: %v", err)
	}
	if !created.HasAPIKey {
		t.Fatal("ожидался признак заданного ключа")
	}
	data, err := json.Marshal(created)
	if err != nil {
		t.Fatalf("сериализовать провайдера: %v", err)
	}
	if strings.Contains(string(data), "super-secret-key") {
		t.Fatalf("ответ содержит ключ: %s", data)
	}

	updated, err := service.UpdateProvider(context.Background(), created.ID, ProviderInput{
		Name: "Новое имя", BaseURL: "https://api.test/v2", APIKey: "",
	})
	if err != nil {
		t.Fatalf("изменить провайдера: %v", err)
	}
	if updated.Name != "Новое имя" || !updated.HasAPIKey {
		t.Fatalf("провайдер = %+v", updated)
	}
	if repo.apiKeys[created.ID] != "super-secret-key" {
		t.Fatalf("ключ изменён: %q", repo.apiKeys[created.ID])
	}

	// Ошибки сервиса не содержат секрет.
	_, err = service.UpdateProvider(context.Background(), created.ID, ProviderInput{
		Name: "", BaseURL: "https://api.test/v2", APIKey: "super-secret-key",
	})
	if err == nil || strings.Contains(err.Error(), "super-secret-key") {
		t.Fatalf("ошибка = %v", err)
	}
}

func TestModelValidation(t *testing.T) {
	repo := newFakeRepo()
	providerID := addTestProvider(repo, "Провайдер", "https://api.test/v1", "secret", StatusActive)
	service := newCatalogService(repo)
	base := ModelInput{
		ProviderID: providerID, DisplayName: "Модель", ModelName: "model-name",
		Temperature: 0.5, MaxTokens: 1000, CostPer1KTokens: 1,
	}

	tests := []struct {
		name      string
		mutate    func(in *ModelInput)
		wantField string
	}{
		{name: "пустое отображаемое имя", mutate: func(in *ModelInput) { in.DisplayName = " " }, wantField: "display_name"},
		{name: "пустое имя модели", mutate: func(in *ModelInput) { in.ModelName = "" }, wantField: "model_name"},
		{name: "отрицательная температура", mutate: func(in *ModelInput) { in.Temperature = -0.1 }, wantField: "temperature"},
		{name: "температура выше двух", mutate: func(in *ModelInput) { in.Temperature = 2.1 }, wantField: "temperature"},
		{name: "нулевой лимит токенов", mutate: func(in *ModelInput) { in.MaxTokens = 0 }, wantField: "max_tokens"},
		{name: "отрицательная стоимость", mutate: func(in *ModelInput) { in.CostPer1KTokens = -1 }, wantField: "cost_per_1k_tokens"},
		{name: "провайдер не найден", mutate: func(in *ModelInput) { in.ProviderID = uuid.Must(uuid.NewV7()) }, wantField: "provider_id"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := base
			tt.mutate(&input)
			_, err := service.CreateModel(context.Background(), input)
			var validation *ValidationError
			if !errors.As(err, &validation) || validation.Field != tt.wantField {
				t.Fatalf("ошибка = %v, ожидалось поле %q", err, tt.wantField)
			}
		})
	}
}

func TestModelSupportsImagesLifecycle(t *testing.T) {
	repo := newFakeRepo()
	providerID := addTestProvider(repo, "Провайдер", "https://api.test/v1", "secret", StatusActive)
	service := newCatalogService(repo)
	input := ModelInput{
		ProviderID: providerID, DisplayName: "Модель", ModelName: "vision-model",
		Temperature: 0.2, MaxTokens: 1000, CostPer1KTokens: 1, SupportsImages: true,
	}

	created, err := service.CreateModel(context.Background(), input)
	if err != nil {
		t.Fatalf("создать модель: %v", err)
	}
	if !created.SupportsImages {
		t.Fatalf("признак изображений не сохранён: %+v", created)
	}
	loaded, err := service.GetModel(context.Background(), created.ID)
	if err != nil || !loaded.SupportsImages {
		t.Fatalf("модель = %+v, ошибка = %v", loaded, err)
	}

	input.SupportsImages = false
	updated, err := service.UpdateModel(context.Background(), created.ID, input)
	if err != nil {
		t.Fatalf("изменить модель: %v", err)
	}
	if updated.SupportsImages {
		t.Fatalf("признак изображений не обновлён: %+v", updated)
	}
	loaded, err = service.GetModel(context.Background(), created.ID)
	if err != nil || loaded.SupportsImages {
		t.Fatalf("модель после обновления = %+v, ошибка = %v", loaded, err)
	}
}

func TestCatalogReferenceIntegrity(t *testing.T) {
	type setup struct {
		repo       *fakeRepo
		providerID uuid.UUID
		modelID    uuid.UUID
	}
	build := func(configure func(repo *fakeRepo, providerID, modelID uuid.UUID)) setup {
		repo := newFakeRepo()
		providerID := addTestProvider(repo, "Провайдер", "https://api.test/v1", "secret", StatusActive)
		modelID := addTestModel(repo, providerID, "Модель", 1, StatusActive)
		configure(repo, providerID, modelID)

		return setup{repo: repo, providerID: providerID, modelID: modelID}
	}

	tests := []struct {
		name     string
		setup    func(repo *fakeRepo, providerID, modelID uuid.UUID)
		action   func(service *Service, s setup) error
		wantErr  bool
		wantKind string
	}{
		{
			name:  "отключение провайдера с активными моделями — конфликт",
			setup: func(*fakeRepo, uuid.UUID, uuid.UUID) {},
			action: func(service *Service, s setup) error {
				_, err := service.SetProviderStatus(context.Background(), s.providerID, StatusDisabled)
				return err
			},
			wantErr: true, wantKind: "model",
		},
		{
			name: "отключение провайдера с моделью в роли — конфликт",
			setup: func(repo *fakeRepo, providerID, modelID uuid.UUID) {
				repo.models[modelID].Status = StatusDisabled
				repo.modelRoutes[RoleStandard] = ModelRoute{Role: RoleStandard, ModelID: &modelID}
			},
			action: func(service *Service, s setup) error {
				_, err := service.SetProviderStatus(context.Background(), s.providerID, StatusDisabled)
				return err
			},
			wantErr: true, wantKind: "role",
		},
		{
			name: "отключение провайдера без моделей — разрешено",
			setup: func(repo *fakeRepo, providerID, modelID uuid.UUID) {
				delete(repo.models, modelID)
			},
			action: func(service *Service, s setup) error {
				_, err := service.SetProviderStatus(context.Background(), s.providerID, StatusDisabled)
				return err
			},
		},
		{
			name: "удаление провайдера с любой моделью — конфликт",
			setup: func(repo *fakeRepo, providerID, modelID uuid.UUID) {
				repo.models[modelID].Status = StatusDisabled
			},
			action: func(service *Service, s setup) error {
				return service.DeleteProvider(context.Background(), s.providerID)
			},
			wantErr: true, wantKind: "model",
		},
		{
			name: "удаление провайдера без моделей — разрешено",
			setup: func(repo *fakeRepo, providerID, modelID uuid.UUID) {
				delete(repo.models, modelID)
			},
			action: func(service *Service, s setup) error {
				return service.DeleteProvider(context.Background(), s.providerID)
			},
		},
		{
			name: "отключение модели в роли — конфликт",
			setup: func(repo *fakeRepo, providerID, modelID uuid.UUID) {
				repo.modelRoutes[RoleStandard] = ModelRoute{Role: RoleStandard, ModelID: &modelID}
			},
			action: func(service *Service, s setup) error {
				_, err := service.SetModelStatus(context.Background(), s.modelID, StatusDisabled)
				return err
			},
			wantErr: true, wantKind: "role",
		},
		{
			name:  "отключение модели без роли — разрешено",
			setup: func(*fakeRepo, uuid.UUID, uuid.UUID) {},
			action: func(service *Service, s setup) error {
				_, err := service.SetModelStatus(context.Background(), s.modelID, StatusDisabled)
				return err
			},
		},
		{
			name: "удаление модели в роли — конфликт",
			setup: func(repo *fakeRepo, providerID, modelID uuid.UUID) {
				repo.modelRoutes[RoleComplex] = ModelRoute{Role: RoleComplex, ModelID: &modelID}
			},
			action: func(service *Service, s setup) error {
				return service.DeleteModel(context.Background(), s.modelID)
			},
			wantErr: true, wantKind: "role",
		},
		{
			name:  "удаление модели без роли — разрешено",
			setup: func(*fakeRepo, uuid.UUID, uuid.UUID) {},
			action: func(service *Service, s setup) error {
				return service.DeleteModel(context.Background(), s.modelID)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := build(tt.setup)
			service := newCatalogService(s.repo)
			err := tt.action(service, s)
			if !tt.wantErr {
				if err != nil {
					t.Fatalf("неожиданная ошибка: %v", err)
				}
				return
			}
			var conflict *DeleteConflictError
			if !errors.As(err, &conflict) || !errors.Is(err, ErrConflict) {
				t.Fatalf("ошибка = %v, ожидался конфликт", err)
			}
			if len(conflict.Related) == 0 || conflict.Related[0].Kind != tt.wantKind {
				t.Fatalf("связанные данные = %+v, ожидался вид %q", conflict.Related, tt.wantKind)
			}
		})
	}
}

func TestSaveModelRoutesValidation(t *testing.T) {
	newRepo := func() (*fakeRepo, uuid.UUID, uuid.UUID, uuid.UUID) {
		repo := newFakeRepo()
		providerID := addTestProvider(repo, "Провайдер", "https://api.test/v1", "secret", StatusActive)
		modelID := addTestModel(repo, providerID, "Модель", 1, StatusActive)
		otherID := addTestModel(repo, providerID, "Другая", 2, StatusActive)
		return repo, providerID, modelID, otherID
	}
	allRoutes := func(modelID *uuid.UUID) []ModelRoute {
		return []ModelRoute{
			{Role: RoleStandard, ModelID: modelID},
			{Role: RoleComplex, ModelID: nil},
			{Role: RoleImage, ModelID: nil},
		}
	}

	t.Run("успешное сохранение", func(t *testing.T) {
		repo, _, modelID, _ := newRepo()
		service := newCatalogService(repo)
		saved, err := service.SaveModelRoutes(context.Background(), allRoutes(&modelID))
		if err != nil {
			t.Fatalf("ошибка: %v", err)
		}
		if len(saved) != 3 || saved[0].ModelID == nil || *saved[0].ModelID != modelID {
			t.Fatalf("маршруты = %+v", saved)
		}
	})

	t.Run("неизвестная роль", func(t *testing.T) {
		repo, _, modelID, _ := newRepo()
		service := newCatalogService(repo)
		routes := allRoutes(&modelID)
		routes[1].Role = "unknown"
		_, err := service.SaveModelRoutes(context.Background(), routes)
		var validation *ValidationError
		if !errors.As(err, &validation) || validation.Field != "role" {
			t.Fatalf("ошибка = %v", err)
		}
	})

	t.Run("повтор роли", func(t *testing.T) {
		repo, _, modelID, _ := newRepo()
		service := newCatalogService(repo)
		routes := allRoutes(&modelID)
		routes[1].Role = RoleStandard
		_, err := service.SaveModelRoutes(context.Background(), routes)
		var validation *ValidationError
		if !errors.As(err, &validation) || validation.Field != "role" {
			t.Fatalf("ошибка = %v", err)
		}
	})

	t.Run("не все роли", func(t *testing.T) {
		repo, _, modelID, _ := newRepo()
		service := newCatalogService(repo)
		_, err := service.SaveModelRoutes(context.Background(), allRoutes(&modelID)[:2])
		var validation *ValidationError
		if !errors.As(err, &validation) || validation.Field != "roles" {
			t.Fatalf("ошибка = %v", err)
		}
	})

	t.Run("отключённая модель", func(t *testing.T) {
		repo, _, modelID, _ := newRepo()
		repo.models[modelID].Status = StatusDisabled
		service := newCatalogService(repo)
		_, err := service.SaveModelRoutes(context.Background(), allRoutes(&modelID))
		var validation *ValidationError
		if !errors.As(err, &validation) || validation.Field != "model_id" {
			t.Fatalf("ошибка = %v", err)
		}
	})

	t.Run("отключённый провайдер модели", func(t *testing.T) {
		repo, providerID, modelID, _ := newRepo()
		repo.providers[providerID].Status = StatusDisabled
		service := newCatalogService(repo)
		_, err := service.SaveModelRoutes(context.Background(), allRoutes(&modelID))
		var validation *ValidationError
		if !errors.As(err, &validation) || validation.Field != "model_id" {
			t.Fatalf("ошибка = %v", err)
		}
	})

	t.Run("модель не найдена", func(t *testing.T) {
		repo, _, _, otherID := newRepo()
		delete(repo.models, otherID)
		service := newCatalogService(repo)
		_, err := service.SaveModelRoutes(context.Background(), allRoutes(&otherID))
		var validation *ValidationError
		if !errors.As(err, &validation) || validation.Field != "model_id" {
			t.Fatalf("ошибка = %v", err)
		}
	})

	t.Run("снятие модели с роли разрешено", func(t *testing.T) {
		repo, _, modelID, _ := newRepo()
		service := newCatalogService(repo)
		if _, err := service.SaveModelRoutes(context.Background(), allRoutes(&modelID)); err != nil {
			t.Fatalf("назначить модель: %v", err)
		}
		saved, err := service.SaveModelRoutes(context.Background(), allRoutes(nil))
		if err != nil {
			t.Fatalf("снять модель: %v", err)
		}
		for _, route := range saved {
			if route.ModelID != nil {
				t.Fatalf("роль не очищена: %+v", route)
			}
		}
	})
}

func TestSetOperationRouteValidation(t *testing.T) {
	repo := newFakeRepo()
	service := newCatalogService(repo)

	tests := []struct {
		name      string
		operation string
		role      RouteRole
		setup     func(repo *fakeRepo)
		wantField string
	}{
		{name: "успех", operation: TemplateCheckExtended, role: RoleStandard},
		{name: "неизвестная операция", operation: "unknown", role: RoleStandard, wantField: "operation"},
		{name: "неизвестная роль", operation: TemplateCheckExtended, role: "unknown", wantField: "role"},
		{
			name: "роль не существует", operation: TemplateCheckExtended, role: RoleComplex, wantField: "role",
			setup: func(repo *fakeRepo) {
				repo.modelRoutes = map[RouteRole]ModelRoute{RoleStandard: {Role: RoleStandard}}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo.modelRoutes = map[RouteRole]ModelRoute{
				RoleStandard: {Role: RoleStandard}, RoleComplex: {Role: RoleComplex}, RoleImage: {Role: RoleImage},
			}
			repo.operationRoutes = map[string]OperationRoute{}
			if tt.setup != nil {
				tt.setup(repo)
			}
			route, err := service.SetOperationRoute(context.Background(), tt.operation, tt.role)
			if tt.wantField != "" {
				var validation *ValidationError
				if !errors.As(err, &validation) || validation.Field != tt.wantField {
					t.Fatalf("ошибка = %v, ожидалось поле %q", err, tt.wantField)
				}
				return
			}
			if err != nil {
				t.Fatalf("ошибка: %v", err)
			}
			if route.Operation != tt.operation || route.Role != tt.role {
				t.Fatalf("назначение = %+v", route)
			}
		})
	}
}

func TestListOperationRoutesDefaultsToStandard(t *testing.T) {
	repo := newFakeRepo()
	service := newCatalogService(repo)
	routes, err := service.ListOperationRoutes(context.Background())
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if len(routes) != len(Operations()) {
		t.Fatalf("операций = %d", len(routes))
	}
	for _, route := range routes {
		if route.Role != RoleStandard {
			t.Fatalf("роль операции %s = %q, ожидалась standard", route.Operation, route.Role)
		}
	}
}
