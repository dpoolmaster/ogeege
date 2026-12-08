package progress

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"oge-ege/internal/shared/db"
)

// Repository описывает доступ к таблицам схемы progress.
type Repository interface {
	ReplaceDailyStats(ctx context.Context, q db.Querier, userID, examYearID uuid.UUID, stats []DailyStat) error
	ListDailyStats(ctx context.Context, q db.Querier, userID, examYearID uuid.UUID) ([]DailyStat, error)
	UpsertForecast(ctx context.Context, q db.Querier, forecast *ScoreForecast) error
	GetForecast(ctx context.Context, q db.Querier, userID, examYearID uuid.UUID) (*ScoreForecast, error)
	InsertWeeklyReport(ctx context.Context, q db.Querier, report *WeeklyReport) (bool, error)
	GetWeeklyReport(ctx context.Context, q db.Querier, userID uuid.UUID, weekStart time.Time) (*WeeklyReport, error)
	ListWeeklyReportCandidates(ctx context.Context, q db.Querier, from, to time.Time) ([]uuid.UUID, error)
	CountForecastsByExam(ctx context.Context, q db.Querier, examID uuid.UUID) (int, error)
}

// PgRepository реализует Repository поверх PostgreSQL.
type PgRepository struct{}

// NewPgRepository создаёт репозиторий progress.
func NewPgRepository() *PgRepository {
	return &PgRepository{}
}

const deleteDailyStatsQuery = `
DELETE FROM progress.daily_stats
WHERE user_id = $1 AND exam_year_id = $2
`

const upsertDailyStatQuery = `
INSERT INTO progress.daily_stats (
    user_id, exam_year_id, date, tasks, correct, seconds, sessions, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, now())
ON CONFLICT (user_id, exam_year_id, date) DO UPDATE SET
    tasks = EXCLUDED.tasks,
    correct = EXCLUDED.correct,
    seconds = EXCLUDED.seconds,
    sessions = EXCLUDED.sessions,
    updated_at = now()
`

const listDailyStatsQuery = `
SELECT user_id, exam_year_id, date, tasks, correct, seconds, sessions
FROM progress.daily_stats
WHERE user_id = $1 AND exam_year_id = $2
ORDER BY date
`

const upsertForecastQuery = `
INSERT INTO progress.score_forecasts (
    user_id, exam_year_id, exam_id, expected_primary, interval_low, interval_high,
    coverage, confidence, low_confidence, test_score, grade, basis_json, scale_snapshot,
    created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12::jsonb, $13::jsonb, now(), now())
ON CONFLICT (user_id, exam_year_id) DO UPDATE SET
    exam_id = EXCLUDED.exam_id,
    expected_primary = EXCLUDED.expected_primary,
    interval_low = EXCLUDED.interval_low,
    interval_high = EXCLUDED.interval_high,
    coverage = EXCLUDED.coverage,
    confidence = EXCLUDED.confidence,
    low_confidence = EXCLUDED.low_confidence,
    test_score = EXCLUDED.test_score,
    grade = EXCLUDED.grade,
    basis_json = EXCLUDED.basis_json,
    scale_snapshot = EXCLUDED.scale_snapshot,
    updated_at = now()
`

const getForecastQuery = `
SELECT
    user_id, exam_year_id, exam_id,
    expected_primary::float8, interval_low::float8, interval_high::float8,
    coverage::float8, confidence::float8, low_confidence,
    test_score, grade, basis_json, scale_snapshot, created_at, updated_at
FROM progress.score_forecasts
WHERE user_id = $1 AND exam_year_id = $2
`

const insertWeeklyReportQuery = `
INSERT INTO progress.weekly_reports (user_id, week_start, report_json, created_at)
VALUES ($1, $2, $3::jsonb, now())
ON CONFLICT (user_id, week_start) DO NOTHING
RETURNING user_id
`

const getWeeklyReportQuery = `
SELECT user_id, week_start, report_json, created_at
FROM progress.weekly_reports
WHERE user_id = $1 AND week_start = $2
`

const listWeeklyReportCandidatesQuery = `
SELECT DISTINCT user_id
FROM progress.daily_stats
WHERE date >= $1 AND date < $2
ORDER BY user_id
`

const countForecastsByExamQuery = `
SELECT count(*)::int
FROM progress.score_forecasts
WHERE exam_id = $1
`

// ReplaceDailyStats перезаписывает агрегаты учебного года целиком.
func (r *PgRepository) ReplaceDailyStats(ctx context.Context, q db.Querier, userID, examYearID uuid.UUID, stats []DailyStat) error {
	if _, err := q.Exec(ctx, deleteDailyStatsQuery, userID, examYearID); err != nil {
		return fmt.Errorf("очистить статистику дня: %w", err)
	}
	for _, stat := range stats {
		if _, err := q.Exec(ctx, upsertDailyStatQuery,
			stat.UserID, stat.ExamYearID, stat.Date, stat.Tasks, stat.Correct, stat.Seconds, stat.Sessions,
		); err != nil {
			return fmt.Errorf("сохранить статистику дня: %w", err)
		}
	}

	return nil
}

