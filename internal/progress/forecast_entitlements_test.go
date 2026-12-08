package progress

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/billing"
	"oge-ege/internal/content"
	"oge-ege/internal/learning"
	"oge-ege/internal/shared/clock"
)

type forecastEntitlements struct {
	allowed bool
	err     error
}

func (f forecastEntitlements) HasFeature(context.Context, uuid.UUID, uuid.UUID, string) (bool, error) {
	return f.allowed, f.err
}

func forecastTestService(entitlements EntitlementsProvider) *Service {
	service := NewService(nil, nil, statsTx{}, clock.New(), nil, nil, nil, nil, nil, nil, "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	service.SetEntitlements(entitlements)

	return service
}

func TestBuildForecastWithoutEntitlement(t *testing.T) {
	year := &content.ExamYear{ID: uuid.New(), ExamID: uuid.New(), Year: 2027}
	exam := &content.Exam{ID: year.ExamID, Title: "Математика"}
	service := forecastTestService(forecastEntitlements{allowed: false})

	view, err := service.buildForecast(context.Background(), uuid.New(), year, exam, learning.ProgressSnapshot{}, nil, nil)
	if err != nil {
		t.Fatalf("buildForecast: %v", err)
	}
	if view.Available {
		t.Fatal("прогноз должен быть недоступен без права")
	}
	if view.HasData {
		t.Fatal("числа прогноза не должны возвращаться без права")
	}
	if view.ExpectedPrimary != 0 || view.IntervalHigh != 0 || view.TestScore != nil {
		t.Fatalf("в ответе не должно быть чисел прогноза: %+v", view)
	}
	if view.Reason == "" {
		t.Fatal("должно быть объяснение недоступности")
	}
}

func TestBuildForecastWithEntitlement(t *testing.T) {
	year := &content.ExamYear{ID: uuid.New(), ExamID: uuid.New(), Year: 2027}
	exam := &content.Exam{ID: year.ExamID, Title: "Математика"}
	service := forecastTestService(forecastEntitlements{allowed: true})

	view, err := service.buildForecast(context.Background(), uuid.New(), year, exam, learning.ProgressSnapshot{}, nil, nil)
	if err != nil {
		t.Fatalf("buildForecast: %v", err)
	}
	if !view.Available {
		t.Fatal("с правом прогноз доступен")
	}
}

var _ = time.Now
var _ = billing.FeatureForecast
