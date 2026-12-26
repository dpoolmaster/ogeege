package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/auth"
)

type fakeCatalog struct {
	providers map[uuid.UUID]ai.Provider
	models    map[uuid.UUID]ai.Model
	routes    map[ai.RouteRole]ai.ModelRoute
	opRoutes  map[string]ai.OperationRoute

	lastProviderInput ai.ProviderInput
	lastModelInput    ai.ModelInput
	lastRoutes        []ai.ModelRoute

	createProviderErr error
	deleteProviderErr error
	statusProviderErr error
	createModelErr    error
	deleteModelErr    error
	statusModelErr    error
	routesErr         error
	opRouteErr        error
}

func newFakeCatalog() *fakeCatalog {
	routes := make(map[ai.RouteRole]ai.ModelRoute)
	for _, role := range ai.RouteRoles() {
		routes[role] = ai.ModelRoute{Role: role}
	}
	return &fakeCatalog{
		providers: make(map[uuid.UUID]ai.Provider),
		models:    make(map[uuid.UUID]ai.Model),
		routes:    routes,
		opRoutes:  make(map[string]ai.OperationRoute),
	}
}

func (f *fakeCatalog) ListProviders(context.Context) ([]ai.Provider, error) {
	result := make([]ai.Provider, 0, len(f.providers))
	for _, provider := range f.providers {
		result = append(result, provider)
	}
	return result, nil
}
func (f *fakeCatalog) GetProvider(_ context.Context, id uuid.UUID) (*ai.Provider, error) {
	provider, ok := f.providers[id]
	if !ok {
		return nil, ai.ErrNotFound
	}
	return &provider, nil
}
func (f *fakeCatalog) CreateProvider(_ context.Context, in ai.ProviderInput) (*ai.Provider, error) {
	f.lastProviderInput = in
	if f.createProviderErr != nil {
		return nil, f.createProviderErr
	}
	now := time.Now().UTC()
	provider := ai.Provider{
		ID: uuid.Must(uuid.NewV7()), Name: in.Name, BaseURL: in.BaseURL,
		HasAPIKey: in.APIKey != "", Status: ai.StatusActive, CreatedAt: now, UpdatedAt: now,
	}
	f.providers[provider.ID] = provider
	return &provider, nil
}
func (f *fakeCatalog) UpdateProvider(_ context.Context, id uuid.UUID, in ai.ProviderInput) (*ai.Provider, error) {
	f.lastProviderInput = in
	provider, ok := f.providers[id]
	if !ok {
		return nil, ai.ErrNotFound
	}
	provider.Name = in.Name
	provider.BaseURL = in.BaseURL
	provider.HasAPIKey = provider.HasAPIKey || in.APIKey != ""
	provider.UpdatedAt = time.Now().UTC()
	f.providers[id] = provider
	return &provider, nil
}
func (f *fakeCatalog) SetProviderStatus(_ context.Context, id uuid.UUID, status ai.Status) (*ai.Provider, error) {
	if f.statusProviderErr != nil {
		return nil, f.statusProviderErr
	}
	provider, ok := f.providers[id]
	if !ok {
		return nil, ai.ErrNotFound
	}
	provider.Status = status
	f.providers[id] = provider
	return &provider, nil
}
func (f *fakeCatalog) DeleteProvider(_ context.Context, id uuid.UUID) error {
	if f.deleteProviderErr != nil {
		return f.deleteProviderErr
	}
	delete(f.providers, id)
	return nil
}

