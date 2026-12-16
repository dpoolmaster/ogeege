package ai

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/config"
	"oge-ege/internal/shared/db"
)

type fakeRepo struct {
	templates map[string]*Template
	reviews   map[uuid.UUID]*Review
	requests  []*Request
	usage     *UsageDaily
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		templates: make(map[string]*Template),
		reviews:   make(map[uuid.UUID]*Review),
		usage:     &UsageDaily{Day: time.Now()},
	}
}

func (f *fakeRepo) CreateTemplate(context.Context, db.Querier, *Template) error { return nil }
func (f *fakeRepo) GetTemplate(_ context.Context, _ db.Querier, id uuid.UUID) (*Template, error) {
	for _, template := range f.templates {
		if template.ID == id {
			return template, nil
		}
	}
	return nil, ErrNotFound
}
func (f *fakeRepo) GetActiveTemplate(_ context.Context, _ db.Querier, code, _, _ string) (*Template, error) {
	template, ok := f.templates[code]
	if !ok {
		return nil, ErrNotFound
	}
	return template, nil
}
func (f *fakeRepo) ListTemplates(context.Context, db.Querier, TemplateFilter) ([]Template, error) {
	items := make([]Template, 0, len(f.templates))
	for _, template := range f.templates {
		items = append(items, *template)
	}
	return items, nil
}
func (f *fakeRepo) ArchiveActiveTemplates(context.Context, db.Querier, string, time.Time) error {
	return nil
}
func (f *fakeRepo) SetTemplateStatus(context.Context, db.Querier, uuid.UUID, TemplateStatus, time.Time) error {
	return nil
}
func (f *fakeRepo) LatestTemplateVersion(context.Context, db.Querier, string) (int, error) {
	return 0, nil
}
func (f *fakeRepo) CreateRequest(_ context.Context, _ db.Querier, request *Request) error {
	f.requests = append(f.requests, request)
	return nil
}
func (f *fakeRepo) ListRequests(_ context.Context, _ db.Querier, filter RequestFilter) ([]Request, error) {
	result := make([]Request, 0, len(f.requests))
	for _, request := range f.requests {
		if filter.Kind != "" && request.Kind != filter.Kind {
			continue
		}
		if filter.Status != nil && request.Status != *filter.Status {
			continue
		}
		result = append(result, *request)
	}
	return result, nil
}
func (f *fakeRepo) CountRequests(_ context.Context, _ db.Querier, filter RequestFilter) (int, error) {
	items, _ := f.ListRequests(context.Background(), nil, filter)
	return len(items), nil
}
func (f *fakeRepo) CreateReview(_ context.Context, _ db.Querier, review *Review) error {
	f.reviews[review.AnswerID] = review
	return nil
}
func (f *fakeRepo) GetReviewByAnswer(_ context.Context, _ db.Querier, answerID uuid.UUID) (*Review, error) {
	review, ok := f.reviews[answerID]
	if !ok {
		return nil, ErrNotFound
	}
	return review, nil
}
func (f *fakeRepo) GetReview(_ context.Context, _ db.Querier, id uuid.UUID) (*Review, error) {
	for _, review := range f.reviews {
		if review.ID == id {
			return review, nil
		}
	}
	return nil, ErrNotFound
}
func (f *fakeRepo) UpsertUsage(_ context.Context, _ db.Querier, _ time.Time, tokensIn, tokensOut int, cost float64, failed bool) error {
	f.usage.Requests++
	f.usage.TokensIn += tokensIn
	f.usage.TokensOut += tokensOut
	f.usage.Cost += cost
	if failed {
		f.usage.Errors++
	}
	return nil
}
func (f *fakeRepo) GetUsage(context.Context, db.Querier, time.Time) (*UsageDaily, error) {
	return f.usage, nil
}
func (f *fakeRepo) ListUsage(context.Context, db.Querier, UsageFilter) ([]UsageDaily, error) {
	return []UsageDaily{*f.usage}, nil
}

func activeTemplate() *Template {
	return &Template{
		ID: uuid.Must(uuid.NewV7()), Code: TemplateCheckExtended, Version: 1, Status: TemplateActive,
		SystemPrompt: "system {{criteria}}", UserPrompt: "user {{statement}} {{answer}} {{reference}}",
		ResponseSchema: json.RawMessage(`{}`),
	}
}

func testService(t *testing.T, repo Repository, serverURL string, cfg config.AIConfig) *Service {
	t.Helper()
	client := NewClient(ClientOptions{
		BaseURL: serverURL, Model: "test-model", Timeout: time.Second, MaxRetries: 0,
		HTTPClient: &http.Client{},
	})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	return NewService(repo, nil, nil, clock.New(), client, cfg, logger)
}

func checkInput() ExtendedCheckInput {
	return ExtendedCheckInput{
		UserID: uuid.Must(uuid.NewV7()), AnswerID: uuid.Must(uuid.NewV7()),
		Subject: "math", AnswerKind: "extended", StatementMD: "2+2", ReferenceSolutionMD: "4",
		Answer: "4", MaxPoints: 2,
		Criteria: []RubricCriterion{{Code: "C1", MaxPoints: 2}},
	}
}

