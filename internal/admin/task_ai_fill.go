package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/content"
)

// Ошибка отсутствия настроенных AI-зависимостей считается системной и
// останавливает весь пакет, а не только текущее задание.
var errTaskAIFillNotConfigured = errors.New("AI-операции для заполнения задания не настроены")

type taskAIFillRunState struct {
	active     bool
	aborted    bool
	status     TaskAIFillStatus
	errText    string
	limit      int
	startedAt  time.Time
	updatedAt  time.Time
	finishedAt *time.Time
	counts     TaskAIFillCounts
	current    *TaskAIFillCurrentTask
	logs       []TaskAIFillLogEntry
	nextSeq    int64
	cancel     context.CancelFunc
}

type taskAIFillProcessOutcome struct {
	Skipped    bool
	SkipReason string
}

// TaskAIFillStats возвращает статистику неполных черновиков по фильтрам.
func (s *Service) TaskAIFillStats(ctx context.Context, actor Actor, filter content.TaskFilter) (content.TaskAIFillStats, error) {
	if err := requireContent(actor); err != nil {
		return content.TaskAIFillStats{}, err
	}

	return s.content.TaskAIFillStats(ctx, filter)
}

// StartTaskAIFill запускает фоновую последовательную обработку неполных
// черновиков в пределах переданного лимита.
func (s *Service) StartTaskAIFill(
	ctx context.Context, actor Actor, filter content.TaskFilter, limit int,
) (*TaskAIFillStatusView, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if limit <= 0 {
		return nil, &content.ValidationError{Field: "limit", Message: "укажите целое положительное число заданий"}
	}

	s.taskAIFillMu.Lock()
	if s.taskAIFillRun != nil && s.taskAIFillRun.active {
		s.taskAIFillMu.Unlock()
		return nil, fmt.Errorf("пакетное AI-заполнение уже выполняется: %w", content.ErrConflict)
	}

	stats, err := s.content.TaskAIFillStats(ctx, filter)
	if err != nil {
		s.taskAIFillMu.Unlock()
		return nil, err
	}
	if stats.All == 0 {
		s.taskAIFillMu.Unlock()
		return nil, &content.ValidationError{
			Field: "limit", Message: "под текущими фильтрами нет неполных черновиков",
		}
	}
	if limit > stats.All {
		s.taskAIFillMu.Unlock()
		return nil, &content.ValidationError{
			Field: "limit", Message: fmt.Sprintf("доступно неполных черновиков: %d", stats.All),
		}
	}

	candidates, err := s.content.ListTaskAIFillCandidates(ctx, filter, limit)
	if err != nil {
		s.taskAIFillMu.Unlock()
		return nil, err
	}
	if len(candidates) == 0 {
		s.taskAIFillMu.Unlock()
		return nil, &content.ValidationError{
			Field: "limit", Message: "под текущими фильтрами нет неполных черновиков",
		}
	}

	now := s.clock.Now()
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	run := &taskAIFillRunState{
		active:    true,
		status:    TaskAIFillRunning,
		limit:     limit,
		startedAt: now,
		updatedAt: now,
		counts:    contentTaskAIFillCounts(len(candidates)),
		cancel:    cancel,
	}
	s.taskAIFillRun = run
	s.appendTaskAIFillLogLocked(run, "info", nil, "",
		fmt.Sprintf("Запуск AI-заполнения: выбрано заданий %d из %d, лимит — %d.", len(candidates), stats.All, limit),
		now,
	)
	snapshot := s.snapshotTaskAIFillRunLocked(run, 0)
	s.taskAIFillMu.Unlock()

	s.recordAudit(ctx, actor, "start_task_ai_fill", "task", nil, nil, map[string]any{
		"limit":    limit,
		"selected": len(candidates),
		"filter":   filter,
	})
	go func() {
		defer cancel()
		s.runTaskAIFill(runCtx, run, actor, candidates)
	}()

	return snapshot, nil
}

// TaskAIFillStatus возвращает состояние пакета и новые записи журнала.
func (s *Service) TaskAIFillStatus(ctx context.Context, actor Actor, afterSeq int64) (*TaskAIFillStatusView, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if afterSeq < 0 {
		afterSeq = 0
	}

	s.taskAIFillMu.Lock()
	defer s.taskAIFillMu.Unlock()
	if s.taskAIFillRun == nil {
		return &TaskAIFillStatusView{Log: make([]TaskAIFillLogEntry, 0)}, nil
	}

	return s.snapshotTaskAIFillRunLocked(s.taskAIFillRun, afterSeq), nil
}

