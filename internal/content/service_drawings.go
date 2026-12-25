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

// DrawingUsages возвращает детальные сведения об использовании рисунков
// пачкой по списку адресов /drawings/<uuid>.svg. Адреса проверяются и
// дедуплицируются; для адресов без ссылок возвращается пустой список.
func (s *Service) DrawingUsages(ctx context.Context, urls []string) (map[string][]DrawingUsage, error) {
	if len(urls) == 0 {
		return map[string][]DrawingUsage{}, nil
	}

	unique := make([]string, 0, len(urls))
	seen := make(map[string]struct{}, len(urls))
	for _, raw := range urls {
		url := strings.TrimSpace(raw)
		if !validDrawingURL(url) {
			return nil, invalid("drawing_url", "некорректный адрес рисунка")
		}
		if _, ok := seen[url]; ok {
			continue
		}
		seen[url] = struct{}{}
		unique = append(unique, url)
	}

	usages, err := s.repo.ListDrawingUsages(ctx, s.db, unique)
	if err != nil {
		return nil, fmt.Errorf("получить использование рисунков: %w", err)
	}

	result := make(map[string][]DrawingUsage, len(unique))
	for _, url := range unique {
		items := usages[url]
		if items == nil {
			items = []DrawingUsage{}
		}
		result[url] = items
	}

	return result, nil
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
