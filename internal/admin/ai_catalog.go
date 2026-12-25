package admin

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
)

func (s *Service) requireCatalog(actor Actor) (AICatalog, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	if s.catalog == nil {
		return nil, errors.New("управление моделями AI не настроено")
	}

	return s.catalog, nil
}

// ListAIProviders возвращает провайдеров без ключей доступа.
func (s *Service) ListAIProviders(ctx context.Context, actor Actor) ([]ai.Provider, error) {
	catalog, err := s.requireCatalog(actor)
	if err != nil {
		return nil, err
	}

	return catalog.ListProviders(ctx)
}

// GetAIProvider возвращает провайдера без ключа доступа.
func (s *Service) GetAIProvider(ctx context.Context, actor Actor, id uuid.UUID) (*ai.Provider, error) {
	catalog, err := s.requireCatalog(actor)
	if err != nil {
		return nil, err
	}

	return catalog.GetProvider(ctx, id)
}

// CreateAIProvider создаёт провайдера и пишет аудит без ключа.
func (s *Service) CreateAIProvider(ctx context.Context, actor Actor, in ai.ProviderInput) (*ai.Provider, error) {
	catalog, err := s.requireCatalog(actor)
	if err != nil {
		return nil, err
	}
	provider, err := catalog.CreateProvider(ctx, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "create", "ai_provider", &provider.ID, nil, provider)

	return provider, nil
}

// UpdateAIProvider изменяет провайдера и пишет аудит без ключа.
func (s *Service) UpdateAIProvider(ctx context.Context, actor Actor, id uuid.UUID, in ai.ProviderInput) (*ai.Provider, error) {
	catalog, err := s.requireCatalog(actor)
	if err != nil {
		return nil, err
	}
	before, err := catalog.GetProvider(ctx, id)
	if err != nil {
		return nil, err
	}
	provider, err := catalog.UpdateProvider(ctx, id, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "update", "ai_provider", &id, before, provider)

	return provider, nil
}

// SetAIProviderStatus включает или отключает провайдера и пишет аудит.
func (s *Service) SetAIProviderStatus(ctx context.Context, actor Actor, id uuid.UUID, status ai.Status) (*ai.Provider, error) {
	catalog, err := s.requireCatalog(actor)
	if err != nil {
		return nil, err
	}
	before, err := catalog.GetProvider(ctx, id)
	if err != nil {
		return nil, err
	}
	provider, err := catalog.SetProviderStatus(ctx, id, status)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "update_status", "ai_provider", &id, before, provider)

	return provider, nil
}

// DeleteAIProvider удаляет провайдера и пишет аудит.
func (s *Service) DeleteAIProvider(ctx context.Context, actor Actor, id uuid.UUID) error {
	catalog, err := s.requireCatalog(actor)
	if err != nil {
		return err
	}
	before, err := catalog.GetProvider(ctx, id)
	if err != nil {
		return err
	}
	if err := catalog.DeleteProvider(ctx, id); err != nil {
		return err
	}
	s.recordAudit(ctx, actor, "delete", "ai_provider", &id, before, nil)

	return nil
}

// ListAIModels возвращает модели каталога.
func (s *Service) ListAIModels(ctx context.Context, actor Actor) ([]ai.Model, error) {
	catalog, err := s.requireCatalog(actor)
	if err != nil {
		return nil, err
	}

	return catalog.ListModels(ctx)
}

// GetAIModel возвращает модель по идентификатору.
func (s *Service) GetAIModel(ctx context.Context, actor Actor, id uuid.UUID) (*ai.Model, error) {
	catalog, err := s.requireCatalog(actor)
	if err != nil {
		return nil, err
	}

	return catalog.GetModel(ctx, id)
}