// AbortTaskAIFill отменяет текущий шаг и весь пакет AI-заполнения.
func (s *Service) AbortTaskAIFill(ctx context.Context, actor Actor) (*TaskAIFillStatusView, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	s.taskAIFillMu.Lock()
	run := s.taskAIFillRun
	if run == nil || !run.active || run.status != TaskAIFillRunning || run.aborted {
		s.taskAIFillMu.Unlock()
		return nil, &content.ValidationError{Field: "status", Message: "активный запуск AI-заполнения не найден"}
	}

	now := s.clock.Now()
	run.aborted = true
	run.status = TaskAIFillAborted
	run.errText = "Прервано пользователем"
	run.updatedAt = now
	var (
		taskID *uuid.UUID
		label  string
	)
	if run.current != nil {
		id := run.current.TaskID
		taskID = &id
		label = run.current.Statement
	}
	s.appendTaskAIFillLogLocked(run, "abort", taskID, label,
		"AI-заполнение прервано пользователем: текущий шаг отменён, оставшиеся задания не обрабатываются.",
		now,
	)
	snapshot := s.snapshotTaskAIFillRunLocked(run, 0)
	cancel := run.cancel
	processed := run.counts.Processed
	s.taskAIFillMu.Unlock()

	if cancel != nil {
		cancel()
	}
	s.recordAudit(context.WithoutCancel(ctx), actor, "abort_task_ai_fill", "task", nil, nil, map[string]any{
		"limit":     run.limit,
		"processed": processed,
	})

	return snapshot, nil
}

func contentTaskAIFillCounts(total int) TaskAIFillCounts {
	return TaskAIFillCounts{Total: total}
}

func (s *Service) runTaskAIFill(
	ctx context.Context, run *taskAIFillRunState, actor Actor, candidates []content.Task,
) {
	var systemErr error
	for _, candidate := range candidates {
		if ctx.Err() != nil || s.taskAIFillIsAborted(run) {
			break
		}
		label := taskAIFillTaskLabel(candidate)
		taskID := candidate.ID
		s.setTaskAIFillCurrent(run, &TaskAIFillCurrentTask{TaskID: candidate.ID, Statement: label})
		s.appendTaskAIFillLog(run, "start", &taskID, label, "Начало обработки задания.", s.clock.Now())

		outcome, step, err := s.processTaskAIFillTask(ctx, run, actor, taskID)
		if err != nil {
			if ctx.Err() != nil || s.taskAIFillIsAborted(run) {
				break
			}
			if isTaskAIFillSystemError(err) {
				systemErr = err
				s.appendTaskAIFillLog(run, "error", &taskID, label,
					"Системная ошибка AI: "+err.Error(), s.clock.Now(),
				)
				break
			}
			if step == "" {
				step = "task"
			}
			if markErr := s.content.MarkTaskAIFillError(ctx, taskID, step, err.Error()); markErr != nil {
				if s.logger != nil {
					s.logger.Error("не удалось сохранить метку ошибки AI-заполнения", "error", markErr, "task_id", taskID)
				}
			}
			s.appendTaskAIFillLog(run, "error", &taskID, label,
				fmt.Sprintf("Ошибка шага «%s»: %s", taskAIFillStepLabel(step), err.Error()), s.clock.Now(),
			)
			s.recordAudit(context.WithoutCancel(ctx), actor, "fail_task_ai_fill", "task", &taskID, nil, map[string]any{
				"step": step, "error": err.Error(),
			})
			s.incrementTaskAIFill(run, "failed")
			s.setTaskAIFillCurrent(run, nil)
			continue
		}

		if outcome.Skipped {
			s.appendTaskAIFillLog(run, "info", &taskID, label, "Задание пропущено: "+outcome.SkipReason+".", s.clock.Now())
			s.recordAudit(context.WithoutCancel(ctx), actor, "skip_task_ai_fill", "task", &taskID, nil, map[string]any{
				"reason": outcome.SkipReason,
			})
			s.incrementTaskAIFill(run, "skipped")
		} else {
			s.appendTaskAIFillLog(run, "success", &taskID, label, "Задание обработано.", s.clock.Now())
			s.recordAudit(context.WithoutCancel(ctx), actor, "complete_task_ai_fill", "task", &taskID, nil, map[string]any{
				"success": true,
			})
			s.incrementTaskAIFill(run, "succeeded")
		}
		s.setTaskAIFillCurrent(run, nil)
	}

	s.finishTaskAIFill(run, systemErr)
}

