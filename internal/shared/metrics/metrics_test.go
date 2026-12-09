package metrics

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func newTestMetrics(t *testing.T) *Metrics {
	t.Helper()
	return New(Options{
		OutboxPending: func(context.Context) (float64, error) { return 3, nil },
		ReviewPending: func(context.Context) (float64, error) { return 2, nil },
		AIDailyCost:   func(context.Context) (float64, error) { return 1.5, nil },
		AIDailyBudget: func() float64 { return 10 },
	})
}

func scrape(t *testing.T, m *Metrics, token string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	for name, value := range header {
		req.Header.Set(name, value)
	}
	rec := httptest.NewRecorder()
	m.Handler(token).ServeHTTP(rec, req)
	return rec
}

func TestMetricsExposition(t *testing.T) {
	gin.SetMode(gin.TestMode)
	m := newTestMetrics(t)

	router := gin.New()
	router.Use(m.Middleware())
	router.GET("/users/:id", func(c *gin.Context) { c.Status(http.StatusOK) })
	router.GET("/boom", func(c *gin.Context) { c.Status(http.StatusInternalServerError) })

	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/users/123", nil))
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/boom", nil))
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/missing", nil))

	rec := scrape(t, m, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, part := range []string{
		`http_requests_total{method="GET",route="/users/:id",status="2xx"} 1`,
		`http_requests_total{method="GET",route="/boom",status="5xx"} 1`,
		`http_requests_total{method="GET",route="unmatched",status="4xx"} 1`,
		`http_request_duration_seconds_count{method="GET",route="/users/:id"} 1`,
		`http_requests_in_flight 0`,
		`notify_outbox_pending 3`,
		`review_queue_pending 2`,
		`ai_daily_cost 1.5`,
		`ai_daily_budget 10`,
	} {
		if !strings.Contains(body, part) {
			t.Fatalf("метрики не содержат %q\n%s", part, body)
		}
	}
}

func TestMetricsLabelsContainNoPersonalData(t *testing.T) {
	gin.SetMode(gin.TestMode)
	m := newTestMetrics(t)

	router := gin.New()
	router.Use(m.Middleware())
	router.GET("/users/:id", func(c *gin.Context) { c.Status(http.StatusOK) })
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/users/123?email=student@example.ru", nil))

	var httpLines []string
	for _, line := range strings.Split(scrape(t, m, "", nil).Body.String(), "\n") {
		if strings.HasPrefix(line, "http_requests_total") {
			httpLines = append(httpLines, line)
		}
	}
	if len(httpLines) == 0 {
		t.Fatal("нет метрик HTTP-запросов")
	}
	for _, line := range httpLines {
		for _, forbidden := range []string{"123", "student@example.ru", "user_id", "email"} {
			if strings.Contains(line, forbidden) {
				t.Fatalf("метки содержат %q: %s", forbidden, line)
			}
		}
	}
}

func TestMetricsHandlerToken(t *testing.T) {
	m := newTestMetrics(t)

	tests := []struct {
		name       string
		header     map[string]string
		wantStatus int
	}{
		{name: "без токена", header: nil, wantStatus: http.StatusUnauthorized},
		{name: "неверный токен", header: map[string]string{"X-Metrics-Token": "wrong"}, wantStatus: http.StatusForbidden},
		{name: "верный токен", header: map[string]string{"X-Metrics-Token": "secret"}, wantStatus: http.StatusOK},
		{name: "bearer", header: map[string]string{"Authorization": "Bearer secret"}, wantStatus: http.StatusOK},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rec := scrape(t, m, "secret", test.header)
			if rec.Code != test.wantStatus {
				t.Fatalf("статус = %d, ожидался %d", rec.Code, test.wantStatus)
			}
			if test.wantStatus != http.StatusOK && strings.Contains(rec.Body.String(), "notify_outbox_pending") {
				t.Fatal("метрики раскрыты без действующего токена")
			}
		})
	}
}

func TestMetricsProviderErrorSkipsValue(t *testing.T) {
	m := New(Options{
		OutboxPending: func(context.Context) (float64, error) { return 0, errors.New("сбой источника") },
		ReviewPending: func(context.Context) (float64, error) { return 5, nil },
	})

	body := scrape(t, m, "", nil).Body.String()
	if strings.Contains(body, "notify_outbox_pending") {
		t.Fatalf("метрика с ошибкой источника опубликована\n%s", body)
	}
	if !strings.Contains(body, "review_queue_pending 5") {
		t.Fatalf("исправная метрика не опубликована\n%s", body)
	}
}

func TestStatusClass(t *testing.T) {
	tests := map[int]string{
		200: "2xx", 204: "2xx", 301: "3xx", 404: "4xx", 500: "5xx", 0: "0",
	}
	for code, want := range tests {
		if got := statusClass(code); got != want {
			t.Fatalf("statusClass(%d) = %q, ожидалось %q", code, got, want)
		}
	}
}
