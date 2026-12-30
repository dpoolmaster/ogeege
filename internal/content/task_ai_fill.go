package content

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

// Шаги AI-заполнения, сохраняемые в метке ошибки.
const (
	TaskAIFillStepTopic         = "topic"
	TaskAIFillStepSolution      = "solution"
	TaskAIFillStepIllustrations = "illustrations"
)

// TaskAIFillStats — статистика неполных черновиков по признакам.
type TaskAIFillStats struct {
	TopicMissing         int
	SolutionMissing      int
	AnswerMissing        int
	IllustrationsMissing int
	All                  int
}

// TaskAIFillCriteria — признаки неполноты задания для AI-заполнения.
type TaskAIFillCriteria struct {
	TopicMissing         bool
	SolutionMissing      bool
	AnswerMissing        bool
	IllustrationsMissing bool
}

// Any сообщает, выполнен ли хотя бы один признак неполноты.
func (c TaskAIFillCriteria) Any() bool {
	return c.TopicMissing || c.SolutionMissing || c.AnswerMissing || c.IllustrationsMissing
}

// TaskAIFillCriteriaFor вычисляет признаки неполноты задания.
func TaskAIFillCriteriaFor(task Task) TaskAIFillCriteria {
	return TaskAIFillCriteria{
		TopicMissing:         task.TopicID == nil || !task.TopicIsSubtopic,
		SolutionMissing:      strings.TrimSpace(task.ReferenceSolutionMD) == "",
		AnswerMissing:        strings.TrimSpace(task.AnswerDisplay) == "",
		IllustrationsMissing: HasIllustrations(task.ReferenceSolutionMD),
	}
}

// TaskNeedsAIFill сообщает, требует ли задание AI-заполнения.
func TaskNeedsAIFill(task Task) bool {
	return TaskAIFillCriteriaFor(task).Any()
}

// TaskAIFillStepPatch содержит только поля одного шага AI-заполнения.
type TaskAIFillStepPatch struct {
	TopicID             *uuid.UUID
	KimNumberID         *uuid.UUID
	ReferenceSolutionMD *string
	AnswerDisplay       *string
}

// TaskAIFillStepResult — результат применения шага AI-заполнения.
type TaskAIFillStepResult struct {
	Task          Task
	ChangedFields []TaskChangeField
}

// TaskAIFillStats возвращает статистику неполных черновиков по фильтру.
func (s *Service) TaskAIFillStats(ctx context.Context, filter TaskFilter) (TaskAIFillStats, error) {
	if filter.Status != nil && *filter.Status != StatusDraft {
		return TaskAIFillStats{}, nil
	}

	return s.repo.TaskAIFillStats(ctx, s.db, filter)
}

// ListTaskAIFillCandidates выбирает не более limit неполных черновиков.
func (s *Service) ListTaskAIFillCandidates(ctx context.Context, filter TaskFilter, limit int) ([]Task, error) {
	if limit <= 0 || (filter.Status != nil && *filter.Status != StatusDraft) {
		return []Task{}, nil
	}
	tasks, err := s.repo.ListTaskAIFillCandidates(ctx, s.db, filter, limit)
	if err != nil {
		return nil, err
	}
	if err := s.attachTaskOptions(ctx, tasks); err != nil {
		return nil, err
	}

	return tasks, nil
}

