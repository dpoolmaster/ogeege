package learning

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"oge-ege/internal/billing"
	"oge-ege/internal/shared/db"
)

// canUseFeature сообщает, доступна ли платная возможность. Без подключённого
// провайдера прав ограничения не применяются (режим тестов и старых вызовов).
func (s *Service) canUseFeature(ctx context.Context, userID, examID uuid.UUID, feature string) (bool, error) {
	if s.entitlements == nil {
		return true, nil
	}
	allowed, err := s.entitlements.HasFeature(ctx, userID, examID, feature)
	if err != nil {
		return false, fmt.Errorf("проверить право %s: %w", feature, err)
	}

	return allowed, nil
}

// practiceLimit возвращает суточный лимит проверки практики (0 — без лимита).
func (s *Service) practiceLimit(ctx context.Context, userID, examID uuid.UUID) (int, error) {
	if s.entitlements == nil {
		return 0, nil
	}
	view, err := s.entitlements.Entitlements(ctx, userID, examID)
	if err != nil {
		return 0, fmt.Errorf("получить права: %w", err)
	}
	if hasFeature(view.Features, billing.FeaturePracticeCheck) {
		return 0, nil
	}

	return view.Limits[billing.FeaturePracticeCheck], nil
}

func hasFeature(features []string, feature string) bool {
	for _, item := range features {
		if item == feature {
			return true
		}
	}

	return false
}

// trialLimitReached сообщает, израсходован ли бесплатный пробник трека.
func (s *Service) trialLimitReached(ctx context.Context, userID, examID uuid.UUID) (bool, error) {
	allowed, err := s.canUseFeature(ctx, userID, examID, billing.FeatureUnlimitedTrials)
	if err != nil {
		return false, err
	}
	if allowed {
		return false, nil
	}
	count, err := s.repo.CountTrialSessions(ctx, s.db, userID, examID)
	if err != nil {
		return false, fmt.Errorf("посчитать пробники: %w", err)
	}

	return count >= 1, nil
}

// consumePracticeCheck учитывает проверку нового ответа практики.
// Повторная отправка уже проверенного ответа лимит не расходует.
func (s *Service) consumePracticeCheck(ctx context.Context, userID, examID, itemID uuid.UUID) (bool, error) {
	existing, err := s.repo.GetAnswerByItem(ctx, s.db, itemID)
	if err == nil && isFinalAnswerStatus(existing.Status) {
		return true, nil
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return false, fmt.Errorf("прочитать предыдущий ответ: %w", err)
	}
	limit, err := s.practiceLimit(ctx, userID, examID)
	if err != nil {
		return false, err
	}
	if limit <= 0 {
		return true, nil
	}

	return s.entitlements.Consume(ctx, userID, billing.FeaturePracticeCheck, limit)
}

// practiceLimitExhausted сообщает, исчерпан ли суточный лимит проверки практики.
func (s *Service) practiceLimitExhausted(ctx context.Context, userID, examID uuid.UUID) (bool, error) {
	limit, err := s.practiceLimit(ctx, userID, examID)
	if err != nil {
		return false, err
	}
	if limit <= 0 {
		return false, nil
	}
	used, err := s.entitlements.Usage(ctx, userID, billing.FeaturePracticeCheck)
	if err != nil {
		return false, err
	}

	return used >= limit, nil
}

// UnlockExtendedReview разблокирует ответы части 2 после активации подписки.
// Вызов идемпотентен: повторная разблокировка не находит заблокированных ответов.
func (s *Service) UnlockExtendedReview(ctx context.Context, userID, examID uuid.UUID) (int, error) {
	var sessionIDs []uuid.UUID
	err := s.tx.WithTx(ctx, func(q db.Querier) error {
		affected, err := s.repo.UnlockLockedAnswers(ctx, q, userID, examID)
		if err != nil {
			return err
		}
		sessionIDs = affected
		for _, sessionID := range uniqueIDs(affected) {
			session, err := s.repo.GetSession(ctx, q, sessionID)
			if err != nil {
				return err
			}
			if session.Status != SessionCompleted {
				continue
			}
			if err := s.recalculateTrialResult(ctx, q, sessionID); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("разблокировать ответы части 2: %w", err)
	}

	return len(sessionIDs), nil
}
