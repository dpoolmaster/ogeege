package content

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
)

// GetTaskTopicData возвращает задание и каталог связанных с КИМ подтем
// для определения темы задания.
func (s *Service) GetTaskTopicData(ctx context.Context, taskID uuid.UUID) (*TaskTopicData, error) {
	task, err := s.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}

	year, err := s.repo.GetExamYear(ctx, s.db, task.ExamYearID)
	if err != nil {
		return nil, fmt.Errorf("прочитать учебный год задания: %w", err)
	}
	exam, err := s.repo.GetExam(ctx, s.db, year.ExamID)
	if err != nil {
		return nil, fmt.Errorf("прочитать трек задания: %w", err)
	}
	kim, err := s.repo.GetKimNumber(ctx, s.db, task.KimNumberID)
	if err != nil {
		return nil, fmt.Errorf("прочитать номер КИМ задания: %w", err)
	}
	candidates, err := s.repo.ListTaskTopicCandidates(ctx, s.db, kim.ID, year.ExamID)
	if err != nil {
		return nil, err
	}
	if candidates == nil {
		candidates = make([]TaskTopicCandidate, 0)
	}

	return &TaskTopicData{
		Task:       *task,
		Exam:       *exam,
		ExamYear:   *year,
		KimNumber:  *kim,
		Candidates: candidates,
	}, nil
}

// GetTaskTopicFormData возвращает трек, учебный год и все темы рубрикатора
// для определения темы по форме задания без номера КИМ, а также множество
// листовых тем, связанных с номерами КИМ того же года и ожидаемого типа ответа.
func (s *Service) GetTaskTopicFormData(ctx context.Context, examYearID uuid.UUID, answerType AnswerType) (*TaskTopicFormData, error) {
	year, err := s.repo.GetExamYear(ctx, s.db, examYearID)
	if err != nil {
		return nil, fmt.Errorf("прочитать учебный год: %w", err)
	}
	exam, err := s.repo.GetExam(ctx, s.db, year.ExamID)
	if err != nil {
		return nil, fmt.Errorf("прочитать трек: %w", err)
	}
	topics, err := s.repo.ListExamTopics(ctx, s.db, year.ExamID)
	if err != nil {
		return nil, err
	}
	numbers, err := s.repo.ListKimNumbers(ctx, s.db, KimNumberFilter{ExamYearID: &examYearID, Limit: 200})
	if err != nil {
		return nil, fmt.Errorf("прочитать номера КИМ учебного года: %w", err)
	}
	expected := RequiredKimAnswerType(string(answerType))
	compatibleKimIDs := make(map[uuid.UUID]struct{}, len(numbers))
	for _, number := range numbers {
		if RequiredKimAnswerType(string(number.AnswerType)) == expected {
			compatibleKimIDs[number.ID] = struct{}{}
		}
	}
	linkedTopicIDs := make(map[uuid.UUID]struct{})
	if len(compatibleKimIDs) > 0 {
		links, linkErr := s.repo.ListKimTopicsByExamYear(ctx, s.db, examYearID)
		if linkErr != nil {
			return nil, fmt.Errorf("прочитать связи тем с номерами КИМ: %w", linkErr)
		}
		for _, link := range links {
			if _, ok := compatibleKimIDs[link.KimNumberID]; ok {
				linkedTopicIDs[link.TopicID] = struct{}{}
			}
		}
	}
	compatibleTopicIDs := taskTopicFormCompatibleTopicIDs(topics, linkedTopicIDs)

	return &TaskTopicFormData{
		Exam: *exam, ExamYear: *year, Topics: topics, CompatibleTopicIDs: compatibleTopicIDs,
	}, nil
}

