package profile

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/shared/httpserver"
)

func newProfileRouter(env *testEnv, user *auth.User) *gin.Engine {
	gin.SetMode(gin.TestMode)

	csrf := httpserver.NewCSRF("test-secret", false, func(*gin.Context) string { return "profile" })
	handler := NewHandler(env.service, csrf, slog.New(slog.NewTextHandler(io.Discard, nil)), "Верно")
	router := gin.New()
	router.Use(func(c *gin.Context) {
		auth.WithUser(c, user)
		c.Next()
	})
	router.GET("/api/me", handler.Me)
	router.GET("/api/me/profile", handler.GetProfile)
	router.PATCH("/api/me/profile", handler.UpdateProfile)
	router.GET("/api/me/goals", handler.GetGoals)
	router.PUT("/api/me/goals", handler.SaveGoals)
	router.GET("/api/me/settings", handler.GetSettings)
	router.PATCH("/api/me/settings", handler.UpdateSettings)
	router.POST("/api/me/delete-request", handler.DeleteRequest)

	return router
}

func TestProfileHandlers(t *testing.T) {
	env := newTestEnv()
	user := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
	router := newProfileRouter(env, user)

	t.Run("пустой профиль", func(t *testing.T) {
		rec := performJSONRequest(t, router, http.MethodGet, "/api/me", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d", rec.Code)
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body["profile"] != nil {
			t.Fatalf("профиль = %v", body["profile"])
		}
	})

	t.Run("без даты рождения", func(t *testing.T) {
		rec := performJSONRequest(t, router, http.MethodPatch, "/api/me/profile", `{"first_name":"Иван","last_name":"Петров"}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("сохранение профиля", func(t *testing.T) {
		rec := performJSONRequest(t, router, http.MethodPatch, "/api/me/profile", `{
			"first_name": "Иван",
			"last_name": "Петров",
			"birth_date": "2010-05-01",
			"grade": 9,
			"timezone": "Europe/Moscow"
		}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело %s", rec.Code, rec.Body.String())
		}

		rec = performJSONRequest(t, router, http.MethodGet, "/api/me/profile", "")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Иван") {
			t.Fatalf("профиль не сохранён: %s", rec.Body.String())
		}
	})

	t.Run("учебные цели", func(t *testing.T) {
		examID := uuid.Must(uuid.NewV7()).String()
		rec := performJSONRequest(t, router, http.MethodPut, "/api/me/goals", `{
			"exam_id": "`+examID+`",
			"exam_date": "2027-06-01",
			"target_score": 80,
			"weekly_minutes": 300
		}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело %s", rec.Code, rec.Body.String())
		}

		rec = performJSONRequest(t, router, http.MethodGet, "/api/me/goals", "")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"target_score":80`) {
			t.Fatalf("цель не сохранена: %s", rec.Body.String())
		}
	})

	t.Run("настройки", func(t *testing.T) {
		rec := performJSONRequest(t, router, http.MethodPatch, "/api/me/settings", `{"email_notifications": false}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"email_notifications":false`) {
			t.Fatalf("настройки = %s", rec.Body.String())
		}
	})

	t.Run("удаление аккаунта", func(t *testing.T) {
		rec := performJSONRequest(t, router, http.MethodPost, "/api/me/delete-request", "{}")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело %s", rec.Code, rec.Body.String())
		}
		if len(env.anonymizer.calls) != 1 {
			t.Fatalf("обезличивание не вызвано: %v", env.anonymizer.calls)
		}
	})
}

func performJSONRequest(t *testing.T, router *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()

	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	return rec
}

func TestUpdateSettingsSessionReminders(t *testing.T) {
	env := newTestEnv()
	user := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
	router := newProfileRouter(env, user)

	rec := performJSONRequest(t, router, http.MethodPatch, "/api/me/settings", `{"session_reminders":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Settings struct {
			EmailNotifications bool `json:"email_notifications"`
			WeeklyReport       bool `json:"weekly_report"`
			SessionReminders   bool `json:"session_reminders"`
		} `json:"settings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("ответ не JSON: %v", err)
	}
	if body.Settings.SessionReminders {
		t.Fatal("напоминания не отключены")
	}
	if !body.Settings.EmailNotifications || !body.Settings.WeeklyReport {
		t.Fatalf("частичное обновление сбросило другие настройки: %+v", body.Settings)
	}
}

