package publicsite

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/httpserver"
)

// TestPublicGETRoutesAreNotRateLimited проверяет, что публичные GET-страницы
// не ограничиваются лимитером даже при минимальном лимите: лимитер в
// handler.Register применяется только к изменяющим POST-маршрутам.
func TestPublicGETRoutesAreNotRateLimited(t *testing.T) {
	gin.SetMode(gin.TestMode)

	exam := publishedExam()
	year := content.ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2026, Status: content.StatusPublished}
	clk := &testClock{now: time.Date(2026, time.November, 27, 12, 0, 0, 0, time.UTC)}
	service := NewService(&fakeRepo{}, nil, testTx{}, clk, &fakeContent{exam: &exam, year: &year}, fakeRecipients{}, &fakeNotifier{}, testLogger())
	csrf := httpserver.NewCSRF("secret", false, nil)
	signer := NewDemoSigner("secret", DemoTTL, clk)
	handler := NewHandler(service, csrf, signer, NewCache(time.Minute, 100), testLogger(), false, "https://example.ru", "Верно")

	router := gin.New()
	router.Use(csrf.Middleware())
	handler.Register(router, httpserver.NewRateLimiter(1, time.Minute))

	rec := perform(router, http.MethodGet, "/", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("главная: %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `content="index, follow"`) {
		t.Fatal("публичная главная закрыта от индексации")
	}

	for _, path := range []string{"/", "/bank", "/articles", "/tracks/oge_math"} {
		for attempt := 1; attempt <= 3; attempt++ {
			rec := perform(router, http.MethodGet, path, nil, nil)
			if rec.Code == http.StatusTooManyRequests {
				t.Fatalf("публичный GET %s ограничен на попытке %d", path, attempt)
			}
		}
	}
}