func (s *Service) processTaskAIFillTask(
	ctx context.Context, run *taskAIFillRunState, actor Actor, taskID uuid.UUID,
) (taskAIFillProcessOutcome, string, error) {
	task, err := s.content.GetTask(ctx, taskID)
	if err != nil {
		if errors.Is(err, content.ErrNotFound) {
			return taskAIFillProcessOutcome{Skipped: true, SkipReason: "задание удалено или не найдено"}, "", nil
		}
		return taskAIFillProcessOutcome{}, "task", err
	}
	if task.Status != content.StatusDraft {
		return taskAIFillProcessOutcome{
			Skipped: true, SkipReason: fmt.Sprintf("статус задания «%s», обрабатываются только черновики", task.Status),
		}, "", nil
	}
	if content.AnswerSpecRulesNotSet(task.AnswerSpec) {
		return taskAIFillProcessOutcome{
			Skipped: true, SkipReason: "не заданы правила проверки ответа — AI-заполнение недоступно",
		}, "", nil
	}
	if !content.TaskNeedsAIFill(*task) {
		return taskAIFillProcessOutcome{Skipped: true, SkipReason: "задание уже заполнено"}, "", nil
	}

	label := taskAIFillTaskLabel(*task)
	expectedUpdatedAt := task.UpdatedAt
	criteria := content.TaskAIFillCriteriaFor(*task)

	if criteria.TopicMissing {
		if s.topicAI == nil {
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepTopic, errTaskAIFillNotConfigured
		}
		if err := ctx.Err(); err != nil {
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepTopic, err
		}
		s.appendTaskAIFillLog(run, "step", &task.ID, label, "Определение темы по ФОП...", s.clock.Now())
		suggestion, err := s.DetermineTaskTopicForm(ctx, actor, TaskTopicFormInput{
			ExamYearID:          task.ExamYearID,
			KimNumberID:         &task.KimNumberID,
			AnswerKind:          taskAIFillAnswerKind(task.AnswerSpec),
			StatementMD:         task.StatementMD,
			Options:             taskAIFillOptionContents(task.Options),
			AnswerDisplay:       task.AnswerDisplay,
			ReferenceSolutionMD: task.ReferenceSolutionMD,
		})
		if err != nil {
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepTopic, err
		}
		if err := ctx.Err(); err != nil {
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepTopic, err
		}
		patch := content.TaskAIFillStepPatch{TopicID: &suggestion.TopicID}
		oldKimID := task.KimNumberID
		if suggestion.KimNumberID != nil && *suggestion.KimNumberID != task.KimNumberID {
			kimID := *suggestion.KimNumberID
			patch.KimNumberID = &kimID
		}
		applied, err := s.content.ApplyTaskAIFillStep(ctx, task.ID, expectedUpdatedAt, patch, taskChangeActor(actor))
		if err != nil {
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepTopic, err
		}
		task = &applied.Task
		expectedUpdatedAt = task.UpdatedAt
		message := fmt.Sprintf("Тема сохранена: %s. %s.", suggestion.Code, suggestion.Title)
		if task.KimNumberID != oldKimID {
			message = fmt.Sprintf("Тема сохранена: %s. %s; номер КИМ изменён.", suggestion.Code, suggestion.Title)
		}
		s.appendTaskAIFillLog(run, "step", &task.ID, label, message, s.clock.Now())
	}

	criteria = content.TaskAIFillCriteriaFor(*task)
	if criteria.SolutionMissing || criteria.AnswerMissing {
		if s.solutionAI == nil {
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepSolution, errTaskAIFillNotConfigured
		}
		if err := ctx.Err(); err != nil {
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepSolution, err
		}
		s.appendTaskAIFillLog(run, "step", &task.ID, label, "Генерация эталонного решения и ответа...", s.clock.Now())
		generated, err := s.GenerateTaskSolution(ctx, actor, TaskSolutionFormInput{
			ExamYearID:    task.ExamYearID,
			KimNumberID:   task.KimNumberID,
			TopicID:       task.TopicID,
			Difficulty:    task.Difficulty,
			StatementMD:   task.StatementMD,
			AnswerSpec:    task.AnswerSpec,
			AnswerDisplay: task.AnswerDisplay,
			Options:       taskAIFillOptionInputs(task.Options),
		})
		if err != nil {
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepSolution, err
		}
		if err := ctx.Err(); err != nil {
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepSolution, err
		}
		solutionMD := strings.TrimSpace(generated.Content)
		answer := strings.TrimSpace(generated.Answer)
		if solutionMD == "" {
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepSolution, errors.New("модель вернула пустое эталонное решение")
		}
		if answer == "" {
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepSolution, errors.New("модель вернула пустой отображаемый ответ")
		}
		applied, err := s.content.ApplyTaskAIFillStep(ctx, task.ID, expectedUpdatedAt, content.TaskAIFillStepPatch{
			ReferenceSolutionMD: &solutionMD,
			AnswerDisplay:       &answer,
		}, taskChangeActor(actor))
		if err != nil {
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepSolution, err
		}
		task = &applied.Task
		expectedUpdatedAt = task.UpdatedAt
		s.appendTaskAIFillLog(run, "step", &task.ID, label, "Решение и ответ сохранены.", s.clock.Now())
	}

	for {
		if err := ctx.Err(); err != nil {
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepIllustrations, err
		}
		markers := content.ParseIllustrations(task.ReferenceSolutionMD)
		if len(markers) == 0 {
			break
		}
		marker := markers[0]
		if !marker.Complete() {
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepIllustrations, &content.ValidationError{
				Field: "illustration", Message: "у маркера иллюстрации не заполнены вид, подпись или описание",
			}
		}
		if s.illustrations == nil || s.drawings == nil {
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepIllustrations, errTaskAIFillNotConfigured
		}
		s.appendTaskAIFillLog(run, "step", &task.ID, label,
			fmt.Sprintf("Генерация рисунка к решению (маркеров осталось: %d)...", len(markers)), s.clock.Now(),
		)
		illustration, err := s.GenerateTaskSolutionIllustration(ctx, actor, TaskSolutionIllustrationInput{
			Kind: marker.Kind, Caption: marker.Caption, Brief: marker.Brief,
		}, nil)
		if err != nil {
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepIllustrations, err
		}
		drawingID := illustration.DrawingID
		cleanupDrawing := func() {
			s.deletePreviousDrawing(context.WithoutCancel(ctx), drawingID)
		}
		if err := ctx.Err(); err != nil {
			cleanupDrawing()
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepIllustrations, err
		}
		index := 0
		confirmed, err := s.ConfirmTaskSolutionIllustration(
			ctx, actor, task.ReferenceSolutionMD, &index, nil, drawingID,
		)
		if err != nil {
			cleanupDrawing()
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepIllustrations, err
		}
		if err := ctx.Err(); err != nil {
			cleanupDrawing()
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepIllustrations, err
		}
		solutionMD := strings.TrimSpace(confirmed.ContentMD)
		applied, err := s.content.ApplyTaskAIFillStep(ctx, task.ID, expectedUpdatedAt, content.TaskAIFillStepPatch{
			ReferenceSolutionMD: &solutionMD,
		}, taskChangeActor(actor))
		if err != nil {
			cleanupDrawing()
			return taskAIFillProcessOutcome{}, content.TaskAIFillStepIllustrations, err
		}
		task = &applied.Task
		expectedUpdatedAt = task.UpdatedAt
		s.appendTaskAIFillLog(run, "step", &task.ID, label, "Рисунок подтверждён и сохранён в решении.", s.clock.Now())
	}

	if err := ctx.Err(); err != nil {
		return taskAIFillProcessOutcome{}, "task", err
	}
	if err := s.content.CompleteTaskAIFill(ctx, task.ID); err != nil {
		return taskAIFillProcessOutcome{}, "task", err
	}

	return taskAIFillProcessOutcome{}, "", nil
}

