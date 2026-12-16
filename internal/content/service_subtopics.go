package content

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
)

// ReplaceSubtopics сопоставляет набор подтем с существующими по коду.
//
// Совпавшие коды обновляются с сохранением идентификатора, новые коды
// создаются, а исчезнувшие из набора подтемы удаляются только при отсутствии
// заданий, теории, освоения и пунктов плана. Привязки удаляемых подтем
// к номерам КИМ и элементам КЭС освобождаются.
func (s *Service) ReplaceSubtopics(ctx context.Context, topicID uuid.UUID, items []SubtopicInput) (*SubtopicReplacement, error) {
	topic, err := s.repo.GetTopic(ctx, s.db, topicID)
	if err != nil {
		return nil, err
	}
	if topic.NodeType != NodeTopic {
		return nil, invalid("topic_id", "подтемы можно создавать только у крупной темы")
	}

	existing, err := s.repo.ListSubtopics(ctx, s.db, topicID)
	if err != nil {
		return nil, err
	}

	input, err := validateSubtopicSet(items)
	if err != nil {
		return nil, err
	}

	branch := make(map[uuid.UUID]struct{}, len(existing))
	existingByCode := make(map[string]Topic, len(existing))
	for _, subtopic := range existing {
		branch[subtopic.ID] = struct{}{}
		existingByCode[subtopic.Code] = subtopic
	}
	if err := s.checkSubtopicCodes(ctx, topic.ExamID, input, branch); err != nil {
		return nil, err
	}

	inputCodes := make(map[string]struct{}, len(input))
	for _, item := range input {
		inputCodes[item.Code] = struct{}{}
	}
	toDelete := make([]Topic, 0, len(existing))
	for _, subtopic := range existing {
		if _, ok := inputCodes[subtopic.Code]; ok {
			continue
		}
		toDelete = append(toDelete, subtopic)
	}

	blockers, err := s.subtopicDeleteBlockers(ctx, toDelete)
	if err != nil {
		return nil, err
	}
	if len(blockers) > 0 {
		return nil, &DeleteConflictError{
			Message: fmt.Sprintf("Нельзя заменить подтемы темы %q: есть связанные данные", topic.Code),
			Related: blockers,
		}
	}

	idsToDelete := make([]uuid.UUID, 0, len(toDelete))
	for _, subtopic := range toDelete {
		idsToDelete = append(idsToDelete, subtopic.ID)
	}
	kimLinks, kesLinks, err := s.repo.CountTopicReferences(ctx, s.db, idsToDelete)
	if err != nil {
		return nil, err
	}

	now := s.clock.Now()
	updated := make([]Topic, 0, len(input))
	created := make([]Topic, 0, len(input))
	for _, item := range input {
		if current, ok := existingByCode[item.Code]; ok {
			current.Title = item.Title
			current.OrderIndex = item.OrderIndex
			current.Description = item.Description
			current.TargetGrade = item.TargetGrade
			current.IntroducedInGrade = item.IntroducedInGrade
			current.RecommendedGrades = item.RecommendedGrades
			current.Content = item.Content
			current.LearningOutcomes = item.LearningOutcomes
			current.OgeSignificance = item.OgeSignificance
			current.OgeRelevance = item.OgeRelevance
			current.MethodologicalRecommendations = item.MethodologicalRecommendations
			current.UpdatedAt = now
			updated = append(updated, current)
			continue
		}

		id, err := ids.New()
		if err != nil {
			return nil, err
		}
		created = append(created, Topic{
			ID:                            id,
			ExamID:                        topic.ExamID,
			ParentID:                      &topic.ID,
			Code:                          item.Code,
			Title:                         item.Title,
			OrderIndex:                    item.OrderIndex,
			NodeType:                      NodeSubtopic,
			Description:                   item.Description,
			TargetGrade:                   item.TargetGrade,
			IntroducedInGrade:             item.IntroducedInGrade,
			RecommendedGrades:             item.RecommendedGrades,
			Content:                       item.Content,
			LearningOutcomes:              item.LearningOutcomes,
			OgeSignificance:               item.OgeSignificance,
			OgeRelevance:                  item.OgeRelevance,
			MethodologicalRecommendations: item.MethodologicalRecommendations,
			CreatedAt:                     now,
			UpdatedAt:                     now,
		})
	}

	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		for index := range updated {
			if err := s.repo.UpdateTopic(ctx, q, &updated[index]); err != nil {
				return err
			}
		}
		if err := s.repo.CreateTopics(ctx, q, created); err != nil {
			return err
		}
		for _, subtopic := range toDelete {
			if err := s.repo.DeleteTopic(ctx, q, subtopic.ID); err != nil {
				return err
			}
		}

		return nil
	}); err != nil {
		return nil, err
	}

	return &SubtopicReplacement{
		Created:          len(created),
		Updated:          len(updated),
		Deleted:          len(toDelete),
		ReleasedKimLinks: kimLinks,
		ReleasedKesLinks: kesLinks,
	}, nil
}

