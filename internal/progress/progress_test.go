package progress

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/learning"
	"oge-ege/internal/shared/clock"
)

func TestComputeForecastMathBoundaries(t *testing.T) {
	kim := content.KimNumber{ID: uuid.New(), Number: 1, MaxPrimaryScore: 2}

	tests := []struct {
		name         string
		mastery      float64
		attempts     int
		wantExpected float64
		wantLow      bool
	}{
		{name: "освоение 0", mastery: 0, attempts: 5, wantExpected: 0, wantLow: false},
		{name: "освоение 1", mastery: 1, attempts: 5, wantExpected: 2, wantLow: false},
		{name: "мало попыток", mastery: 0.5, attempts: 1, wantExpected: 1, wantLow: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := computeForecastMath([]content.KimNumber{kim}, []learning.KimMasterySnapshot{{
				KimNumberID: kim.ID, Mastery: test.mastery, Attempts: test.attempts,
			}})
			if !result.HasData {
				t.Fatal("ожидался прогноз")
			}
			if result.ExpectedPrimary != test.wantExpected {
				t.Fatalf("expected = %v, ожидалось %v", result.ExpectedPrimary, test.wantExpected)
			}
			if result.LowConfidence != test.wantLow {
				t.Fatalf("low = %v, ожидалось %v", result.LowConfidence, test.wantLow)
			}
			if result.IntervalLow > result.ExpectedPrimary || result.IntervalHigh < result.ExpectedPrimary {
				t.Fatalf("интервал не содержит ожидание: %v–%v", result.IntervalLow, result.IntervalHigh)
			}
		})
	}
}

func TestComputeForecastMathNoData(t *testing.T) {
	kim := content.KimNumber{ID: uuid.New(), Number: 1, MaxPrimaryScore: 2}
	result := computeForecastMath([]content.KimNumber{kim}, nil)
	if result.HasData {
		t.Fatal("без проверенных номеров прогноза быть не должно")
	}
}

func TestComputeForecastCoverage(t *testing.T) {
	kims := make([]content.KimNumber, 10)
	for i := range kims {
		kims[i] = content.KimNumber{ID: uuid.New(), Number: i + 1, MaxPrimaryScore: 1}
	}
	mastery := func(covered int) []learning.KimMasterySnapshot {
		records := make([]learning.KimMasterySnapshot, 0, covered)
		for i := 0; i < covered; i++ {
			records = append(records, learning.KimMasterySnapshot{
				KimNumberID: kims[i].ID, Mastery: 0.5, Attempts: 3,
			})
		}

		return records
	}

	tests := []struct {
		name     string
		covered  int
		wantData bool
		wantLow  bool
	}{
		{name: "покрытие 0%", covered: 0, wantData: false, wantLow: false},
		{name: "покрытие 49%", covered: 4, wantData: true, wantLow: true},
		{name: "покрытие 50%", covered: 5, wantData: true, wantLow: false},
		{name: "покрытие 100%", covered: 10, wantData: true, wantLow: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := computeForecastMath(kims, mastery(test.covered))
			if result.HasData != test.wantData {
				t.Fatalf("has data = %v, ожидалось %v", result.HasData, test.wantData)
			}
			if test.wantData && result.LowConfidence != test.wantLow {
				t.Fatalf("low = %v, ожидалось %v", result.LowConfidence, test.wantLow)
			}
		})
	}
}