func (f *fakeCatalog) ListModels(context.Context) ([]ai.Model, error) {
	result := make([]ai.Model, 0, len(f.models))
	for _, model := range f.models {
		result = append(result, model)
	}
	return result, nil
}
func (f *fakeCatalog) GetModel(_ context.Context, id uuid.UUID) (*ai.Model, error) {
	model, ok := f.models[id]
	if !ok {
		return nil, ai.ErrNotFound
	}
	return &model, nil
}
func (f *fakeCatalog) CreateModel(_ context.Context, in ai.ModelInput) (*ai.Model, error) {
	f.lastModelInput = in
	if f.createModelErr != nil {
		return nil, f.createModelErr
	}
	now := time.Now().UTC()
	model := ai.Model{
		ID: uuid.Must(uuid.NewV7()), ProviderID: in.ProviderID, DisplayName: in.DisplayName,
		ModelName: in.ModelName, Temperature: in.Temperature, MaxTokens: in.MaxTokens,
		CostPer1KTokens: in.CostPer1KTokens, SupportsImages: in.SupportsImages,
		Status: ai.StatusActive, CreatedAt: now, UpdatedAt: now,
	}
	f.models[model.ID] = model
	return &model, nil
}
func (f *fakeCatalog) UpdateModel(_ context.Context, id uuid.UUID, in ai.ModelInput) (*ai.Model, error) {
	f.lastModelInput = in
	model, ok := f.models[id]
	if !ok {
		return nil, ai.ErrNotFound
	}
	model.ProviderID = in.ProviderID
	model.DisplayName = in.DisplayName
	model.ModelName = in.ModelName
	model.Temperature = in.Temperature
	model.MaxTokens = in.MaxTokens
	model.CostPer1KTokens = in.CostPer1KTokens
	model.SupportsImages = in.SupportsImages
	model.UpdatedAt = time.Now().UTC()
	f.models[id] = model
	return &model, nil
}
func (f *fakeCatalog) SetModelStatus(_ context.Context, id uuid.UUID, status ai.Status) (*ai.Model, error) {
	if f.statusModelErr != nil {
		return nil, f.statusModelErr
	}
	model, ok := f.models[id]
	if !ok {
		return nil, ai.ErrNotFound
	}
	model.Status = status
	f.models[id] = model
	return &model, nil
}
func (f *fakeCatalog) DeleteModel(_ context.Context, id uuid.UUID) error {
	if f.deleteModelErr != nil {
		return f.deleteModelErr
	}
	delete(f.models, id)
	return nil
}

func (f *fakeCatalog) ListModelRoutes(_ context.Context) ([]ai.ModelRoute, error) {
	if f.routesErr != nil {
		return nil, f.routesErr
	}
	result := make([]ai.ModelRoute, 0, len(ai.RouteRoles()))
	for _, role := range ai.RouteRoles() {
		result = append(result, f.routes[role])
	}
	return result, nil
}
func (f *fakeCatalog) SaveModelRoutes(_ context.Context, routes []ai.ModelRoute) ([]ai.ModelRoute, error) {
	f.lastRoutes = append([]ai.ModelRoute(nil), routes...)
	for _, route := range routes {
		f.routes[route.Role] = route
	}
	return f.ListModelRoutes(context.Background())
}
func (f *fakeCatalog) ListOperationRoutes(_ context.Context) ([]ai.OperationRoute, error) {
	result := make([]ai.OperationRoute, 0, len(ai.Operations()))
	for _, operation := range ai.Operations() {
		route, ok := f.opRoutes[operation]
		if !ok {
			route = ai.OperationRoute{Operation: operation, Role: ai.RoleStandard}
		}
		result = append(result, route)
	}
	return result, nil
}
func (f *fakeCatalog) SetOperationRoute(_ context.Context, operation string, role ai.RouteRole) (*ai.OperationRoute, error) {
	if f.opRouteErr != nil {
		return nil, f.opRouteErr
	}
	route := ai.OperationRoute{Operation: operation, Role: role}
	f.opRoutes[operation] = route
	return &route, nil
}

func TestAICatalogAccess(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}

	requests := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/admin/ai/providers", ""},
		{http.MethodPost, "/api/admin/ai/providers", `{"name":"П","base_url":"https://api.test/v1","api_key":"secret"}`},
		{http.MethodGet, "/api/admin/ai/models", ""},
		{http.MethodPost, "/api/admin/ai/models", `{"provider_id":"` + uuid.Must(uuid.NewV7()).String() + `","display_name":"М","model_name":"m","max_tokens":100}`},
		{http.MethodGet, "/api/admin/ai/model-routes", ""},
		{http.MethodPut, "/api/admin/ai/model-routes", `{"roles":[]}`},
		{http.MethodGet, "/api/admin/ai/operation-routes", ""},
		{http.MethodPut, "/api/admin/ai/operation-routes/check_extended_answer", `{"role":"standard"}`},
	}

	for _, user := range []*auth.User{methodist, student} {
		for _, request := range requests {
			t.Run(string(user.Role)+" "+request.method+" "+request.path, func(t *testing.T) {
				catalog := newFakeCatalog()
				repo := &fakeAuditRepo{}
				service := newAdminService(&fakeContent{}, newFakeUsers(), repo)
				service.SetAICatalog(catalog)
				router := newAdminRouter(user, &fakeContent{}, service)

				rec := perform(t, router, request.method, request.path, request.body)
				if rec.Code != http.StatusForbidden {
					t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
				}
				if strings.Contains(rec.Body.String(), "secret") || strings.Contains(rec.Body.String(), "api_key") {
					t.Fatalf("ответ раскрывает настройки: %s", rec.Body.String())
				}
				if len(repo.entries) != 0 {
					t.Fatalf("неуспешный запрос записал аудит: %+v", repo.entries)
				}
			})
		}
	}
}