// ListSubtopics возвращает прямые подтемы темы в порядке отображения.
func (s *Service) ListSubtopics(ctx context.Context, topicID uuid.UUID) ([]Topic, error) {
	return s.repo.ListSubtopics(ctx, s.db, topicID)
}

// ReplaceSubtopicsFromText разбирает текст ответа модели и заменяет подтемы темы.
func (s *Service) ReplaceSubtopicsFromText(ctx context.Context, topicID uuid.UUID, raw string) (*SubtopicReplacement, error) {
	items, err := ParseSubtopics(raw)
	if err != nil {
		return nil, err
	}

	return s.ReplaceSubtopics(ctx, topicID, items)
}

// validateSubtopicSet проверяет набор подтем до удаления существующих.
func validateSubtopicSet(items []SubtopicInput) ([]SubtopicInput, error) {
	if len(items) == 0 {
		return nil, invalid("items", "набор подтем не может быть пустым")
	}

	codes := make(map[string]struct{}, len(items))
	orders := make(map[int]struct{}, len(items))
	result := make([]SubtopicInput, 0, len(items))
	for index, item := range items {
		prefix := fmt.Sprintf("items[%d]", index)
		code, err := required(joinField(prefix, "code"), item.Code)
		if err != nil {
			return nil, err
		}
		if _, ok := codes[code]; ok {
			return nil, invalid(joinField(prefix, "code"), "код подтемы повторяется в наборе")
		}
		codes[code] = struct{}{}
		title, err := required(joinField(prefix, "title"), item.Title)
		if err != nil {
			return nil, err
		}
		if item.OrderIndex < 0 {
			return nil, invalid(joinField(prefix, "order_index"), "порядок не может быть отрицательным")
		}
		if _, ok := orders[item.OrderIndex]; ok {
			return nil, invalid(joinField(prefix, "order_index"), "порядок подтемы повторяется в наборе")
		}
		orders[item.OrderIndex] = struct{}{}

		metadata := metadataFromSubtopicInput(item)
		if err := metadata.validate(prefix); err != nil {
			return nil, err
		}

		item.Code = code
		item.Title = title
		item.Description = metadata.Description
		result = append(result, item)
	}

	return result, nil
}

// checkSubtopicCodes отклоняет коды, занятые темами трека вне заменяемой ветки.
func (s *Service) checkSubtopicCodes(ctx context.Context, examID uuid.UUID, items []SubtopicInput, replaced map[uuid.UUID]struct{}) error {
	topics, err := s.listAllTopics(ctx, s.db, examID)
	if err != nil {
		return err
	}
	byCode := make(map[string]uuid.UUID, len(topics))
	for _, topic := range topics {
		byCode[topic.Code] = topic.ID
	}

	for index, item := range items {
		id, ok := byCode[item.Code]
		if !ok {
			continue
		}
		if _, inBranch := replaced[id]; inBranch {
			continue
		}

		// Конфликт кода: ошибка указывает элемент набора, а по типу остаётся
		// конфликтом данных, чтобы интерфейс не путал его с ошибкой формы.
		return &CodeConflictError{
			Field:   fmt.Sprintf("items[%d].code", index),
			Message: fmt.Sprintf("код %q уже занят другой темой трека", item.Code),
		}
	}

	return nil
}

// subtopicDeleteBlockers собирает связанные данные всех подтем темы.
func (s *Service) subtopicDeleteBlockers(ctx context.Context, subtopics []Topic) ([]RelatedObject, error) {
	var result []RelatedObject
	for _, subtopic := range subtopics {
		blockers, err := s.deleteBlockers(ctx, DeleteTargetTopic, subtopic.ID)
		if err != nil {
			return nil, err
		}
		for _, blocker := range blockers {
			if blocker.Kind == RelatedTopics {
				continue
			}
			result = append(result, RelatedObject{
				Kind:   blocker.Kind,
				Filter: blocker.Filter,
				ID:     subtopic.ID,
				Count:  blocker.Count,
			})
		}
	}

	return result, nil
}