// taskTopicFormCompatibleTopicIDs оставляет только листовые темы рубрикатора,
// связанные с номерами КИМ ожидаемого типа ответа.
func taskTopicFormCompatibleTopicIDs(topics []Topic, linkedTopicIDs map[uuid.UUID]struct{}) map[uuid.UUID]struct{} {
	result := make(map[uuid.UUID]struct{})
	if len(linkedTopicIDs) == 0 {
		return result
	}
	hasNonSectionChild := make(map[uuid.UUID]struct{}, len(topics))
	for _, topic := range topics {
		if topic.NodeType != NodeSection && topic.ParentID != nil {
			hasNonSectionChild[*topic.ParentID] = struct{}{}
		}
	}
	for _, topic := range topics {
		if topic.NodeType == NodeSection {
			continue
		}
		if _, linked := linkedTopicIDs[topic.ID]; !linked {
			continue
		}
		if _, branch := hasNonSectionChild[topic.ID]; branch {
			continue
		}
		result[topic.ID] = struct{}{}
	}

	return result
}

// SetTaskTopic сохраняет тему задания после серверной проверки. Для
// опубликованного задания предыдущая версия сохраняется в истории, а версия
// увеличивается; остальные поля задания не перезаписываются.
func (s *Service) SetTaskTopic(ctx context.Context, taskID, topicID uuid.UUID, actor *TaskChangeActor) (*Task, error) {
	now := s.clock.Now()
	var updated Task
	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		task, err := s.repo.GetTask(ctx, q, taskID)
		if err != nil {
			return fmt.Errorf("прочитать задание: %w", err)
		}
		year, err := s.repo.GetExamYear(ctx, q, task.ExamYearID)
		if err != nil {
			return fmt.Errorf("прочитать учебный год задания: %w", err)
		}
		topic, err := s.repo.GetTopic(ctx, q, topicID)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return invalid("topic_id", "тема не найдена")
			}
			return err
		}
		if topic.NodeType != NodeSubtopic {
			return invalid("topic_id", "тема должна быть листовой подтемой")
		}
		if topic.ExamID != year.ExamID {
			return invalid("topic_id", "тема принадлежит другому треку")
		}
		if _, err := s.repo.GetKimTopic(ctx, q, task.KimNumberID, topic.ID); err != nil {
			if errors.Is(err, ErrNotFound) {
				return invalid("topic_id", "тема не связана с номером КИМ")
			}
			return err
		}

		newVersion := task.Version
		if task.Status == StatusPublished {
			versionID, err := ids.New()
			if err != nil {
				return err
			}
			if err := s.repo.CreateTaskVersion(ctx, q, &TaskVersion{
				ID:                  versionID,
				TaskID:              task.ID,
				Version:             task.Version,
				StatementMD:         task.StatementMD,
				StatementRaw:        task.StatementRaw,
				AnswerSpec:          task.AnswerSpec,
				AnswerDisplay:       task.AnswerDisplay,
				ReferenceSolutionMD: task.ReferenceSolutionMD,
				Difficulty:          task.Difficulty,
				KimNumberID:         task.KimNumberID,
				TopicID:             task.TopicID,
				Source:              task.Source,
				SourceRef:           task.SourceRef,
				CreatedBy:           task.CreatedBy,
				CreatedAt:           now,
			}); err != nil {
				return err
			}
			newVersion = task.Version + 1
		}
		if err := s.repo.UpdateTaskTopic(ctx, q, task.ID, topic.ID, newVersion, now); err != nil {
			return err
		}
		if err := s.repo.DeleteTaskAIFillMarks(ctx, q, task.ID); err != nil {
			return err
		}

		updated = *task
		updated.TopicID = &topic.ID
		updated.TopicIsSubtopic = true
		updated.HasKimSubtopics = true
		updated.Version = newVersion
		updated.UpdatedAt = now
		clearTaskAIFillMarks(&updated)

		return recordTaskChange(ctx, s.repo, q, *task, updated, TaskChangeTopicAccept, actor, now)
	}); err != nil {
		return nil, err
	}

	return &updated, nil
}
