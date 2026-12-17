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
	"oge-ege/internal/shared/httpserver"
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
		if response.Kind != KindGeometry || response.Caption != DefaultCaption || response.Source != SourceTask {
			t.Fatalf("поля ответа = %+v", response)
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
			Kind:       KindGeometry,
			Caption:    "Высота [CH]",
			Source:     SourceTheory,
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
		if item.ID != id.String() || item.URL != DrawingURL(id) || item.Markdown != DrawingMarkdownFor(id, "Высота [CH]") {
			t.Fatalf("элемент = %+v", item)
		}
		if item.TaskText != "Дан треугольник ABC" || item.CreatedAt.IsZero() {
			t.Fatalf("элемент = %+v", item)
		}
		if item.Kind != KindGeometry || item.Caption != "Высота [CH]" || item.Source != SourceTheory {
			t.Fatalf("поля рисунка = %+v", item)
		}
	})

	t.Run("фильтр по источнику", func(t *testing.T) {
		repo := newFakeRepository()
		taskID := uuid.Must(uuid.NewV7())
		theoryID := uuid.Must(uuid.NewV7())
		repo.drawings[taskID] = &Drawing{ID: taskID, StorageKey: DrawingKey(taskID), Source: SourceTask, Kind: KindGeometry, Caption: DefaultCaption, CreatedAt: time.Now().UTC()}
		repo.drawings[theoryID] = &Drawing{ID: theoryID, StorageKey: DrawingKey(theoryID), Source: SourceTheory, Kind: KindChart, Caption: "Диаграмма", CreatedAt: time.Now().UTC().Add(time.Minute)}
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodGet, "/api/admin/tools/drawings?source=theory", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var response drawingListResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatalf("разобрать ответ: %v", err)
		}
		if response.Total != 1 || len(response.Items) != 1 || response.Items[0].ID != theoryID.String() {
			t.Fatalf("ответ = %+v", response)
		}
	})

	t.Run("неизвестный источник", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodGet, "/api/admin/tools/drawings?source=lesson", "")
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "source") {
			t.Fatalf("тело = %s", rec.Body.String())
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

func TestHandlerGet(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}

	t.Run("рисунок возвращается с описанием", func(t *testing.T) {
		repo := newFakeRepository()
		id := uuid.Must(uuid.NewV7())
		repo.drawings[id] = &Drawing{
			ID: id, StorageKey: DrawingKey(id), TaskText: "Дан треугольник ABC",
			Kind: KindGeometry, Caption: "Высота [CH]", Source: SourceTheory,
		}
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodGet, "/api/admin/tools/drawings/"+id.String(), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var response drawingDetailResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatalf("разобрать ответ: %v", err)
		}
		if response.ID != id.String() || response.URL != DrawingURL(id) || response.TaskText != "Дан треугольник ABC" ||
			response.Kind != KindGeometry || response.Caption != "Высота [CH]" || response.Source != SourceTheory {
			t.Fatalf("ответ = %+v", response)
		}
	})

	t.Run("некорректный идентификатор", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodGet, "/api/admin/tools/drawings/not-a-uuid", "")
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("рисунок не найден", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodGet, "/api/admin/tools/drawings/"+uuid.Must(uuid.NewV7()).String(), "")
		if rec.Code != http.StatusNotFound {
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

	t.Run("рисунок используется — конфликт со списком ссылок", func(t *testing.T) {
		id := uuid.Must(uuid.NewV7())
		store := newFakeStore()
		store.objects[DrawingKey(id)] = []byte(validSVG)
		repo := newFakeRepository()
		repo.drawings[id] = &Drawing{ID: id, StorageKey: DrawingKey(id)}
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))
		service.references = &fakeReferenceChecker{references: []Reference{
			{Kind: "theory", Field: "content_md", Count: 2},
		}}
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodDelete, "/api/admin/tools/drawings/"+id.String(), "")
		if rec.Code != http.StatusConflict {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		for _, want := range []string{`"code":"conflict"`, `"kind":"theory"`, `"filter":"content_md"`, `"count":2`} {
			if !strings.Contains(body, want) {
				t.Fatalf("в теле нет %s: %s", want, body)
			}
		}
		if _, ok := store.objects[DrawingKey(id)]; !ok {
			t.Fatal("объект удалён при конфликте")
		}
		if _, ok := repo.drawings[id]; !ok {
			t.Fatal("запись удалена при конфликте")
		}
	})
}

