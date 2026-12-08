package learning

import (
	"context"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

// applyAnswerProgress применяет переход одного ответа в итоговый статус:
// сериализует прогресс ученика, обновляет освоение и, когда по теме впервые
// собраны все итоговые вердикты сессии, рассчитывает интервальное повторение.
func (s *Service) applyAnswerProgress(
	ctx context.Context,
	q db.Querier,
	userID uuid.UUID,
	session *Session,
	item SessionItem,
	answer Answer,
	previous AnswerStatus,
	now time.Time,
) error {
	if err := s.repo.LockUserProgress(ctx, q, userID); err != nil {
		return err
	}
	topicMastery, kimMastery, err := s.loadMastery(ctx, q, userID)
	if err != nil {
		return err
	}

	answers := map[uuid.UUID]Answer{item.ID: answer}
	previousStatuses := map[uuid.UUID]AnswerStatus{item.ID: previous}
	touchedTopics, touchedKims := applyMastery(userID, topicMastery, kimMastery, []SessionItem{item}, answers, previousStatuses, now)

	if session.Kind == SessionKindPractice || session.Kind == SessionKindReview {
		items, err := s.repo.ListSessionItems(ctx, q, session.ID)
		if err != nil {
			return err
		}
		sessionAnswers, err := s.repo.ListAnswers(ctx, q, session.ID)
		if err != nil {
			return err
		}
		answerByItem := make(map[uuid.UUID]Answer, len(sessionAnswers))
		for _, saved := range sessionAnswers {
			answerByItem[saved.SessionItemID] = saved
		}
		finishedAt := now
		if session.FinishedAt != nil {
			finishedAt = *session.FinishedAt
		}
		intervalTopics := applyTransitionIntervals(userID, topicMastery, items, answerByItem, previousStatuses, finishedAt)
		touchedTopics = append(touchedTopics, intervalTopics...)
	}

	for _, topicID := range uniqueIDs(touchedTopics) {
		record := topicMastery[topicID]
		if err := s.repo.UpsertTopicMastery(ctx, q, &record); err != nil {
			return err
		}
	}
	for _, kimID := range uniqueIDs(touchedKims) {
		record := kimMastery[kimID]
		if err := s.repo.UpsertKimMastery(ctx, q, &record); err != nil {
			return err
		}
	}

	return nil
}

func uniqueIDs(ids []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]struct{}, len(ids))
	result := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}

	return result
}
