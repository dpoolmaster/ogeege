package ai

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
)

// ListProviders возвращает провайдеров без ключей доступа.
func (s *Service) ListProviders(ctx context.Context) ([]Provider, error) {
	return s.repo.ListProviders(ctx, s.db)
}

// GetProvider возвращает провайдера без ключа доступа.
func (s *Service) GetProvider(ctx context.Context, id uuid.UUID) (*Provider, error) {
	return s.repo.GetProvider(ctx, s.db, id)
}

// CreateProvider создаёт активного провайдера.
func (s *Service) CreateProvider(ctx context.Context, in ProviderInput) (*Provider, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.BaseURL = strings.TrimSpace(in.BaseURL)
	in.APIKey = strings.TrimSpace(in.APIKey)
	if err := validateProviderFields(in.Name, in.BaseURL); err != nil {
		return nil, err
	}
	if in.APIKey == "" {
		return nil, invalidField("api_key", "ключ доступа обязателен")
	}
	id, err := ids.New()
	if err != nil {
		return nil, fmt.Errorf("создать идентификатор провайдера: %w", err)
	}
	now := s.clock.Now()
	provider := &Provider{
		ID: id, Name: in.Name, BaseURL: in.BaseURL, HasAPIKey: true,
		Status: StatusActive, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.repo.CreateProvider(ctx, s.db, provider, in.APIKey); err != nil {
		return nil, err
	}

	return provider, nil
}

// UpdateProvider изменяет провайдера; пустой ключ сохраняет прежний.
func (s *Service) UpdateProvider(ctx context.Context, id uuid.UUID, in ProviderInput) (*Provider, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.BaseURL = strings.TrimSpace(in.BaseURL)
	in.APIKey = strings.TrimSpace(in.APIKey)
	if err := validateProviderFields(in.Name, in.BaseURL); err != nil {
		return nil, err
	}
	existing, err := s.repo.GetProvider(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	existing.Name = in.Name
	existing.BaseURL = in.BaseURL
	existing.HasAPIKey = existing.HasAPIKey || in.APIKey != ""
	existing.UpdatedAt = s.clock.Now()
	if err := s.repo.UpdateProvider(ctx, s.db, existing, in.APIKey); err != nil {
		return nil, err
	}

	return existing, nil
}

// SetProviderStatus включает или отключает провайдера с проверкой ссылок.
func (s *Service) SetProviderStatus(ctx context.Context, id uuid.UUID, status Status) (*Provider, error) {
	if !status.Valid() {
		return nil, invalidField("status", "неизвестный статус")
	}
	provider, err := s.repo.GetProvider(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	if status == StatusDisabled {
		if err := s.checkProviderDisable(ctx, provider); err != nil {
			return nil, err
		}
	}
	now := s.clock.Now()
	if err := s.repo.SetProviderStatus(ctx, s.db, id, status, now); err != nil {
		return nil, err
	}
	provider.Status = status
	provider.UpdatedAt = now

	return provider, nil
}

// DeleteProvider удаляет провайдера, только если у него нет моделей.
func (s *Service) DeleteProvider(ctx context.Context, id uuid.UUID) error {
	if _, err := s.repo.GetProvider(ctx, s.db, id); err != nil {
		return err
	}
	models, err := s.repo.ListModels(ctx, s.db, &id)
	if err != nil {
		return err
	}
	if len(models) > 0 {
		return &DeleteConflictError{
			Message: "Нельзя удалить провайдера: у него есть модели",
			Related: relatedModels(models),
		}
	}

	return s.repo.DeleteProvider(ctx, s.db, id)
}

func (s *Service) checkProviderDisable(ctx context.Context, provider *Provider) error {
	models, err := s.repo.ListModels(ctx, s.db, &provider.ID)
	if err != nil {
		return err
	}
	var active []Model
	for _, model := range models {
		if model.Status == StatusActive {
			active = append(active, model)
		}
	}
	if len(active) > 0 {
		return &DeleteConflictError{
			Message: "Нельзя отключить провайдера: у него есть активные модели",
			Related: relatedModels(active),
		}
	}
	if len(models) == 0 {
		return nil
	}
	routes, err := s.repo.ListModelRoutes(ctx, s.db)
	if err != nil {
		return err
	}
	usage := relatedModelRoles(routes, models)
	if len(usage) > 0 {
		return &DeleteConflictError{
			Message: "Нельзя отключить провайдера: его модели назначены ролям маршрутов",
			Related: usage,
		}
	}

	return nil
}

// ListModels возвращает модели каталога.
func (s *Service) ListModels(ctx context.Context) ([]Model, error) {
	return s.repo.ListModels(ctx, s.db, nil)
}

// GetModel возвращает модель по идентификатору.
func (s *Service) GetModel(ctx context.Context, id uuid.UUID) (*Model, error) {
	return s.repo.GetModel(ctx, s.db, id)
}

// CreateModel создаёт активную модель провайдера.
func (s *Service) CreateModel(ctx context.Context, in ModelInput) (*Model, error) {
	if err := validateModelFields(in); err != nil {
		return nil, err
	}
	if in.ProviderID == uuid.Nil {
		return nil, invalidField("provider_id", "провайдер обязателен")
	}
	if _, err := s.repo.GetProvider(ctx, s.db, in.ProviderID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, invalidField("provider_id", "провайдер не найден")
		}
		return nil, err
	}
	id, err := ids.New()
	if err != nil {
		return nil, fmt.Errorf("создать идентификатор модели: %w", err)
	}
	now := s.clock.Now()
	model := &Model{
		ID: id, ProviderID: in.ProviderID, DisplayName: strings.TrimSpace(in.DisplayName),
		ModelName: strings.TrimSpace(in.ModelName), Temperature: in.Temperature,
		MaxTokens: in.MaxTokens, CostPer1KTokens: in.CostPer1KTokens,
		SupportsImages: in.SupportsImages,
		Status:         StatusActive, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.repo.CreateModel(ctx, s.db, model); err != nil {
		return nil, err
	}

	return model, nil
}

// UpdateModel изменяет параметры модели.
func (s *Service) UpdateModel(ctx context.Context, id uuid.UUID, in ModelInput) (*Model, error) {
	if err := validateModelFields(in); err != nil {
		return nil, err
	}
	if in.ProviderID == uuid.Nil {
		return nil, invalidField("provider_id", "провайдер обязателен")
	}
	if _, err := s.repo.GetProvider(ctx, s.db, in.ProviderID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, invalidField("provider_id", "провайдер не найден")
		}
		return nil, err
	}
	existing, err := s.repo.GetModel(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	existing.ProviderID = in.ProviderID
	existing.DisplayName = strings.TrimSpace(in.DisplayName)
	existing.ModelName = strings.TrimSpace(in.ModelName)
	existing.Temperature = in.Temperature
	existing.MaxTokens = in.MaxTokens
	existing.CostPer1KTokens = in.CostPer1KTokens
	existing.SupportsImages = in.SupportsImages
	existing.UpdatedAt = s.clock.Now()
	if err := s.repo.UpdateModel(ctx, s.db, existing); err != nil {
		return nil, err
	}

	return existing, nil
}

// SetModelStatus включает или отключает модель с проверкой ролей маршрутов.
func (s *Service) SetModelStatus(ctx context.Context, id uuid.UUID, status Status) (*Model, error) {
	if !status.Valid() {
		return nil, invalidField("status", "неизвестный статус")
	}
	model, err := s.repo.GetModel(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	if status == StatusDisabled {
		if err := s.checkModelUnused(ctx, id, "отключить"); err != nil {
			return nil, err
		}
	}
	now := s.clock.Now()
	if err := s.repo.SetModelStatus(ctx, s.db, id, status, now); err != nil {
		return nil, err
	}
	model.Status = status
	model.UpdatedAt = now

	return model, nil
}

// DeleteModel удаляет модель, только если она не назначена роли маршрута.
func (s *Service) DeleteModel(ctx context.Context, id uuid.UUID) error {
	if _, err := s.repo.GetModel(ctx, s.db, id); err != nil {
		return err
	}
	if err := s.checkModelUnused(ctx, id, "удалить"); err != nil {
		return err
	}

	return s.repo.DeleteModel(ctx, s.db, id)
}

func (s *Service) checkModelUnused(ctx context.Context, id uuid.UUID, action string) error {
	routes, err := s.repo.ListModelRoutes(ctx, s.db)
	if err != nil {
		return err
	}
	var related []RelatedObject
	for _, route := range routes {
		if route.ModelID != nil && *route.ModelID == id {
			related = append(related, RelatedObject{Kind: "role", Name: string(route.Role)})
		}
	}
	if len(related) > 0 {
		return &DeleteConflictError{
			Message: fmt.Sprintf("Нельзя %s модель: она назначена роли маршрута", action),
			Related: related,
		}
	}

	return nil
}

// ListModelRoutes возвращает три роли маршрутов в фиксированном порядке.
func (s *Service) ListModelRoutes(ctx context.Context) ([]ModelRoute, error) {
	routes, err := s.repo.ListModelRoutes(ctx, s.db)
	if err != nil {
		return nil, err
	}
	byRole := make(map[RouteRole]ModelRoute, len(routes))
	for _, route := range routes {
		byRole[route.Role] = route
	}
	result := make([]ModelRoute, 0, len(RouteRoles()))
	for _, role := range RouteRoles() {
		route, ok := byRole[role]
		if !ok {
			route = ModelRoute{Role: role}
		}
		result = append(result, route)
	}

	return result, nil
}

// SaveModelRoutes атомарно сохраняет назначение моделей трём ролям.
func (s *Service) SaveModelRoutes(ctx context.Context, routes []ModelRoute) ([]ModelRoute, error) {
	if len(routes) != len(RouteRoles()) {
		return nil, invalidField("roles", "нужно задать все три роли маршрутов")
	}
	existing, err := s.repo.ListModelRoutes(ctx, s.db)
	if err != nil {
		return nil, err
	}
	knownRoles := make(map[RouteRole]bool, len(existing))
	for _, route := range existing {
		knownRoles[route.Role] = true
	}
	seen := make(map[RouteRole]bool, len(routes))
	normalized := make([]ModelRoute, 0, len(routes))
	for _, route := range routes {
		if !route.Role.Valid() {
			return nil, invalidField("role", fmt.Sprintf("неизвестная роль %q", route.Role))
		}
		if !knownRoles[route.Role] {
			return nil, invalidField("role", fmt.Sprintf("роль %q не найдена", route.Role))
		}
		if seen[route.Role] {
			return nil, invalidField("role", fmt.Sprintf("роль %q повторяется", route.Role))
		}
		seen[route.Role] = true
		if route.ModelID != nil {
			if err := s.validateRoleModel(ctx, *route.ModelID); err != nil {
				return nil, err
			}
		}
		normalized = append(normalized, route)
	}
	for _, role := range RouteRoles() {
		if !seen[role] {
			return nil, invalidField("roles", "нужно задать все три роли маршрутов")
		}
	}
	if s.tx == nil {
		return nil, errors.New("менеджер транзакций не настроен")
	}
	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		for _, route := range normalized {
			if err := s.repo.UpsertModelRoute(ctx, q, route); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}

	return s.ListModelRoutes(ctx)
}

func (s *Service) validateRoleModel(ctx context.Context, modelID uuid.UUID) error {
	model, err := s.repo.GetModel(ctx, s.db, modelID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return invalidField("model_id", "модель не найдена")
		}
		return err
	}
	if model.Status != StatusActive {
		return invalidField("model_id", "нельзя назначить отключённую модель")
	}
	provider, err := s.repo.GetProvider(ctx, s.db, model.ProviderID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return invalidField("model_id", "провайдер модели не найден")
		}
		return err
	}
	if provider.Status != StatusActive {
		return invalidField("model_id", "провайдер модели отключён")
	}

	return nil
}

// ListOperationRoutes возвращает все фиксированные операции с ролями.
func (s *Service) ListOperationRoutes(ctx context.Context) ([]OperationRoute, error) {
	rows, err := s.repo.ListOperationRoutes(ctx, s.db)
	if err != nil {
		return nil, err
	}
	byOperation := make(map[string]RouteRole, len(rows))
	for _, row := range rows {
		byOperation[row.Operation] = row.Role
	}
	result := make([]OperationRoute, 0, len(Operations()))
	for _, operation := range Operations() {
		role, ok := byOperation[operation]
		if !ok {
			role = RoleStandard
		}
		result = append(result, OperationRoute{Operation: operation, Role: role})
	}

	return result, nil
}

// SetOperationRoute назначает роль фиксированной операции AI.
func (s *Service) SetOperationRoute(ctx context.Context, operation string, role RouteRole) (*OperationRoute, error) {
	operation = strings.TrimSpace(operation)
	if !ValidOperation(operation) {
		return nil, invalidField("operation", "неизвестная операция AI")
	}
	if !role.Valid() {
		return nil, invalidField("role", "неизвестная роль маршрута")
	}
	routes, err := s.repo.ListModelRoutes(ctx, s.db)
	if err != nil {
		return nil, err
	}
	found := false
	for _, route := range routes {
		if route.Role == role {
			found = true
			break
		}
	}
	if !found {
		return nil, invalidField("role", "роль маршрута не найдена")
	}
	route := OperationRoute{Operation: operation, Role: role}
	if err := s.repo.UpsertOperationRoute(ctx, s.db, route); err != nil {
		return nil, err
	}

	return &route, nil
}

func validateProviderFields(name, baseURL string) error {
	if name == "" {
		return invalidField("name", "имя провайдера обязательно")
	}
	if baseURL == "" {
		return invalidField("base_url", "базовый URL обязателен")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return invalidField("base_url", "укажите абсолютный URL с http или https")
	}

	return nil
}

func validateModelFields(in ModelInput) error {
	if strings.TrimSpace(in.DisplayName) == "" {
		return invalidField("display_name", "отображаемое имя обязательно")
	}
	if strings.TrimSpace(in.ModelName) == "" {
		return invalidField("model_name", "имя модели обязательно")
	}
	if in.Temperature < 0 || in.Temperature > 2 {
		return invalidField("temperature", "температура должна быть в диапазоне от 0 до 2")
	}
	if in.MaxTokens < 1 || in.MaxTokens > 100000 {
		return invalidField("max_tokens", "лимит токенов должен быть в диапазоне от 1 до 100000")
	}
	if in.CostPer1KTokens < 0 || in.CostPer1KTokens > 1e9 {
		return invalidField("cost_per_1k_tokens", "стоимость должна быть неотрицательным числом")
	}

	return nil
}

func relatedModels(models []Model) []RelatedObject {
	result := make([]RelatedObject, 0, len(models))
	for _, model := range models {
		result = append(result, RelatedObject{Kind: "model", Name: model.DisplayName, ID: model.ID})
	}

	return result
}

func relatedModelRoles(routes []ModelRoute, models []Model) []RelatedObject {
	ids := make(map[uuid.UUID]struct{}, len(models))
	for _, model := range models {
		ids[model.ID] = struct{}{}
	}
	var result []RelatedObject
	for _, route := range routes {
		if route.ModelID == nil {
			continue
		}
		if _, ok := ids[*route.ModelID]; ok {
			result = append(result, RelatedObject{Kind: "role", Name: string(route.Role)})
		}
	}

	return result
}