// ApplyTaskAIFillStep применяет шаг AI-заполнения одним транзакционным
// изменением черновика и пишет фактически изменившиеся поля в журнал.
func (s *Service) ApplyTaskAIFillStep(
	ctx context.Context,
	taskID uuid.UUID,
	expectedUpdatedAt time.Time,
	patch TaskAIFillStepPatch,
	actor *TaskChangeActor,
) (*TaskAIFillStepResult, error) {
	var result TaskAIFillStepResult
	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		if err := s.repo.LockTask(ctx, q, taskID); err != nil {
			return err
		}
		task, err := s.repo.GetTask(ctx, q, taskID)
		if err != nil {
			return err
		}
		if task.Status != StatusDraft {
			return fmt.Errorf("изменить задание AI-заполнением можно только у черновика: %w", ErrConflict)
		}
		if answerSpecRulesNotSet(task.AnswerSpec) {
			return invalid("answer_spec", "нельзя применить AI-заполнение: не заданы правила проверки ответа")
		}
		if !task.UpdatedAt.Equal(expectedUpdatedAt) {
			return fmt.Errorf("задание изменено во время AI-заполнения: %w", ErrConflict)
		}
		options, err := s.repo.ListTaskOptions(ctx, q, taskID)
		if err != nil {
			return err
		}
		task.Options = options

		next := *task
		needsTopicValidation := patch.TopicID != nil || patch.KimNumberID != nil
		if needsTopicValidation {
			year, err := s.repo.GetExamYear(ctx, q, task.ExamYearID)
			if err != nil {
				return fmt.Errorf("прочитать учебный год задания: %w", err)
			}
			if patch.TopicID != nil {
				topicID := *patch.TopicID
				next.TopicID = &topicID
				next.TopicIsSubtopic = true
				next.HasKimSubtopics = true
			}
			if patch.KimNumberID != nil {
				kim, err := s.repo.GetKimNumber(ctx, q, *patch.KimNumberID)
				if err != nil {
					if errors.Is(err, ErrNotFound) {
						return invalid("kim_number_id", "номер КИМ не найден")
					}
					return fmt.Errorf("прочитать номер КИМ: %w", err)
				}
				if kim.ExamYearID != task.ExamYearID {
					return invalid("kim_number_id", "номер КИМ принадлежит другому учебному году")
				}
				kind, kindErr := answerSpecKind(task.AnswerSpec)
				if kindErr != nil {
					return invalid("answer_spec", "некорректные правила проверки ответа")
				}
				if !AnswerTypeCompatible(kind, kim.AnswerType) {
					return invalid("kim_number_id", "номер КИМ не совместим с типом проверки ответа задания")
				}
				next.KimNumberID = kim.ID
				next.HasKimSubtopics = true
			}
			if next.TopicID != nil {
				topic, err := s.repo.GetTopic(ctx, q, *next.TopicID)
				if err != nil {
					if errors.Is(err, ErrNotFound) {
						return invalid("topic_id", "тема не найдена")
					}
					return fmt.Errorf("прочитать тему задания: %w", err)
				}
				if topic.NodeType != NodeSubtopic {
					return invalid("topic_id", "тема должна быть листовой подтемой")
				}
				if topic.ExamID != year.ExamID {
					return invalid("topic_id", "тема принадлежит другому треку")
				}
				if _, err := s.repo.GetKimTopic(ctx, q, next.KimNumberID, topic.ID); err != nil {
					if errors.Is(err, ErrNotFound) {
						return invalid("topic_id", "тема не связана с номером КИМ")
					}
					return fmt.Errorf("проверить связь темы с номером КИМ: %w", err)
				}
			}
		}

		if patch.ReferenceSolutionMD != nil {
			next.ReferenceSolutionMD = strings.TrimSpace(*patch.ReferenceSolutionMD)
			if err := validateReferenceSolution(next.ReferenceSolutionMD); err != nil {
				return err
			}
		}
		if patch.AnswerDisplay != nil {
			next.AnswerDisplay = strings.TrimSpace(*patch.AnswerDisplay)
		}

		changed := !sameUUIDPtr(task.TopicID, next.TopicID) ||
			task.KimNumberID != next.KimNumberID ||
			task.ReferenceSolutionMD != next.ReferenceSolutionMD ||
			task.AnswerDisplay != next.AnswerDisplay
		if !changed {
			result.Task = *task
			result.ChangedFields = make([]TaskChangeField, 0)

			return nil
		}

		// PostgreSQL хранит timestamptz с точностью до микросекунд, а pgx
		// обрезает наносекунды при записи; без обрезки возвращённый UpdatedAt
		// не совпадёт с прочитанным из БД на следующем шаге.
		now := s.clock.Now().Truncate(time.Microsecond)
		next.UpdatedAt = now
		next.Version = task.Version
		if err := s.repo.UpdateTask(ctx, q, &next); err != nil {
			return err
		}
		fields, err := recordTaskChangeFields(ctx, s.repo, q, *task, next, TaskChangeAIFill, actor, now)
		if err != nil {
			return err
		}
		if next.KimNumberID != task.KimNumberID {
			oldKim, err := s.repo.GetKimNumber(ctx, q, task.KimNumberID)
			if err != nil {
				return fmt.Errorf("прочитать прежний номер КИМ: %w", err)
			}
			if err := s.repo.SetTaskAIFillKimChange(ctx, q, task.ID, oldKim.Number, now); err != nil {
				return err
			}
			changedAt := now
			previous := oldKim.Number
			next.KimChangedAt = &changedAt
			next.PreviousKimNumber = &previous
		}
		result.Task = next
		result.ChangedFields = fields

		return nil
	}); err != nil {
		return nil, err
	}

	return &result, nil
}

// MarkTaskAIFillError сохраняет метку ошибки шага AI-заполнения.
func (s *Service) MarkTaskAIFillError(ctx context.Context, taskID uuid.UUID, step, message string) error {
	return s.repo.MarkTaskAIFillError(ctx, s.db, taskID, strings.TrimSpace(step), strings.TrimSpace(message), s.clock.Now())
}

// CompleteTaskAIFill снимает только метку ошибки после успешного заполнения.
func (s *Service) CompleteTaskAIFill(ctx context.Context, taskID uuid.UUID) error {
	now := s.clock.Now()
	return s.tx.WithTx(ctx, func(q db.Querier) error {
		return s.repo.ClearTaskAIFillError(ctx, q, taskID, now)
	})
}

// MarkTaskAIFillKimChange сохраняет метку изменения номера КИМ.
func (s *Service) MarkTaskAIFillKimChange(ctx context.Context, taskID uuid.UUID, previousKimNumber int) error {
	return s.repo.SetTaskAIFillKimChange(ctx, s.db, taskID, previousKimNumber, s.clock.Now())
}

func clearTaskAIFillMarks(task *Task) {
	task.AIFillErrorStep = ""
	task.AIFillErrorMessage = ""
	task.AIFillFailedAt = nil
	task.KimChangedAt = nil
	task.PreviousKimNumber = nil
}
