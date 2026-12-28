package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/content"
)

type fakeImageStore struct {
	objects map[string][]byte
	types   map[string]string
}

func newFakeImageStore() *fakeImageStore {
	return &fakeImageStore{objects: map[string][]byte{}, types: map[string]string{}}
}

func (f *fakeImageStore) Put(_ context.Context, key, contentType string, r io.Reader, _ int64) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	f.objects[key] = data
	f.types[key] = contentType
	return nil
}

func (f *fakeImageStore) Get(_ context.Context, key string) (io.ReadCloser, string, error) {
	data, ok := f.objects[key]
	if !ok {
		return nil, "", io.EOF
	}
	return io.NopCloser(bytes.NewReader(data)), f.types[key], nil
}

func (f *fakeImageStore) Delete(_ context.Context, key string) error {
	delete(f.objects, key)
	delete(f.types, key)
	return nil
}

func multipartImageRequest(t *testing.T, path, filename string, data []byte) *http.Request {
	t.Helper()

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("создать multipart-поле: %v", err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatalf("записать файл: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("закрыть multipart: %v", err)
	}

	request := httptest.NewRequest(http.MethodPost, path, &buf)
	request.Header.Set("Content-Type", writer.FormDataContentType())

	return request
}

var pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), []byte("test-image")...)

func TestDeleteTaskImageHandler(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}

	t.Run("свободное изображение", func(t *testing.T) {
		store := newFakeImageStore()
		store.objects[testImageKey] = []byte("image")
		contentAdmin := &fakeImageReferences{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetImageStore(store)
		router := newAdminRouterWithStore(methodist, contentAdmin, service, store)

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/admin/tasks/images?key="+url.QueryEscape(testImageKey), nil))

		if rec.Code != http.StatusNoContent {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if _, ok := store.objects[testImageKey]; ok {
			t.Fatal("объект не удалён")
		}
	})

	t.Run("изображение используется", func(t *testing.T) {
		store := newFakeImageStore()
		store.objects[testImageKey] = []byte("image")
		contentAdmin := &fakeImageReferences{references: []content.ImageReference{
			{Kind: content.RelatedTaskOptions, Field: "content_md", Count: 1},
		}}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetImageStore(store)
		router := newAdminRouterWithStore(methodist, contentAdmin, service, store)

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/admin/tasks/images?key="+url.QueryEscape(testImageKey), nil))

		if rec.Code != http.StatusConflict {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if _, ok := store.objects[testImageKey]; !ok {
			t.Fatal("объект удалён, хотя на него есть ссылки")
		}
	})

	t.Run("некорректный ключ", func(t *testing.T) {
		store := newFakeImageStore()
		contentAdmin := &fakeImageReferences{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetImageStore(store)
		router := newAdminRouterWithStore(methodist, contentAdmin, service, store)

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/admin/tasks/images?key=tasks/not-a-key.png", nil))

		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})
}

func TestUploadTaskImage(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}

	t.Run("успешная загрузка без task_id", func(t *testing.T) {
		store := newFakeImageStore()
		router := newAdminRouterWithStore(methodist, &fakeContent{}, newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{}), store)

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, multipartImageRequest(t, "/api/admin/tasks/images", "screenshot.png", pngBytes))

		if rec.Code != http.StatusCreated {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body struct {
			URL         string `json:"url"`
			StorageKey  string `json:"storage_key"`
			ContentType string `json:"content_type"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.URL != "/media/"+body.StorageKey {
			t.Fatalf("url = %q, storage_key = %q", body.URL, body.StorageKey)
		}
		if !strings.HasPrefix(body.StorageKey, "tasks/") || body.ContentType != "image/png" {
			t.Fatalf("ответ = %+v", body)
		}
		if string(store.objects[body.StorageKey]) != string(pngBytes) {
			t.Fatal("объект не сохранён")
		}
	})

	t.Run("превышение размера", func(t *testing.T) {
		store := newFakeImageStore()
		router := newAdminRouterWithStore(methodist, &fakeContent{}, newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{}), store)

		request := multipartImageRequest(t, "/api/admin/tasks/images", "screenshot.png", pngBytes)
		rec := httptest.NewRecorder()
		request.Body = http.MaxBytesReader(rec, request.Body, 10)
		router.ServeHTTP(rec, request)

		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if len(store.objects) != 0 {
			t.Fatal("объект сохранён при превышении размера")
		}
	})

	t.Run("недопустимый тип", func(t *testing.T) {
		store := newFakeImageStore()
		router := newAdminRouterWithStore(methodist, &fakeContent{}, newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{}), store)

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, multipartImageRequest(t, "/api/admin/tasks/images", "notes.txt", []byte("просто текст")))

		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if len(store.objects) != 0 {
			t.Fatal("объект сохранён при недопустимом типе")
		}
	})
}

func multipartAttachmentRequest(t *testing.T, path, filename string, data []byte, alt string) *http.Request {
	t.Helper()

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("создать multipart-поле: %v", err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatalf("записать файл: %v", err)
	}
	if err := writer.WriteField("alt", alt); err != nil {
		t.Fatalf("записать alt: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("закрыть multipart: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, path, &buf)
	request.Header.Set("Content-Type", writer.FormDataContentType())

	return request
}

func TestUploadTaskAttachmentRequiresAlt(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	taskID := uuid.Must(uuid.NewV7())

	t.Run("без описания", func(t *testing.T) {
		store := newFakeImageStore()
		contentAdmin := &fakeContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouterWithStore(methodist, contentAdmin, service, store)

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, multipartAttachmentRequest(t, "/api/admin/tasks/"+taskID.String()+"/attachments", "image.png", pngBytes, "  "))
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"alt"`) {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if len(store.objects) != 0 || contentAdmin.attachment != nil {
			t.Fatal("вложение без описания не должно сохраняться")
		}
	})

	t.Run("с описанием", func(t *testing.T) {
		store := newFakeImageStore()
		contentAdmin := &fakeContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouterWithStore(methodist, contentAdmin, service, store)

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, multipartAttachmentRequest(t, "/api/admin/tasks/"+taskID.String()+"/attachments", "image.png", pngBytes, "График функции"))
		if rec.Code != http.StatusCreated {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body struct {
			URL string `json:"url"`
			Alt string `json:"alt"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.Alt != "График функции" || !strings.HasPrefix(body.URL, "/media/tasks/") {
			t.Fatalf("вложение = %+v", body)
		}
	})
}
