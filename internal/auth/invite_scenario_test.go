package auth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// TestInviteNextScenario проверяет сценарий приглашения без схемы БД: ссылка
// ведёт на вход, регистрация сохраняет адрес возврата в письме, подтверждение
// email и вход возвращают к подтверждению привязки.
func TestInviteNextScenario(t *testing.T) {
	env := newTestEnv()
	router := newHTMLRouter(env)
	next := "/parent/invites/token-123"

	t.Run("форма входа сохраняет адрес возврата", func(t *testing.T) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/login?next="+url.QueryEscape(next), nil))
		if !strings.Contains(rec.Body.String(), `name="next" value="`+next+`"`) {
			t.Fatalf("форма входа не сохраняет next: %s", rec.Body.String())
		}
	})

	t.Run("регистрация передаёт адрес возврата в письмо", func(t *testing.T) {
		rec := performForm(t, router, "/register", url.Values{
			"email":         {"parent-invite@example.ru"},
			"password":      {"strong-password"},
			"role":          {"parent"},
			"personal_data": {"true"},
			"next":          {next},
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "Аккаунт создан") {
			t.Fatalf("страница не подтвердила регистрацию: %s", rec.Body.String())
		}
		link, ok := env.enqueuer.messages[len(env.enqueuer.messages)-1].Payload["link"].(string)
		if !ok {
			t.Fatal("в письме нет ссылки")
		}
		parsed, err := url.Parse(link)
		if err != nil {
			t.Fatalf("разобрать ссылку: %v", err)
		}
		if parsed.Query().Get("next") != next {
			t.Fatalf("в ссылке подтверждения нет next: %s", link)
		}
	})

	t.Run("страница подтверждения по ссылке сохраняет next", func(t *testing.T) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/verify-email?token=abc&next="+url.QueryEscape(next), nil))
		if !strings.Contains(rec.Body.String(), `name="next" value="`+next+`"`) {
			t.Fatalf("форма подтверждения не сохраняет next: %s", rec.Body.String())
		}
	})

	t.Run("подтверждение email возвращает к привязке", func(t *testing.T) {
		token := tokenFromLastMessage(t, env.enqueuer)
		rec := performForm(t, router, "/verify-email", url.Values{
			"token": {token},
			"next":  {next},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("статус = %d", rec.Code)
		}
		location := rec.Header().Get("Location")
		if !strings.HasPrefix(location, "/login?verified=1&next=") {
			t.Fatalf("Location = %q", location)
		}
		if !strings.Contains(location, url.QueryEscape(next)) {
			t.Fatalf("Location не содержит next: %q", location)
		}
	})

	t.Run("вход возвращает к привязке", func(t *testing.T) {
		rec := performForm(t, router, "/login", url.Values{
			"email":    {"parent-invite@example.ru"},
			"password": {"strong-password"},
			"next":     {next},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("статус = %d", rec.Code)
		}
		if location := rec.Header().Get("Location"); location != next {
			t.Fatalf("Location = %q, ожидался %q", location, next)
		}
	})
}
