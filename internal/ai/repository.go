package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"oge-ege/internal/shared/db"
)

// Repository описывает доступ к таблицам схемы ai.
type Repository interface {
	CreateTemplate(ctx context.Context, q db.Querier, template *Template) error
	GetTemplate(ctx context.Context, q db.Querier, id uuid.UUID) (*Template, error)
	GetActiveTemplate(ctx context.Context, q db.Querier, code, subject, answerKind string) (*Template, error)
	ListTemplates(ctx context.Context, q db.Querier, filter TemplateFilter) ([]Template, error)
	ArchiveActiveTemplates(ctx context.Context, q db.Querier, code string, now time.Time) error
	SetTemplateStatus(ctx context.Context, q db.Querier, id uuid.UUID, status TemplateStatus, now time.Time) error
	LatestTemplateVersion(ctx context.Context, q db.Querier, code string) (int, error)

	CreateRequest(ctx context.Context, q db.Querier, request *Request) error
	ListRequests(ctx context.Context, q db.Querier, filter RequestFilter) ([]Request, error)
	CountRequests(ctx context.Context, q db.Querier, filter RequestFilter) (int, error)
	CreateReview(ctx context.Context, q db.Querier, review *Review) error
	GetReviewByAnswer(ctx context.Context, q db.Querier, answerID uuid.UUID) (*Review, error)
	GetReview(ctx context.Context, q db.Querier, id uuid.UUID) (*Review, error)

	UpsertUsage(ctx context.Context, q db.Querier, day time.Time, tokensIn, tokensOut int, cost float64, failed bool) error
	GetUsage(ctx context.Context, q db.Querier, day time.Time) (*UsageDaily, error)
	ListUsage(ctx context.Context, q db.Querier, filter UsageFilter) ([]UsageDaily, error)

	CreateProvider(ctx context.Context, q db.Querier, provider *Provider, apiKey string) error
	GetProvider(ctx context.Context, q db.Querier, id uuid.UUID) (*Provider, error)
	ListProviders(ctx context.Context, q db.Querier) ([]Provider, error)
	UpdateProvider(ctx context.Context, q db.Querier, provider *Provider, apiKey string) error
	SetProviderStatus(ctx context.Context, q db.Querier, id uuid.UUID, status Status, now time.Time) error
	DeleteProvider(ctx context.Context, q db.Querier, id uuid.UUID) error

	CreateModel(ctx context.Context, q db.Querier, model *Model) error
	GetModel(ctx context.Context, q db.Querier, id uuid.UUID) (*Model, error)
	ListModels(ctx context.Context, q db.Querier, providerID *uuid.UUID) ([]Model, error)
	UpdateModel(ctx context.Context, q db.Querier, model *Model) error
	SetModelStatus(ctx context.Context, q db.Querier, id uuid.UUID, status Status, now time.Time) error
	DeleteModel(ctx context.Context, q db.Querier, id uuid.UUID) error

	ListModelRoutes(ctx context.Context, q db.Querier) ([]ModelRoute, error)
	UpsertModelRoute(ctx context.Context, q db.Querier, route ModelRoute) error
	ListOperationRoutes(ctx context.Context, q db.Querier) ([]OperationRoute, error)
	UpsertOperationRoute(ctx context.Context, q db.Querier, route OperationRoute) error
	ResolveModelForOperation(ctx context.Context, q db.Querier, operation string) (*ResolvedModel, error)
}

// PgRepository реализует Repository поверх PostgreSQL.
type PgRepository struct{}

// NewPgRepository создаёт репозиторий ai.
func NewPgRepository() *PgRepository {
	return &PgRepository{}
}

const templateColumns = `
    id,
    code,
    COALESCE(subject, ''),
    COALESCE(answer_kind, ''),
    version,
    system_prompt,
    user_prompt,
    response_schema,
    status,
    created_by,
    created_at,
    updated_at
`

const createTemplateQuery = `
INSERT INTO ai.prompt_templates (
    id, code, subject, answer_kind, version, system_prompt, user_prompt,
    response_schema, status, created_by, created_at, updated_at
) VALUES (
    $1, $2, NULLIF($3, ''), NULLIF($4, ''), $5, $6, $7, $8::jsonb, $9, $10, $11, $11
)
`

