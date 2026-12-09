package httpserver

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestSecurityHeadersCSP(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	router.Use(SecurityHeaders("test"))
	router.GET("/", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	policy := rec.Header().Get("Content-Security-Policy")
	for _, part := range []string{
		"default-src 'self'",
		"font-src 'self' data:",
		"style-src 'self'",
		"style-src-attr 'unsafe-inline'",
		"script-src 'self'",
		"connect-src 'self'",
		"object-src 'none'",
		"frame-src 'none'",
	} {
		if !strings.Contains(policy, part) {
			t.Fatalf("в CSP нет %q: %q", part, policy)
		}
	}
	for _, external := range []string{"cdn.jsdelivr.net", "http://", "https://"} {
		if strings.Contains(policy, external) {
			t.Fatalf("CSP содержит внешний источник %q: %q", external, policy)
		}
	}
}
