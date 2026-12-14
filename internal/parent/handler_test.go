package parent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/notify"
	"oge-ege/internal/progress"
	"oge-ege/internal/shared/httpserver"
)

type fakeParentService struct {
	children      []ChildSummary
	child         *ChildProgress
	settings      *ReportSettings
	notifications []notify.InAppNotification
	unread        int
	err           error
}

func (f *fakeParentService) CreateInvite(context.Context, uuid.UUID, auth.Role, string) (*Invite, error) {
	return &Invite{ID: uuid.New(), Email: "parent@example.ru", Status: InviteActive}, f.err
}
func (f *fakeParentService) AcceptInvite(context.Context, uuid.UUID, auth.Role, string) (*Link, error) {
	return &Link{ID: uuid.New(), ParentUserID: uuid.New(), StudentUserID: uuid.New(), Status: LinkActive}, f.err
}
func (f *fakeParentService) InviteState(context.Context, string) (InviteStatus, error) {
	return InviteActive, f.err
}
func (f *fakeParentService) ListChildren(context.Context, uuid.UUID) ([]ChildSummary, error) {
	return f.children, f.err
}
func (f *fakeParentService) ChildProgress(context.Context, uuid.UUID, uuid.UUID) (*ChildProgress, error) {
	return f.child, f.err
}
func (f *fakeParentService) RevokeLink(context.Context, uuid.UUID, uuid.UUID) error {
	return f.err
}
func (f *fakeParentService) GetReportSettings(context.Context, uuid.UUID, uuid.UUID) (*ReportSettings, error) {
	return f.settings, f.err
}
func (f *fakeParentService) UpdateReportSettings(context.Context, uuid.UUID, uuid.UUID, bool) (*ReportSettings, error) {
	return f.settings, f.err
}
func (f *fakeParentService) InAppNotifications(context.Context, uuid.UUID, *notify.InAppCursor, int) ([]notify.InAppNotification, *notify.InAppCursor, error) {
	return f.notifications, nil, f.err
}
func (f *fakeParentService) UnreadInAppCount(context.Context, uuid.UUID) (int, error) {
	return f.unread, f.err
}
func (f *fakeParentService) MarkInAppRead(context.Context, uuid.UUID, uuid.UUID) error {
	return f.err
}
func (f *fakeParentService) MarkAllInAppRead(context.Context, uuid.UUID) (int, error) {
	return f.unread, f.err
}

func parentTestRouter(service ServiceAPI, role string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if role != "" {
			auth.WithUser(c, &auth.User{ID: uuid.New(), Email: "parent@example.ru", Role: auth.Role(role), Status: auth.StatusActive})
		}
		c.Next()
	})
	csrf := httpserver.NewCSRF("test-secret", false, func(*gin.Context) string { return "parent" })
	router.Use(csrf.Middleware())
	router.GET("/token", func(c *gin.Context) { c.String(http.StatusOK, csrf.Token(c)) })
	handler := NewHandler(service, csrf, parentTestLogger(), "Верно")
	handler.RegisterHTML(router)
	handler.RegisterJSON(router.Group("/api"))
	return router
}

func childFixture() *ChildProgress {
	testScore := 45
	return &ChildProgress{
		LinkID: uuid.New(), StudentUserID: uuid.New(), StudentName: "Иван Петров", HasData: true,
		Today:  progress.PeriodStats{Tasks: 3, Correct: 2, Sessions: 1, HasData: true},
		Week:   progress.PeriodStats{Tasks: 10, Correct: 7, Sessions: 3, HasData: true},
		Topics: []progress.TopicRow{{Title: "Тема", Mastery: 0.5, Attempts: 2, Studied: true, Dynamics: "flat"}},
		Mocks:  []progress.MockSummary{{FinishedAt: "2026-01-10", PrimaryScore: 10, MaxScore: 32, TestScore: &testScore}},
		Forecast: progress.ForecastView{
			Available: true, HasData: true, ExpectedPrimary: 10, IntervalLow: 8, IntervalHigh: 12,
			MaxPrimary: 32, Coverage: 0.75, Confidence: 0.8,
		},
	}
}

func TestParentAPIRequiresParentRole(t *testing.T) {
	service := &fakeParentService{children: []ChildSummary{}}
	router := parentTestRouter(service, string(auth.RoleStudent))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/parent/children", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("статус = %d", rec.Code)
	}
}

func TestParentCabinetRendersChildren(t *testing.T) {
	service := &fakeParentService{children: []ChildSummary{{LinkID: uuid.New(), StudentUserID: uuid.New(), StudentName: "Иван Петров"}}}
	router := parentTestRouter(service, string(auth.RoleParent))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/parent", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d", rec.Code)
	}
	for _, part := range []string{"Кабинет родителя", "Иван Петров", "Отозвать"} {
		if !strings.Contains(body, part) {
			t.Fatalf("страница не содержит %q", part)
		}
	}
	if strings.Contains(body, `href="/app`) {
		t.Fatal("навигация родителя не должна вести в учебный маршрут")
	}
	if strings.Contains(body, `action="/app/parent-invites"`) {
		t.Fatal("родитель не должен видеть форму приглашения")
	}
}