func TestScaleFor(t *testing.T) {
	examYearID := uuid.New()
	grade := 4
	scales := []content.ScoreScale{
		{PrimaryScore: 0, TestScore: 0, Grade: &grade},
		{PrimaryScore: 10, TestScore: 45, Grade: &grade},
		{PrimaryScore: 20, TestScore: 80, Grade: &grade},
	}

	tests := []struct {
		name      string
		primary   float64
		wantTest  int
		wantFound bool
	}{
		{name: "точное значение", primary: 10, wantTest: 45, wantFound: true},
		{name: "между строками", primary: 15, wantTest: 45, wantFound: true},
		{name: "ниже шкалы", primary: -5, wantTest: 0, wantFound: true},
		{name: "выше шкалы", primary: 99, wantTest: 80, wantFound: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			snapshot, ok := scaleFor(examYearID, scales, test.primary)
			if ok != test.wantFound {
				t.Fatalf("found = %v, ожидалось %v", ok, test.wantFound)
			}
			if ok && snapshot.TestScore != test.wantTest {
				t.Fatalf("test = %d, ожидалось %d", snapshot.TestScore, test.wantTest)
			}
		})
	}

	if _, ok := scaleFor(examYearID, nil, 10); ok {
		t.Fatal("без шкалы прогноз переводить нельзя")
	}
}

// TestScaleChangeAffectsOnlyNewForecast проверяет, что смена шкалы меняет новый
// прогноз, но не трогает сохранённые результаты прошлых сессий: снимок учебных
// фактов передаётся только на чтение, а progress пишет лишь прогноз.
func TestScaleChangeAffectsOnlyNewForecast(t *testing.T) {
	examYearID := uuid.New()
	examID := uuid.New()
	kimID := uuid.New()
	userID := uuid.New()
	repo := &statsRepo{}
	service := &Service{repo: repo, tx: statsTx{}, clock: clock.New(), logger: progressTestLogger()}
	kims := []content.KimNumber{{ID: kimID, Number: 1, MaxPrimaryScore: 2}}
	snapshot := learning.ProgressSnapshot{
		KimMastery: []learning.KimMasterySnapshot{{KimNumberID: kimID, Mastery: 0.5, Attempts: 3}},
	}
	year := &content.ExamYear{ID: examYearID, ExamID: examID}
	exam := &content.Exam{ID: examID, Subject: "math"}
	oldScale := []content.ScoreScale{{PrimaryScore: 0, TestScore: 0}, {PrimaryScore: 1, TestScore: 10}}
	newScale := []content.ScoreScale{{PrimaryScore: 0, TestScore: 0}, {PrimaryScore: 1, TestScore: 20}}

	oldView, err := service.buildForecast(context.Background(), userID, year, exam, snapshot, kims, oldScale)
	if err != nil {
		t.Fatalf("старый прогноз: %v", err)
	}
	newView, err := service.buildForecast(context.Background(), userID, year, exam, snapshot, kims, newScale)
	if err != nil {
		t.Fatalf("новый прогноз: %v", err)
	}

	if oldView.TestScore == nil || newView.TestScore == nil || *oldView.TestScore == *newView.TestScore {
		t.Fatalf("смена шкалы не изменила новый прогноз: %v / %v", oldView.TestScore, newView.TestScore)
	}
	if oldView.ExpectedPrimary != newView.ExpectedPrimary {
		t.Fatalf("смена шкалы изменила первичный балл: %v / %v", oldView.ExpectedPrimary, newView.ExpectedPrimary)
	}
	if len(snapshot.KimMastery) != 1 || snapshot.KimMastery[0].Mastery != 0.5 {
		t.Fatal("снимок учебных фактов изменился при расчёте прогноза")
	}
	if repo.forecast == nil || repo.forecast.TestScore == nil || *repo.forecast.TestScore != *newView.TestScore {
		t.Fatalf("сохранён новый прогноз по старой шкале: %+v", repo.forecast)
	}
}

