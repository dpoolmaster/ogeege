package progress

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestWeeklyReportHasNoPersonalData фиксирует, что недельный отчёт содержит
// только числа и идентификаторы, без email, имени и условий заданий.
func TestWeeklyReportHasNoPersonalData(t *testing.T) {
	data := weeklyReportData{
		WeekStart: "2026-01-05",
		Tasks:     10, Correct: 7, Seconds: 1800, Sessions: 3,
		ChangedTopics:    []string{"Тема"},
		ForecastExpected: 10, ForecastLow: 8, ForecastHigh: 12,
	}
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	lower := strings.ToLower(string(raw))
	for _, forbidden := range []string{"email", "name", "answer", "statement", "rubric", "reference"} {
		if strings.Contains(lower, forbidden) {
			t.Fatalf("отчёт содержит запрещённое поле %q: %s", forbidden, lower)
		}
	}
}

// TestSavedDailyStatsFields фиксирует состав сохраняемых агрегатов: только
// user_id, exam_year_id и числа, без персональных данных.
func TestSavedDailyStatsFields(t *testing.T) {
	stat := DailyStat{Date: mustDate(t), Tasks: 1, Correct: 1, Seconds: 60, Sessions: 1}
	raw, err := json.Marshal(stat)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	lower := strings.ToLower(string(raw))
	for _, forbidden := range []string{"email", "firstname", "lastname", "phone"} {
		if strings.Contains(lower, forbidden) {
			t.Fatalf("агрегат содержит персональные данные %q: %s", forbidden, lower)
		}
	}
}

func mustDate(t *testing.T) time.Time {
	t.Helper()

	return time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
}
