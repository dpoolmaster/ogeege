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

func TestHandlerCreateManual(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}

	body := func(t *testing.T, svg, caption string) string {
		t.Helper()
		data, err := json.Marshal(manualDrawingRequest{SVG: svg, Caption: caption})
		if err != nil {
			t.Fatalf("собрать тело запроса: %v", err)
		}
		return string(data)
	}

	t.Run("успех", func(t *testing.T) {
		store := newFakeStore()
		repo := newFakeRepository()
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodPost, "/api/admin/tools/drawings/manual", body(t, manualDrawingSVG, "Схема [1]"))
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
		if response.Kind != KindGeometry || response.Caption != "Схема [1]" || response.Source != SourceManual {
			t.Fatalf("поля ответа = %+v", response)
		}
		if !strings.HasPrefix(response.URL, "/drawings/") || !strings.Contains(response.Markdown, response.URL) {
			t.Fatalf("ответ = %+v", response)
		}
		if len(store.objects) != 1 || len(repo.drawings) != 1 {
			t.Fatalf("объектов = %d, записей = %d", len(store.objects), len(repo.drawings))
		}
	})

	t.Run("сцена и вид", func(t *testing.T) {
		store := newFakeStore()
		repo := newFakeRepository()
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		data, err := json.Marshal(map[string]any{
			"svg":     manualDrawingSVG,
			"caption": "Диаграмма",
			"scene":   json.RawMessage(validSceneJSON),
			"kind":    KindChart,
		})
		if err != nil {
			t.Fatalf("собрать тело запроса: %v", err)
		}
		rec := performRequest(t, router, http.MethodPost, "/api/admin/tools/drawings/manual", string(data))
		if rec.Code != http.StatusCreated {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var response drawingResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatalf("разобрать ответ: %v", err)
		}
		if response.Kind != KindChart || response.Source != SourceManual {
			t.Fatalf("ответ = %+v", response)
		}
		if len(repo.drawings) != 1 {
			t.Fatalf("записей = %d", len(repo.drawings))
		}
		for _, saved := range repo.drawings {
			if saved.Scene == nil || saved.Scene.Version != SceneVersion || saved.Kind != KindChart {
				t.Fatalf("сохранённый рисунок = %+v", saved)
			}
		}
	})

	t.Run("старый клиент без сцены", func(t *testing.T) {
		store := newFakeStore()
		repo := newFakeRepository()
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodPost, "/api/admin/tools/drawings/manual", body(t, manualDrawingSVG, "подпись"))
		if rec.Code != http.StatusCreated {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		for _, saved := range repo.drawings {
			if saved.Scene != nil || saved.Kind != KindGeometry {
				t.Fatalf("сохранённый рисунок = %+v", saved)
			}
		}
	})

	t.Run("недопустимая сцена", func(t *testing.T) {
		store := newFakeStore()
		repo := newFakeRepository()
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		data, err := json.Marshal(map[string]any{
			"svg":     manualDrawingSVG,
			"caption": "подпись",
			"scene":   map[string]any{"version": 2, "canvas": map[string]any{"width": 320, "height": 200}, "items": []any{}},
		})
		if err != nil {
			t.Fatalf("собрать тело запроса: %v", err)
		}
		rec := performRequest(t, router, http.MethodPost, "/api/admin/tools/drawings/manual", string(data))
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"scene"`) || !strings.Contains(rec.Body.String(), "версия") {
			t.Fatalf("тело = %s", rec.Body.String())
		}
		if len(store.objects) != 0 || len(repo.drawings) != 0 {
			t.Fatal("рисунок сохранён при недопустимой сцене")
		}
	})

	t.Run("недопустимый вид", func(t *testing.T) {
		store := newFakeStore()
		repo := newFakeRepository()
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodPost, "/api/admin/tools/drawings/manual", `{"svg":`+mustJSONString(t, manualDrawingSVG)+`,"caption":"подпись","kind":"poster"}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"kind"`) {
			t.Fatalf("тело = %s", rec.Body.String())
		}
		if len(store.objects) != 0 || len(repo.drawings) != 0 {
			t.Fatal("рисунок сохранён при недопустимом виде")
		}
	})

	t.Run("пустой SVG", func(t *testing.T) {
		store := newFakeStore()
		repo := newFakeRepository()
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodPost, "/api/admin/tools/drawings/manual", body(t, "", "подпись"))
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"svg"`) || !strings.Contains(rec.Body.String(), "введите SVG") {
			t.Fatalf("тело = %s", rec.Body.String())
		}
		if len(store.objects) != 0 || len(repo.drawings) != 0 {
			t.Fatal("рисунок сохранён при пустом SVG")
		}
	})

	t.Run("некорректный XML", func(t *testing.T) {
		store := newFakeStore()
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodPost, "/api/admin/tools/drawings/manual", body(t, `<svg><path`, "подпись"))
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"svg"`) {
			t.Fatalf("тело = %s", rec.Body.String())
		}
		if len(store.objects) != 0 {
			t.Fatal("объект сохранён при некорректном SVG")
		}
	})

	t.Run("некорректный JSON", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodPost, "/api/admin/tools/drawings/manual", `{"svg":`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"svg"`) || !strings.Contains(rec.Body.String(), `"caption"`) {
			t.Fatalf("тело = %s", rec.Body.String())
		}
	})

	t.Run("ошибка хранилища", func(t *testing.T) {
		store := newFakeStore()
		store.putErr = errors.New("S3 недоступен")
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodPost, "/api/admin/tools/drawings/manual", body(t, manualDrawingSVG, "подпись"))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "storage_unavailable") {
			t.Fatalf("тело = %s", rec.Body.String())
		}
	})

	t.Run("без аутентификации", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))
		router := newTestRouter(t, service, nil)

		rec := performRequest(t, router, http.MethodPost, "/api/admin/tools/drawings/manual", body(t, manualDrawingSVG, "подпись"))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})
}

