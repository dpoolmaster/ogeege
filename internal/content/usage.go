package content

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// SetUsageChecker подключает проверку использования контента в других модулях.
// usage реализуется learning, goals — profile.
func (s *Service) SetUsageChecker(usage UsageChecker, goals GoalUsageChecker) {
	s.usage = usage
	s.goalUsage = goals
}

// SetForecastUsageChecker подключает проверку прогнозов балла по треку.
func (s *Service) SetForecastUsageChecker(checker ForecastUsageChecker) {
	s.forecastUsage = checker
}

// SetBillingUsageChecker подключает проверку тарифов и подписок по треку.
func (s *Service) SetBillingUsageChecker(checker BillingUsageChecker) {
	s.billingUsage = checker
}

// deleteBlockers объединяет собственные связанные данные content с
// использованием объекта в других модулях.
func (s *Service) deleteBlockers(ctx context.Context, target DeleteTarget, id uuid.UUID) ([]RelatedObject, error) {
	var own []RelatedObject
	if target != DeleteTargetVariant {
		blockers, err := s.repo.ListDeleteBlockers(ctx, s.db, target, id)
		if err != nil {
			return nil, err
		}
		own = blockers
	}

	usage, err := s.usageBlockers(ctx, target, id)
	if err != nil {
		return nil, err
	}

	return append(own, usage...), nil
}

// usageBlockers возвращает связанные данные из других модулей для объекта.
func (s *Service) usageBlockers(ctx context.Context, target DeleteTarget, id uuid.UUID) ([]RelatedObject, error) {
	usage, err := s.collectUsage(ctx, target, id)
	if err != nil {
		return nil, err
	}

	return usageRelatedObjects(target, id, usage), nil
}

func (s *Service) collectUsage(ctx context.Context, target DeleteTarget, id uuid.UUID) (Usage, error) {
	var usage Usage

	if s.usage != nil {
		var (
			part Usage
			err  error
		)
		switch target {
		case DeleteTargetTask:
			part, err = s.usage.TaskUsage(ctx, id)
		case DeleteTargetVariant:
			part, err = s.usage.VariantUsage(ctx, id)
		case DeleteTargetTopic:
			part, err = s.usage.TopicUsage(ctx, id)
		case DeleteTargetKimNumber:
			part, err = s.usage.KimNumberUsage(ctx, id)
		case DeleteTargetExamYear:
			part, err = s.usage.ExamYearUsage(ctx, id)
		case DeleteTargetExam:
			part, err = s.usage.ExamUsage(ctx, id)
		}
		if err != nil {
			return Usage{}, fmt.Errorf("проверить использование: %w", err)
		}
		usage.add(part)
	}

	if target == DeleteTargetExam && s.goalUsage != nil {
		goals, err := s.goalUsage.ExamUsage(ctx, id)
		if err != nil {
			return Usage{}, fmt.Errorf("проверить использование в учебных целях: %w", err)
		}
		usage.add(goals)
	}

	if target == DeleteTargetExam && s.forecastUsage != nil {
		forecasts, err := s.forecastUsage.ExamForecastUsage(ctx, id)
		if err != nil {
			return Usage{}, fmt.Errorf("проверить прогнозы балла: %w", err)
		}
		usage.Forecasts += forecasts
	}

	if target == DeleteTargetExam && s.billingUsage != nil {
		billing, err := s.billingUsage.ExamBillingUsage(ctx, id)
		if err != nil {
			return Usage{}, fmt.Errorf("проверить тарифы и подписки: %w", err)
		}
		usage.BillingPlans += billing.Plans
		usage.ActiveSubscriptions += billing.ActiveSubscriptions
	}

	return usage, nil
}

func (u *Usage) add(other Usage) {
	u.Sessions += other.Sessions
	u.SessionItems += other.SessionItems
	u.Plans += other.Plans
	u.PlanItems += other.PlanItems
	u.TopicMastery += other.TopicMastery
	u.KimMastery += other.KimMastery
	u.StudyGoals += other.StudyGoals
	u.Forecasts += other.Forecasts
	u.BillingPlans += other.BillingPlans
	u.ActiveSubscriptions += other.ActiveSubscriptions
}

func usageRelatedObjects(target DeleteTarget, id uuid.UUID, usage Usage) []RelatedObject {
	var items []RelatedObject
	add := func(kind, filter string, count int) {
		if count > 0 {
			items = append(items, RelatedObject{Kind: kind, Filter: filter, ID: id, Count: count})
		}
	}

	switch target {
	case DeleteTargetTask:
		add(RelatedSessionItems, "task_id", usage.SessionItems)
	case DeleteTargetVariant:
		add(RelatedSessions, "variant_id", usage.Sessions)
	case DeleteTargetTopic:
		add(RelatedTopicMastery, "topic_id", usage.TopicMastery)
		add(RelatedPlanItems, "topic_id", usage.PlanItems)
	case DeleteTargetKimNumber:
		add(RelatedKimMastery, "kim_number_id", usage.KimMastery)
		add(RelatedPlanItems, "kim_number_id", usage.PlanItems)
	case DeleteTargetExamYear:
		add(RelatedSessions, "exam_year_id", usage.Sessions)
	case DeleteTargetExam:
		add(RelatedSessions, "exam_id", usage.Sessions)
		add(RelatedPlans, "exam_id", usage.Plans)
		add(RelatedStudyGoals, "exam_id", usage.StudyGoals)
		add(RelatedForecasts, "exam_id", usage.Forecasts)
		add(RelatedBillingPlans, "exam_id", usage.BillingPlans)
		add(RelatedSubscriptions, "exam_id", usage.ActiveSubscriptions)
	}

	return items
}
