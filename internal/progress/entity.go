// Package progress реализует агрегированную статистику подготовки, разрезы по
// темам и номерам КИМ, детерминированный прогноз балла, объяснение прогноза и
// недельные отчёты ученику.
package progress

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// DailyStat — агрегированная статистика за один день учебного года.
type DailyStat struct {
	UserID     uuid.UUID
	ExamYearID uuid.UUID
	Date       time.Time
	Tasks      int
	Correct    int
	Seconds    int
	Sessions   int
}

// ScoreForecast — сохранённый прогноз балла по учебному году.
type ScoreForecast struct {
	UserID          uuid.UUID
	ExamYearID      uuid.UUID
	ExamID          uuid.UUID
	ExpectedPrimary float64
	IntervalLow     float64
	IntervalHigh    float64
	Coverage        float64
	Confidence      float64
	LowConfidence   bool
	TestScore       *int
	Grade           *int
	Basis           json.RawMessage
	ScaleSnapshot   json.RawMessage
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// WeeklyReport — сохранённый недельный отчёт ученику.
type WeeklyReport struct {
	UserID    uuid.UUID
	WeekStart time.Time
	Report    json.RawMessage
	CreatedAt time.Time
}

// PeriodStats — статистика за период (день или неделю).
type PeriodStats struct {
	Tasks    int  `json:"tasks"`
	Correct  int  `json:"correct"`
	Seconds  int  `json:"seconds"`
	Sessions int  `json:"sessions"`
	HasData  bool `json:"has_data"`
}

// TopicRow — строка разреза по теме.
type TopicRow struct {
	TopicID  uuid.UUID `json:"topic_id"`
	Title    string    `json:"title"`
	Mastery  float64   `json:"mastery"`
	Attempts int       `json:"attempts"`
	Studied  bool      `json:"studied"`
	Dynamics string    `json:"dynamics"`
}

// KimRow — строка разреза по номеру КИМ.
type KimRow struct {
	KimNumberID     uuid.UUID `json:"kim_number_id"`
	Number          int       `json:"number"`
	MaxPrimaryScore int       `json:"max_primary_score"`
	Probability     float64   `json:"probability"`
	Contribution    float64   `json:"contribution"`
	Studied         bool      `json:"studied"`
}

// ForecastContribution — вклад номера КИМ в первичный балл.
type ForecastContribution struct {
	KimNumberID     uuid.UUID `json:"kim_number_id"`
	Number          int       `json:"number"`
	MaxPrimaryScore int       `json:"max_primary_score"`
	Probability     float64   `json:"probability"`
	Contribution    float64   `json:"contribution"`
}

// ForecastTopic — тема с потенциальным приростом первичного балла.
type ForecastTopic struct {
	TopicID  uuid.UUID `json:"topic_id"`
	Title    string    `json:"title"`
	Gain     float64   `json:"gain"`
	Mastery  float64   `json:"mastery"`
	Attempts int       `json:"attempts"`
}

// ForecastView — прогноз балла с объяснением.
type ForecastView struct {
	Available       bool                   `json:"available"`
	Reason          string                 `json:"reason,omitempty"`
	HasData         bool                   `json:"has_data"`
	ExpectedPrimary float64                `json:"expected_primary"`
	IntervalLow     float64                `json:"interval_low"`
	IntervalHigh    float64                `json:"interval_high"`
	MaxPrimary      float64                `json:"max_primary"`
	TestScore       *int                   `json:"test_score,omitempty"`
	Grade           *int                   `json:"grade,omitempty"`
	Coverage        float64                `json:"coverage"`
	Confidence      float64                `json:"confidence"`
	LowConfidence   bool                   `json:"low_confidence"`
	Comment         string                 `json:"comment,omitempty"`
	Contributions   []ForecastContribution `json:"contributions"`
	PriorityTopics  []ForecastTopic        `json:"priority_topics"`
}

// PlanSummary — сводка активного плана подготовки.
type PlanSummary struct {
	TargetScore   int    `json:"target_score"`
	WeeklyMinutes int    `json:"weekly_minutes"`
	Weeks         int    `json:"weeks"`
	TotalItems    int    `json:"total_items"`
	DoneItems     int    `json:"done_items"`
	ExamDate      string `json:"exam_date"`
}

// MockSummary — результат завершённого пробника.
type MockSummary struct {
	FinishedAt   string  `json:"finished_at"`
	PrimaryScore float64 `json:"primary_score"`
	MaxScore     float64 `json:"max_score"`
	TestScore    *int    `json:"test_score,omitempty"`
	Grade        *int    `json:"grade,omitempty"`
}

// WeeklySummary — агрегаты недели без ответов и условий заданий.
type WeeklySummary struct {
	WeekStart     string        `json:"week_start"`
	HasData       bool          `json:"has_data"`
	Tasks         int           `json:"tasks"`
	Correct       int           `json:"correct"`
	Seconds       int           `json:"seconds"`
	Sessions      int           `json:"sessions"`
	ChangedTopics []string      `json:"changed_topics"`
	Mocks         []MockSummary `json:"mocks"`
	Forecast      ForecastView  `json:"forecast"`
}

// Overview — данные экрана прогресса.
type Overview struct {
	HasGoal       bool          `json:"has_goal"`
	ExamTitle     string        `json:"exam_title"`
	ExamYearLabel string        `json:"exam_year_label"`
	Today         PeriodStats   `json:"today"`
	Week          PeriodStats   `json:"week"`
	HasData       bool          `json:"has_data"`
	Topics        []TopicRow    `json:"topics"`
	Kims          []KimRow      `json:"kims"`
	Plan          *PlanSummary  `json:"plan,omitempty"`
	Mocks         []MockSummary `json:"mocks"`
	Forecast      ForecastView  `json:"forecast"`
}

// Ошибки модуля progress.
var (
	ErrNotFound        = errors.New("данные не найдены")
	ErrNoGoal          = errors.New("учебная цель не задана")
	ErrExamUnavailable = errors.New("учебный год недоступен")
	ErrNoData          = errors.New("нет данных для прогноза")
	ErrForbidden       = errors.New("доступ запрещён")
)
