package fipi

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/storage"
)

type fakeImageStore struct {
	objects map[string][]byte
	types   map[string]string
}

func newFakeImageStore() *fakeImageStore {
	return &fakeImageStore{objects: make(map[string][]byte), types: make(map[string]string)}
}

func (s *fakeImageStore) Put(_ context.Context, key, contentType string, r io.Reader, _ int64) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	s.objects[key] = data
	s.types[key] = contentType
	return nil
}

func (s *fakeImageStore) Get(_ context.Context, key string) (io.ReadCloser, string, error) {
	return io.NopCloser(bytes.NewReader(s.objects[key])), s.types[key], nil
}

func (s *fakeImageStore) Delete(_ context.Context, key string) error {
	delete(s.objects, key)
	delete(s.types, key)
	return nil
}

func TestStorageImagePersisterDownloadsAndRewrites(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != server.URL+"/page" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	}))
	defer server.Close()

	client := NewClient(Options{
		BaseURL: server.URL, HTTPClient: server.Client(), MaxAttempts: 1,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	store := newFakeImageStore()
	persister := NewStorageImagePersister(client, store)
	images := []content.ImportImage{{URL: server.URL + "/img.png", Alt: "Схема"}}

	stored, err := persister.Persist(context.Background(), server.URL+"/page", images)
	if err != nil {
		t.Fatalf("сохранить изображения: %v", err)
	}
	if len(stored) != 1 || stored[0].Alt != "Схема" {
		t.Fatalf("изображения = %+v", stored)
	}
	key := strings.TrimPrefix(stored[0].URL, "/media/")
	if !storage.ValidImageKey(key) {
		t.Fatalf("недопустимый ключ %q", key)
	}
	if store.types[key] != "image/png" || !bytes.Equal(store.objects[key], png) {
		t.Fatalf("сохранённое изображение = %q, тип %q", store.objects[key], store.types[key])
	}

	repeated, err := persister.Persist(context.Background(), server.URL+"/page", images)
	if err != nil {
		t.Fatalf("повторно сохранить изображения: %v", err)
	}
	if repeated[0].URL != stored[0].URL {
		t.Fatalf("ключ не детерминирован: %q и %q", stored[0].URL, repeated[0].URL)
	}
}

func TestStorageImagePersisterRejectsForeignHost(t *testing.T) {
	persister := NewStorageImagePersister(NewClient(Options{BaseURL: "https://oge.fipi.ru"}), newFakeImageStore())
	_, err := persister.Persist(context.Background(), "https://oge.fipi.ru/page", []content.ImportImage{{URL: "http://127.0.0.1/img.png"}})
	if err == nil {
		t.Fatal("ожидалась ошибка для чужого адреса")
	}
}

func TestReplaceImageURLs(t *testing.T) {
	original := []content.ImportImage{{URL: "https://oge.fipi.ru/docs/a.png"}, {URL: "https://oge.fipi.ru/docs/b.png"}}
	stored := []content.ImportImage{{URL: "/media/tasks/1/a.png"}, {URL: "/media/tasks/1/b.png"}}

	markdown := replaceImageURLs("![a](https://oge.fipi.ru/docs/a.png) и ![b](https://oge.fipi.ru/docs/b.png)", original, stored)

	if markdown != "![a](/media/tasks/1/a.png) и ![b](/media/tasks/1/b.png)" {
		t.Fatalf("markdown = %q", markdown)
	}
}

func TestStorageImagePersisterRejectsEmptyAlt(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	}))
	defer server.Close()

	client := NewClient(Options{BaseURL: server.URL, HTTPClient: server.Client(), MaxAttempts: 1,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	store := newFakeImageStore()
	persister := NewStorageImagePersister(client, store)
	_, err := persister.Persist(context.Background(), server.URL+"/page", []content.ImportImage{{URL: server.URL + "/img.png", Alt: "  "}})
	if err == nil || !strings.Contains(err.Error(), "alt") {
		t.Fatalf("ошибка = %v, ожидалось требование alt", err)
	}
	if len(store.objects) != 0 {
		t.Fatal("изображение без alt не должно сохраняться")
	}
}
