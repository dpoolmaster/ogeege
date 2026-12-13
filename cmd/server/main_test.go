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
