package content

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// SetDrawingUsageChecker подключает проверку снимков сессий обучения.
func (s *Service) SetDrawingUsageChecker(checker DrawingUsageChecker) {
	s.drawingUsage = checker
}

// DrawingReferences возвращает все места, где ещё используется рисунок по
// его адресу /drawings/<uuid>.svg.
func (s *Service) DrawingReferences(ctx context.Context, url string) ([]ImageReference, error) {
	url = strings.TrimSpace(url)
	if !validDrawingURL(url) {
		return nil, invalid("drawing_url", "некорректный адрес рисунка")
	}

	references, err := s.repo.ListDrawingReferences(ctx, s.db, url)
	if err != nil {
		return nil, fmt.Errorf("проверить ссылки на рисунок: %w", err)
	}

	if s.drawingUsage == nil {
		return references, nil
	}

	count, err := s.drawingUsage.DrawingUsage(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("проверить рисунок в снимках сессий: %w", err)
	}
	if count > 0 {
		references = append(references, ImageReference{
			Kind: RelatedSessionItems, Field: "task_snapshot", Count: count,
		})
	}

	return references, nil
}

// validDrawingURL проверяет строгий формат адреса рисунка, чтобы пустая или
// произвольная строка не совпала со всеми текстами контента.
func validDrawingURL(url string) bool {
	name, ok := strings.CutPrefix(url, "/drawings/")
	if !ok || strings.Contains(name, "/") {
		return false
	}
	id, ok := strings.CutSuffix(name, ".svg")
	if !ok {
		return false
	}
	_, err := uuid.Parse(id)

	return err == nil
}
