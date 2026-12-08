package billing

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
)

// Seed создаёт бесплатный тариф и тарифы track_month/track_year для
// опубликованных треков. Повторный запуск не создаёт дубликатов.
func Seed(ctx context.Context, q db.Querier, logger *slog.Logger) error {
	now := time.Now().UTC()
	if err := seedFreePlan(ctx, q, now); err != nil {
		return err
	}

	rows, err := q.Query(ctx, `SELECT id FROM content.exams WHERE status = 'published'`)
	if err != nil {
		return fmt.Errorf("получить опубликованные треки: %w", err)
	}
	defer rows.Close()

	var examIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return fmt.Errorf("прочитать трек: %w", err)
		}
		examIDs = append(examIDs, id)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("прочитать треки: %w", err)
	}

	for _, examID := range examIDs {
		if err := seedTrackPlan(ctx, q, examID, "track_month", "Подписка на трек (месяц)", PeriodMonth, now); err != nil {
			return err
		}
		if err := seedTrackPlan(ctx, q, examID, "track_year", "Подписка на трек (год)", PeriodYear, now); err != nil {
			return err
		}
	}

	if logger != nil {
		logger.Info("тарифы billing созданы", "exams", len(examIDs))
	}

	return nil
}

func seedFreePlan(ctx context.Context, q db.Querier, now time.Time) error {
	id, err := ids.New()
	if err != nil {
		return err
	}
	features := []string{FeaturePracticeCheck}
	limits := map[string]int{FeaturePracticeCheck: 20}
	plan := &Plan{
		ID:           id,
		Code:         FreePlanCode,
		Title:        "Бесплатный доступ",
		Period:       PeriodNone,
		PriceKopecks: 0,
		Features:     features,
		Limits:       limits,
		Status:       PlanPublished,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := NewPgRepository().CreatePlan(ctx, q, plan); err != nil && !IsUniqueViolation(err) {
		return fmt.Errorf("создать бесплатный тариф: %w", err)
	}

	return nil
}

func seedTrackPlan(ctx context.Context, q db.Querier, examID, code, title string, period Period, now time.Time) error {
	id, err := ids.New()
	if err != nil {
		return err
	}
	owner, err := uuid.Parse(examID)
	if err != nil {
		return fmt.Errorf("разобрать идентификатор трека: %w", err)
	}
	plan := &Plan{
		ID:           id,
		Code:         code,
		Title:        title,
		ExamID:       &owner,
		Period:       period,
		PriceKopecks: 0,
		Features: []string{
			FeatureUnlimitedTrials, FeaturePracticeCheck, FeatureFullPlan,
			FeatureExtendedReview, FeatureForecast, FeatureAIExplanation,
		},
		Limits:    map[string]int{},
		Status:    PlanDraft,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := NewPgRepository().CreatePlan(ctx, q, plan); err != nil && !IsUniqueViolation(err) {
		return fmt.Errorf("создать тариф %s: %w", code, err)
	}

	return nil
}
