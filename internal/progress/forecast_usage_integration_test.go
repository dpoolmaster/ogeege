package progress

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

// TestDeleteExamWithForecastsIntegration проверяет сквозную проверку: трек с
// сохранёнными прогнозами не удаляется, а без прогнозов — удаляется.
func TestDeleteExamWithForecastsIntegration(t *testing.T) {
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL, 0, 2)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(pool.Close)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	txManager := db.NewTxManager(pool)
	contentService := content.NewService(content.NewPgRepository(), pool, txManager, clock.New(), nil, logger)
	progressRepo := NewPgRepository()
	progressService := &Service{repo: progressRepo, db: pool, tx: txManager, clock: clock.New(), logger: logger}
	contentService.SetForecastUsageChecker(progressService)

	createDraft := func(code string) uuid.UUID {
		exam, err := contentService.CreateExam(ctx, content.ExamInput{
			Code: code, Title: "Проверка удаления", Subject: "math",
		})
		if err != nil {
			t.Fatalf("создать трек: %v", err)
		}

		return exam.ID
	}
	code := func(prefix string) string {
		return prefix + "_" + uuid.NewString()
	}

	withForecast := createDraft(code("forecast"))
	withoutForecast := createDraft(code("clean"))
	t.Cleanup(func() {
		background := context.Background()
		_, _ = pool.Exec(background, `DELETE FROM progress.score_forecasts WHERE exam_id = $1`, withForecast)
		_, _ = pool.Exec(background, `DELETE FROM content.exams WHERE id = ANY($1)`, []uuid.UUID{withForecast, withoutForecast})
	})

	if err := progressRepo.UpsertForecast(ctx, pool, &ScoreForecast{
		UserID: uuid.New(), ExamYearID: uuid.New(), ExamID: withForecast,
		ExpectedPrimary: 10, IntervalLow: 8, IntervalHigh: 12,
		Coverage: 0.5, Confidence: 0.5, LowConfidence: true,
	}); err != nil {
		t.Fatalf("сохранить прогноз: %v", err)
	}

	err = contentService.DeleteExam(ctx, withForecast)
	var conflict *content.DeleteConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("ожидался конфликт, получено %v", err)
	}
	found := false
	for _, item := range conflict.Related {
		if item.Kind == content.RelatedForecasts && item.Count == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("в перечне связанных данных нет прогнозов: %+v", conflict.Related)
	}

	if err := contentService.DeleteExam(ctx, withoutForecast); err != nil {
		t.Fatalf("удаление трека без прогнозов: %v", err)
	}
}