const getTemplateQuery = `
SELECT ` + templateColumns + `
FROM ai.prompt_templates
WHERE id = $1
`

const getActiveTemplateQuery = `
SELECT ` + templateColumns + `
FROM ai.prompt_templates
WHERE code = $1
  AND status = 'active'
  AND (subject IS NULL OR subject = '' OR subject = $2)
  AND (answer_kind IS NULL OR answer_kind = '' OR answer_kind = $3)
ORDER BY
    (subject IS NOT NULL AND subject <> '') DESC,
    (answer_kind IS NOT NULL AND answer_kind <> '') DESC,
    version DESC
LIMIT 1
`

const listTemplatesQuery = `
SELECT ` + templateColumns + `
FROM ai.prompt_templates
WHERE ($1::text = '' OR code = $1)
  AND ($2::text IS NULL OR status = $2)
ORDER BY code, version DESC
LIMIT $3
`

const archiveActiveTemplatesQuery = `
UPDATE ai.prompt_templates
SET status = 'archived', updated_at = $2
WHERE code = $1 AND status = 'active'
`

const setTemplateStatusQuery = `
UPDATE ai.prompt_templates
SET status = $2, updated_at = $3
WHERE id = $1
`

const latestTemplateVersionQuery = `
SELECT COALESCE(MAX(version), 0)
FROM ai.prompt_templates
WHERE code = $1
`

// CreateTemplate сохраняет версию шаблона.
func (r *PgRepository) CreateTemplate(ctx context.Context, q db.Querier, template *Template) error {
	schema := template.ResponseSchema
	if len(schema) == 0 {
		schema = json.RawMessage(`{}`)
	}
	if _, err := q.Exec(ctx, createTemplateQuery,
		template.ID, template.Code, template.Subject, template.AnswerKind, template.Version,
		template.SystemPrompt, template.UserPrompt, []byte(schema), string(template.Status),
		template.CreatedBy, template.CreatedAt,
	); err != nil {
		return wrapWriteError("создать шаблон промпта", err)
	}

	return nil
}

// GetTemplate возвращает шаблон по идентификатору.
func (r *PgRepository) GetTemplate(ctx context.Context, q db.Querier, id uuid.UUID) (*Template, error) {
	return scanTemplate(q.QueryRow(ctx, getTemplateQuery, id))
}

// GetActiveTemplate возвращает действующую версию шаблона.
func (r *PgRepository) GetActiveTemplate(ctx context.Context, q db.Querier, code, subject, answerKind string) (*Template, error) {
	return scanTemplate(q.QueryRow(ctx, getActiveTemplateQuery, code, subject, answerKind))
}

// ListTemplates возвращает шаблоны с версиями.
func (r *PgRepository) ListTemplates(ctx context.Context, q db.Querier, filter TemplateFilter) ([]Template, error) {
	var status *string
	if filter.Status != nil {
		value := string(*filter.Status)
		status = &value
	}
	rows, err := q.Query(ctx, listTemplatesQuery, filter.Code, status, normalizeLimit(filter.Limit))
	if err != nil {
		return nil, fmt.Errorf("выбрать шаблоны промптов: %w", err)
	}
	defer rows.Close()

	var templates []Template
	for rows.Next() {
		template, err := scanTemplate(rows)
		if err != nil {
			return nil, err
		}
		templates = append(templates, *template)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать шаблоны промптов: %w", err)
	}

	return templates, nil
}

// ArchiveActiveTemplates архивирует действующие версии кода.
func (r *PgRepository) ArchiveActiveTemplates(ctx context.Context, q db.Querier, code string, now time.Time) error {
	if _, err := q.Exec(ctx, archiveActiveTemplatesQuery, code, now); err != nil {
		return fmt.Errorf("архивировать действующие шаблоны: %w", err)
	}

	return nil
}

// SetTemplateStatus меняет статус шаблона.
func (r *PgRepository) SetTemplateStatus(ctx context.Context, q db.Querier, id uuid.UUID, status TemplateStatus, now time.Time) error {
	if _, err := q.Exec(ctx, setTemplateStatusQuery, id, string(status), now); err != nil {
		return fmt.Errorf("изменить статус шаблона: %w", err)
	}

	return nil
}

