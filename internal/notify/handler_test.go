package notify

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/shared/httpserver"
)

type fakeInAppService struct {
	items []InAppNotification
	err   error
}

func (f *fakeInAppService) ListInApp(_ context.Context, userID uuid.UUID, _ *InAppCursor, _ int) ([]InAppNotification, *InAppCursor, error) {
	if f.err != nil {
		return nil, nil, f.err
	}
	var items []InAppNotification
	for _, item := range f.items {
		if item.UserID == userID {
			items = append(items, item)
		}
	}
	return items, nil, nil
}

func (f *fakeInAppService) UnreadInAppCount(_ context.Context, userID uuid.UUID) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	count := 0
	for _, item := range f.items {
		if item.UserID == userID && item.ReadAt == nil {
			count++
		}
	}
	return count, nil
}

func (f *fakeInAppService) MarkInAppRead(_ context.Context, userID, id uuid.UUID) error {
	if f.err != nil {
		return f.err
	}
	for i := range f.items {
		if f.items[i].ID == id && f.items[i].UserID == userID {
			if f.items[i].ReadAt == nil {
				now := time.Now()
				f.items[i].ReadAt = &now
			}
			return nil
		}
	}
	return ErrInAppNotFound
}

func (f *fakeInAppService) MarkAllInAppRead(_ context.Context, userID uuid.UUID) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	now := time.Now()
	count := 0
	for i := range f.items {
		if f.items[i].UserID == userID && f.items[i].ReadAt == nil {
			f.items[i].ReadAt = &now
			count++
		}
	}
	return count, nil
}

func notifyTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

type notifyFixture struct {
	router  *gin.Engine
	csrf    *httpserver.CSRF
	service *fakeInAppService
	userID  uuid.UUID
	token   string
	cookie  *http.Cookie
}

func newNotifyFixture(t *testing.T) *notifyFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)

	userID := uuid.Must(uuid.NewV7())
	service := &fakeInAppService{}
	csrf := httpserver.NewCSRF("test-secret", false, func(*gin.Context) string { return "user-1" })

	router := gin.New()
	router.Use(csrf.Middleware())
	router.GET("/token", func(c *gin.Context) {
		c.String(http.StatusOK, csrf.Token(c))
	})
	handler := NewHandler(service, csrf, func(*gin.Context) (uuid.UUID, bool) { return userID, true }, notifyTestLogger(), "Верно")
	handler.RegisterHTML(router)

	token, cookie := fetchNotifyToken(t, router)
	return &notifyFixture{router: router, csrf: csrf, service: service, userID: userID, token: token, cookie: cookie}
}

func fetchNotifyToken(t *testing.T, router *gin.Engine) (string, *http.Cookie) {
	t.Helper()

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/token", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("токен: статус %d", rec.Code)
	}
	token := strings.TrimSpace(rec.Body.String())
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "csrf_token" {
			return token, cookie
		}
	}
	t.Fatal("cookie CSRF не установлена")
	return "", nil
}

func (f *notifyFixture) post(path string, withCSRF bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, nil)
	if withCSRF {
		req.Header.Set("X-CSRF-Token", f.token)
		req.AddCookie(f.cookie)
	}
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	return rec
}

func (f *notifyFixture) addItem(title string, unread bool) InAppNotification {
	item := InAppNotification{
		ID:        uuid.Must(uuid.NewV7()),
		UserID:    f.userID,
		Code:      TemplateCodeSessionReminder,
		Title:     title,
		Body:      "Текст уведомления",
		Link:      "/app/plan",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if !unread {
		now := time.Now()
		item.ReadAt = &now
	}
	f.service.items = append(f.service.items, item)
	return item
}

func TestShowInAppRendersFeed(t *testing.T) {
	fixture := newNotifyFixture(t)
	fixture.addItem("Напоминание о занятии", true)

	rec := httptest.NewRecorder()
	fixture.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/notifications", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, part := range []string{`role="status"`, "Непрочитанных:", "Напоминание о занятии", "Отметить все прочитанными", `href="/app/plan"`} {
		if !strings.Contains(body, part) {
			t.Fatalf("страница не содержит %q", part)
		}
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
}

func TestShowInAppEmptyState(t *testing.T) {
	fixture := newNotifyFixture(t)

	rec := httptest.NewRecorder()
	fixture.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/notifications", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Уведомлений пока нет") {
		t.Fatal("нет пустого состояния")
	}
}

func TestShowInAppErrorState(t *testing.T) {
	fixture := newNotifyFixture(t)
	fixture.service.err = errors.New("сбой")

	rec := httptest.NewRecorder()
	fixture.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/notifications", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("статус = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Не удалось загрузить уведомления") {
		t.Fatal("нет состояния ошибки")
	}
}

func TestMarkOneFullPost(t *testing.T) {
	fixture := newNotifyFixture(t)
	item := fixture.addItem("Непрочитанное", true)

	rec := fixture.post("/app/notifications/"+item.ID.String()+"/read", true)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("статус = %d, тело %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Location") != "/app/notifications" {
		t.Fatalf("Location = %q", rec.Header().Get("Location"))
	}
	if fixture.service.items[0].ReadAt == nil {
		t.Fatal("уведомление не отмечено")
	}
}

func TestMarkForeignNotificationNotFound(t *testing.T) {
	fixture := newNotifyFixture(t)
	foreign := uuid.Must(uuid.NewV7())

	rec := fixture.post("/app/notifications/"+foreign.String()+"/read", true)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("статус = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Уведомление не найдено") {
		t.Fatal("нет сообщения об отказе")
	}
}

func TestMarkOneRequiresCSRF(t *testing.T) {
	fixture := newNotifyFixture(t)
	item := fixture.addItem("Непрочитанное", true)

	rec := fixture.post("/app/notifications/"+item.ID.String()+"/read", false)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("статус = %d", rec.Code)
	}
	if fixture.service.items[0].ReadAt != nil {
		t.Fatal("операция выполнена без CSRF")
	}
}

func TestMarkAllFullPost(t *testing.T) {
	fixture := newNotifyFixture(t)
	fixture.addItem("Первое", true)
	fixture.addItem("Второе", true)

	rec := fixture.post("/app/notifications/read-all", true)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("статус = %d", rec.Code)
	}
	if count, _ := fixture.service.UnreadInAppCount(context.Background(), fixture.userID); count != 0 {
		t.Fatalf("непрочитанных = %d", count)
	}
}

func TestHXFragmentMarkOneNoCache(t *testing.T) {
	fixture := newNotifyFixture(t)
	item := fixture.addItem("Непрочитанное", true)

	rec := fixture.post("/hx/notifications/"+item.ID.String()+"/read", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Непрочитанных:") || strings.Contains(body, "Отметить все прочитанными") {
		t.Fatalf("фрагмент не обновился: %s", body)
	}
}

func TestHXFragmentMarkAllNoCache(t *testing.T) {
	fixture := newNotifyFixture(t)
	fixture.addItem("Первое", true)

	rec := fixture.post("/hx/notifications/read-all", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d", rec.Code)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
}
