package tools

import (
	"context"
	"encoding/json"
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

	"oge-ege/internal/ai"
	"oge-ege/internal/auth"
)

func newTestRouter(t *testing.T, service *Service, user *auth.User) *gin.Engine {
	t.Helper()

	gin.SetMode(gin.TestMode)
	handler := NewHandler(service, slog.New(slog.NewTextHandler(io.Discard, nil)))

	router := gin.New()
	if user != nil {
		router.Use(func(c *gin.Context) {
			auth.WithUser(c, user)
			c.Next()
		})
	}
	handler.Register(router.Group("/api/admin"))
	handler.RegisterPublic(router)

	return router
}

func performRequest(t *testing.T, router *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()

	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	return recorder
}

func TestHandlerGenerate(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}

	t.Run("успех", func(t *testing.T) {
		generator := &fakeGenerator{result: &ai.GenerateTextResult{Content: "beginfig(1); endfig;"}}
		store := newFakeStore()
		service := newTestService(t, generator, &fakeRenderer{svg: []byte(validSVG)}, store, newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodPost, "/api/admin/tools/drawings", `{"task_text":"Дан треугольник ABC"}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}

		var response drawingResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatalf("разобрать ответ: %v", err)
		}
		if response.ID == "" || response.URL == "" || response.Markdown == "" {
			t.Fatalf("ответ = %+v", response)
		}
		if !strings.HasPrefix(response.URL, "/drawings/") {
			t.Fatalf("URL = %q", response.URL)
		}
		if !strings.Contains(response.Markdown, response.URL) {
			t.Fatalf("Markdown = %q", response.Markdown)
		}
	})

	t.Run("пустое условие", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{svg: []byte(validSVG)}, newFakeStore(), newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodPost, "/api/admin/tools/drawings", `{"task_text":"   "}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "заполните условие") {
			t.Fatalf("тело = %s", rec.Body.String())
		}
	})

	t.Run("некорректный JSON", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{svg: []byte(validSVG)}, newFakeStore(), newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodPost, "/api/admin/tools/drawings", `{"task_text":`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("ошибка генерации", func(t *testing.T) {
		generator := &fakeGenerator{err: ai.ErrDisabled}
		service := newTestService(t, generator, &fakeRenderer{svg: []byte(validSVG)}, newFakeStore(), newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodPost, "/api/admin/tools/drawings", `{"task_text":"Дан треугольник"}`)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "ai_unavailable") {
			t.Fatalf("тело = %s", rec.Body.String())
		}
	})

	t.Run("ошибка рендера", func(t *testing.T) {
		generator := &fakeGenerator{result: &ai.GenerateTextResult{Content: "beginfig(1); endfig;"}}
		service := newTestService(t, generator, &fakeRenderer{err: ErrRender}, newFakeStore(), newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodPost, "/api/admin/tools/drawings", `{"task_text":"Дан треугольник"}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("без аутентификации", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{svg: []byte(validSVG)}, newFakeStore(), newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, nil)

		rec := performRequest(t, router, http.MethodPost, "/api/admin/tools/drawings", `{"task_text":"Дан треугольник"}`)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})
}

func TestHandlerList(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}

	t.Run("страница рисунков", func(t *testing.T) {
		repo := newFakeRepository()
		id := uuid.Must(uuid.NewV7())
		repo.drawings[id] = &Drawing{
			ID:         id,
			StorageKey: DrawingKey(id),
			TaskText:   "Дан треугольник ABC",
			CreatedAt:  time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC),
		}
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodGet, "/api/admin/tools/drawings?page=1&page_size=20", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}

		var response drawingListResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatalf("разобрать ответ: %v", err)
		}
		if response.Total != 1 || response.Page != 1 || response.PageSize != 20 {
			t.Fatalf("ответ = %+v", response)
		}
		if len(response.Items) != 1 {
			t.Fatalf("элементов = %d", len(response.Items))
		}
		item := response.Items[0]
		if item.ID != id.String() || item.URL != DrawingURL(id) || item.Markdown != DrawingMarkdown(id) {
			t.Fatalf("элемент = %+v", item)
		}
		if item.TaskText != "Дан треугольник ABC" || item.CreatedAt.IsZero() {
			t.Fatalf("элемент = %+v", item)
		}
	})

	t.Run("пустой список", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodGet, "/api/admin/tools/drawings", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"items":[]`) {
			t.Fatalf("тело = %s", rec.Body.String())
		}
	})

	t.Run("некорректный номер страницы", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodGet, "/api/admin/tools/drawings?page=abc", "")
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("некорректный размер страницы", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodGet, "/api/admin/tools/drawings?page_size=abc", "")
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})
}