func TestBuildForecastTopicsOrder(t *testing.T) {
	priorities := []learning.TopicPrioritySnapshot{
		{TopicID: uuid.New(), Title: "Низкий прирост", Weight: 0.2, Mastery: 0.9, OrderIndex: 1},
		{TopicID: uuid.New(), Title: "Высокий прирост", Weight: 0.9, Mastery: 0.1, OrderIndex: 2},
		{TopicID: uuid.New(), Title: "Средний прирост", Weight: 0.5, Mastery: 0.5, OrderIndex: 3},
	}
	topics := buildForecastTopics(priorities, 32)
	if len(topics) != 3 {
		t.Fatalf("тем = %d", len(topics))
	}
	if topics[0].Title != "Высокий прирост" || topics[2].Title != "Низкий прирост" {
		t.Fatalf("порядок тем неверен: %+v", topics)
	}
}

func TestBuildDailyStatsTimezone(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		t.Fatalf("загрузить пояс: %v", err)
	}
	finished := time.Date(2026, 1, 10, 22, 30, 0, 0, time.UTC)
	started := finished.Add(-20 * time.Minute)
	snapshot := learning.ProgressSnapshot{
		Sessions: []learning.SessionSnapshot{{
			SessionID: uuid.New(), Status: learning.SessionCompleted,
			StartedAt: started, FinishedAt: &finished,
		}},
		Items: []learning.ItemSnapshot{{
			SessionID: uuid.Nil, IsCorrect: boolPtr(true),
		}},
	}
	snapshot.Items[0].SessionID = snapshot.Sessions[0].SessionID

	stats := buildDailyStats(snapshot, loc, finished)
	if len(stats) != 1 {
		t.Fatalf("строк = %d", len(stats))
	}
	wantDate := time.Date(2026, 1, 11, 0, 0, 0, 0, time.UTC)
	if !stats[0].Date.Equal(wantDate) {
		t.Fatalf("дата = %v, ожидалась %v", stats[0].Date, wantDate)
	}
	if stats[0].Tasks != 1 || stats[0].Correct != 1 {
		t.Fatalf("статистика = %+v", stats[0])
	}

	if empty := buildDailyStats(learning.ProgressSnapshot{}, loc, finished); len(empty) != 0 {
		t.Fatalf("пустой период дал строки: %+v", empty)
	}
}

func TestBuildTopicRowsUnknown(t *testing.T) {
	studiedID := uuid.New()
	unknownID := uuid.New()
	snapshot := learning.ProgressSnapshot{
		TopicMastery: []learning.TopicMasterySnapshot{
			{TopicID: studiedID, Mastery: 0.7, Attempts: 4, Correct: 3},
		},
		Priorities: []learning.TopicPrioritySnapshot{
			{TopicID: studiedID, Title: "Изученная"},
			{TopicID: unknownID, Title: "Неизученная"},
		},
	}
	rows := buildTopicRows(snapshot, time.UTC, time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 12, 0, 0, 0, 0, time.UTC))
	if len(rows) != 2 {
		t.Fatalf("строк = %d", len(rows))
	}
	if !rows[0].Studied || rows[0].Dynamics != "insufficient" {
		t.Fatalf("изученная тема = %+v", rows[0])
	}
	if rows[1].Studied || rows[1].Dynamics != "unknown" {
		t.Fatalf("неизученная тема = %+v", rows[1])
	}
}

func TestBuildKimRows(t *testing.T) {
	first := uuid.New()
	second := uuid.New()
	kims := []content.KimNumber{
		{ID: second, Number: 2, MaxPrimaryScore: 2},
		{ID: first, Number: 1, MaxPrimaryScore: 1},
	}
	rows := buildKimRows(kims, []learning.KimMasterySnapshot{{KimNumberID: first, Mastery: 0.5, Attempts: 2}})
	if rows[0].Number != 1 || rows[1].Number != 2 {
		t.Fatalf("порядок номеров неверен: %+v", rows)
	}
	if !rows[0].Studied || rows[0].Contribution != 0.5 {
		t.Fatalf("номер 1 = %+v", rows[0])
	}
	if rows[1].Studied {
		t.Fatalf("номер 2 без попыток должен быть неизученным: %+v", rows[1])
	}
}

func boolPtr(value bool) *bool {
	return &value
}