func isTaskAIFillSystemError(err error) bool {
	return errors.Is(err, ai.ErrDisabled) ||
		errors.Is(err, ai.ErrNotConfigured) ||
		errors.Is(err, ai.ErrBudgetExhausted) ||
		errors.Is(err, errTaskAIFillNotConfigured)
}

func taskAIFillStepLabel(step string) string {
	switch step {
	case content.TaskAIFillStepTopic:
		return "Определение темы"
	case content.TaskAIFillStepSolution:
		return "Генерация решения"
	case content.TaskAIFillStepIllustrations:
		return "Рисунки решения"
	default:
		return "Обработка задания"
	}
}

func taskAIFillTaskLabel(task content.Task) string {
	text := strings.Join(strings.Fields(task.StatementMD), " ")
	if text == "" {
		return task.ID.String()
	}
	runes := []rune(text)
	const limit = 80
	if len(runes) > limit {
		return string(runes[:limit]) + "…"
	}

	return text
}

func taskAIFillAnswerKind(raw json.RawMessage) string {
	var payload struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return ""
	}

	return strings.TrimSpace(payload.Kind)
}

func taskAIFillOptionContents(options []content.TaskOption) []string {
	result := make([]string, 0, len(options))
	for _, option := range options {
		if text := strings.TrimSpace(option.ContentMD); text != "" {
			result = append(result, text)
		}
	}

	return result
}

