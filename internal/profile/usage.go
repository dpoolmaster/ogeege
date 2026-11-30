package profile

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"oge-ege/internal/content"
)

// ExamUsage сообщает, используется ли трек в учебных целях.
func (s *Service) ExamUsage(ctx context.Context, examID uuid.UUID) (content.Usage, error) {
	count, err := s.repo.CountStudyGoalsByExam(ctx, s.db, examID)
	if err != nil {
		return content.Usage{}, fmt.Errorf("проверить учебные цели трека: %w", err)
	}

	return content.Usage{StudyGoals: count}, nil
}
