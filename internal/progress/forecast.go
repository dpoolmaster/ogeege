package progress

import (
	"math"
	"sort"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/learning"
)

const confidenceZ = 1.64

// forecastMath — детерминированный расчёт прогноза без обращения к БД.
type forecastMath struct {
	HasData         bool
	ExpectedPrimary float64
	IntervalLow     float64
	IntervalHigh    float64
	TotalMax        float64
	Coverage        float64
	Confidence      float64
	LowConfidence   bool
}

// computeForecastMath считает ожидаемый первичный балл, стандартную ошибку,
// интервал и уверенность. Сложность уже учтена в освоении номера КИМ.
func computeForecastMath(kims []content.KimNumber, mastery []learning.KimMasterySnapshot) forecastMath {
	records := make(map[uuid.UUID]learning.KimMasterySnapshot, len(mastery))
	for _, record := range mastery {
		records[record.KimNumberID] = record
	}

	var (
		expected    float64
		variance    float64
		totalMax    float64
		covered     int
		minAttempts = math.MaxInt
	)
	for _, kim := range kims {
		totalMax += float64(kim.MaxPrimaryScore)
		record, ok := records[kim.ID]
		if !ok || record.Attempts <= 0 {
			continue
		}
		probability := clamp01(record.Mastery)
		expected += probability * float64(kim.MaxPrimaryScore)
		variance += float64(kim.MaxPrimaryScore*kim.MaxPrimaryScore) * probability * (1 - probability)
		covered++
		if record.Attempts < minAttempts {
			minAttempts = record.Attempts
		}
	}
	if covered == 0 || len(kims) == 0 {
		return forecastMath{}
	}

	coverage := float64(covered) / float64(len(kims))
	confidence := coverage * math.Min(1, float64(minAttempts)/3)
	deviation := confidenceZ * math.Sqrt(variance)

	return forecastMath{
		HasData:         true,
		ExpectedPrimary: expected,
		IntervalLow:     math.Max(0, expected-deviation),
		IntervalHigh:    math.Min(totalMax, expected+deviation),
		TotalMax:        totalMax,
		Coverage:        coverage,
		Confidence:      confidence,
		LowConfidence:   coverage < 0.5 || confidence < 0.5,
	}
}

func clamp01(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}

	return value
}

// scaleFor переводит первичный балл в тестовый балл или оценку по действующей
// шкале учебного года и возвращает снимок применённой шкалы.
func scaleFor(examYearID uuid.UUID, scales []content.ScoreScale, primary float64) (*learning.ScaleSnapshot, bool) {
	if len(scales) == 0 {
		return nil, false
	}

	sorted := make([]content.ScoreScale, len(scales))
	copy(sorted, scales)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].PrimaryScore < sorted[j].PrimaryScore })

	rounded := int(math.Round(primary))
	if rounded < sorted[0].PrimaryScore {
		rounded = sorted[0].PrimaryScore
	}
	if rounded > sorted[len(sorted)-1].PrimaryScore {
		rounded = sorted[len(sorted)-1].PrimaryScore
	}

	applied := sorted[0]
	for _, row := range sorted {
		if row.PrimaryScore <= rounded {
			applied = row
		}
	}

	snapshot := &learning.ScaleSnapshot{
		ExamYearID:   examYearID,
		PrimaryScore: applied.PrimaryScore,
		TestScore:    applied.TestScore,
		Grade:        applied.Grade,
		MinThreshold: applied.MinThreshold,
		Rows:         make([]learning.ScaleRow, 0, len(sorted)),
	}
	for _, row := range sorted {
		snapshot.Rows = append(snapshot.Rows, learning.ScaleRow{
			PrimaryScore: row.PrimaryScore,
			TestScore:    row.TestScore,
			Grade:        row.Grade,
		})
	}

	return snapshot, true
}
