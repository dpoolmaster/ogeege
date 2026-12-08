package content

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
)

// CloneExamYear переносит задания, рубрики и шкалу перевода из прошлого
// учебного года в новый. Задания копируются черновиками, номера КИМ
// перепривязываются по номеру. Учебный цикл не меняется.
func (s *Service) CloneExamYear(ctx context.Context, sourceYearID, targetYearID uuid.UUID, actor *uuid.UUID) (*ExamYearCloneReport, error) {
	if sourceYearID == targetYearID {
		return nil, invalid("target_exam_year_id", "исходный и целевой год совпадают")
	}
	source, err := s.repo.GetExamYear(ctx, s.db, sourceYearID)
	if err != nil {
		return nil, invalid("source_exam_year_id", "исходный учебный год не найден")
	}
	target, err := s.repo.GetExamYear(ctx, s.db, targetYearID)
	if err != nil {
		return nil, invalid("target_exam_year_id", "целевой учебный год не найден")
	}
	if source.ExamID != target.ExamID {
		return nil, invalid("target_exam_year_id", "учебные годы относятся к разным трекам")
	}

	report := &ExamYearCloneReport{SourceYearID: sourceYearID, TargetYearID: targetYearID}
	err = s.tx.WithTx(ctx, func(q db.Querier) error {
		kimMap, missing, err := s.cloneKimMapping(ctx, q, sourceYearID, targetYearID)
		if err != nil {
			return err
		}
		report.MissingNumbers = missing

		if err := s.cloneRubrics(ctx, q, sourceYearID, targetYearID, kimMap, report); err != nil {
			return err
		}
		if err := s.cloneScoreScales(ctx, q, sourceYearID, targetYearID, report); err != nil {
			return err
		}

		return s.cloneTasks(ctx, q, sourceYearID, targetYearID, kimMap, actor, report)
	})
	if err != nil {
		return nil, err
	}

	return report, nil
}

func (s *Service) cloneKimMapping(ctx context.Context, q db.Querier, sourceYearID, targetYearID uuid.UUID) (map[uuid.UUID]uuid.UUID, []int, error) {
	sourceKims, err := s.listAllKimNumbers(ctx, q, sourceYearID)
	if err != nil {
		return nil, nil, err
	}
	targetKims, err := s.listAllKimNumbers(ctx, q, targetYearID)
	if err != nil {
		return nil, nil, err
	}
	byNumber := make(map[int]uuid.UUID, len(targetKims))
	for _, kim := range targetKims {
		byNumber[kim.Number] = kim.ID
	}

	mapping := make(map[uuid.UUID]uuid.UUID, len(sourceKims))
	var missing []int
	for _, kim := range sourceKims {
		targetID, ok := byNumber[kim.Number]
		if !ok {
			missing = append(missing, kim.Number)
			continue
		}
		mapping[kim.ID] = targetID
	}

	return mapping, missing, nil
}

func (s *Service) listAllKimNumbers(ctx context.Context, q db.Querier, examYearID uuid.UUID) ([]KimNumber, error) {
	var result []KimNumber
	cursor := uuid.Nil
	for {
		page, err := s.repo.ListKimNumbers(ctx, q, KimNumberFilter{
			Cursor: cursor, ExamYearID: &examYearID, Limit: 200,
		})
		if err != nil {
			return nil, err
		}
		result = append(result, page...)
		if len(page) < 200 {
			return result, nil
		}
		cursor = page[len(page)-1].ID
	}
}

