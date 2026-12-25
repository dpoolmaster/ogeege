package ai

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/config"
	"oge-ege/internal/shared/db"
)

type forecastRepo struct {
	Repository
	template    *Template
	templateErr error
	usage       *UsageDaily
	requests    int
	resolved    *ResolvedModel
}

func (r *forecastRepo) ResolveModelForOperation(context.Context, db.Querier, string) (*ResolvedModel, error) {
	if r.resolved == nil {
		return nil, ErrNotConfigured
	}

	return r.resolved, nil
}

func (r *forecastRepo) GetActiveTemplate(context.Context, db.Querier, string, string, string) (*Template, error) {
	if r.templateErr != nil {
		return nil, r.templateErr
	}

	return r.template, nil
}

func (r *forecastRepo) GetUsage(context.Context, db.Querier, time.Time) (*UsageDaily, error) {
	if r.usage == nil {
		return &UsageDaily{}, nil
	}

	return r.usage, nil
}

func (r *forecastRepo) CreateRequest(context.Context, db.Querier, *Request) error {
	r.requests++

	return nil
}

func (r *forecastRepo) UpsertUsage(context.Context, db.Querier, time.Time, int, int, float64, bool) error {
	return nil
}

func forecastTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestForecastCommentDegradation(t *testing.T) {
	active := &Template{
		ID:           uuid.New(),
		Code:         TemplateForecastComment,
		SystemPrompt: "Прокомментируй прогноз.",
		UserPrompt:   "Прогноз: {{forecast}}",
		Status:       TemplateActive,
		Version:      1,
	}

	tests := []struct {
		name     string
		cfg      config.AIConfig
		client   *Client
		repo     *forecastRepo
		handler  http.HandlerFunc
		wantText string
	}{
		{
			name: "AI отключён",
			cfg:  config.AIConfig{Enabled: false},
			repo: &forecastRepo{template: active},
		},
		{
			name:   "нет активного шаблона",
			cfg:    config.AIConfig{Enabled: true},
			client: NewClient(ClientOptions{MaxRetries: 0}),
			repo:   &forecastRepo{templateErr: ErrNotFound},
		},
		{
			name:   "бюджет исчерпан",
			cfg:    config.AIConfig{Enabled: true, DailyBudget: 1},
			client: NewClient(ClientOptions{MaxRetries: 0}),
			repo:   &forecastRepo{template: active, usage: &UsageDaily{Cost: 5}},
		},
		{
			name: "ошибка провайдера",
			cfg:  config.AIConfig{Enabled: true},
			repo: &forecastRepo{template: active},
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
			},
		},
		{
			name: "комментарий сформирован",
			cfg:  config.AIConfig{Enabled: true},
			repo: &forecastRepo{template: active},
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"model":"test","choices":[{"message":{"content":"Комментарий"}}]}`))
			},
			wantText: "Комментарий",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := test.client
			if test.handler != nil {
				server := httptest.NewServer(test.handler)
				defer server.Close()
				client = NewClient(ClientOptions{MaxRetries: 0, Timeout: 2 * time.Second})
				test.repo.resolved = &ResolvedModel{
					Role:     RoleStandard,
					Model:    Model{ModelName: "test-model", MaxTokens: 1000, Status: StatusActive},
					Provider: Provider{BaseURL: server.URL, HasAPIKey: true, Status: StatusActive},
				}
			}
			service := NewService(test.repo, nil, nil, clock.New(), client, test.cfg, forecastTestLogger())
			text, err := service.ForecastComment(context.Background(), ForecastCommentInput{
				ExpectedPrimary: 10, MaxPrimary: 32, IntervalLow: 8, IntervalHigh: 12,
			})
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if text != test.wantText {
				t.Fatalf("текст = %q, ожидалось %q", text, test.wantText)
			}
			if test.wantText != "" && test.repo.requests == 0 {
				t.Fatal("обращение к AI не попало в журнал")
			}
		})
	}
}

func TestForecastCommentNoActiveTemplateIsNotError(t *testing.T) {
	repo := &forecastRepo{templateErr: ErrNotFound}
	service := NewService(repo, nil, nil, clock.New(), NewClient(ClientOptions{}), config.AIConfig{Enabled: true}, forecastTestLogger())
	text, err := service.ForecastComment(context.Background(), ForecastCommentInput{})
	if err != nil || text != "" {
		t.Fatalf("text = %q, err = %v", text, err)
	}
}