// LatestTemplateVersion возвращает последнюю версию кода.
func (r *PgRepository) LatestTemplateVersion(ctx context.Context, q db.Querier, code string) (int, error) {
	var version int
	if err := q.QueryRow(ctx, latestTemplateVersionQuery, code).Scan(&version); err != nil {
		return 0, fmt.Errorf("получить версию шаблона: %w", err)
	}

	return version, nil
}

const insertRequestQuery = `
INSERT INTO ai.requests (
    id, kind, user_id, template_id, template_version, model, payload, response,
    status, error_text, tokens_in, tokens_out, cost, latency_ms, created_at
) VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9, $10, $11, $12, $13, $14, $15)
`

// CreateRequest сохраняет запись журнала.
func (r *PgRepository) CreateRequest(ctx context.Context, q db.Querier, request *Request) error {
	payload := request.Payload
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	if _, err := q.Exec(ctx, insertRequestQuery,
		request.ID, request.Kind, request.UserID, request.TemplateID, request.TemplateVersion,
		request.Model, []byte(payload), request.Response, string(request.Status), request.ErrorText,
		request.TokensIn, request.TokensOut, request.Cost, request.LatencyMS, request.CreatedAt,
	); err != nil {
		return wrapWriteError("сохранить запрос AI", err)
	}

	return nil
}

const requestColumns = `
    id,
    kind,
    user_id,
    template_id,
    template_version,
    model,
    payload,
    response,
    status,
    error_text,
    tokens_in,
    tokens_out,
    cost::float8,
    latency_ms,
    created_at
`

const requestsFilterPredicates = `
WHERE ($1::text = '' OR kind = $1)
  AND ($2::text IS NULL OR status = $2)
  AND ($3::timestamptz IS NULL OR created_at >= $3)
  AND ($4::timestamptz IS NULL OR created_at <= $4)
`

const listRequestsQuery = `
SELECT ` + requestColumns + `
FROM ai.requests
` + requestsFilterPredicates + `
ORDER BY created_at DESC, id DESC
LIMIT $5 OFFSET $6
`

const countRequestsQuery = `
SELECT COUNT(*)
FROM ai.requests
` + requestsFilterPredicates

// ListRequests возвращает страницу журнала обращений к AI.
func (r *PgRepository) ListRequests(ctx context.Context, q db.Querier, filter RequestFilter) ([]Request, error) {
	pageSize := normalizeRequestsPageSize(filter.PageSize)
	page := normalizeRequestsPage(filter.Page)
	offset := (page - 1) * pageSize
	status := nullableRequestStatus(filter.Status)
	rows, err := q.Query(ctx, listRequestsQuery,
		filter.Kind, status, filter.From, filter.To, pageSize, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("выбрать журнал обращений к AI: %w", err)
	}
	defer rows.Close()

	var requests []Request
	for rows.Next() {
		request, err := scanRequest(rows)
		if err != nil {
			return nil, err
		}
		requests = append(requests, *request)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать журнал обращений к AI: %w", err)
	}

	return requests, nil
}

// CountRequests возвращает число записей журнала обращений к AI по фильтру.
func (r *PgRepository) CountRequests(ctx context.Context, q db.Querier, filter RequestFilter) (int, error) {
	var total int
	err := q.QueryRow(ctx, countRequestsQuery,
		filter.Kind, nullableRequestStatus(filter.Status), filter.From, filter.To,
	).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("посчитать журнал обращений к AI: %w", err)
	}

	return total, nil
}

func nullableRequestStatus(status *RequestStatus) *string {
	if status == nil {
		return nil
	}
	value := string(*status)

	return &value
}

func normalizeRequestsPage(page int) int {
	if page < 1 {
		return 1
	}

	return page
}

func normalizeRequestsPageSize(size int) int {
	if size <= 0 {
		return defaultRequestsPageSize
	}
	if size > maxRequestsPageSize {
		return maxRequestsPageSize
	}

	return size
}

const insertReviewQuery = `
INSERT INTO ai.reviews (
    id, answer_id, request_id, template_id, template_version, model, verdict,
    awarded_points, max_points, confidence, needs_human, criteria_json, comment,
    recommendations, raw_response, created_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12::jsonb, $13, $14, $15, $16
)
ON CONFLICT (answer_id) DO NOTHING
`