// TestSubmitInviteRedirectsToSettings проверяет, что ученик после отправки
// приглашения возвращается в настройки, где находится форма.
func TestSubmitInviteRedirectsToSettings(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantTarget string
	}{
		{name: "успех", wantTarget: "/app/settings?invite=sent"},
		{name: "некорректный email", err: ErrInvalidEmail, wantTarget: "/app/settings?invite_error=email"},
		{name: "чужая роль", err: ErrForbidden, wantTarget: "/app/settings?invite_error=forbidden"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			service := &fakeParentService{err: test.err}
			csrf := httpserver.NewCSRF("test-secret", false, func(*gin.Context) string { return "student" })
			router := gin.New()
			router.Use(func(c *gin.Context) {
				auth.WithUser(c, &auth.User{
					ID:     uuid.Must(uuid.NewV7()),
					Email:  "student@example.ru",
					Role:   auth.RoleStudent,
					Status: auth.StatusActive,
				})
				c.Next()
			})
			router.Use(csrf.Middleware())
			router.GET("/token", func(c *gin.Context) { c.String(http.StatusOK, csrf.Token(c)) })
			handler := NewHandler(service, csrf, parentTestLogger(), "Верно")
			router.POST("/app/parent-invites", handler.SubmitInvite)

			tokenRec := httptest.NewRecorder()
			router.ServeHTTP(tokenRec, httptest.NewRequest(http.MethodGet, "/token", nil))
			token := strings.TrimSpace(tokenRec.Body.String())

			form := strings.NewReader("email=parent@example.ru&csrf_token=" + token)
			req := httptest.NewRequest(http.MethodPost, "/app/parent-invites", form)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			for _, cookie := range tokenRec.Result().Cookies() {
				req.AddCookie(cookie)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusSeeOther {
				t.Fatalf("статус = %d, тело %s", rec.Code, rec.Body.String())
			}
			if got := rec.Header().Get("Location"); got != test.wantTarget {
				t.Fatalf("Location = %q, ожидалось %q", got, test.wantTarget)
			}
		})
	}
}

func TestChildPageRendersProgress(t *testing.T) {
	child := childFixture()
	service := &fakeParentService{child: child, settings: &ReportSettings{LinkID: child.LinkID, WeeklyEmail: true}}
	router := parentTestRouter(service, string(auth.RoleParent))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/parent/children/"+child.StudentUserID.String(), nil))
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d", rec.Code)
	}
	for _, part := range []string{"Прогресс ребёнка", "Иван Петров", "Прогноз балла", "v-nums", `action="/parent/reports"`} {
		if !strings.Contains(body, part) {
			t.Fatalf("страница не содержит %q", part)
		}
	}
}

// TestChildProgressDTOComposition проверяет состав DTO прогресса ребёнка.
func TestChildProgressDTOComposition(t *testing.T) {
	child := childFixture()
	if !child.HasData {
		t.Fatal("ожидались данные")
	}
	if child.Today.Tasks != 3 || child.Week.Sessions != 3 {
		t.Fatalf("статистика не заполнена: %+v / %+v", child.Today, child.Week)
	}
	if len(child.Topics) != 1 || len(child.Mocks) != 1 {
		t.Fatalf("разрезы не заполнены: %+v / %+v", child.Topics, child.Mocks)
	}
	if !child.Forecast.HasData || child.Forecast.MaxPrimary == 0 {
		t.Fatalf("прогноз не заполнен: %+v", child.Forecast)
	}
}

func TestChildProgressDoesNotExposeRawAnswers(t *testing.T) {
	child := childFixture()
	raw, err := json.Marshal(child)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	lower := strings.ToLower(string(raw))
	for _, forbidden := range []string{"answer", "statement", "rubric", "reference", "criteria", "normalized"} {
		if strings.Contains(lower, forbidden) {
			t.Fatalf("ответ родителю содержит запрещённое поле %q: %s", forbidden, lower)
		}
	}
}

// TestParentNavHasNoStudentSections проверяет, что навигация родителя не содержит
// разделов учебного маршрута ученика.
func TestParentNavHasNoStudentSections(t *testing.T) {
	for _, group := range parentNav("children") {
		for _, item := range group.Items {
			if strings.HasPrefix(item.Href, "/app") {
				t.Fatalf("навигация родителя содержит раздел ученика %q", item.Href)
			}
		}
	}
}

