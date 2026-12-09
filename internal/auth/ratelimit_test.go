package auth

import (
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"oge-ege/internal/shared/httpserver"
)

// TestPasswordResetRateLimited проверяет, что запрос и сброс пароля защищены
// лимитером чувствительных маршрутов: первый запрос проходит, второй — 429.
func TestPasswordResetRateLimited(t *testing.T) {
	tests := []struct {
		name string
		path string
		body string
		call func(*Handler) gin.HandlerFunc
	}{
		{
			name: "запрос сброса",
			path: "/api/auth/password/reset-request",
			body: `{"email":"student@example.ru"}`,
			call: func(h *Handler) gin.HandlerFunc { return h.RequestPasswordReset },
		},
		{
			name: "сброс",
			path: "/api/auth/password/reset",
			body: `{"token":"invalid","password":"strong-password"}`,
			call: func(h *Handler) gin.HandlerFunc { return h.ResetPassword },
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			env := newTestEnv()
			handler := NewHandler(env.service, nil, nil, discardLogger(), "")
			limiter := httpserver.NewRateLimiter(1, time.Minute)

			router := gin.New()
			router.POST(test.path, limiter.Middleware(httpserver.ClientIPKey), test.call(handler))

			first := performJSON(t, router, http.MethodPost, test.path, test.body)
			if first.Code == http.StatusTooManyRequests {
				t.Fatal("первый запрос не должен ограничиваться")
			}
			second := performJSON(t, router, http.MethodPost, test.path, test.body)
			if second.Code != http.StatusTooManyRequests {
				t.Fatalf("статус = %d, ожидался 429", second.Code)
			}
		})
	}
}