// CreateReview сохраняет черновик проверки.
func (r *PgRepository) CreateReview(ctx context.Context, q db.Querier, review *Review) error {
	criteria, err := json.Marshal(review.Criteria)
	if err != nil {
		return fmt.Errorf("собрать критерии проверки: %w", err)
	}
	if _, err := q.Exec(ctx, insertReviewQuery,
		review.ID, review.AnswerID, review.RequestID, review.TemplateID, review.TemplateVersion,
		review.Model, review.Verdict, review.AwardedPoints, review.MaxPoints, review.Confidence,
		review.NeedsHuman, string(criteria), review.Comment, review.Recommendations,
		review.RawResponse, review.CreatedAt,
	); err != nil {
		return wrapWriteError("сохранить черновик проверки", err)
	}

	return nil
}

const reviewColumns = `
    id,
    answer_id,
    request_id,
    template_id,
    template_version,
    model,
    verdict,
    awarded_points::float8,
    max_points::float8,
    confidence::float8,
    needs_human,
    criteria_json,
    comment,
    recommendations,
    raw_response,
    created_at
`

const getReviewByAnswerQuery = `
SELECT ` + reviewColumns + `
FROM ai.reviews
WHERE answer_id = $1
`

const getReviewQuery = `
SELECT ` + reviewColumns + `
FROM ai.reviews
WHERE id = $1
`

// GetReviewByAnswer возвращает черновик проверки ответа.
func (r *PgRepository) GetReviewByAnswer(ctx context.Context, q db.Querier, answerID uuid.UUID) (*Review, error) {
	return scanReview(q.QueryRow(ctx, getReviewByAnswerQuery, answerID))
}

// GetReview возвращает черновик проверки по идентификатору.
func (r *PgRepository) GetReview(ctx context.Context, q db.Querier, id uuid.UUID) (*Review, error) {
	return scanReview(q.QueryRow(ctx, getReviewQuery, id))
}

const upsertUsageQuery = `
INSERT INTO ai.usage_daily (day, requests, tokens_in, tokens_out, cost, errors)
VALUES ($1, 1, $2, $3, $4, $5)
ON CONFLICT (day) DO UPDATE SET
    requests = ai.usage_daily.requests + 1,
    tokens_in = ai.usage_daily.tokens_in + EXCLUDED.tokens_in,
    tokens_out = ai.usage_daily.tokens_out + EXCLUDED.tokens_out,
    cost = ai.usage_daily.cost + EXCLUDED.cost,
    errors = ai.usage_daily.errors + EXCLUDED.errors
`

// UpsertUsage увеличивает суточную статистику.
func (r *PgRepository) UpsertUsage(ctx context.Context, q db.Querier, day time.Time, tokensIn, tokensOut int, cost float64, failed bool) error {
	errorsCount := 0
	if failed {
		errorsCount = 1
	}
	if _, err := q.Exec(ctx, upsertUsageQuery, day, tokensIn, tokensOut, cost, errorsCount); err != nil {
		return wrapWriteError("обновить суточную статистику AI", err)
	}

	return nil
}

const getUsageQuery = `
SELECT day, requests, tokens_in, tokens_out, cost::float8, errors
FROM ai.usage_daily
WHERE day = $1
`

// GetUsage возвращает суточную статистику.
func (r *PgRepository) GetUsage(ctx context.Context, q db.Querier, day time.Time) (*UsageDaily, error) {
	var usage UsageDaily
	err := q.QueryRow(ctx, getUsageQuery, day).Scan(
		&usage.Day, &usage.Requests, &usage.TokensIn, &usage.TokensOut, &usage.Cost, &usage.Errors,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return &UsageDaily{Day: day}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать суточную статистику AI: %w", err)
	}

	return &usage, nil
}

const listUsageQuery = `
SELECT day, requests, tokens_in, tokens_out, cost::float8, errors
FROM ai.usage_daily
WHERE ($1::date IS NULL OR day >= $1)
  AND ($2::date IS NULL OR day <= $2)
ORDER BY day DESC
LIMIT $3
`