func mustScene(t *testing.T) *Scene {
	t.Helper()
	scene, err := ParseScene(json.RawMessage(validSceneJSON))
	if err != nil {
		t.Fatalf("разобрать сцену: %v", err)
	}

	return scene
}

func mustJSONString(t *testing.T, value string) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("сериализовать строку: %v", err)
	}

	return string(data)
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
			Scene:      mustScene(t),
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
		if strings.Contains(rec.Body.String(), `"scene"`) {
			t.Fatalf("список содержит сцену: %s", rec.Body.String())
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
			Scene: mustScene(t),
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
		if response.Scene == nil || response.Scene.Version != SceneVersion || len(response.Scene.Items) != 2 {
			t.Fatalf("сцена ответа = %+v", response.Scene)
		}
	})

	t.Run("рисунок без сцены", func(t *testing.T) {
		repo := newFakeRepository()
		id := uuid.Must(uuid.NewV7())
		repo.drawings[id] = &Drawing{
			ID: id, StorageKey: DrawingKey(id), Kind: KindGeometry, Caption: "Старый", Source: SourceTheory,
		}
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodGet, "/api/admin/tools/drawings/"+id.String(), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), `"scene"`) {
			t.Fatalf("ответ содержит сцену: %s", rec.Body.String())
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

func newProtectedToolsRouter(t *testing.T, service *Service) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)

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

func fetchProtectedToolsToken(t *testing.T, router *gin.Engine) (string, *http.Cookie) {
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

func performProtectedToolsRequest(router *gin.Engine, method, path, body, role, token string, cookie *http.Cookie) *httptest.ResponseRecorder {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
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

func TestHandlerDeleteAccess(t *testing.T) {
	deleteRequest := func(router *gin.Engine, id, role, token string, cookie *http.Cookie) *httptest.ResponseRecorder {
		return performProtectedToolsRequest(router, http.MethodDelete, "/api/admin/tools/drawings/"+id, "", role, token, cookie)
	}

	t.Run("без CSRF-токена", func(t *testing.T) {
		id := uuid.Must(uuid.NewV7())
		store := newFakeStore()
		store.objects[DrawingKey(id)] = []byte(validSVG)
		repo := newFakeRepository()
		repo.drawings[id] = &Drawing{ID: id, StorageKey: DrawingKey(id)}
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))
		router := newProtectedToolsRouter(t, service)
		_, cookie := fetchProtectedToolsToken(t, router)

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
		router := newProtectedToolsRouter(t, service)
		token, cookie := fetchProtectedToolsToken(t, router)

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
		router := newProtectedToolsRouter(t, service)
		token, cookie := fetchProtectedToolsToken(t, router)

		rec := deleteRequest(router, id.String(), string(auth.RoleMethodist), token, cookie)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if _, ok := store.objects[DrawingKey(id)]; ok {
			t.Fatal("объект остался в хранилище")
		}
	})
}

