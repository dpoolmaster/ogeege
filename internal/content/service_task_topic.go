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
// для определения темы по форме задания без номера КИМ.
func (s *Service) GetTaskTopicFormData(ctx context.Context, examYearID uuid.UUID) (*TaskTopicFormData, error) {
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

	return &TaskTopicFormData{Exam: *exam, ExamYear: *year, Topics: topics}, nil
}

// SetTaskTopic сохраняет тему задания после серверной проверки. Для
// опубликованного задания предыдущая версия сохраняется в истории, а версия
// увеличивается; остальные поля задания не перезаписываются.
func (s *Service) SetTaskTopic(ctx context.Context, taskID, topicID uuid.UUID) (*Task, error) {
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

		updated = *task
		updated.TopicID = &topic.ID
		updated.TopicIsSubtopic = true
		updated.HasKimSubtopics = true
		updated.Version = newVersion
		updated.UpdatedAt = now

		return nil
	}); err != nil {
		return nil, err
	}

	return &updated, nil
}
