package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/auth"
)

type fakeAIJournal struct {
	PromptAdmin
	requests []ai.Request
	usage    []ai.UsageDaily
	filter   ai.RequestFilter
}

func (f *fakeAIJournal) ListRequests(_ context.Context, filter ai.RequestFilter) ([]ai.Request, error) {
	f.filter = filter
	return f.requests, nil
}

func (f *fakeAIJournal) CountRequests(_ context.Context, _ ai.RequestFilter) (int, error) {
	return len(f.requests), nil
}

func (f *fakeAIJournal) UsageHistory(context.Context, ai.UsageFilter) ([]ai.UsageDaily, error) {
	return f.usage, nil
}

func TestAdminAIJournal(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
	day := time.Date(2026, time.November, 29, 0, 0, 0, 0, time.UTC)
	journal := &fakeAIJournal{
		requests: []ai.Request{{
			ID: uuid.Must(uuid.NewV7()), Kind: ai.TemplateSuggestAnswer, Model: "test",
			Payload: json.RawMessage(`[{"role":"user","content":"2+2"}]`), Response: `{"answer":"4"}`,
			Status: ai.RequestSuccess, TokensIn: 10, TokensOut: 5, Cost: 0.01, LatencyMS: 120,
			CreatedAt: day.Add(time.Hour),
		}},
		usage: []ai.UsageDaily{{Day: day, Requests: 1, TokensIn: 10, TokensOut: 5, Cost: 0.01}},
	}

	newService := func() *Service {
		service := newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{})
		service.ConfigureIntegrations(journal, &fakeReviews{}, &fakeLearningAdmin{})
		return service
	}

	t.Run("методист видит журнал и сводку", func(t *testing.T) {
		router := newAdminRouter(methodist, &fakeContent{}, newService())

		rec := perform(t, router, http.MethodGet, "/api/admin/ai/requests?kind=suggest_short_answer&status=success", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body aiRequestPageResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if len(body.Items) != 1 || body.Items[0].Kind != ai.TemplateSuggestAnswer {
			t.Fatalf("журнал = %+v", body.Items)
		}
		if body.Total != 1 || body.Page != 1 || body.PageSize != 100 {
			t.Fatalf("пагинация = total:%d page:%d page_size:%d", body.Total, body.Page, body.PageSize)
		}
		if journal.filter.Kind != ai.TemplateSuggestAnswer || journal.filter.Status == nil || *journal.filter.Status != ai.RequestSuccess {
			t.Fatalf("фильтр не передан: %+v", journal.filter)
		}
		if journal.filter.Page != 1 || journal.filter.PageSize != 100 {
			t.Fatalf("пагинация не передана: %+v", journal.filter)
		}

		rec = perform(t, router, http.MethodGet, "/api/admin/ai/usage", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var usageBody struct {
			Items []aiUsageResponse `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &usageBody); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if len(usageBody.Items) != 1 || usageBody.Items[0].Day != "2026-11-29" {
			t.Fatalf("сводка = %+v", usageBody.Items)
		}
	})

	t.Run("ученик не получает доступ", func(t *testing.T) {
		router := newAdminRouter(student, &fakeContent{}, newService())

		if rec := perform(t, router, http.MethodGet, "/api/admin/ai/requests", ""); rec.Code != http.StatusForbidden {
			t.Fatalf("журнал: статус = %d", rec.Code)
		}
		if rec := perform(t, router, http.MethodGet, "/api/admin/ai/usage", ""); rec.Code != http.StatusForbidden {
			t.Fatalf("сводка: статус = %d", rec.Code)
		}
	})

	t.Run("номер страницы нормализуется", func(t *testing.T) {
		router := newAdminRouter(methodist, &fakeContent{}, newService())

		rec := perform(t, router, http.MethodGet, "/api/admin/ai/requests?page=3", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d", rec.Code)
		}
		var body aiRequestPageResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.Page != 3 || journal.filter.Page != 3 {
			t.Fatalf("страница = %d, фильтр = %+v", body.Page, journal.filter)
		}

		rec = perform(t, router, http.MethodGet, "/api/admin/ai/requests?page=-1", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d", rec.Code)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.Page != 1 || journal.filter.Page != 1 {
			t.Fatalf("страница = %d, фильтр = %+v", body.Page, journal.filter)
		}
	})

	t.Run("неизвестный статус игнорируется", func(t *testing.T) {
		router := newAdminRouter(methodist, &fakeContent{}, newService())

		rec := perform(t, router, http.MethodGet, "/api/admin/ai/requests?status=broken", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d", rec.Code)
		}
		if journal.filter.Status != nil {
			t.Fatalf("неизвестный статус не должен попадать в фильтр: %+v", journal.filter.Status)
		}
	})
}
