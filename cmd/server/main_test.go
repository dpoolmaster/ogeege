package main

import (
	"testing"
	"time"

	"oge-ege/internal/shared/config"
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
		HTTP:  config.HTTPConfig{WriteTimeout: 15 * time.Second},
		AI:    config.AIConfig{Timeout: 190 * time.Second},
		MPost: config.MPostConfig{Timeout: 30 * time.Second},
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
}
