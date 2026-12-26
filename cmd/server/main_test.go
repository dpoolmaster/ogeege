package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/admin"
	"oge-ege/internal/shared/config"
	"oge-ege/internal/tools"
)

// TestDrawingWriteLimit покрывает сумму таймаутов модели и MetaPost:
// синхронный сценарий генерации рисунка ждёт оба этапа последовательно.
func TestDrawingWriteLimit(t *testing.T) {
	tests := []struct {
		name  string
		ai    time.Duration
		mpost time.Duration
	}{
		{name: "значения по умолчанию", ai: 30 * time.Second, mpost: 30 * time.Second},
		{name: "медленная модель", ai: 60 * time.Second, mpost: 15 * time.Second},
		{name: "долгий MetaPost", ai: 20 * time.Second, mpost: 120 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			limit := drawingWriteLimit(
				config.AIConfig{Timeout: tt.ai},
				config.MPostConfig{Timeout: tt.mpost},
			)
			if limit <= tt.ai+tt.mpost {
				t.Fatalf("лимит %s не покрывает сумму таймаутов %s", limit, tt.ai+tt.mpost)
			}
		})
	}
}

// TestRouteWriteLimits проверяет, что синхронная генерация иллюстрации теории
// получает продлённый дедлайн: иначе браузер обрывает запрос с "Failed to fetch"
// раньше, чем модель и MetaPost успевают вернуть результат.
func TestRouteWriteLimits(t *testing.T) {
	cfg := &config.Config{
		HTTP:   config.HTTPConfig{WriteTimeout: 15 * time.Second},
		AI:     config.AIConfig{Timeout: 190 * time.Second},
		MPost:  config.MPostConfig{Timeout: 30 * time.Second},
		Chrome: config.ChromeConfig{Timeout: 15 * time.Second},
	}
	limits := routeWriteLimits(cfg)

	paths := []string{
		"/api/admin/tools/drawings",
		"/api/admin/theory/:id/illustrations",
		"/api/admin/tasks/solution",
		"/api/admin/tasks/solution/illustrations",
	}
	for _, path := range paths {
		limit, ok := limits[path]
		if !ok {
			t.Fatalf("для маршрута %s не задан срок записи", path)
		}
		if limit <= cfg.HTTP.WriteTimeout {
			t.Fatalf("маршрут %s: лимит %s не больше WriteTimeout %s", path, limit, cfg.HTTP.WriteTimeout)
		}
		if limit <= cfg.AI.Timeout+cfg.MPost.Timeout {
			t.Fatalf("маршрут %s: лимит %s не покрывает таймауты модели и MetaPost", path, limit)
		}
	}

	solutionLimit := limits["/api/admin/tasks/solution"]
	if solutionLimit <= aiWriteLimit(cfg.AI)*2+cfg.Chrome.Timeout {
		t.Fatalf("лимит генерации решения %s не учитывает растеризацию SVG", solutionLimit)
	}
}

type fakeDrawingStore struct {
	objects map[string][]byte
}

func (s *fakeDrawingStore) Put(context.Context, string, string, io.Reader, int64) error {
	return nil
}

func (s *fakeDrawingStore) Get(_ context.Context, key string) (io.ReadCloser, string, error) {
	data, ok := s.objects[key]
	if !ok {
		return nil, "", errors.New("not found")
	}
	return io.NopCloser(bytes.NewReader(data)), "image/svg+xml", nil
}

func (s *fakeDrawingStore) Delete(context.Context, string) error {
	return nil
}

func TestTheoryIllustrationAdapterOpenDrawing(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	store := &fakeDrawingStore{objects: map[string][]byte{
		tools.DrawingKey(id): []byte("<svg/>"),
	}}
	service := tools.NewService(tools.Options{Store: store})
	adapter := theoryIllustrationAdapter{tools: service}

	reader, err := adapter.OpenDrawing(context.Background(), id)
	if err != nil {
		t.Fatalf("открыть рисунок: %v", err)
	}
	data, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil || string(data) != "<svg/>" {
		t.Fatalf("содержимое = %q, ошибка = %v", data, err)
	}

	if _, err := adapter.OpenDrawing(context.Background(), uuid.Must(uuid.NewV7())); !errors.Is(err, admin.ErrDrawingNotFound) {
		t.Fatalf("ошибка отсутствующего рисунка = %v", err)
	}
	if _, err := adapter.OpenDrawing(context.Background(), uuid.Nil); !errors.Is(err, admin.ErrDrawingNotFound) {
		t.Fatalf("ошибка пустого идентификатора = %v", err)
	}
}
