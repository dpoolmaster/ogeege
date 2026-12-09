package parent

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/shared/httpserver"
)

// TestParentInviteRateLimited проверяет, что создание приглашения родителя
// защищено лимитером чувствительных маршрутов и в HTML, и в JSON API:
// первый запрос проходит, второй — 429.
func TestParentInviteRateLimited(t *testing.T) {
	tests := []struct {
		name        string
		path        string
		contentType string
		body        string
		register    func(*gin.Engine, *Handler, gin.HandlerFunc)
	}{
		{
			name:        "HTML",
			path:        "/app/parent-invites",
			contentType: "application/x-www-form-urlencoded",
			body:        "email=parent@example.ru",
			register: func(router *gin.Engine, handler *Handler, limit gin.HandlerFunc) {
				router.POST("/app/parent-invites", limit, handler.SubmitInvite)
			},
		},
		{
			name:        "JSON API",
			path:        "/api/parent/invites",
			contentType: "application/json",
			body:        `{"email":"parent@example.ru"}`,
			register: func(router *gin.Engine, handler *Handler, limit gin.HandlerFunc) {
				router.POST("/api/parent/invites", limit, handler.APICreateInvite)
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)

			service := &fakeParentService{}
			csrf := httpserver.NewCSRF("test-secret", false, func(*gin.Context) string { return "parent" })
			limiter := httpserver.NewRateLimiter(1, time.Minute)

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
			test.register(router, handler, limiter.Middleware(httpserver.ClientIPKey))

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

			post := func() *httptest.ResponseRecorder {
				req := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(test.body))
				req.Header.Set("Content-Type", test.contentType)
				req.Header.Set("X-CSRF-Token", token)
				req.AddCookie(cookie)
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)

				return rec
			}

			if first := post(); first.Code == http.StatusTooManyRequests {
				t.Fatal("первый запрос не должен ограничиваться")
			}
			if second := post(); second.Code != http.StatusTooManyRequests {
				t.Fatalf("статус = %d, ожидался 429", second.Code)
			}
		})
	}
}
