package content

import (
	"context"
	"sort"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

// TransferKimTopicsToSubtopics переносит связь номера КИМ с крупной темы
// на её подтемы одной транзакцией.
func (s *Service) TransferKimTopicsToSubtopics(ctx context.Context, in KimTopicTransferInput) ([]KimTopic, error) {
	var result []KimTopic
	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		links, err := s.transferKimTopics(ctx, q, in)
		if err != nil {
			return err
		}
		result = links

		return nil
	}); err != nil {
		return nil, err
	}

	return result, nil
}

func (s *Service) transferKimTopics(ctx context.Context, q db.Querier, in KimTopicTransferInput) ([]KimTopic, error) {
	source, err := s.repo.GetTopic(ctx, q, in.TopicID)
	if err != nil {
		return nil, invalid("topic_id", "тема не найдена")
	}
	if source.NodeType != NodeTopic {
		return nil, invalid("topic_id", "перенос возможен только с крупной темы")
	}

	number, err := s.repo.GetKimNumber(ctx, q, in.KimNumberID)
	if err != nil {
		return nil, invalid("kim_number_id", "номер КИМ не найден")
	}
	year, err := s.repo.GetExamYear(ctx, q, number.ExamYearID)
	if err != nil {
		return nil, err
	}
	if year.ExamID != source.ExamID {
		return nil, invalid("kim_number_id", "номер КИМ принадлежит другому треку")
	}
	if len(in.Weights) == 0 {
		return nil, invalid("weights", "не выбран ни один объект переноса")
	}

	subtopics, err := s.repo.ListSubtopics(ctx, q, source.ID)
	if err != nil {
		return nil, err
	}
	allowed := make(map[uuid.UUID]struct{}, len(subtopics))
	for _, subtopic := range subtopics {
		allowed[subtopic.ID] = struct{}{}
	}

	existing, err := s.repo.ListKimTopics(ctx, q, number.ID)
	if err != nil {
		return nil, err
	}
	hasSource := false
	for _, link := range existing {
		if link.TopicID == source.ID {
			hasSource = true
			break
		}
	}
	if !hasSource {
		return nil, invalid("topic_id", "у темы нет связи с этим номером КИМ")
	}

	result := make([]KimTopic, 0, len(existing)+len(in.Weights))
	total := 0.0
	for _, link := range existing {
		if link.TopicID == source.ID {
			continue
		}
		result = append(result, link)
		total += link.Weight
	}

	targets := make([]uuid.UUID, 0, len(in.Weights))
	for topicID := range in.Weights {
		targets = append(targets, topicID)
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].String() < targets[j].String() })

	for _, topicID := range targets {
		if _, ok := allowed[topicID]; !ok {
			return nil, invalid("weights", "подтема не принадлежит выбранной теме")
		}
		weight := in.Weights[topicID]
		if weight < 0 {
			return nil, invalid("weights", "вес подтемы не может быть отрицательным")
		}

		replaced := false
		for index := range result {
			if result[index].TopicID != topicID {
				continue
			}
			total -= result[index].Weight
			result[index].Weight = weight
			total += weight
			replaced = true
			break
		}
		if replaced {
			continue
		}
		result = append(result, KimTopic{KimNumberID: number.ID, TopicID: topicID, Weight: weight})
		total += weight
	}

	if total > 1+1e-9 {
		return nil, invalid("weights", "сумма весов связей номера КИМ не может превышать 1")
	}

	sort.Slice(result, func(i, j int) bool { return result[i].TopicID.String() < result[j].TopicID.String() })

	if err := s.repo.ReplaceKimTopics(ctx, q, number.ID, result); err != nil {
		return nil, err
	}

	return result, nil
}
