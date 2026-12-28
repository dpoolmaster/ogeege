package content

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ImportTasks создаёт черновики заданий из структурированного батча.
// Импорт никогда не публикует задания автоматически.
func (s *Service) ImportTasks(ctx context.Context, items []ImportItem) (*ImportReport, error) {
	report := &ImportReport{
		Created:  []ImportCreated{},
		Skipped:  []ImportSkipped{},
		Rejected: []ImportRejected{},
	}
	if len(items) == 0 {
		return nil, invalid("items", "батч импорта пуст")
	}

	for index, item := range items {
		task, err := s.importOne(ctx, item)
		if err != nil {
			var validationErr *ValidationError
			switch {
			case errors.Is(err, ErrConflict):
				report.Skipped = append(report.Skipped, ImportSkipped{Index: index, Reason: "условие уже существует в банке"})
			case errors.As(err, &validationErr):
				report.Rejected = append(report.Rejected, ImportRejected{Index: index, Reason: err.Error()})
			default:
				return nil, fmt.Errorf("импортировать задание %d: %w", index, err)
			}
			continue
		}

		if task == nil {
			existing, err := s.repo.GetTaskByHashInYear(ctx, s.db, item.ExamYearID, TaskContentHash(item.StatementMD, item.Options))
			if err != nil {
				return nil, fmt.Errorf("найти дубликат задания %d: %w", index, err)
			}
			report.Skipped = append(report.Skipped, ImportSkipped{
				Index:  index,
				TaskID: existing.ID,
				Reason: "условие уже существует в банке",
			})
			continue
		}

		report.Created = append(report.Created, ImportCreated{Index: index, TaskID: task.ID})
	}

	return report, nil
}

func (s *Service) importOne(ctx context.Context, item ImportItem) (*Task, error) {
	statement, err := RewriteMarkdownImages(ctx, s.imageStore, s.imageHTTPClient(), item.StatementMD, "statement_md")
	if err != nil {
		return nil, err
	}
	reference, err := RewriteMarkdownImages(ctx, s.imageStore, s.imageHTTPClient(), item.ReferenceSolutionMD, "reference_solution_md")
	if err != nil {
		return nil, err
	}
	options := make([]TaskOptionInput, 0, len(item.Options))
	for _, option := range item.Options {
		contentMD, err := RewriteMarkdownImages(ctx, s.imageStore, s.imageHTTPClient(), option.ContentMD, "options")
		if err != nil {
			return nil, err
		}
		option.ContentMD = contentMD
		options = append(options, option)
	}
	input := TaskInput{
		ExamYearID:          item.ExamYearID,
		KimNumberID:         item.KimNumberID,
		TopicID:             item.TopicID,
		KesElementID:        item.KesElementID,
		Difficulty:          item.Difficulty,
		StatementMD:         strings.TrimSpace(statement),
		StatementRaw:        strings.TrimSpace(item.StatementRaw),
		AnswerSpec:          item.AnswerSpec,
		AnswerDisplay:       item.AnswerDisplay,
		ReferenceSolutionMD: strings.TrimSpace(reference),
		Source:              item.Source,
		SourceRef:           item.SourceRef,
		CreatedBy:           item.CreatedBy,
		Options:             options,
	}

	hash := TaskContentHash(input.StatementMD, input.Options)
	if _, err := s.repo.GetTaskByHashInYear(ctx, s.db, input.ExamYearID, hash); err == nil {
		return nil, nil
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	return s.CreateTask(ctx, input)
}
