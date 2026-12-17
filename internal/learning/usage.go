package learning

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"oge-ege/internal/content"
)

// TaskUsage сообщает, используется ли задание в обучении.
func (s *Service) TaskUsage(ctx context.Context, taskID uuid.UUID) (content.Usage, error) {
	count, err := s.repo.CountTaskSessionItems(ctx, s.db, taskID)
	if err != nil {
		return content.Usage{}, fmt.Errorf("проверить задание: %w", err)
	}

	return content.Usage{SessionItems: count}, nil
}

// ImageUsage сообщает, сколько снимков сессий ссылаются на изображение.
func (s *Service) ImageUsage(ctx context.Context, key string) (int, error) {
	count, err := s.repo.CountSessionItemsWithImage(ctx, s.db, key)
	if err != nil {
		return 0, fmt.Errorf("проверить изображение в снимках сессий: %w", err)
	}

	return count, nil
}

// DrawingUsage сообщает, сколько снимков сессий ссылаются на рисунок.
func (s *Service) DrawingUsage(ctx context.Context, url string) (int, error) {
	count, err := s.repo.CountSessionItemsWithImage(ctx, s.db, url)
	if err != nil {
		return 0, fmt.Errorf("проверить рисунок в снимках сессий: %w", err)
	}

	return count, nil
}

// VariantUsage сообщает, используется ли вариант в обучении.
func (s *Service) VariantUsage(ctx context.Context, variantID uuid.UUID) (content.Usage, error) {
	count, err := s.repo.CountVariantSessions(ctx, s.db, variantID)
	if err != nil {
		return content.Usage{}, fmt.Errorf("проверить вариант: %w", err)
	}

	return content.Usage{Sessions: count}, nil
}

// TopicUsage сообщает, используется ли тема в обучении.
func (s *Service) TopicUsage(ctx context.Context, topicID uuid.UUID) (content.Usage, error) {
	mastery, err := s.repo.CountTopicMasteryByTopic(ctx, s.db, topicID)
	if err != nil {
		return content.Usage{}, fmt.Errorf("проверить освоение темы: %w", err)
	}
	planItems, err := s.repo.CountTopicPlanItems(ctx, s.db, topicID)
	if err != nil {
		return content.Usage{}, fmt.Errorf("проверить пункты плана по теме: %w", err)
	}

	return content.Usage{TopicMastery: mastery, PlanItems: planItems}, nil
}

// KimNumberUsage сообщает, используется ли номер КИМ в обучении.
func (s *Service) KimNumberUsage(ctx context.Context, kimNumberID uuid.UUID) (content.Usage, error) {
	mastery, err := s.repo.CountKimMasteryByKimNumber(ctx, s.db, kimNumberID)
	if err != nil {
		return content.Usage{}, fmt.Errorf("проверить освоение номера КИМ: %w", err)
	}
	planItems, err := s.repo.CountKimPlanItems(ctx, s.db, kimNumberID)
	if err != nil {
		return content.Usage{}, fmt.Errorf("проверить пункты плана по номеру КИМ: %w", err)
	}

	return content.Usage{KimMastery: mastery, PlanItems: planItems}, nil
}

// ExamYearUsage сообщает, используется ли учебный год в обучении.
func (s *Service) ExamYearUsage(ctx context.Context, examYearID uuid.UUID) (content.Usage, error) {
	count, err := s.repo.CountExamYearSessions(ctx, s.db, examYearID)
	if err != nil {
		return content.Usage{}, fmt.Errorf("проверить учебный год: %w", err)
	}

	return content.Usage{Sessions: count}, nil
}

// ExamUsage сообщает, используется ли трек в обучении.
func (s *Service) ExamUsage(ctx context.Context, examID uuid.UUID) (content.Usage, error) {
	sessions, err := s.repo.CountExamSessions(ctx, s.db, examID)
	if err != nil {
		return content.Usage{}, fmt.Errorf("проверить сессии трека: %w", err)
	}
	plans, err := s.repo.CountExamPlans(ctx, s.db, examID)
	if err != nil {
		return content.Usage{}, fmt.Errorf("проверить планы трека: %w", err)
	}

	return content.Usage{Sessions: sessions, Plans: plans}, nil
}
