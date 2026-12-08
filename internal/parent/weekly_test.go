package parent

import (
	"strings"
	"testing"

	"oge-ege/internal/progress"
)

func TestParentReportSummaryWithoutForecastRight(t *testing.T) {
	summary := &progress.WeeklySummary{
		HasData: true, Tasks: 5, Correct: 4,
		Forecast: progress.ForecastView{Available: false},
	}
	text := parentReportSummary(summary)
	if strings.Contains(text, "Прогноз первичного балла") {
		t.Fatalf("отчёт не должен содержать числа прогноза: %q", text)
	}
	if !strings.Contains(text, "подписку") {
		t.Fatalf("отчёт должен объяснять, что прогноз входит в подписку: %q", text)
	}

	withForecast := &progress.WeeklySummary{
		HasData:  true,
		Forecast: progress.ForecastView{Available: true, HasData: true, ExpectedPrimary: 12, MaxPrimary: 32, IntervalLow: 10, IntervalHigh: 14},
	}
	if !strings.Contains(parentReportSummary(withForecast), "Прогноз первичного балла") {
		t.Fatal("при праве на прогноз отчёт должен содержать числа")
	}
}