func TestAICatalogProviderAndModelLifecycle(t *testing.T) {
	admin := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "admin@example.ru", Role: auth.RoleAdmin, Status: auth.StatusActive}
	catalog := newFakeCatalog()
	repo := &fakeAuditRepo{}
	service := newAdminService(&fakeContent{}, newFakeUsers(), repo)
	service.SetAICatalog(catalog)
	router := newAdminRouter(admin, &fakeContent{}, service)

	rec := perform(t, router, http.MethodPost, "/api/admin/ai/providers",
		`{"name":"Провайдер","base_url":"https://api.test/v1","api_key":"provider-secret"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "provider-secret") || !strings.Contains(rec.Body.String(), `"has_api_key":true`) {
		t.Fatalf("ответ провайдера = %s", rec.Body.String())
	}
	var provider aiProviderResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &provider); err != nil {
		t.Fatalf("ответ не JSON: %v", err)
	}

	rec = perform(t, router, http.MethodPatch, "/api/admin/ai/providers/"+provider.ID.String(),
		`{"name":"Новое имя","base_url":"https://api.test/v2","api_key":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	if catalog.lastProviderInput.APIKey != "" {
		t.Fatalf("пустой ключ не передан: %+v", catalog.lastProviderInput)
	}
	if !strings.Contains(rec.Body.String(), `"has_api_key":true`) {
		t.Fatalf("признак ключа потерян: %s", rec.Body.String())
	}

	rec = perform(t, router, http.MethodPost, "/api/admin/ai/providers/"+provider.ID.String()+"/status", `{"status":"disabled"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}

	rec = perform(t, router, http.MethodPost, "/api/admin/ai/models",
		`{"provider_id":"`+provider.ID.String()+`","display_name":"Модель","model_name":"model-v1","temperature":0.4,"max_tokens":2048,"cost_per_1k_tokens":1.5,"supports_images":true}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var model aiModelResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &model); err != nil {
		t.Fatalf("ответ не JSON: %v", err)
	}
	if model.ProviderID != provider.ID || model.ModelName != "model-v1" || model.MaxTokens != 2048 || !model.SupportsImages {
		t.Fatalf("модель = %+v", model)
	}
	if catalog.lastModelInput.ProviderID != provider.ID || !catalog.lastModelInput.SupportsImages {
		t.Fatalf("данные модели не переданы: %+v", catalog.lastModelInput)
	}
	rec = perform(t, router, http.MethodPatch, "/api/admin/ai/models/"+model.ID.String(),
		`{"provider_id":"`+provider.ID.String()+`","display_name":"Модель","model_name":"model-v1","temperature":0.4,"max_tokens":2048,"cost_per_1k_tokens":1.5,"supports_images":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	if catalog.lastModelInput.SupportsImages {
		t.Fatalf("признак изображений не обновлён: %+v", catalog.lastModelInput)
	}
	if !strings.Contains(rec.Body.String(), `"supports_images":false`) {
		t.Fatalf("признак изображений не возвращён: %s", rec.Body.String())
	}

	rec = perform(t, router, http.MethodPut, "/api/admin/ai/model-routes",
		`{"roles":[{"role":"standard","model_id":"`+model.ID.String()+`"},{"role":"complex","model_id":null},{"role":"image","model_id":null}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	if len(catalog.lastRoutes) != 3 || catalog.lastRoutes[0].ModelID == nil || *catalog.lastRoutes[0].ModelID != model.ID {
		t.Fatalf("маршруты = %+v", catalog.lastRoutes)
	}

	rec = perform(t, router, http.MethodPut, "/api/admin/ai/operation-routes/check_extended_answer", `{"role":"standard"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}

	// Аудит содержит все изменения и не содержит ключ.
	found := map[string]bool{}
	for _, entry := range repo.entries {
		found[entry.Entity+":"+entry.Action] = true
		if strings.Contains(string(entry.Before), "provider-secret") || strings.Contains(string(entry.After), "provider-secret") {
			t.Fatalf("аудит содержит ключ: %+v", entry)
		}
	}
	for _, key := range []string{
		"ai_provider:create", "ai_provider:update", "ai_provider:update_status",
		"ai_model:create", "ai_model_routes:save_routes", "ai_operation_route:set_role",
	} {
		if !found[key] {
			t.Fatalf("нет записи аудита %s: %+v", key, repo.entries)
		}
	}

	rec = perform(t, router, http.MethodDelete, "/api/admin/ai/models/"+model.ID.String(), "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	rec = perform(t, router, http.MethodDelete, "/api/admin/ai/providers/"+provider.ID.String(), "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
}

func TestAICatalogValidationAndConflict(t *testing.T) {
	admin := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "admin@example.ru", Role: auth.RoleAdmin, Status: auth.StatusActive}

	t.Run("ошибка валидации поля", func(t *testing.T) {
		catalog := newFakeCatalog()
		catalog.createModelErr = &ai.ValidationError{Field: "temperature", Message: "температура должна быть в диапазоне от 0 до 2"}
		service := newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{})
		service.SetAICatalog(catalog)
		router := newAdminRouter(admin, &fakeContent{}, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/ai/models",
			`{"provider_id":"`+uuid.Must(uuid.NewV7()).String()+`","display_name":"М","model_name":"m","temperature":-1,"max_tokens":100,"cost_per_1k_tokens":0}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Error struct {
				Fields map[string]string `json:"fields"`
			} `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.Error.Fields["temperature"] == "" {
			t.Fatalf("ошибка поля не указана: %s", rec.Body.String())
		}
	})

	t.Run("конфликт удаления провайдера", func(t *testing.T) {
		catalog := newFakeCatalog()
		repo := &fakeAuditRepo{}
		modelID := uuid.Must(uuid.NewV7())
		providerID := uuid.Must(uuid.NewV7())
		catalog.providers[providerID] = ai.Provider{ID: providerID, Name: "П", Status: ai.StatusActive}
		catalog.deleteProviderErr = &ai.DeleteConflictError{
			Message: "Нельзя удалить провайдера: у него есть модели",
			Related: []ai.RelatedObject{{Kind: "model", Name: "Модель", ID: modelID}},
		}
		service := newAdminService(&fakeContent{}, newFakeUsers(), repo)
		service.SetAICatalog(catalog)
		router := newAdminRouter(admin, &fakeContent{}, service)

		rec := perform(t, router, http.MethodDelete, "/api/admin/ai/providers/"+providerID.String(), "")
		if rec.Code != http.StatusConflict {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Error struct {
				Details []struct {
					Kind string `json:"kind"`
					ID   string `json:"id"`
				} `json:"details"`
			} `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if len(body.Error.Details) != 1 || body.Error.Details[0].Kind != "model" || body.Error.Details[0].ID != modelID.String() {
			t.Fatalf("детали конфликта = %+v", body.Error.Details)
		}
		if len(repo.entries) != 0 {
			t.Fatalf("конфликт не должен писать аудит: %+v", repo.entries)
		}
	})

	t.Run("конфликт отключения модели в роли", func(t *testing.T) {
		catalog := newFakeCatalog()
		modelID := uuid.Must(uuid.NewV7())
		catalog.models[modelID] = ai.Model{ID: modelID, DisplayName: "М", Status: ai.StatusActive}
		catalog.statusModelErr = &ai.DeleteConflictError{
			Message: "Нельзя отключить модель: она назначена роли маршрута",
			Related: []ai.RelatedObject{{Kind: "role", Name: "standard"}},
		}
		service := newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{})
		service.SetAICatalog(catalog)
		router := newAdminRouter(admin, &fakeContent{}, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/ai/models/"+modelID.String()+"/status", `{"status":"disabled"}`)
		if rec.Code != http.StatusConflict {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"filter":"standard"`) {
			t.Fatalf("роль не указана в деталях: %s", rec.Body.String())
		}
	})

	t.Run("некорректный идентификатор модели в маршрутах", func(t *testing.T) {
		catalog := newFakeCatalog()
		service := newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{})
		service.SetAICatalog(catalog)
		router := newAdminRouter(admin, &fakeContent{}, service)

		rec := perform(t, router, http.MethodPut, "/api/admin/ai/model-routes",
			`{"roles":[{"role":"standard","model_id":"bad"}]}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"model_id"`) {
			t.Fatalf("поле не указано: %s", rec.Body.String())
		}
	})
}
