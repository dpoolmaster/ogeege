package content

import (
	"context"
	"fmt"
)

// SetImageUsageChecker подключает проверку снимков сессий обучения.
func (s *Service) SetImageUsageChecker(checker ImageUsageChecker) {
	s.imageUsage = checker
}

// ImageReferences возвращает все места, где ещё используется изображение.
func (s *Service) ImageReferences(ctx context.Context, key string) ([]ImageReference, error) {
	references, err := s.repo.ListImageReferences(ctx, s.db, key)
	if err != nil {
		return nil, fmt.Errorf("проверить ссылки на изображение: %w", err)
	}

	if s.imageUsage == nil {
		return references, nil
	}

	count, err := s.imageUsage.ImageUsage(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("проверить изображение в снимках сессий: %w", err)
	}
	if count > 0 {
		references = append(references, ImageReference{
			Kind: RelatedSessionItems, Field: "task_snapshot", Count: count,
		})
	}

	return references, nil
}
