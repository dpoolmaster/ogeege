package httpserver

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// TestWriteDeadline проверяет, что маршрут из RouteWriteLimits отвечает, даже
// когда обработка дольше серверного WriteTimeout. Без продления ответ
// обрывается: клиент получает пустое тело при успешном статусе.
func TestWriteDeadline(t *testing.T) {
	const serverTimeout = 100 * time.Millisecond
	const handlerDelay = 400 * time.Millisecond

	engine := NewRouter(Options{
		Env:          "local",
		Logger:       discardLogger(),
		MaxBodyBytes: 1024,
		RouteWriteLimits: map[string]time.Duration{
			"/slow": 5 * time.Second,
		},
		Routes: func(router *gin.Engine) {
			router.POST("/slow", func(c *gin.Context) {
				time.Sleep(handlerDelay)
				c.JSON(http.StatusOK, gin.H{"answer": "ok"})
			})
		},
	})

	server := httptest.NewUnstartedServer(engine)
	server.Config.WriteTimeout = serverTimeout
	server.Start()
	defer server.Close()

	response, err := server.Client().Post(server.URL+"/slow", "application/json", nil)
	if err != nil {
		t.Fatalf("запрос: %v", err)
	}
	defer func() { _ = response.Body.Close() }()

	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("прочитать ответ: %v", err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("статус = %d", response.StatusCode)
	}
	if len(body) == 0 {
		t.Fatal("ответ пуст: срок записи не продлён")
	}
}