// ListDailyStats возвращает агрегаты учебного года.
func (r *PgRepository) ListDailyStats(ctx context.Context, q db.Querier, userID, examYearID uuid.UUID) ([]DailyStat, error) {
	rows, err := q.Query(ctx, listDailyStatsQuery, userID, examYearID)
	if err != nil {
		return nil, fmt.Errorf("выбрать статистику дня: %w", err)
	}
	defer rows.Close()

	var stats []DailyStat
	for rows.Next() {
		var stat DailyStat
		if err := rows.Scan(
			&stat.UserID, &stat.ExamYearID, &stat.Date, &stat.Tasks, &stat.Correct, &stat.Seconds, &stat.Sessions,
		); err != nil {
			return nil, fmt.Errorf("прочитать статистику дня: %w", err)
		}
		stats = append(stats, stat)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать статистику дня: %w", err)
	}

	return stats, nil
}

// UpsertForecast сохраняет прогноз по ключу «ученик и учебный год».
func (r *PgRepository) UpsertForecast(ctx context.Context, q db.Querier, forecast *ScoreForecast) error {
	basis := forecast.Basis
	if len(basis) == 0 {
		basis = json.RawMessage(`{}`)
	}
	scale := forecast.ScaleSnapshot
	if len(scale) == 0 {
		scale = json.RawMessage(`{}`)
	}
	if _, err := q.Exec(ctx, upsertForecastQuery,
		forecast.UserID, forecast.ExamYearID, forecast.ExamID, forecast.ExpectedPrimary,
		forecast.IntervalLow, forecast.IntervalHigh, forecast.Coverage, forecast.Confidence,
		forecast.LowConfidence, forecast.TestScore, forecast.Grade, string(basis), string(scale),
	); err != nil {
		return fmt.Errorf("сохранить прогноз: %w", err)
	}

	return nil
}

// GetForecast возвращает сохранённый прогноз.
func (r *PgRepository) GetForecast(ctx context.Context, q db.Querier, userID, examYearID uuid.UUID) (*ScoreForecast, error) {
	var forecast ScoreForecast
	err := q.QueryRow(ctx, getForecastQuery, userID, examYearID).Scan(
		&forecast.UserID, &forecast.ExamYearID, &forecast.ExamID,
		&forecast.ExpectedPrimary, &forecast.IntervalLow, &forecast.IntervalHigh,
		&forecast.Coverage, &forecast.Confidence, &forecast.LowConfidence,
		&forecast.TestScore, &forecast.Grade, &forecast.Basis, &forecast.ScaleSnapshot,
		&forecast.CreatedAt, &forecast.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать прогноз: %w", err)
	}

	return &forecast, nil
}

// InsertWeeklyReport сохраняет отчёт; повторный запуск не создаёт дубликат.
func (r *PgRepository) InsertWeeklyReport(ctx context.Context, q db.Querier, report *WeeklyReport) (bool, error) {
	var userID uuid.UUID
	err := q.QueryRow(ctx, insertWeeklyReportQuery, report.UserID, report.WeekStart, string(report.Report)).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("сохранить недельный отчёт: %w", err)
	}

	return true, nil
}

// GetWeeklyReport возвращает сохранённый отчёт за неделю.
func (r *PgRepository) GetWeeklyReport(ctx context.Context, q db.Querier, userID uuid.UUID, weekStart time.Time) (*WeeklyReport, error) {
	var report WeeklyReport
	err := q.QueryRow(ctx, getWeeklyReportQuery, userID, weekStart).Scan(
		&report.UserID, &report.WeekStart, &report.Report, &report.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("прочитать недельный отчёт: %w", err)
	}

	return &report, nil
}

// ListWeeklyReportCandidates возвращает учеников с агрегатами за неделю.
func (r *PgRepository) ListWeeklyReportCandidates(ctx context.Context, q db.Querier, from, to time.Time) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, listWeeklyReportCandidatesQuery, from, to)
	if err != nil {
		return nil, fmt.Errorf("выбрать получателей отчёта: %w", err)
	}
	defer rows.Close()

	var users []uuid.UUID
	for rows.Next() {
		var userID uuid.UUID
		if err := rows.Scan(&userID); err != nil {
			return nil, fmt.Errorf("прочитать получателя отчёта: %w", err)
		}
		users = append(users, userID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать получателей отчёта: %w", err)
	}

	return users, nil
}

// CountForecastsByExam считает прогнозы по треку для проверки удаления контента.
func (r *PgRepository) CountForecastsByExam(ctx context.Context, q db.Querier, examID uuid.UUID) (int, error) {
	var count int
	if err := q.QueryRow(ctx, countForecastsByExamQuery, examID).Scan(&count); err != nil {
		return 0, fmt.Errorf("посчитать прогнозы по треку: %w", err)
	}

	return count, nil
}