func TestUpdateSettingsFull(t *testing.T) {
	env := newTestEnv()
	user := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
	router := newProfileRouter(env, user)

	rec := performJSONRequest(t, router, http.MethodPatch, "/api/me/settings", `{"email_notifications":false,"weekly_report":false,"session_reminders":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d", rec.Code)
	}
	var body struct {
		Settings struct {
			EmailNotifications bool `json:"email_notifications"`
			WeeklyReport       bool `json:"weekly_report"`
			SessionReminders   bool `json:"session_reminders"`
		} `json:"settings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("ответ не JSON: %v", err)
	}
	if body.Settings.EmailNotifications || body.Settings.WeeklyReport || body.Settings.SessionReminders {
		t.Fatalf("настройки = %+v", body.Settings)
	}
}

func newSettingsRouter(env *testEnv, user *auth.User) (*gin.Engine, *httpserver.CSRF) {
	gin.SetMode(gin.TestMode)
	csrf := httpserver.NewCSRF("test-secret", false, func(*gin.Context) string { return "profile" })
	handler := NewHandler(env.service, csrf, slog.New(slog.NewTextHandler(io.Discard, nil)), "Верно")
	router := gin.New()
	router.Use(func(c *gin.Context) {
		auth.WithUser(c, user)
		c.Next()
	})
	router.Use(csrf.Middleware())
	router.GET("/token", func(c *gin.Context) { c.String(http.StatusOK, csrf.Token(c)) })
	handler.RegisterHTML(router)
	return router, csrf
}

func fetchProfileToken(t *testing.T, router *gin.Engine) (string, *http.Cookie) {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/token", nil))
	token := strings.TrimSpace(rec.Body.String())
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "csrf_token" {
			return token, cookie
		}
	}
	t.Fatal("cookie CSRF не установлена")
	return "", nil
}

func TestSettingsPageRendersAndSaves(t *testing.T) {
	env := newTestEnv()
	user := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
	router, _ := newSettingsRouter(env, user)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/settings", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, part := range []string{"Email-уведомления", "Недельный отчёт", "Напоминания о запланированных занятиях", `name="session_reminders"`, `name="csrf_token"`, "Родитель", `action="/app/parent-invites"`} {
		if !strings.Contains(body, part) {
			t.Fatalf("страница не содержит %q", part)
		}
	}

	token, cookie := fetchProfileToken(t, router)
	form := strings.NewReader("email_notifications=on&session_reminders=on")
	req := httptest.NewRequest(http.MethodPost, "/app/settings", form)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", token)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("статус = %d, тело %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Location") != "/app/settings?saved=1" {
		t.Fatalf("Location = %q", rec.Header().Get("Location"))
	}

	settings, err := env.service.GetSettings(context.Background(), user.ID)
	if err != nil {
		t.Fatalf("настройки: %v", err)
	}
	if !settings.EmailNotifications || settings.WeeklyReport || !settings.SessionReminders {
		t.Fatalf("настройки = %+v", settings)
	}
}

// TestSettingsPageHidesParentInviteForParent проверяет, что блок приглашения
// родителя виден только ученику.
func TestSettingsPageHidesParentInviteForParent(t *testing.T) {
	env := newTestEnv()
	user := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "parent@example.ru", Role: auth.RoleParent, Status: auth.StatusActive}
	router, _ := newSettingsRouter(env, user)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/settings", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "/app/parent-invites") {
		t.Fatalf("родителю показана форма приглашения")
	}
}

func TestSettingsPageRequiresCSRF(t *testing.T) {
	env := newTestEnv()
	user := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
	router, _ := newSettingsRouter(env, user)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/app/settings", strings.NewReader("email_notifications=on")))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("статус = %d", rec.Code)
	}
}