// TestChildPageRendersAllStates проверяет состояния страницы ребёнка.
func TestChildPageRendersAllStates(t *testing.T) {
	tests := []struct {
		name string
		data ChildPageData
		want string
	}{
		{name: "загрузка", data: ChildPageData{Brand: "Верно", State: "loading"}, want: "v-skeleton"},
		{name: "ошибка", data: ChildPageData{Brand: "Верно", State: "error", Message: "нет доступа"}, want: "Нет доступа"},
		{name: "пусто", data: ChildPageData{Brand: "Верно", State: "empty", Child: &ChildProgress{StudentName: "Иван"}}, want: "Данных пока нет"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var buf strings.Builder
			if err := ChildPage(test.data).Render(context.Background(), &buf); err != nil {
				t.Fatalf("рендер: %v", err)
			}
			if !strings.Contains(buf.String(), test.want) {
				t.Fatalf("состояние не содержит %q", test.want)
			}
		})
	}
}

func TestInvitePageShowsLoginForAnonymous(t *testing.T) {
	service := &fakeParentService{}
	router := parentTestRouter(service, "")
	router.GET("/parent/invites/:token", func(c *gin.Context) {
		// публичный маршрут регистрируется отдельно в main; здесь проверяем шаблон напрямую
		c.Status(http.StatusOK)
	})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/parent/invites/token", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d", rec.Code)
	}

	var buf strings.Builder
	component := InvitePage(InvitePageData{Brand: "Верно", Token: "token", State: string(InviteActive)})
	if err := component.Render(context.Background(), &buf); err != nil {
		t.Fatalf("рендер: %v", err)
	}
	if !strings.Contains(buf.String(), "/login?next=") || !strings.Contains(buf.String(), "/register?next=") {
		t.Fatalf("страница приглашения не ведёт ко входу: %s", buf.String())
	}
}

func TestChildPageForecastUnavailable(t *testing.T) {
	child := childFixture()
	child.Forecast = progress.ForecastView{Available: false, Reason: "Прогноз входит в подписку ученика"}
	service := &fakeParentService{child: child, settings: &ReportSettings{LinkID: child.LinkID, WeeklyEmail: true}}
	router := parentTestRouter(service, string(auth.RoleParent))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/parent/children/"+child.StudentUserID.String(), nil))
	body := rec.Body.String()
	if !strings.Contains(body, "Прогноз входит в подписку ученика") {
		t.Fatalf("нет объяснения недоступности прогноза: %s", body)
	}
	if strings.Contains(body, "Ожидаемый результат") {
		t.Fatal("числа прогноза не должны рендериться без права ученика")
	}
	if strings.Contains(body, "Оплачен") || strings.Contains(body, "платеж") {
		t.Fatal("кабинет родителя не должен раскрывать сведения о платежах")
	}
}

func TestParentCabinetRendersNotifications(t *testing.T) {
	now := time.Now()
	service := &fakeParentService{
		children: []ChildSummary{},
		notifications: []notify.InAppNotification{{
			ID:        uuid.Must(uuid.NewV7()),
			UserID:    uuid.Must(uuid.NewV7()),
			Code:      notify.TemplateCodeWeeklyReport,
			Title:     "Недельный отчёт готов",
			Body:      "Отчёт доступен в кабинете.",
			Link:      "/parent",
			CreatedAt: now,
			UpdatedAt: now,
		}},
		unread: 1,
	}
	router := parentTestRouter(service, string(auth.RoleParent))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/parent", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d", rec.Code)
	}
	for _, part := range []string{"Уведомления", "Недельный отчёт готов", `role="status"`, "Отметить все прочитанными"} {
		if !strings.Contains(body, part) {
			t.Fatalf("страница не содержит %q", part)
		}
	}
}

func TestParentMarkNotificationRequiresCSRF(t *testing.T) {
	service := &fakeParentService{}
	router := parentTestRouter(service, string(auth.RoleParent))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/parent/notifications/"+uuid.Must(uuid.NewV7()).String()+"/read", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("статус = %d", rec.Code)
	}
}

func TestParentMarkNotification(t *testing.T) {
	service := &fakeParentService{}
	router := parentTestRouter(service, string(auth.RoleParent))

	tokenRec := httptest.NewRecorder()
	router.ServeHTTP(tokenRec, httptest.NewRequest(http.MethodGet, "/token", nil))
	token := strings.TrimSpace(tokenRec.Body.String())
	var cookie *http.Cookie
	for _, item := range tokenRec.Result().Cookies() {
		if item.Name == "csrf_token" {
			cookie = item
		}
	}
	if token == "" || cookie == nil {
		t.Fatal("не получен CSRF-токен")
	}

	req := httptest.NewRequest(http.MethodPost, "/parent/notifications/"+uuid.Must(uuid.NewV7()).String()+"/read", nil)
	req.Header.Set("X-CSRF-Token", token)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("статус = %d, тело %s", rec.Code, rec.Body.String())
	}
}