func TestHandlerManualDrawingAccess(t *testing.T) {
	bodyBytes, err := json.Marshal(manualDrawingRequest{SVG: manualDrawingSVG, Caption: "подпись"})
	if err != nil {
		t.Fatalf("собрать тело запроса: %v", err)
	}
	body := string(bodyBytes)

	t.Run("без CSRF-токена", func(t *testing.T) {
		store := newFakeStore()
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, newFakeRepository(), defaultLoader(t))
		router := newProtectedToolsRouter(t, service)
		_, cookie := fetchProtectedToolsToken(t, router)

		rec := performProtectedToolsRequest(router, http.MethodPost, "/api/admin/tools/drawings/manual", body, string(auth.RoleMethodist), "", cookie)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if len(store.objects) != 0 {
			t.Fatal("рисунок сохранён без CSRF-токена")
		}
	})

	t.Run("роль ученика", func(t *testing.T) {
		store := newFakeStore()
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, newFakeRepository(), defaultLoader(t))
		router := newProtectedToolsRouter(t, service)
		token, cookie := fetchProtectedToolsToken(t, router)

		rec := performProtectedToolsRequest(router, http.MethodPost, "/api/admin/tools/drawings/manual", body, string(auth.RoleStudent), token, cookie)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if len(store.objects) != 0 {
			t.Fatal("рисунок сохранён учеником")
		}
	})

	t.Run("методист с CSRF-токеном", func(t *testing.T) {
		store := newFakeStore()
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, newFakeRepository(), defaultLoader(t))
		router := newProtectedToolsRouter(t, service)
		token, cookie := fetchProtectedToolsToken(t, router)

		rec := performProtectedToolsRequest(router, http.MethodPost, "/api/admin/tools/drawings/manual", body, string(auth.RoleMethodist), token, cookie)
		if rec.Code != http.StatusCreated {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if len(store.objects) != 1 {
			t.Fatal("рисунок не сохранён")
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

func TestHandlerDrawingUsage(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}

	t.Run("использование в списке и деталях", func(t *testing.T) {
		repo := newFakeRepository()
		usedID := uuid.Must(uuid.NewV7())
		unusedID := uuid.Must(uuid.NewV7())
		base := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
		repo.drawings[usedID] = &Drawing{ID: usedID, StorageKey: DrawingKey(usedID), Source: SourceTheory, CreatedAt: base.Add(time.Minute)}
		repo.drawings[unusedID] = &Drawing{ID: unusedID, StorageKey: DrawingKey(unusedID), Source: SourceManual, CreatedAt: base}
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))
		topicID := uuid.Must(uuid.NewV7())
		taskID := uuid.Must(uuid.NewV7())
		service.usages = &fakeUsageLister{usages: map[string][]DrawingUsage{
			DrawingURL(usedID): {
				{Kind: "theory", ID: topicID, Title: "Тема", Version: 2, Status: "published", Fields: []string{"content_md"}},
				{Kind: "task_versions", ID: taskID, Title: "Старое условие", Version: 1, Status: "archived", Fields: []string{"statement_md", "reference_solution_md"}},
			},
		}}
		service.sessionUsage = &fakeSessionUsage{counts: map[string]int{DrawingURL(usedID): 3}}
		router := newTestRouter(t, service, methodist)

		rec := performRequest(t, router, http.MethodGet, "/api/admin/tools/drawings", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var list drawingListResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
			t.Fatalf("разобрать список: %v", err)
		}
		if len(list.Items) != 2 {
			t.Fatalf("элементов = %d", len(list.Items))
		}
		var used, unused drawingListItem
		for _, item := range list.Items {
			switch item.ID {
			case usedID.String():
				used = item
			case unusedID.String():
				unused = item
			}
		}
		if len(used.Usage) != 2 || used.SessionUsage != 3 {
			t.Fatalf("использование в списке = %+v", used)
		}
		if used.Usage[0].Kind != "theory" || used.Usage[0].ID != topicID.String() || used.Usage[0].Version != 2 ||
			used.Usage[0].Status != "published" || len(used.Usage[0].Fields) != 1 {
			t.Fatalf("запись использования в списке = %+v", used.Usage[0])
		}
		if used.Usage[1].Kind != "task_versions" || used.Usage[1].ID != taskID.String() ||
			used.Usage[1].Status != "archived" || len(used.Usage[1].Fields) != 2 {
			t.Fatalf("старая версия в списке = %+v", used.Usage[1])
		}
		if unused.Usage == nil || len(unused.Usage) != 0 || unused.SessionUsage != 0 {
			t.Fatalf("неиспользуемый рисунок = %+v", unused)
		}
		if !strings.Contains(rec.Body.String(), `"usage":[]`) {
			t.Fatalf("пустое использование не сериализовано как массив: %s", rec.Body.String())
		}

		detailRec := performRequest(t, router, http.MethodGet, "/api/admin/tools/drawings/"+usedID.String(), "")
		if detailRec.Code != http.StatusOK {
			t.Fatalf("статус деталей = %d, тело = %s", detailRec.Code, detailRec.Body.String())
		}
		var detail drawingDetailResponse
		if err := json.Unmarshal(detailRec.Body.Bytes(), &detail); err != nil {
			t.Fatalf("разобрать детали: %v", err)
		}
		if len(detail.Usage) != 2 || detail.SessionUsage != 3 {
			t.Fatalf("использование в деталях = %+v", detail)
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