// CreateAIModel создаёт модель и пишет аудит.
func (s *Service) CreateAIModel(ctx context.Context, actor Actor, in ai.ModelInput) (*ai.Model, error) {
	catalog, err := s.requireCatalog(actor)
	if err != nil {
		return nil, err
	}
	model, err := catalog.CreateModel(ctx, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "create", "ai_model", &model.ID, nil, model)

	return model, nil
}

// UpdateAIModel изменяет модель и пишет аудит.
func (s *Service) UpdateAIModel(ctx context.Context, actor Actor, id uuid.UUID, in ai.ModelInput) (*ai.Model, error) {
	catalog, err := s.requireCatalog(actor)
	if err != nil {
		return nil, err
	}
	before, err := catalog.GetModel(ctx, id)
	if err != nil {
		return nil, err
	}
	model, err := catalog.UpdateModel(ctx, id, in)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "update", "ai_model", &id, before, model)

	return model, nil
}

// SetAIModelStatus включает или отключает модель и пишет аудит.
func (s *Service) SetAIModelStatus(ctx context.Context, actor Actor, id uuid.UUID, status ai.Status) (*ai.Model, error) {
	catalog, err := s.requireCatalog(actor)
	if err != nil {
		return nil, err
	}
	before, err := catalog.GetModel(ctx, id)
	if err != nil {
		return nil, err
	}
	model, err := catalog.SetModelStatus(ctx, id, status)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "update_status", "ai_model", &id, before, model)

	return model, nil
}

// DeleteAIModel удаляет модель и пишет аудит.
func (s *Service) DeleteAIModel(ctx context.Context, actor Actor, id uuid.UUID) error {
	catalog, err := s.requireCatalog(actor)
	if err != nil {
		return err
	}
	before, err := catalog.GetModel(ctx, id)
	if err != nil {
		return err
	}
	if err := catalog.DeleteModel(ctx, id); err != nil {
		return err
	}
	s.recordAudit(ctx, actor, "delete", "ai_model", &id, before, nil)

	return nil
}

// ListAIModelRoutes возвращает роли маршрутов.
func (s *Service) ListAIModelRoutes(ctx context.Context, actor Actor) ([]ai.ModelRoute, error) {
	catalog, err := s.requireCatalog(actor)
	if err != nil {
		return nil, err
	}

	return catalog.ListModelRoutes(ctx)
}

// SaveAIModelRoutes атомарно сохраняет роли маршрутов и пишет аудит.
func (s *Service) SaveAIModelRoutes(ctx context.Context, actor Actor, routes []ai.ModelRoute) ([]ai.ModelRoute, error) {
	catalog, err := s.requireCatalog(actor)
	if err != nil {
		return nil, err
	}
	before, err := catalog.ListModelRoutes(ctx)
	if err != nil {
		return nil, err
	}
	saved, err := catalog.SaveModelRoutes(ctx, routes)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "save_routes", "ai_model_routes", nil, before, saved)

	return saved, nil
}

// ListAIOperationRoutes возвращает назначение ролей операциям.
func (s *Service) ListAIOperationRoutes(ctx context.Context, actor Actor) ([]ai.OperationRoute, error) {
	catalog, err := s.requireCatalog(actor)
	if err != nil {
		return nil, err
	}

	return catalog.ListOperationRoutes(ctx)
}

// SetAIOperationRoute меняет роль операции и пишет аудит.
func (s *Service) SetAIOperationRoute(ctx context.Context, actor Actor, operation string, role ai.RouteRole) (*ai.OperationRoute, error) {
	catalog, err := s.requireCatalog(actor)
	if err != nil {
		return nil, err
	}
	routes, err := catalog.ListOperationRoutes(ctx)
	if err != nil {
		return nil, err
	}
	var before *ai.OperationRoute
	for _, route := range routes {
		if route.Operation == operation {
			copyRoute := route
			before = &copyRoute
			break
		}
	}
	route, err := catalog.SetOperationRoute(ctx, operation, role)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, "set_role", "ai_operation_route", nil, before, route)

	return route, nil
}
