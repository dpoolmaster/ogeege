package content

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
)

const reassignPageSize = 200

// ReassignTasksTopic переназначает тему набора заданий одной операцией.
func (s *Service) ReassignTasksTopic(ctx context.Context, in ReassignTasksInput, actor *TaskChangeActor) (*ReassignTasksResult, error) {
	target, err := s.repo.GetTopic(ctx, s.db, in.TargetTopicID)
	if err != nil {
		return nil, invalid("target_topic_id", "тема назначения не найдена")
	}
	if target.NodeType == NodeSection {
		return nil, invalid("target_topic_id", "раздел не может быть темой задания")
	}

	tasks, err := s.listAllTasksForReassign(ctx, in.Filter)
	if err != nil {
		return nil, err
	}

	now := s.clock.Now()
	result := &ReassignTasksResult{}
	updates := make([]reassignUpdate, 0, len(tasks))
	for _, task := range tasks {
		if task.TopicID != nil && *task.TopicID == target.ID {
			result.Skipped++
			continue
		}

		year, err := s.repo.GetExamYear(ctx, s.db, task.ExamYearID)
		if err != nil {
			return nil, fmt.Errorf("прочитать учебный год задания: %w", err)
		}
		if year.ExamID != target.ExamID {
			result.Rejected = append(result.Rejected, ReassignTaskRejection{
				TaskID: task.ID,
				Reason: "задание принадлежит другому треку",
			})
			continue
		}
		if task.Status == StatusPublished {
			if _, err := s.repo.GetKimTopic(ctx, s.db, task.KimNumberID, target.ID); err != nil {
				if errors.Is(err, ErrNotFound) {
					result.Rejected = append(result.Rejected, ReassignTaskRejection{
						TaskID: task.ID,
						Reason: "тема назначения не связана с номером КИМ",
					})
					continue
				}
				return nil, err
			}
		}

		updated := task
		updated.TopicID = &target.ID
		updated.UpdatedAt = now
		if task.Status == StatusPublished {
			updated.Version = task.Version + 1
		}
		updates = append(updates, reassignUpdate{task: task, updated: updated})
	}

	if len(updates) == 0 {
		return result, nil
	}

	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		for _, update := range updates {
			if update.task.Status == StatusPublished {
				versionID, err := ids.New()
				if err != nil {
					return err
				}
				if err := s.repo.CreateTaskVersion(ctx, q, &TaskVersion{
					ID:                  versionID,
					TaskID:              update.task.ID,
					Version:             update.task.Version,
					StatementMD:         update.task.StatementMD,
					StatementRaw:        update.task.StatementRaw,
					AnswerSpec:          update.task.AnswerSpec,
					AnswerDisplay:       update.task.AnswerDisplay,
					ReferenceSolutionMD: update.task.ReferenceSolutionMD,
					Difficulty:          update.task.Difficulty,
					KimNumberID:         update.task.KimNumberID,
					TopicID:             update.task.TopicID,
					Source:              update.task.Source,
					SourceRef:           update.task.SourceRef,
					CreatedBy:           update.task.CreatedBy,
					CreatedAt:           now,
				}); err != nil {
					return err
				}
			}
			if err := s.repo.UpdateTask(ctx, q, &update.updated); err != nil {
				return err
			}
			if err := s.repo.DeleteTaskAIFillMarks(ctx, q, update.task.ID); err != nil {
				return err
			}
			if err := recordTaskChange(ctx, s.repo, q, update.task, update.updated, TaskChangeTopicReassign, actor, now); err != nil {
				return err
			}
		}

		return nil
	}); err != nil {
		return nil, err
	}

	result.Updated = len(updates)

	return result, nil
}

type reassignUpdate struct {
	task    Task
	updated Task
}

func (s *Service) listAllTasksForReassign(ctx context.Context, filter TaskFilter) ([]Task, error) {
	filter.Limit = reassignPageSize
	filter.Cursor = uuid.Nil
	var result []Task
	for {
		page, err := s.repo.ListTasks(ctx, s.db, filter)
		if err != nil {
			return nil, err
		}
		result = append(result, page...)
		if len(page) < reassignPageSize {
			return result, nil
		}
		filter.Cursor = page[len(page)-1].ID
	}
}