// ListUsage возвращает суточную статистику за диапазон дней.
func (r *PgRepository) ListUsage(ctx context.Context, q db.Querier, filter UsageFilter) ([]UsageDaily, error) {
	var from, to *time.Time
	if !filter.From.IsZero() {
		from = &filter.From
	}
	if !filter.To.IsZero() {
		to = &filter.To
	}
	rows, err := q.Query(ctx, listUsageQuery, from, to, normalizeLimit(0))
	if err != nil {
		return nil, fmt.Errorf("выбрать суточную статистику AI: %w", err)
	}
	defer rows.Close()

	var usage []UsageDaily
	for rows.Next() {
		var day UsageDaily
		if err := rows.Scan(&day.Day, &day.Requests, &day.TokensIn, &day.TokensOut, &day.Cost, &day.Errors); err != nil {
			return nil, fmt.Errorf("прочитать суточную статистику AI: %w", err)
		}
		usage = append(usage, day)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать суточную статистику AI: %w", err)
	}

	return usage, nil
}

func scanRequest(row rowScanner) (*Request, error) {
	var (
		request Request
		payload []byte
	)
	err := row.Scan(
		&request.ID, &request.Kind, &request.UserID, &request.TemplateID, &request.TemplateVersion,
		&request.Model, &payload, &request.Response, &request.Status, &request.ErrorText,
		&request.TokensIn, &request.TokensOut, &request.Cost, &request.LatencyMS, &request.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать запрос AI: %w", err)
	}
	request.Payload = payload

	return &request, nil
}

func scanTemplate(row rowScanner) (*Template, error) {
	var (
		template Template
		schema   []byte
	)
	err := row.Scan(
		&template.ID, &template.Code, &template.Subject, &template.AnswerKind, &template.Version,
		&template.SystemPrompt, &template.UserPrompt, &schema, &template.Status, &template.CreatedBy,
		&template.CreatedAt, &template.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать шаблон промпта: %w", err)
	}
	template.ResponseSchema = schema

	return &template, nil
}

