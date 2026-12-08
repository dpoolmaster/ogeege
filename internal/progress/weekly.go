package progress

import (
	"fmt"
	"sort"
	"time"

	"oge-ege/internal/learning"
)

// forecastBasis — сохраняемое объяснение прогноза без AI.
type forecastBasis struct {
	Contributions  []ForecastContribution `json:"contributions"`
	PriorityTopics []ForecastTopic        `json:"priority_topics"`
}

// weeklyReportData — состав недельного отчёта ученику. Не содержит ответов,
// условий заданий и служебных данных проверки.
type weeklyReportData struct {
	WeekStart        string        `json:"week_start"`
	Tasks            int           `json:"tasks"`
	Correct          int           `json:"correct"`
	Seconds          int           `json:"seconds"`
	Sessions         int           `json:"sessions"`
	ForecastExpected float64       `json:"forecast_expected"`
	ForecastLow      float64       `json:"forecast_low"`
	ForecastHigh     float64       `json:"forecast_high"`
	LowConfidence    bool          `json:"low_confidence"`
	ChangedTopics    []string      `json:"changed_topics"`
	MockResults      []MockSummary `json:"mock_results"`
}

func sortContributions(items []ForecastContribution) {
	sort.Slice(items, func(i, j int) bool { return items[i].Number < items[j].Number })
}

// changedTopics возвращает темы с направлением динамики за неделю.
func changedTopics(snapshot learning.ProgressSnapshot, loc *time.Location, from, to time.Time) []string {
	rows := buildTopicRows(snapshot, loc, from, to)
	titles := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.Dynamics == "up" || row.Dynamics == "down" {
			titles = append(titles, row.Title)
		}
	}

	return titles
}

// mockSummaries переводит результаты пробников в безопасную сводку.
func mockSummaries(results []learning.MockResultSnapshot) []MockSummary {
	items := make([]MockSummary, 0, len(results))
	for _, result := range results {
		items = append(items, MockSummary{
			FinishedAt:   result.FinishedAt.Format("2006-01-02"),
			PrimaryScore: result.PrimaryScore,
			MaxScore:     result.MaxScore,
			TestScore:    result.TestScore,
			Grade:        result.Grade,
		})
	}

	return items
}

// mockSummariesInWeek выбирает пробники, завершённые за неделю.
func mockSummariesInWeek(snapshot learning.ProgressSnapshot, loc *time.Location, from, to time.Time) []MockSummary {
	results := make([]MockSummary, 0, len(snapshot.MockResults))
	for _, result := range snapshot.MockResults {
		date := localDate(result.FinishedAt, loc)
		if date.Before(from) || !date.Before(to) {
			continue
		}
		results = append(results, MockSummary{
			FinishedAt:   result.FinishedAt.Format("2006-01-02"),
			PrimaryScore: result.PrimaryScore,
			MaxScore:     result.MaxScore,
			TestScore:    result.TestScore,
			Grade:        result.Grade,
		})
	}

	return results
}

func planSummary(plan *learning.PlanSnapshot) *PlanSummary {
	if plan == nil {
		return nil
	}

	return &PlanSummary{
		TargetScore:   plan.TargetScore,
		WeeklyMinutes: plan.WeeklyMinutes,
		Weeks:         plan.Weeks,
		TotalItems:    plan.TotalItems,
		DoneItems:     plan.DoneItems,
		ExamDate:      plan.ExamDate.Format("2006-01-02"),
	}
}

func reportSummary(forecast *ForecastView) string {
	if forecast == nil || !forecast.HasData {
		return "Прогноз появится после проверки ответов."
	}
	text := fmt.Sprintf(
		"Прогноз первичного балла: %.1f из %.0f (интервал %.1f–%.1f).",
		forecast.ExpectedPrimary, forecast.MaxPrimary, forecast.IntervalLow, forecast.IntervalHigh,
	)
	if forecast.LowConfidence {
		text += " Прогноз недостоверен: пройдено мало номеров КИМ."
	}

	return text
}
