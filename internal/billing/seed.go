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

// SeedOptions управляет сидированием тарифов.
type SeedOptions struct {
	// PublishDemoPlans публикует тарифы треков с ненулевой ценой. По умолчанию
	// тарифы создаются черновиками и бесплатными, чтобы демонстрационная цена не
	// попала в боевые данные без явного решения.
	PublishDemoPlans bool
	// DemoPriceKopecks — цена демонстрационных тарифов в копейках.
	DemoPriceKopecks int64
}

const defaultDemoPriceKopecks = 149000

// Seed создаёт бесплатный тариф и тарифы track_month/track_year для
// опубликованных треков. Повторный запуск не создаёт дубликатов.
func Seed(ctx context.Context, q db.Querier, logger *slog.Logger) error {
	return SeedWithOptions(ctx, q, logger, SeedOptions{})
}

// SeedWithOptions создаёт тарифы с учётом настроек сидирования.
func SeedWithOptions(ctx context.Context, q db.Querier, logger *slog.Logger, options SeedOptions) error {
	now := time.Now().UTC()
	if err := seedFreePlan(ctx, q, now); err != nil {
		return err
	}

	price := int64(0)
	status := PlanDraft
	if options.PublishDemoPlans {
		price = options.DemoPriceKopecks
		if price <= 0 {
			price = defaultDemoPriceKopecks
		}
		status = PlanPublished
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
		if err := seedTrackPlan(ctx, q, examID, "track_month", "Подписка на трек (месяц)", PeriodMonth, price, status, now); err != nil {
			return err
		}
		if err := seedTrackPlan(ctx, q, examID, "track_year", "Подписка на трек (год)", PeriodYear, price, status, now); err != nil {
			return err
		}
	}

	// Флаг публикации должен действовать и на уже существующие тарифы, иначе
	// повторный запуск на засеянной базе ничего не изменит.
	if options.PublishDemoPlans {
		if err := publishDemoPlans(ctx, q, price, now); err != nil {
			return err
		}
	}

	if logger != nil {
		logger.Info("тарифы billing созданы", "exams", len(examIDs), "demo_published", options.PublishDemoPlans)
	}

	return nil
}

func seedFreePlan(ctx context.Context, q db.Querier, now time.Time) error {
	id, err := ids.New()
	if err != nil {
		return err
	}
	// practice_check в features означает безлимит, поэтому у бесплатного
	// тарифа только суточный лимит без этой возможности.
	plan := &Plan{
		ID:           id,
		Code:         FreePlanCode,
		Title:        "Бесплатный доступ",
		Period:       PeriodNone,
		PriceKopecks: 0,
		Features:     []string{},
		Limits:       map[string]int{FeaturePracticeCheck: 20},
		Status:       PlanPublished,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := NewPgRepository().CreatePlan(ctx, q, plan); err != nil && !IsUniqueViolation(err) {
		return fmt.Errorf("создать бесплатный тариф: %w", err)
	}

	return nil
}

func seedTrackPlan(ctx context.Context, q db.Querier, examID, code, title string, period Period, priceKopecks int64, status PlanStatus, now time.Time) error {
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
		PriceKopecks: priceKopecks,
		Features: []string{
			FeatureUnlimitedTrials, FeaturePracticeCheck, FeatureFullPlan,
			FeatureExtendedReview, FeatureForecast, FeatureAIExplanation,
		},
		Limits:    map[string]int{},
		Status:    status,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := NewPgRepository().CreatePlan(ctx, q, plan); err != nil && !IsUniqueViolation(err) {
		return fmt.Errorf("создать тариф %s: %w", code, err)
	}

	return nil
}

// publishDemoPlans публикует существующие демонстрационные тарифы треков с
// заданной ценой. Выполняется только по явному флагу сидирования.
func publishDemoPlans(ctx context.Context, q db.Querier, priceKopecks int64, now time.Time) error {
	_, err := q.Exec(ctx, `
		UPDATE billing.plans
		SET status = $1, price_kopecks = $2, updated_at = $3
		WHERE code IN ('track_month', 'track_year')
		  AND exam_id IS NOT NULL
		  AND (status <> $1 OR price_kopecks <> $2)
	`, PlanPublished, priceKopecks, now)
	if err != nil {
		return fmt.Errorf("опубликовать демонстрационные тарифы: %w", err)
	}

	return nil
}