func (s *Service) cloneRubrics(ctx context.Context, q db.Querier, sourceYearID, targetYearID uuid.UUID, kimMap map[uuid.UUID]uuid.UUID, report *ExamYearCloneReport) error {
	var rubrics []Rubric
	cursor := uuid.Nil
	for {
		page, err := s.repo.ListRubrics(ctx, q, RubricFilter{
			Cursor: cursor, ExamYearID: &sourceYearID, Limit: 200,
		})
		if err != nil {
			return fmt.Errorf("прочитать рубрики года: %w", err)
		}
		rubrics = append(rubrics, page...)
		if len(page) < 200 {
			break
		}
		cursor = page[len(page)-1].ID
	}

	now := s.clock.Now()
	checked := make(map[uuid.UUID]bool)
	skip := make(map[uuid.UUID]bool)
	for _, rubric := range rubrics {
		kimID, ok := kimMap[rubric.KimNumberID]
		if !ok {
			report.Warnings = append(report.Warnings, fmt.Sprintf("рубрика версии %d не перенесена: номер КИМ отсутствует в целевом году", rubric.Version))
			continue
		}
		if !checked[kimID] {
			existing, err := s.repo.ListRubrics(ctx, q, RubricFilter{KimNumberID: &kimID, ExamYearID: &targetYearID, Limit: 200})
			if err != nil {
				return fmt.Errorf("прочитать рубрики целевого года: %w", err)
			}
			if len(existing) > 0 {
				report.Warnings = append(report.Warnings, "рубрики целевого года уже заполнены и не изменялись")
				skip[kimID] = true
			}
			checked[kimID] = true
		}
		if skip[kimID] {
			continue
		}
		id, err := ids.New()
		if err != nil {
			return err
		}
		cloned := &Rubric{
			ID:          id,
			KimNumberID: kimID,
			ExamYearID:  targetYearID,
			Version:     rubric.Version,
			Criteria:    rubric.Criteria,
			Status:      rubric.Status,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := s.repo.CreateRubric(ctx, q, cloned); err != nil {
			return err
		}
		report.RubricsCopied++
	}

	return nil
}

func (s *Service) cloneScoreScales(ctx context.Context, q db.Querier, sourceYearID, targetYearID uuid.UUID, report *ExamYearCloneReport) error {
	existing, err := s.repo.ListScoreScales(ctx, q, targetYearID)
	if err != nil {
		return fmt.Errorf("прочитать шкалу целевого года: %w", err)
	}
	if len(existing) > 0 {
		report.Warnings = append(report.Warnings, "шкала перевода целевого года уже заполнена и не изменялась")
		return nil
	}
	source, err := s.repo.ListScoreScales(ctx, q, sourceYearID)
	if err != nil {
		return fmt.Errorf("прочитать шкалу исходного года: %w", err)
	}
	if len(source) == 0 {
		return nil
	}

	now := s.clock.Now()
	entries := make([]ScoreScale, 0, len(source))
	for _, scale := range source {
		id, err := ids.New()
		if err != nil {
			return err
		}
		entries = append(entries, ScoreScale{
			ID:           id,
			ExamYearID:   targetYearID,
			PrimaryScore: scale.PrimaryScore,
			TestScore:    scale.TestScore,
			Grade:        scale.Grade,
			MinThreshold: scale.MinThreshold,
			CreatedAt:    now,
			UpdatedAt:    now,
		})
	}
	if err := s.repo.ReplaceScoreScales(ctx, q, targetYearID, entries); err != nil {
		return err
	}
	report.ScoreScalesCopied = len(entries)

	return nil
}

func (s *Service) cloneTasks(ctx context.Context, q db.Querier, sourceYearID, targetYearID uuid.UUID, kimMap map[uuid.UUID]uuid.UUID, actor *uuid.UUID, report *ExamYearCloneReport) error {
	now := s.clock.Now()
	cursor := uuid.Nil
	for {
		page, err := s.repo.ListTasks(ctx, q, TaskFilter{
			Cursor: cursor, ExamYearID: &sourceYearID, Limit: 200,
		})
		if err != nil {
			return fmt.Errorf("прочитать задания года: %w", err)
		}
		for _, task := range page {
			if task.Status == StatusArchived {
				report.TasksSkipped++
				continue
			}
			if err := s.cloneTask(ctx, q, task, targetYearID, kimMap, actor, now, report); err != nil {
				return err
			}
		}
		if len(page) < 200 {
			return nil
		}
		cursor = page[len(page)-1].ID
	}
}

func (s *Service) cloneTask(ctx context.Context, q db.Querier, task Task, targetYearID uuid.UUID, kimMap map[uuid.UUID]uuid.UUID, actor *uuid.UUID, now time.Time, report *ExamYearCloneReport) error {
	kimID, ok := kimMap[task.KimNumberID]
	if !ok {
		report.TasksSkipped++
		report.Warnings = append(report.Warnings, fmt.Sprintf("задание %s не перенесено: номер КИМ отсутствует в целевом году", task.ID))
		return nil
	}
	targetKim, err := s.repo.GetKimNumber(ctx, q, kimID)
	if err != nil {
		return fmt.Errorf("прочитать номер КИМ целевого года: %w", err)
	}
	kind, err := answerSpecKind(task.AnswerSpec)
	if err != nil {
		return fmt.Errorf("прочитать тип проверки задания %s: %w", task.ID, err)
	}
	if (kind == string(AnswerTypeExtended)) != (targetKim.AnswerType == AnswerTypeExtended) {
		report.TasksSkipped++
		report.Warnings = append(report.Warnings, fmt.Sprintf(
			"задание %s не перенесено: номер КИМ %d требует другого способа проверки", task.ID, targetKim.Number,
		))
		return nil
	}
	if _, err := s.repo.GetTaskByHashInYear(ctx, q, targetYearID, task.ContentHash); err == nil {
		report.TasksSkipped++
		return nil
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}

	options, err := s.repo.ListTaskOptions(ctx, q, task.ID)
	if err != nil {
		return fmt.Errorf("прочитать варианты задания: %w", err)
	}
	attachments, err := s.repo.ListTaskAttachments(ctx, q, task.ID)
	if err != nil {
		return fmt.Errorf("прочитать изображения задания: %w", err)
	}

	id, err := ids.New()
	if err != nil {
		return err
	}
	optionMap := make(map[uuid.UUID]uuid.UUID, len(options))
	clonedOptions := make([]TaskOption, 0, len(options))
	for _, option := range options {
		optionID, err := ids.New()
		if err != nil {
			return err
		}
		optionMap[option.ID] = optionID
		clonedOptions = append(clonedOptions, TaskOption{
			ID:        optionID,
			TaskID:    id,
			Position:  option.Position,
			ContentMD: option.ContentMD,
			IsCorrect: option.IsCorrect,
		})
	}
	answerSpec, err := remapChoiceAnswerSpec(task.AnswerSpec, optionMap)
	if err != nil {
		return fmt.Errorf("перенести правила проверки задания: %w", err)
	}

	cloned := &Task{
		ID:                  id,
		ExamYearID:          targetYearID,
		KimNumberID:         kimID,
		TopicID:             task.TopicID,
		Difficulty:          task.Difficulty,
		StatementMD:         task.StatementMD,
		StatementRaw:        task.StatementRaw,
		AnswerSpec:          answerSpec,
		AnswerDisplay:       task.AnswerDisplay,
		ReferenceSolutionMD: task.ReferenceSolutionMD,
		Source:              task.Source,
		SourceRef:           task.SourceRef,
		Status:              StatusDraft,
		IsPublic:            false,
		ContentHash:         task.ContentHash,
		Version:             1,
		CreatedBy:           actor,
		CreatedAt:           now,
		UpdatedAt:           now,
		Options:             clonedOptions,
	}
	if err := s.repo.CreateTask(ctx, q, cloned); err != nil {
		return err
	}
	if len(clonedOptions) > 0 {
		inputs := make([]TaskOptionInput, 0, len(clonedOptions))
		for _, option := range clonedOptions {
			inputs = append(inputs, TaskOptionInput{
				ID: option.ID, Position: option.Position, ContentMD: option.ContentMD, IsCorrect: option.IsCorrect,
			})
		}
		built, err := buildTaskOptions(id, inputs)
		if err != nil {
			return err
		}
		if err := s.repo.ReplaceTaskOptions(ctx, q, id, built); err != nil {
			return err
		}
	}

	for _, attachment := range attachments {
		attachmentID, err := ids.New()
		if err != nil {
			return err
		}
		if err := s.repo.CreateTaskAttachment(ctx, q, &TaskAttachment{
			ID:         attachmentID,
			TaskID:     id,
			Kind:       attachment.Kind,
			StorageKey: attachment.StorageKey,
			URL:        attachment.URL,
			Alt:        attachment.Alt,
			CreatedAt:  now,
		}); err != nil {
			return err
		}
		report.AttachmentsCopied++
	}

	report.TasksCopied++

	return nil
}

func remapChoiceAnswerSpec(spec json.RawMessage, optionMap map[uuid.UUID]uuid.UUID) (json.RawMessage, error) {
	if len(spec) == 0 {
		return spec, nil
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(spec, &payload); err != nil {
		return nil, err
	}
	kind, err := answerSpecKind(spec)
	if err != nil {
		return nil, err
	}
	if kind != "choice" {
		return spec, nil
	}
	optionIDs, err := answerSpecOptionIDs(spec)
	if err != nil {
		return nil, err
	}
	remapped := make([]string, 0, len(optionIDs))
	for _, raw := range optionIDs {
		oldID, err := uuid.Parse(raw)
		if err != nil {
			return nil, err
		}
		newID, ok := optionMap[oldID]
		if !ok {
			return nil, fmt.Errorf("правильный вариант %s отсутствует в задании", raw)
		}
		remapped = append(remapped, newID.String())
	}
	encoded, err := json.Marshal(remapped)
	if err != nil {
		return nil, err
	}
	payload["option_ids"] = encoded

	return json.Marshal(payload)
}