const validResponse = `{"choices":[{"message":{"content":"{\"verdict\":\"correct\",\"awarded_points\":2,\"confidence\":0.9,\"needs_human\":false,\"criteria\":[{\"code\":\"C1\",\"points\":2}],\"comment\":\"верно\",\"recommendations\":\"\"}"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`

func TestCheckExtendedDisabled(t *testing.T) {
	repo := newFakeRepo()
	service := testService(t, repo, "http://127.0.0.1:1", config.AIConfig{Enabled: false})

	result, err := service.CheckExtended(context.Background(), checkInput())
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if !result.Degraded || result.DegradeReason != DegradeDisabled || !result.NeedsHuman {
		t.Fatalf("результат = %+v", result)
	}
}

func TestCheckExtendedNoReference(t *testing.T) {
	repo := newFakeRepo()
	service := testService(t, repo, "http://127.0.0.1:1", config.AIConfig{Enabled: true})
	input := checkInput()
	input.ReferenceSolutionMD = ""

	result, err := service.CheckExtended(context.Background(), input)
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if result.DegradeReason != DegradeNoReference {
		t.Fatalf("результат = %+v", result)
	}
}

func TestCheckExtendedBudget(t *testing.T) {
	repo := newFakeRepo()
	repo.usage.Cost = 10
	service := testService(t, repo, "http://127.0.0.1:1", config.AIConfig{Enabled: true, DailyBudget: 5})

	result, err := service.CheckExtended(context.Background(), checkInput())
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if result.DegradeReason != DegradeBudget {
		t.Fatalf("результат = %+v", result)
	}
	if len(repo.requests) != 0 {
		t.Fatalf("запрос не должен отправляться")
	}
}

func TestCheckExtendedSuccess(t *testing.T) {
	repo := newFakeRepo()
	repo.templates[TemplateCheckExtended] = activeTemplate()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, validResponse)
	}))
	defer server.Close()
	service := testService(t, repo, server.URL, config.AIConfig{Enabled: true, Model: "test-model"})

	result, err := service.CheckExtended(context.Background(), checkInput())
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if result.Degraded || result.Verdict != "correct" || result.AwardedPoints != 2 || result.Confidence != 0.9 {
		t.Fatalf("результат = %+v", result)
	}
	if len(repo.reviews) != 1 || len(repo.requests) != 1 || repo.usage.Requests != 1 {
		t.Fatalf("журнал = %d, черновики = %d, статистика = %+v", len(repo.requests), len(repo.reviews), repo.usage)
	}
}

func TestCheckExtendedInvalidResponseDegrades(t *testing.T) {
	repo := newFakeRepo()
	repo.templates[TemplateCheckExtended] = activeTemplate()
	var attempts int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts++
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"не json"}}]}`)
	}))
	defer server.Close()
	service := testService(t, repo, server.URL, config.AIConfig{Enabled: true, Model: "test-model"})

	result, err := service.CheckExtended(context.Background(), checkInput())
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if result.DegradeReason != DegradeInvalid {
		t.Fatalf("результат = %+v", result)
	}
	if attempts != 3 {
		t.Fatalf("попыток = %d, ожидалось 3", attempts)
	}
	if repo.usage.Errors != 1 || repo.requests[0].Status != RequestError {
		t.Fatalf("статистика ошибок не записана: %+v", repo.usage)
	}
}

func TestCheckExtendedFallsBackWithoutResponseFormat(t *testing.T) {
	repo := newFakeRepo()
	repo.templates[TemplateCheckExtended] = activeTemplate()
	var attempts int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		attempts++
		body, _ := io.ReadAll(request.Body)
		if strings.Contains(string(body), "response_format") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"response_format is not supported"}`)
			return
		}
		_, _ = io.WriteString(w, validResponse)
	}))
	defer server.Close()
	service := testService(t, repo, server.URL, config.AIConfig{Enabled: true, Model: "test-model"})

	result, err := service.CheckExtended(context.Background(), checkInput())
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if result.Degraded || result.Verdict != "correct" {
		t.Fatalf("результат = %+v", result)
	}
	if attempts != 2 {
		t.Fatalf("попыток = %d, ожидалось 2", attempts)
	}
}

func TestCheckExtendedJournalHasNoPII(t *testing.T) {
	repo := newFakeRepo()
	repo.templates[TemplateCheckExtended] = activeTemplate()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, validResponse)
	}))
	defer server.Close()
	service := testService(t, repo, server.URL, config.AIConfig{Enabled: true, Model: "test-model"})

	input := checkInput()
	input.Answer = "ученик@example.ru ivan 89990000000"
	if _, err := service.CheckExtended(context.Background(), input); err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	payload := string(repo.requests[0].Payload)
	for _, forbidden := range []string{"ученик@example.ru", "89990000000"} {
		if strings.Contains(payload, forbidden) {
			t.Fatalf("в payload журнала найдено %q", forbidden)
		}
	}
}