func TestHandlerRemove(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}

	t.Run("рисунок удалён", func(t *testing.T) {
		id := uuid.Must(uuid.NewV7())
		store := newFakeStore()
		store.objects[DrawingKey(id)] = []byte(validSVG)
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodDelete, "/api/admin/tools/drawings/"+id.String(), "")
		if rec.Code != http.StatusNoContent {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if _, ok := store.objects[DrawingKey(id)]; ok {
			t.Fatal("объект остался в хранилище")
		}
	})

	t.Run("некорректный идентификатор", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodDelete, "/api/admin/tools/drawings/not-a-uuid", "")
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("ошибка хранилища", func(t *testing.T) {
		store := newFakeStore()
		store.delErr = errors.New("S3 недоступен")
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodDelete, "/api/admin/tools/drawings/"+uuid.Must(uuid.NewV7()).String(), "")
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})
}

func TestHandlerServeDrawing(t *testing.T) {
	id := uuid.Must(uuid.NewV7())

	t.Run("корректный ключ", func(t *testing.T) {
		store := newFakeStore()
		store.objects[DrawingKey(id)] = []byte(validSVG)
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, nil)

		rec := performRequest(t, router, http.MethodGet, "/drawings/"+id.String()+".svg", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d", rec.Code)
		}
		if got := rec.Header().Get("Content-Type"); got != SVGContentType {
			t.Fatalf("Content-Type = %q", got)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("X-Content-Type-Options = %q", got)
		}
		if !strings.Contains(rec.Body.String(), "<svg") {
			t.Fatalf("тело = %s", rec.Body.String())
		}
	})

	t.Run("чужой ключ", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, nil)

		for _, path := range []string{"/drawings/abc.svg", "/drawings/" + id.String() + ".png"} {
			rec := performRequest(t, router, http.MethodGet, path, "")
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s: статус = %d", path, rec.Code)
			}
		}
	})

	t.Run("отсутствующий объект", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, nil)

		rec := performRequest(t, router, http.MethodGet, "/drawings/"+id.String()+".svg", "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("статус = %d", rec.Code)
		}
	})
}

func TestOpenDrawing(t *testing.T) {
	id := uuid.Must(uuid.NewV7())

	t.Run("объект открыт", func(t *testing.T) {
		store := newFakeStore()
		store.objects[DrawingKey(id)] = []byte(validSVG)
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, newFakeRepository(), defaultLoader(t))

		object, err := service.OpenDrawing(context.Background(), id.String()+".svg")
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		defer func() { _ = object.Close() }()

		data, err := io.ReadAll(object)
		if err != nil || len(data) == 0 {
			t.Fatalf("прочитать объект: %v", err)
		}
	})

	t.Run("некорректное имя", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))

		if _, err := service.OpenDrawing(context.Background(), "../secrets.svg"); !errors.Is(err, ErrInvalid) {
			t.Fatalf("ожидалась ошибка ErrInvalid, получено %v", err)
		}
	})

	t.Run("объекта нет", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))

		if _, err := service.OpenDrawing(context.Background(), id.String()+".svg"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("ожидалась ошибка ErrNotFound, получено %v", err)
		}
	})
}