func scanReview(row rowScanner) (*Review, error) {
	var (
		review   Review
		criteria []byte
	)
	err := row.Scan(
		&review.ID, &review.AnswerID, &review.RequestID, &review.TemplateID, &review.TemplateVersion,
		&review.Model, &review.Verdict, &review.AwardedPoints, &review.MaxPoints, &review.Confidence,
		&review.NeedsHuman, &criteria, &review.Comment, &review.Recommendations, &review.RawResponse,
		&review.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать черновик проверки: %w", err)
	}
	if len(criteria) > 0 {
		if err := json.Unmarshal(criteria, &review.Criteria); err != nil {
			return nil, fmt.Errorf("разобрать критерии проверки: %w", err)
		}
	}

	return &review, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

const providerColumns = `
    id,
    name,
    base_url,
    (api_key <> '') AS has_api_key,
    status,
    created_at,
    updated_at
`

const createProviderQuery = `
INSERT INTO ai.providers (
    id, name, base_url, api_key, status, created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $6)
`

const getProviderQuery = `
SELECT ` + providerColumns + `
FROM ai.providers
WHERE id = $1
`

const listProvidersQuery = `
SELECT ` + providerColumns + `
FROM ai.providers
ORDER BY name, id
`

const updateProviderQuery = `
UPDATE ai.providers
SET name = $2,
    base_url = $3,
    api_key = CASE WHEN $4 = '' THEN api_key ELSE $4 END,
    updated_at = $5
WHERE id = $1
`

const setProviderStatusQuery = `
UPDATE ai.providers
SET status = $2, updated_at = $3
WHERE id = $1
`

const deleteProviderQuery = `
DELETE FROM ai.providers
WHERE id = $1
`

// CreateProvider сохраняет провайдера вместе с ключом доступа.
func (r *PgRepository) CreateProvider(ctx context.Context, q db.Querier, provider *Provider, apiKey string) error {
	if _, err := q.Exec(ctx, createProviderQuery,
		provider.ID, provider.Name, provider.BaseURL, apiKey, string(provider.Status), provider.CreatedAt,
	); err != nil {
		return wrapWriteError("создать AI-провайдера", err)
	}

	return nil
}

// GetProvider возвращает провайдера по идентификатору без ключа доступа.
func (r *PgRepository) GetProvider(ctx context.Context, q db.Querier, id uuid.UUID) (*Provider, error) {
	return scanProvider(q.QueryRow(ctx, getProviderQuery, id))
}

// ListProviders возвращает всех провайдеров без ключей доступа.
func (r *PgRepository) ListProviders(ctx context.Context, q db.Querier) ([]Provider, error) {
	rows, err := q.Query(ctx, listProvidersQuery)
	if err != nil {
		return nil, fmt.Errorf("выбрать AI-провайдеров: %w", err)
	}
	defer rows.Close()

	var providers []Provider
	for rows.Next() {
		provider, err := scanProvider(rows)
		if err != nil {
			return nil, err
		}
		providers = append(providers, *provider)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать AI-провайдеров: %w", err)
	}

	return providers, nil
}

// UpdateProvider изменяет провайдера; пустой apiKey сохраняет прежний ключ.
func (r *PgRepository) UpdateProvider(ctx context.Context, q db.Querier, provider *Provider, apiKey string) error {
	if _, err := q.Exec(ctx, updateProviderQuery,
		provider.ID, provider.Name, provider.BaseURL, apiKey, provider.UpdatedAt,
	); err != nil {
		return wrapWriteError("изменить AI-провайдера", err)
	}

	return nil
}

// SetProviderStatus меняет статус провайдера.
func (r *PgRepository) SetProviderStatus(ctx context.Context, q db.Querier, id uuid.UUID, status Status, now time.Time) error {
	if _, err := q.Exec(ctx, setProviderStatusQuery, id, string(status), now); err != nil {
		return fmt.Errorf("изменить статус AI-провайдера: %w", err)
	}

	return nil
}

// DeleteProvider удаляет провайдера.
func (r *PgRepository) DeleteProvider(ctx context.Context, q db.Querier, id uuid.UUID) error {
	if _, err := q.Exec(ctx, deleteProviderQuery, id); err != nil {
		return fmt.Errorf("удалить AI-провайдера: %w", err)
	}

	return nil
}

const modelColumns = `
    id,
    provider_id,
    display_name,
    model_name,
    temperature::float8,
    max_tokens,
    cost_per_1k_tokens::float8,
    supports_images,
    status,
    created_at,
    updated_at
`

const createModelQuery = `
INSERT INTO ai.models (
    id, provider_id, display_name, model_name, temperature, max_tokens,
    cost_per_1k_tokens, supports_images, status, created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10)
`

const getModelQuery = `
SELECT ` + modelColumns + `
FROM ai.models
WHERE id = $1
`

const listModelsQuery = `
SELECT ` + modelColumns + `
FROM ai.models
WHERE ($1::uuid IS NULL OR provider_id = $1)
ORDER BY display_name, id
`

const updateModelQuery = `
UPDATE ai.models
SET provider_id = $2,
    display_name = $3,
    model_name = $4,
    temperature = $5,
    max_tokens = $6,
    cost_per_1k_tokens = $7,
    supports_images = $8,
    updated_at = $9
WHERE id = $1
`

const setModelStatusQuery = `
UPDATE ai.models
SET status = $2, updated_at = $3
WHERE id = $1
`

const deleteModelQuery = `
DELETE FROM ai.models
WHERE id = $1
`

// CreateModel сохраняет модель провайдера.
func (r *PgRepository) CreateModel(ctx context.Context, q db.Querier, model *Model) error {
	if _, err := q.Exec(ctx, createModelQuery,
		model.ID, model.ProviderID, model.DisplayName, model.ModelName, model.Temperature,
		model.MaxTokens, model.CostPer1KTokens, model.SupportsImages, string(model.Status), model.CreatedAt,
	); err != nil {
		return wrapWriteError("создать AI-модель", err)
	}

	return nil
}

// GetModel возвращает модель по идентификатору.
func (r *PgRepository) GetModel(ctx context.Context, q db.Querier, id uuid.UUID) (*Model, error) {
	return scanModel(q.QueryRow(ctx, getModelQuery, id))
}

// ListModels возвращает модели, при необходимости только одного провайдера.
func (r *PgRepository) ListModels(ctx context.Context, q db.Querier, providerID *uuid.UUID) ([]Model, error) {
	rows, err := q.Query(ctx, listModelsQuery, providerID)
	if err != nil {
		return nil, fmt.Errorf("выбрать AI-модели: %w", err)
	}
	defer rows.Close()

	var models []Model
	for rows.Next() {
		model, err := scanModel(rows)
		if err != nil {
			return nil, err
		}
		models = append(models, *model)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать AI-модели: %w", err)
	}

	return models, nil
}

// UpdateModel изменяет параметры модели.
func (r *PgRepository) UpdateModel(ctx context.Context, q db.Querier, model *Model) error {
	if _, err := q.Exec(ctx, updateModelQuery,
		model.ID, model.ProviderID, model.DisplayName, model.ModelName, model.Temperature,
		model.MaxTokens, model.CostPer1KTokens, model.SupportsImages, model.UpdatedAt,
	); err != nil {
		return wrapWriteError("изменить AI-модель", err)
	}

	return nil
}

// SetModelStatus меняет статус модели.
func (r *PgRepository) SetModelStatus(ctx context.Context, q db.Querier, id uuid.UUID, status Status, now time.Time) error {
	if _, err := q.Exec(ctx, setModelStatusQuery, id, string(status), now); err != nil {
		return fmt.Errorf("изменить статус AI-модели: %w", err)
	}

	return nil
}

// DeleteModel удаляет модель.
func (r *PgRepository) DeleteModel(ctx context.Context, q db.Querier, id uuid.UUID) error {
	if _, err := q.Exec(ctx, deleteModelQuery, id); err != nil {
		return fmt.Errorf("удалить AI-модель: %w", err)
	}

	return nil
}

const listModelRoutesQuery = `
SELECT role, model_id
FROM ai.model_routes
ORDER BY CASE role WHEN 'standard' THEN 0 WHEN 'complex' THEN 1 WHEN 'image' THEN 2 ELSE 3 END
`

const upsertModelRouteQuery = `
INSERT INTO ai.model_routes (role, model_id)
VALUES ($1, $2)
ON CONFLICT (role) DO UPDATE SET model_id = EXCLUDED.model_id
`

// ListModelRoutes возвращает три роли маршрутов.
func (r *PgRepository) ListModelRoutes(ctx context.Context, q db.Querier) ([]ModelRoute, error) {
	rows, err := q.Query(ctx, listModelRoutesQuery)
	if err != nil {
		return nil, fmt.Errorf("выбрать роли маршрутов AI: %w", err)
	}
	defer rows.Close()

	var routes []ModelRoute
	for rows.Next() {
		var (
			role    string
			modelID *uuid.UUID
		)
		if err := rows.Scan(&role, &modelID); err != nil {
			return nil, fmt.Errorf("прочитать роль маршрута AI: %w", err)
		}
		routes = append(routes, ModelRoute{Role: RouteRole(role), ModelID: modelID})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать роли маршрутов AI: %w", err)
	}

	return routes, nil
}

// UpsertModelRoute сохраняет модель роли маршрута.
func (r *PgRepository) UpsertModelRoute(ctx context.Context, q db.Querier, route ModelRoute) error {
	if _, err := q.Exec(ctx, upsertModelRouteQuery, string(route.Role), route.ModelID); err != nil {
		return wrapWriteError("сохранить роль маршрута AI", err)
	}

	return nil
}

const listOperationRoutesQuery = `
SELECT operation, role
FROM ai.operation_routes
ORDER BY operation
`

const upsertOperationRouteQuery = `
INSERT INTO ai.operation_routes (operation, role)
VALUES ($1, $2)
ON CONFLICT (operation) DO UPDATE SET role = EXCLUDED.role
`

// ListOperationRoutes возвращает назначения ролей операциям.
func (r *PgRepository) ListOperationRoutes(ctx context.Context, q db.Querier) ([]OperationRoute, error) {
	rows, err := q.Query(ctx, listOperationRoutesQuery)
	if err != nil {
		return nil, fmt.Errorf("выбрать операции AI: %w", err)
	}
	defer rows.Close()

	var routes []OperationRoute
	for rows.Next() {
		var route OperationRoute
		if err := rows.Scan(&route.Operation, &route.Role); err != nil {
			return nil, fmt.Errorf("прочитать операцию AI: %w", err)
		}
		routes = append(routes, route)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать операции AI: %w", err)
	}

	return routes, nil
}

// UpsertOperationRoute сохраняет роль операции AI.
func (r *PgRepository) UpsertOperationRoute(ctx context.Context, q db.Querier, route OperationRoute) error {
	if _, err := q.Exec(ctx, upsertOperationRouteQuery, route.Operation, string(route.Role)); err != nil {
		return wrapWriteError("сохранить роль операции AI", err)
	}

	return nil
}

const resolveModelForOperationQuery = `
WITH requested AS (
    SELECT COALESCE(
        (SELECT role FROM ai.operation_routes WHERE operation = $1),
        'standard'
    ) AS role
)
SELECT
    r.role,
    m.id,
    m.provider_id,
    m.display_name,
    m.model_name,
    m.temperature::float8,
    m.max_tokens,
    m.cost_per_1k_tokens::float8,
    m.supports_images,
    m.status,
    m.created_at,
    m.updated_at,
    p.id,
    p.name,
    p.base_url,
    p.api_key,
    (p.api_key <> ''),
    p.status,
    p.created_at,
    p.updated_at
FROM requested req
JOIN ai.model_routes r ON r.role IN (req.role, 'standard')
JOIN ai.models m ON m.id = r.model_id AND m.status = 'active'
JOIN ai.providers p ON p.id = m.provider_id AND p.status = 'active'
ORDER BY CASE WHEN r.role = req.role THEN 0 ELSE 1 END
LIMIT 1
`

// ResolveModelForOperation выбирает активную модель по цепочке
// «операция → роль → модель» с резервным переходом на standard.
func (r *PgRepository) ResolveModelForOperation(ctx context.Context, q db.Querier, operation string) (*ResolvedModel, error) {
	var (
		resolved ResolvedModel
		role     string
		apiKey   string
		hasKey   bool
	)
	err := q.QueryRow(ctx, resolveModelForOperationQuery, operation).Scan(
		&role,
		&resolved.Model.ID, &resolved.Model.ProviderID, &resolved.Model.DisplayName,
		&resolved.Model.ModelName, &resolved.Model.Temperature, &resolved.Model.MaxTokens,
		&resolved.Model.CostPer1KTokens, &resolved.Model.SupportsImages, &resolved.Model.Status, &resolved.Model.CreatedAt,
		&resolved.Model.UpdatedAt,
		&resolved.Provider.ID, &resolved.Provider.Name, &resolved.Provider.BaseURL,
		&apiKey, &hasKey, &resolved.Provider.Status, &resolved.Provider.CreatedAt,
		&resolved.Provider.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotConfigured
	}
	if err != nil {
		return nil, fmt.Errorf("выбрать модель AI по операции: %w", err)
	}
	resolved.Role = RouteRole(role)
	resolved.Provider.HasAPIKey = hasKey
	resolved.APIKey = apiKey

	return &resolved, nil
}

func scanProvider(row rowScanner) (*Provider, error) {
	var provider Provider
	err := row.Scan(
		&provider.ID, &provider.Name, &provider.BaseURL, &provider.HasAPIKey,
		&provider.Status, &provider.CreatedAt, &provider.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать AI-провайдера: %w", err)
	}

	return &provider, nil
}

func scanModel(row rowScanner) (*Model, error) {
	var model Model
	err := row.Scan(
		&model.ID, &model.ProviderID, &model.DisplayName, &model.ModelName,
		&model.Temperature, &model.MaxTokens, &model.CostPer1KTokens,
		&model.SupportsImages, &model.Status, &model.CreatedAt, &model.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать AI-модель: %w", err)
	}

	return &model, nil
}

const (
	defaultRequestsPageSize = 100
	maxRequestsPageSize     = 500
)

func normalizeLimit(limit int) int {
	if limit <= 0 {
		return 100
	}
	if limit > 500 {
		return 500
	}

	return limit
}

func wrapWriteError(action string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return fmt.Errorf("%s: %w", action, ErrConflict)
	}

	return fmt.Errorf("%s: %w", action, err)
}
