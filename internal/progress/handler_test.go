package progress

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/shared/render/ui"
)

type fakeProgressService struct {
	overview *Overview
	forecast *ForecastView
	err      error
}

func (f *fakeProgressService) Overview(context.Context, uuid.UUID) (*Overview, error) {
	return f.overview, f.err
}

func (f *fakeProgressService) Forecast(context.Context, uuid.UUID) (*ForecastView, error) {
	return f.forecast, f.err
}

func progressTestRouter(service ServiceAPI, role string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if role != "" {
			auth.WithUser(c, &auth.User{ID: uuid.New(), Email: "student@example.ru", Role: auth.Role(role), Status: auth.StatusActive})
		}
		c.Next()
	})
	handler := NewHandler(service, progressTestLogger(), "Верно")
	handler.RegisterHTML(router)
	handler.RegisterJSON(router)
	return router
}

func overviewFixture() *Overview {
	testScore := 45
	return &Overview{
		HasGoal: true, ExamTitle: "Математика", ExamYearLabel: "2026/2027", HasData: true,
		Today:  PeriodStats{Tasks: 3, Correct: 2, Seconds: 600, Sessions: 1, HasData: true},
		Week:   PeriodStats{Tasks: 10, Correct: 7, Seconds: 1800, Sessions: 3, HasData: true},
		Topics: []TopicRow{{Title: "Тема", Mastery: 0.5, Attempts: 2, Studied: true, Dynamics: "flat"}},
		Kims:   []KimRow{{Number: 1, MaxPrimaryScore: 1, Probability: 0.5, Contribution: 0.5, Studied: true}},
		Forecast: ForecastView{
			HasData: true, ExpectedPrimary: 10, IntervalLow: 8, IntervalHigh: 12,
			MaxPrimary: 32, TestScore: &testScore, Coverage: 0.75, Confidence: 0.8,
		},
	}
}

func TestAPIGetOverview(t *testing.T) {
	service := &fakeProgressService{overview: overviewFixture()}

	t.Run("ученик получает контракт", func(t *testing.T) {
		router := progressTestRouter(service, string(auth.RoleStudent))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/progress", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d", rec.Code)
		}
		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("разобрать JSON: %v", err)
		}
		for _, key := range []string{"has_goal", "today", "week", "topics", "kims", "forecast"} {
			if _, ok := payload[key]; !ok {
				t.Fatalf("в ответе нет %q: %s", key, rec.Body.String())
			}
		}
	})

	t.Run("родитель получает отказ", func(t *testing.T) {
		router := progressTestRouter(service, string(auth.RoleParent))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/progress", nil))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d", rec.Code)
		}
	})

	t.Run("без сессии отказ", func(t *testing.T) {
		router := progressTestRouter(service, "")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/progress", nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("статус = %d", rec.Code)
		}
	})
}

func TestAPIGetForecastNoData(t *testing.T) {
	service := &fakeProgressService{forecast: &ForecastView{HasData: false}}
	router := progressTestRouter(service, string(auth.RoleStudent))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/progress/forecast", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"has_data":false`) {
		t.Fatalf("нет признака отсутствия данных: %s", rec.Body.String())
	}
}

func TestShowProgressStates(t *testing.T) {
	tests := []struct {
		name     string
		service  *fakeProgressService
		role     string
		wantCode int
		wantText string
	}{
		{
			name: "нет цели", service: &fakeProgressService{err: ErrNoGoal}, role: string(auth.RoleStudent),
			wantCode: http.StatusOK, wantText: "Учебная цель не задана",
		},
		{
			name: "есть данные", service: &fakeProgressService{overview: overviewFixture()}, role: string(auth.RoleStudent),
			wantCode: http.StatusOK, wantText: "Прогноз балла",
		},
		{
			name: "ошибка загрузки", service: &fakeProgressService{err: errors.New("boom")}, role: string(auth.RoleStudent),
			wantCode: http.StatusInternalServerError, wantText: "Не удалось загрузить прогресс",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			router := progressTestRouter(test.service, test.role)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/progress", nil))
			if rec.Code != test.wantCode {
				t.Fatalf("статус = %d", rec.Code)
			}
			if !strings.Contains(rec.Body.String(), test.wantText) {
				t.Fatalf("страница не содержит %q", test.wantText)
			}
		})
	}
}

func TestProgressPageUsesDesignSystemAndNumbers(t *testing.T) {
	router := progressTestRouter(&fakeProgressService{overview: overviewFixture()}, string(auth.RoleStudent))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/progress", nil))
	body := rec.Body.String()
	for _, part := range []string{"v-nums", "v-card", "v-section", `href="/app/progress"`, "Прогресс", `action="/app/parent-invites"`} {
		if !strings.Contains(body, part) {
			t.Fatalf("страница не содержит %q", part)
		}
	}
}

// TestProgressPageRendersAllStates проверяет, что экран прогресса поддерживает
// состояния загрузки, пустого результата, ошибки и недоступности.
func TestProgressPageRendersAllStates(t *testing.T) {
	tests := []struct {
		state string
		want  string
	}{
		{state: stateLoading, want: "v-skeleton"},
		{state: stateUnavailable, want: "Прогресс недоступен"},
		{state: stateError, want: "Не удалось загрузить прогресс"},
		{state: stateEmpty, want: "Пока нет данных"},
		{state: stateNoGoal, want: "Учебная цель не задана"},
	}
	for _, test := range tests {
		t.Run(test.state, func(t *testing.T) {
			var buf strings.Builder
			if err := ProgressPage(PageData{Brand: "Верно", State: test.state, Message: "ошибка"}).Render(context.Background(), &buf); err != nil {
				t.Fatalf("рендер: %v", err)
			}
			if !strings.Contains(buf.String(), test.want) {
				t.Fatalf("состояние %q не содержит %q", test.state, test.want)
			}
		})
	}
}

func TestProgressNavItem(t *testing.T) {
	studentNav := ui.CabinetNav("progress")
	found := false
	for _, group := range studentNav {
		for _, item := range group.Items {
			if item.Label == "Прогресс" && item.Href == "/app/progress" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("в навигации ученика нет пункта «Прогресс»")
	}
}

func TestProgressPageForecastUnavailableWithoutNumbers(t *testing.T) {
	overview := overviewFixture()
	overview.Forecast = ForecastView{Available: false, Reason: "Прогноз балла входит в подписку на трек."}
	router := progressTestRouter(&fakeProgressService{overview: overview}, string(auth.RoleStudent))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/progress", nil))
	body := rec.Body.String()
	if !strings.Contains(body, "Прогноз балла входит в подписку") {
		t.Fatalf("нет объяснения недоступности прогноза: %s", body)
	}
	if strings.Contains(body, "Ожидаемый результат") {
		t.Fatal("числа прогноза не должны рендериться без права")
	}
	if !strings.Contains(body, "Освоение тем") {
		t.Fatal("статистика и разрезы должны оставаться доступными")
	}
}