func taskAIFillOptionInputs(options []content.TaskOption) []content.TaskOptionInput {
	result := make([]content.TaskOptionInput, 0, len(options))
	for _, option := range options {
		result = append(result, content.TaskOptionInput{
			ID: option.ID, Position: option.Position, ContentMD: option.ContentMD, IsCorrect: option.IsCorrect,
		})
	}

	return result
}

func (s *Service) appendTaskAIFillLog(
	run *taskAIFillRunState, kind string, taskID *uuid.UUID, label, message string, at time.Time,
) {
	s.taskAIFillMu.Lock()
	defer s.taskAIFillMu.Unlock()
	s.appendTaskAIFillLogLocked(run, kind, taskID, label, message, at)
}

func (s *Service) appendTaskAIFillLogLocked(
	run *taskAIFillRunState, kind string, taskID *uuid.UUID, label, message string, at time.Time,
) {
	run.nextSeq++
	entry := TaskAIFillLogEntry{
		Seq: run.nextSeq, At: at, Kind: kind, TaskLabel: label, Message: message,
	}
	if taskID != nil {
		id := *taskID
		entry.TaskID = &id
	}
	run.logs = append(run.logs, entry)
	run.updatedAt = at
}

func (s *Service) setTaskAIFillCurrent(run *taskAIFillRunState, current *TaskAIFillCurrentTask) {
	s.taskAIFillMu.Lock()
	defer s.taskAIFillMu.Unlock()
	if current == nil {
		run.current = nil
	} else {
		copied := *current
		run.current = &copied
	}
	run.updatedAt = s.clock.Now()
}

func (s *Service) incrementTaskAIFill(run *taskAIFillRunState, outcome string) {
	s.taskAIFillMu.Lock()
	defer s.taskAIFillMu.Unlock()
	run.counts.Processed++
	switch outcome {
	case "succeeded":
		run.counts.Succeeded++
	case "failed":
		run.counts.Failed++
	case "skipped":
		run.counts.Skipped++
	}
	run.updatedAt = s.clock.Now()
}

func (s *Service) taskAIFillIsAborted(run *taskAIFillRunState) bool {
	s.taskAIFillMu.Lock()
	defer s.taskAIFillMu.Unlock()

	return run.aborted
}

func (s *Service) finishTaskAIFill(run *taskAIFillRunState, systemErr error) {
	s.taskAIFillMu.Lock()
	defer s.taskAIFillMu.Unlock()
	now := s.clock.Now()
	switch {
	case systemErr != nil:
		run.status = TaskAIFillFailed
		run.errText = systemErr.Error()
	case run.aborted || run.status == TaskAIFillAborted:
		run.status = TaskAIFillAborted
		if run.errText == "" {
			run.errText = "Прервано пользователем"
		}
	default:
		run.status = TaskAIFillCompleted
		run.errText = ""
	}
	run.finishedAt = &now
	run.updatedAt = now
	run.active = false
	run.current = nil
	run.cancel = nil
	s.appendTaskAIFillLogLocked(run, "summary", nil, "",
		fmt.Sprintf("Итог AI-заполнения: обработано %d из %d, успешно %d, ошибок %d, пропущено %d.",
			run.counts.Processed, run.limit, run.counts.Succeeded, run.counts.Failed, run.counts.Skipped),
		now,
	)
}

func (s *Service) snapshotTaskAIFillRunLocked(run *taskAIFillRunState, afterSeq int64) *TaskAIFillStatusView {
	snapshot := &TaskAIFillRun{
		Status: run.status, Error: run.errText, Limit: run.limit,
		StartedAt: run.startedAt, UpdatedAt: run.updatedAt, Counts: run.counts,
		Current: nil,
	}
	if run.finishedAt != nil {
		finishedAt := *run.finishedAt
		snapshot.FinishedAt = &finishedAt
	}
	if run.current != nil {
		current := *run.current
		snapshot.Current = &current
	}
	entries := make([]TaskAIFillLogEntry, 0)
	for _, entry := range run.logs {
		if entry.Seq <= afterSeq {
			continue
		}
		copied := entry
		if entry.TaskID != nil {
			id := *entry.TaskID
			copied.TaskID = &id
		}
		entries = append(entries, copied)
	}

	return &TaskAIFillStatusView{Run: snapshot, Log: entries, LastSeq: run.nextSeq}
}