func TestHandlerDeleteAccess(t *testing.T) {
	gin.SetMode(gin.TestMode)

	newProtectedRouter := func(t *testing.T, service *Service) *gin.Engine {
		t.Helper()

		csrf := httpserver.NewCSRF("test-secret", false, func(c *gin.Context) string {
			return c.GetHeader("X-Subject")
		})
		router := gin.New()
		router.Use(csrf.Middleware())
		router.GET("/token", func(c *gin.Context) {
			c.String(http.StatusOK, csrf.Token(c))
		})
		router.Use(func(c *gin.Context) {
			role := c.GetHeader("X-Role")
			if role != "" {
				auth.WithUser(c, &auth.User{
					ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru",
					Role: auth.Role(role), Status: auth.StatusActive,
				})
			}
			c.Next()
		})
		handler := NewHandler(service, slog.New(slog.NewTextHandler(io.Discard, nil)))
		handler.Register(router.Group("/api/admin", auth.RequireRole(auth.RoleMethodist, auth.RoleAdmin)))

		return router
	}

	fetchToken := func(t *testing.T, router *gin.Engine) (string, *http.Cookie) {
		t.Helper()

		req := httptest.NewRequest(http.MethodGet, "/token", nil)
		req.Header.Set("X-Subject", "session-1")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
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

	deleteRequest := func(router *gin.Engine, id, role, token string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodDelete, "/api/admin/tools/drawings/"+id, nil)
		req.Header.Set("X-Subject", "session-1")
		req.Header.Set("X-Role", role)
		if token != "" {
			req.Header.Set("X-CSRF-Token", token)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		return rec
	}

	t.Run("без CSRF-токена", func(t *testing.T) {
		id := uuid.Must(uuid.NewV7())
		store := newFakeStore()
		store.objects[DrawingKey(id)] = []byte(validSVG)
		repo := newFakeRepository()
		repo.drawings[id] = &Drawing{ID: id, StorageKey: DrawingKey(id)}
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))
		router := newProtectedRouter(t, service)
		_, cookie := fetchToken(t, router)

		rec := deleteRequest(router, id.String(), string(auth.RoleMethodist), "", cookie)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if _, ok := store.objects[DrawingKey(id)]; !ok {
			t.Fatal("объект удалён без CSRF-токена")
		}
	})

	t.Run("роль ученика", func(t *testing.T) {
		id := uuid.Must(uuid.NewV7())
		store := newFakeStore()
		store.objects[DrawingKey(id)] = []byte(validSVG)
		repo := newFakeRepository()
		repo.drawings[id] = &Drawing{ID: id, StorageKey: DrawingKey(id)}
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))
		router := newProtectedRouter(t, service)
		token, cookie := fetchToken(t, router)

		rec := deleteRequest(router, id.String(), string(auth.RoleStudent), token, cookie)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if _, ok := store.objects[DrawingKey(id)]; !ok {
			t.Fatal("объект удалён учеником")
		}
	})

	t.Run("методист с CSRF-токеном", func(t *testing.T) {
		id := uuid.Must(uuid.NewV7())
		store := newFakeStore()
		store.objects[DrawingKey(id)] = []byte(validSVG)
		repo := newFakeRepository()
		repo.drawings[id] = &Drawing{ID: id, StorageKey: DrawingKey(id)}
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))
		router := newProtectedRouter(t, service)
		token, cookie := fetchToken(t, router)

		rec := deleteRequest(router, id.String(), string(auth.RoleMethodist), token, cookie)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if _, ok := store.objects[DrawingKey(id)]; ok {
			t.Fatal("объект остался в хранилище")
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
