package content

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
)

// AIBudget сообщает, исчерпан ли дневной бюджет AI-контура.
type AIBudget interface {
	OverBudget(ctx context.Context) bool
}

// SetAIBudget подключает источник сведений о дневном бюджете AI.
func (s *Service) SetAIBudget(budget AIBudget) {
	s.budget = budget
}

// CreateImportJob создаёт работу импорта в состоянии pending.
func (s *Service) CreateImportJob(ctx context.Context, in ImportJobInput) (*ImportJob, error) {
	if !in.Kind.Valid() {
		return nil, invalid("kind", "неизвестный вид работы импорта")
	}
	year, err := s.repo.GetExamYear(ctx, s.db, in.ExamYearID)
	if err != nil {
		return nil, invalid("exam_year_id", "учебный год не найден")
	}
	if active, err := s.repo.GetActiveImportJob(ctx, s.db); err == nil {
		return nil, fmt.Errorf("создать работу импорта: уже есть активная работа %s в состоянии %s, завершите или отмените её: %w", active.ID, active.Status, ErrConflict)
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	settings := in.Settings
	if settings.ProjectGUID == "" && settings.ListURL == "" {
		if preset, err := s.repo.GetImportPreset(ctx, s.db, year.ExamID); err == nil {
			settings.ProjectGUID = preset.ProjectGUID
			settings.ListURL = preset.ListURL
			settings.SdamgiaURL = preset.SdamgiaURL
			if settings.SourceBank == "" {
				settings.SourceBank = preset.SourceBank
			}
		} else if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}
	settings = withImportDefaults(settings)
	if err := validateImportSettings(settings); err != nil {
		return nil, err
	}
	id, err := ids.New()
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	job := &ImportJob{
		ID:         id,
		Kind:       in.Kind,
		ExamYearID: in.ExamYearID,
		Status:     ImportJobPending,
		Settings:   settings,
		Cursor:     ImportCursor{Page: settings.PageFrom - 1},
		CreatedBy:  in.CreatedBy,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := s.repo.CreateImportJob(ctx, s.db, job); err != nil {
		return nil, err
	}
	if settings.ProjectGUID != "" || settings.ListURL != "" || settings.SdamgiaURL != "" {
		preset := &ImportPreset{
			ExamID:      year.ExamID,
			SourceBank:  settings.SourceBank,
			ProjectGUID: settings.ProjectGUID,
			ListURL:     settings.ListURL,
			SdamgiaURL:  settings.SdamgiaURL,
		}
		if err := s.repo.UpsertImportPreset(ctx, s.db, preset, now); err != nil {
			return nil, err
		}
	}

	return job, nil
}

// EnsureImportPreset сохраняет настройки источника для трека, если они ещё не заданы.
func (s *Service) EnsureImportPreset(ctx context.Context, examID uuid.UUID, sourceBank ImportBank, projectGUID string) error {
	if !sourceBank.Valid() {
		return invalid("source_bank", "банк источника должен быть ege или oge")
	}
	projectGUID = strings.TrimSpace(projectGUID)
	if projectGUID == "" {
		return invalid("project_guid", "проект банка обязателен")
	}
	if _, err := s.repo.GetImportPreset(ctx, s.db, examID); err == nil {
		return nil
	} else if !errors.Is(err, ErrNotFound) {
		return fmt.Errorf("прочитать настройки импорта: %w", err)
	}
	preset := &ImportPreset{ExamID: examID, SourceBank: sourceBank, ProjectGUID: projectGUID}
	if err := s.repo.UpsertImportPreset(ctx, s.db, preset, s.clock.Now()); err != nil {
		return fmt.Errorf("сохранить настройки импорта: %w", err)
	}

	return nil
}

// GetImportPreset возвращает сохранённые настройки источника для трека.
func (s *Service) GetImportPreset(ctx context.Context, examYearID uuid.UUID) (*ImportPreset, error) {
	year, err := s.repo.GetExamYear(ctx, s.db, examYearID)
	if err != nil {
		return nil, err
	}

	return s.repo.GetImportPreset(ctx, s.db, year.ExamID)
}

// GetImportJob возвращает работу импорта.
func (s *Service) GetImportJob(ctx context.Context, id uuid.UUID) (*ImportJob, error) {
	return s.repo.GetImportJob(ctx, s.db, id)
}

// ListImportJobs возвращает страницу работ импорта.
func (s *Service) ListImportJobs(ctx context.Context, filter ImportJobFilter) ([]ImportJob, error) {
	return s.repo.ListImportJobs(ctx, s.db, filter)
}

// RetryImportItem возвращает элемент в очередь на повторную обработку.
// Доступно для элементов на проверке, с ошибкой и для импортированных
// черновиков: повторный импорт удаляет черновик и создаёт его заново.
func (s *Service) RetryImportItem(ctx context.Context, id uuid.UUID) (*ImportQueueItem, error) {
	item, err := s.repo.GetImportItem(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	retryable := item.Status == ImportItemNeedsReview || item.Status == ImportItemFailed ||
		item.Status == ImportItemImported || item.Status == ImportItemDuplicate ||
		(item.Status == ImportItemVerified && item.TaskID == nil)
	if !retryable {
		return nil, invalid("status", "повторная обработка доступна только для элементов на проверке, с ошибкой, дубликатов, импортированных черновиков и подтверждённых без задания")
	}
	previous := item.Status
	now := s.clock.Now()
	if previous == ImportItemImported {
		if err := s.deleteImportedDraft(ctx, item); err != nil {
			return nil, err
		}
	}
	item.Status = ImportItemPending
	item.Error = ""
	item.ReviewReason = ""
	item.AnswerCandidate = ""
	item.AnswerDisplay = ""
	item.AnswerVerified = false
	item.AIAttempts = 0
	item.SolveAttempts = 0
	item.TaskID = nil
	item.UpdatedAt = now
	if err := s.repo.UpdateImportItem(ctx, s.db, item); err != nil {
		return nil, err
	}

	job, err := s.repo.GetImportJob(ctx, s.db, item.JobID)
	if err != nil {
		return nil, err
	}
	if job.Settings.SdamgiaURL == "" {
		if preset, err := s.GetImportPreset(ctx, job.ExamYearID); err == nil && preset.SdamgiaURL != "" {
			job.Settings.SdamgiaURL = preset.SdamgiaURL
		}
	}
	delta := ImportJobCounterDelta{Processed: -1}
	switch previous {
	case ImportItemNeedsReview:
		delta.NeedsReview = -1
	case ImportItemFailed:
		delta.Failed = -1
	case ImportItemImported, ImportItemVerified:
		delta.Verified = -1
	}
	if err := s.repo.AdjustImportJobCounters(ctx, s.db, job.ID, delta, now); err != nil {
		return nil, err
	}
	if job.Status == ImportJobPaused || job.Status == ImportJobCompleted || job.Status == ImportJobFailed {
		if _, err := s.changeJobStatus(ctx, job.ID, []ImportJobStatus{ImportJobPaused, ImportJobCompleted, ImportJobFailed}, ImportJobRunning); err != nil {
			return nil, err
		}
	}

	return item, nil
}

// deleteImportedDraft удаляет черновик, созданный предыдущим импортом, чтобы
// элемент можно было обработать заново. Опубликованные и архивные задания не
// затрагиваются.
func (s *Service) deleteImportedDraft(ctx context.Context, item *ImportQueueItem) error {
	if item.TaskID == nil {
		return invalid("status", "у импортированного элемента нет задания")
	}
	task, err := s.repo.GetTask(ctx, s.db, *item.TaskID)
	if err != nil {
		return err
	}
	if task.Status != StatusDraft {
		return invalid("status", "повторный импорт доступен только для черновиков")
	}
	// Ссылка элемента блокирует удаление задания, поэтому сначала снимаем её.
	taskID := item.TaskID
	item.TaskID = nil
	if err := s.repo.UpdateImportItem(ctx, s.db, item); err != nil {
		item.TaskID = taskID
		return err
	}
	if err := s.DeleteTask(ctx, *taskID); err != nil {
		item.TaskID = taskID
		if restoreErr := s.repo.UpdateImportItem(ctx, s.db, item); restoreErr != nil {
			return restoreErr
		}
		return err
	}

	return nil
}

// StartImportJob переводит работу в running.
func (s *Service) StartImportJob(ctx context.Context, id uuid.UUID) (*ImportJob, error) {
	if err := s.hydrateImportSettings(ctx, id); err != nil {
		return nil, err
	}

	return s.changeJobStatus(ctx, id, []ImportJobStatus{ImportJobPending, ImportJobPaused, ImportJobFailed, ImportJobCompleted}, ImportJobRunning)
}

// hydrateImportSettings дополняет настройки работы сохранёнными для трека,
// чтобы работы, созданные до появления новых полей, подхватывали их при запуске.
func (s *Service) hydrateImportSettings(ctx context.Context, id uuid.UUID) error {
	job, err := s.repo.GetImportJob(ctx, s.db, id)
	if err != nil {
		return err
	}
	year, err := s.repo.GetExamYear(ctx, s.db, job.ExamYearID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	preset, err := s.repo.GetImportPreset(ctx, s.db, year.ExamID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	changed := false
	if job.Settings.SdamgiaURL == "" && preset.SdamgiaURL != "" {
		job.Settings.SdamgiaURL = preset.SdamgiaURL
		changed = true
	}
	if job.Settings.ProjectGUID == "" && preset.ProjectGUID != "" {
		job.Settings.ProjectGUID = preset.ProjectGUID
		changed = true
	}
	if job.Settings.ListURL == "" && preset.ListURL != "" {
		job.Settings.ListURL = preset.ListURL
		changed = true
	}
	if !changed {
		return nil
	}
	job.UpdatedAt = s.clock.Now()

	return s.repo.UpdateImportJob(ctx, s.db, job)
}

// PauseImportJob ставит работу на паузу.
func (s *Service) PauseImportJob(ctx context.Context, id uuid.UUID) (*ImportJob, error) {
	return s.changeJobStatus(ctx, id, []ImportJobStatus{ImportJobRunning}, ImportJobPaused)
}

// ResumeImportJob возобновляет приостановленную работу.
func (s *Service) ResumeImportJob(ctx context.Context, id uuid.UUID) (*ImportJob, error) {
	if err := s.hydrateImportSettings(ctx, id); err != nil {
		return nil, err
	}

	return s.changeJobStatus(ctx, id, []ImportJobStatus{ImportJobPaused}, ImportJobRunning)
}

// CancelImportJob отменяет работу.
func (s *Service) CancelImportJob(ctx context.Context, id uuid.UUID) (*ImportJob, error) {
	return s.changeJobStatus(ctx, id, []ImportJobStatus{ImportJobPending, ImportJobRunning, ImportJobPaused}, ImportJobCancelled)
}

// DeleteImportJob удаляет работу без обработанных элементов вместе с очередью.
func (s *Service) DeleteImportJob(ctx context.Context, id uuid.UUID) error {
	job, err := s.repo.GetImportJob(ctx, s.db, id)
	if err != nil {
		return err
	}
	if job.Status == ImportJobRunning {
		return &DeleteConflictError{Message: "Нельзя удалить выполняющуюся работу импорта: сначала остановите её"}
	}
	if job.Processed > 0 {
		return &DeleteConflictError{Message: "Нельзя удалить работу импорта: есть обработанные элементы"}
	}

	return s.repo.DeleteImportJob(ctx, s.db, id)
}

// PauseImportJobForLimit ставит работу на паузу без ошибки при достижении предела.
func (s *Service) PauseImportJobForLimit(ctx context.Context, id uuid.UUID, reason string) (*ImportJob, error) {
	job, err := s.repo.GetImportJob(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	if job.Status != ImportJobRunning {
		return job, nil
	}
	now := s.clock.Now()
	if err := s.repo.MarkImportJobLimitReached(ctx, s.db, id, reason, now); err != nil {
		return nil, err
	}
	if err := s.repo.SetImportJobStatus(ctx, s.db, id, ImportJobPaused, reason, now); err != nil {
		return nil, err
	}
	job.LimitReached = true
	job.LastError = reason
	job.UpdatedAt = now
	job.Status = ImportJobPaused

	return job, nil
}

// NextImportBatch возвращает следующую пачку необработанных элементов.
func (s *Service) NextImportBatch(ctx context.Context, jobID uuid.UUID, limit int) ([]ImportQueueItem, error) {
	return s.repo.ListPendingImportItems(ctx, s.db, jobID, uuid.Nil, limit)
}

// GetImportItem возвращает элемент очереди.
func (s *Service) GetImportItem(ctx context.Context, id uuid.UUID) (*ImportQueueItem, error) {
	return s.repo.GetImportItem(ctx, s.db, id)
}

// ListImportItems возвращает страницу элементов очереди.
func (s *Service) ListImportItems(ctx context.Context, filter ImportItemFilter) ([]ImportQueueItem, error) {
	return s.repo.ListImportItems(ctx, s.db, filter)
}

// ImportItemCounts возвращает счётчики элементов работы.
func (s *Service) ImportItemCounts(ctx context.Context, jobID uuid.UUID) (map[ImportItemStatus]int, error) {
	return s.repo.CountImportItems(ctx, s.db, jobID)
}

// AddImportItems сохраняет новую пачку элементов.
func (s *Service) AddImportItems(ctx context.Context, jobID uuid.UUID, items []ImportQueueItem) ([]ImportQueueItem, error) {
	job, err := s.repo.GetImportJob(ctx, s.db, jobID)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	created := make([]ImportQueueItem, 0, len(items))
	for _, item := range items {
		if _, err := s.repo.GetImportItemByExternal(ctx, s.db, job.ExamYearID, item.Source, item.ExternalID); err == nil {
			continue
		} else if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		id, err := ids.New()
		if err != nil {
			return nil, err
		}
		item.ID = id
		item.JobID = jobID
		item.ExamYearID = job.ExamYearID
		if item.Status == "" {
			item.Status = ImportItemPending
		}
		item.CreatedAt = now
		item.UpdatedAt = now
		created = append(created, item)
	}
	if len(created) == 0 {
		return created, nil
	}
	if err := s.repo.CreateImportItems(ctx, s.db, created); err != nil {
		return nil, err
	}

	return created, nil
}

// SaveImportItem сохраняет элемент с проверкой допустимости перехода.
func (s *Service) SaveImportItem(ctx context.Context, item *ImportQueueItem, next ImportItemStatus) error {
	if !next.Valid() {
		return invalid("status", "неизвестный статус элемента импорта")
	}
	if !canTransitionImportItem(item.Status, next) {
		return invalid("status", fmt.Sprintf("недопустимый переход %s → %s", item.Status, next))
	}
	item.Status = next
	item.UpdatedAt = s.clock.Now()

	return s.repo.UpdateImportItem(ctx, s.db, item)
}

// FindDuplicateTask ищет задание года по нормализованному условию и вариантам.
func (s *Service) FindDuplicateTask(ctx context.Context, examYearID uuid.UUID, statementMD string, options []ImportOption) (*Task, error) {
	task, err := s.repo.GetTaskByHashInYear(ctx, s.db, examYearID, ImportContentHash(statementMD, options))
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	return task, nil
}

// RecordProcessedItem обновляет суточные и общие счётчики работы.
func (s *Service) RecordProcessedItem(ctx context.Context, job *ImportJob, status ImportItemStatus) error {
	now := s.clock.Now()
	updated, err := s.repo.RecordImportJobProcessed(ctx, s.db, job.ID, status, dayStart(now), job.Settings.MaxItemsPerDay, now)
	if err != nil {
		return err
	}
	job.Processed = updated.Processed
	job.Verified = updated.Verified
	job.NeedsReview = updated.NeedsReview
	job.Failed = updated.Failed
	job.DailyProcessed = updated.DailyProcessed
	job.DailyDate = updated.DailyDate
	job.LimitReached = updated.LimitReached
	job.UpdatedAt = now

	return nil
}

// DailyLimitReached сообщает, достигнут ли суточный предел работы.
func (s *Service) DailyLimitReached(ctx context.Context, job *ImportJob) (bool, string) {
	day := dayStart(s.clock.Now())
	if job.DailyDate == nil || !job.DailyDate.Equal(day) {
		return false, ""
	}
	if job.Settings.MaxItemsPerDay > 0 && job.DailyProcessed >= job.Settings.MaxItemsPerDay {
		return true, "достигнут суточный лимит заданий"
	}
	if s.budget != nil && s.budget.OverBudget(ctx) {
		return true, "исчерпан дневной бюджет AI"
	}

	return false, ""
}

// UpdateImportItemMapping исправляет тип ответа, номер КИМ и тему элемента
// импорта до создания задания. Связь выбранной темы с номером КИМ гарантируется.
func (s *Service) UpdateImportItemMapping(ctx context.Context, id uuid.UUID, in ImportItemMappingInput) (*ImportQueueItem, error) {
	item, err := s.repo.GetImportItem(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	if item.TaskID != nil {
		return nil, invalid("mapping", "у элемента уже есть задание — редактируйте его в разделе «Задания»")
	}
	switch item.Status {
	case ImportItemNeedsReview, ImportItemMapped, ImportItemAwaitingAnswer, ImportItemVerified:
	default:
		return nil, invalid("status", "сопоставление можно исправить только до создания задания: у элемента на проверке, сопоставленного, ожидающего ответа или подтверждённого")
	}

	answerType := strings.TrimSpace(in.AnswerType)
	switch answerType {
	case string(AnswerTypeShort), string(AnswerTypeExtended), "choice":
	default:
		return nil, invalid("answer_type", "неизвестный тип ответа")
	}
	if in.TopicID == nil {
		return nil, invalid("topic_id", "тема обязательна")
	}

	kim, err := s.repo.GetKimNumber(ctx, s.db, in.KimNumberID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, invalid("kim_number_id", "номер КИМ не найден")
		}
		return nil, fmt.Errorf("прочитать номер КИМ: %w", err)
	}
	if kim.ExamYearID != item.ExamYearID {
		return nil, invalid("kim_number_id", "номер КИМ принадлежит другому учебному году")
	}
	if !AnswerTypeCompatible(answerType, kim.AnswerType) {
		return nil, invalid("answer_type", "тип ответа задания не соответствует типу ответа номера КИМ")
	}

	year, err := s.repo.GetExamYear(ctx, s.db, item.ExamYearID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, invalid("exam_year_id", "учебный год не найден")
		}
		return nil, fmt.Errorf("прочитать учебный год: %w", err)
	}
	topic, err := s.repo.GetTopic(ctx, s.db, *in.TopicID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, invalid("topic_id", "тема не найдена")
		}
		return nil, fmt.Errorf("прочитать тему: %w", err)
	}
	if topic.ExamID != year.ExamID {
		return nil, invalid("topic_id", "тема принадлежит другому треку")
	}
	if topic.NodeType == NodeSection {
		return nil, invalid("topic_id", "раздел не может быть темой задания")
	}

	item.AnswerType = answerType
	item.KimNumberID = &kim.ID
	item.TopicID = &topic.ID
	item.MaxPrimaryScore = float64(kim.MaxPrimaryScore)
	item.UpdatedAt = s.clock.Now()
	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		if err := s.repo.EnsureKimTopic(ctx, q, kim.ID, topic.ID, 1); err != nil {
			return fmt.Errorf("связать тему с номером КИМ: %w", err)
		}
		return s.repo.UpdateImportItem(ctx, q, item)
	}); err != nil {
		return nil, err
	}

	return item, nil
}

// CreateTaskDraftFromImportItem создаёт неполный черновик задания из
// сопоставленного элемента импорта без подтверждённого ответа. Повторный
// вызов для элемента с заданием возвращает существующую связь.
func (s *Service) CreateTaskDraftFromImportItem(ctx context.Context, itemID uuid.UUID, actor *uuid.UUID) (*ImportQueueItem, error) {
	stored, err := s.repo.GetImportItem(ctx, s.db, itemID)
	if err != nil {
		return nil, err
	}
	if stored.TaskID != nil {
		if _, err := s.repo.GetTask(ctx, s.db, *stored.TaskID); err != nil {
			return nil, err
		}
		return stored, nil
	}

	itemCopy := *stored
	item := &itemCopy
	switch item.Status {
	case ImportItemNeedsReview, ImportItemMapped, ImportItemAwaitingAnswer, ImportItemVerified:
	default:
		return nil, invalid("status", "черновик можно создать только из элемента на проверке, сопоставленного, ожидающего ответа или подтверждённого")
	}
	if item.KimNumberID == nil || item.TopicID == nil {
		return nil, invalid("mapping", "элемент не сопоставлен с номером КИМ и темой")
	}

	answerType, err := normalizeDraftAnswerType(item.AnswerType)
	if err != nil {
		return nil, err
	}
	kim, err := s.repo.GetKimNumber(ctx, s.db, *item.KimNumberID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, invalid("kim_number_id", "номер КИМ не найден")
		}
		return nil, fmt.Errorf("прочитать номер КИМ: %w", err)
	}
	if kim.ExamYearID != item.ExamYearID {
		return nil, invalid("kim_number_id", "номер КИМ принадлежит другому учебному году")
	}
	if !AnswerTypeCompatible(answerType, kim.AnswerType) {
		return nil, invalid("answer_type", "тип ответа задания не соответствует типу ответа номера КИМ")
	}

	input, err := draftInputFromImportItem(*item, answerType, actor)
	if err != nil {
		return nil, err
	}
	if err := s.validateTask(ctx, s.db, input, false, true); err != nil {
		return nil, err
	}

	hash := TaskContentHash(input.StatementMD, input.Options)
	existing, err := s.repo.GetTaskByHashInYear(ctx, s.db, item.ExamYearID, hash)
	if err == nil {
		taskID := existing.ID
		item.TaskID = &taskID
		previousStatus := item.Status
		if err := s.SaveImportItem(ctx, item, ImportItemDuplicate); err != nil {
			return nil, err
		}
		if err := s.adjustImportCountersAfterDraft(ctx, item.JobID, previousStatus); err != nil {
			return nil, err
		}

		return item, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	task, err := s.createTask(ctx, input, true)
	if err != nil {
		return nil, err
	}
	taskID := task.ID
	item.TaskID = &taskID
	previousStatus := item.Status
	if err := s.SaveImportItem(ctx, item, ImportItemImported); err != nil {
		return nil, err
	}
	if err := s.adjustImportCountersAfterDraft(ctx, item.JobID, previousStatus); err != nil {
		return nil, err
	}

	return item, nil
}

func (s *Service) adjustImportCountersAfterDraft(ctx context.Context, jobID uuid.UUID, previous ImportItemStatus) error {
	if previous != ImportItemNeedsReview {
		return nil
	}

	return s.repo.AdjustImportJobCounters(ctx, s.db, jobID, ImportJobCounterDelta{NeedsReview: -1, Verified: 1}, s.clock.Now())
}

func normalizeDraftAnswerType(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return string(AnswerTypeShort), nil
	}
	switch value {
	case string(AnswerTypeShort), string(AnswerTypeExtended), "choice":
		return value, nil
	default:
		return "", invalid("answer_type", "неизвестный тип ответа")
	}
}

func draftInputFromImportItem(item ImportQueueItem, answerType string, actor *uuid.UUID) (TaskInput, error) {
	input := TaskInput{
		ExamYearID:    item.ExamYearID,
		KimNumberID:   *item.KimNumberID,
		TopicID:       item.TopicID,
		Difficulty:    item.Difficulty,
		StatementMD:   item.StatementMD,
		StatementRaw:  item.StatementRaw,
		Source:        item.Source,
		SourceRef:     item.SourceURL,
		CreatedBy:     actor,
		AnswerDisplay: "",
	}
	if input.Difficulty == "" {
		input.Difficulty = DifficultyMedium
	}

	switch answerType {
	case string(AnswerTypeExtended):
		input.AnswerSpec = json.RawMessage(`{"kind":"extended"}`)
		input.AnswerDisplay = strings.TrimSpace(firstNonEmpty(item.AnswerDisplay, item.AnswerCandidate))
	case "choice":
		input.AnswerSpec = json.RawMessage(`{}`)
		options := make([]TaskOptionInput, 0, len(item.Options))
		for index, option := range item.Options {
			id, err := ids.New()
			if err != nil {
				return TaskInput{}, err
			}
			options = append(options, TaskOptionInput{
				ID:        id,
				Position:  index + 1,
				ContentMD: option.ContentMD,
				IsCorrect: false,
			})
		}
		input.Options = options
	default:
		input.AnswerSpec = json.RawMessage(`{}`)
	}

	return input, nil
}

// ConfirmImportItemAnswer вручную подтверждает ответ элемента и создаёт из него
// задание. Нужен для случаев, когда ответ не удаётся подтвердить ни источником,
// ни AI: без этого элемент навсегда остаётся в «Требует проверки».
func (s *Service) ConfirmImportItemAnswer(ctx context.Context, itemID uuid.UUID, answer string, actor *uuid.UUID) (*ImportQueueItem, error) {
	stored, err := s.repo.GetImportItem(ctx, s.db, itemID)
	if err != nil {
		return nil, err
	}
	if stored.TaskID != nil {
		return stored, nil
	}
	itemCopy := *stored
	item := &itemCopy
	switch item.Status {
	case ImportItemNeedsReview, ImportItemMapped, ImportItemAwaitingAnswer, ImportItemVerified:
	default:
		return nil, invalid("status", "ответ можно подтвердить только для элемента на проверке или сопоставленного")
	}
	answer = strings.TrimSpace(answer)
	if answer == "" && item.AnswerType != string(AnswerTypeExtended) {
		return nil, invalid("answer", "укажите ответ")
	}
	if item.KimNumberID == nil || item.TopicID == nil {
		return nil, invalid("mapping", "элемент не сопоставлен с номером КИМ и темой")
	}

	job, err := s.repo.GetImportJob(ctx, s.db, item.JobID)
	if err != nil {
		return nil, err
	}
	previousItem := *item
	item.AnswerCandidate = answer
	item.AnswerDisplay = answer
	item.AnswerVerified = true
	item.ReviewReason = ""
	item.Error = ""
	input, err := materializeInput(*item, job, actor)
	if err != nil {
		return nil, err
	}
	if err := s.validateImportItemAnswerType(ctx, *item, input); err != nil {
		return nil, err
	}

	previousStatus := item.Status
	if err := s.SaveImportItem(ctx, item, ImportItemVerified); err != nil {
		return nil, err
	}
	if _, err := s.MaterializeImportItem(ctx, item.ID, actor); err != nil {
		if restoreErr := s.restoreImportItemAfterFailedMaterialize(ctx, item.ID, previousItem); restoreErr != nil {
			return nil, restoreErr
		}
		return nil, err
	}

	if previousStatus == ImportItemNeedsReview {
		delta := ImportJobCounterDelta{NeedsReview: -1, Verified: 1}
		if err := s.repo.AdjustImportJobCounters(ctx, s.db, job.ID, delta, s.clock.Now()); err != nil {
			return nil, err
		}
	}

	return s.repo.GetImportItem(ctx, s.db, item.ID)
}

func (s *Service) validateImportItemAnswerType(ctx context.Context, item ImportQueueItem, input TaskInput) error {
	kim, err := s.repo.GetKimNumber(ctx, s.db, *item.KimNumberID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return invalid("kim_number_id", "номер КИМ не найден")
		}
		return fmt.Errorf("прочитать номер КИМ: %w", err)
	}
	kind, err := answerSpecKind(input.AnswerSpec)
	if err != nil {
		return invalid("answer_spec", "некорректные правила проверки ответа")
	}
	if !AnswerTypeCompatible(kind, kim.AnswerType) {
		return invalid("answer_spec", "тип проверки не соответствует типу ответа номера КИМ")
	}

	return nil
}

// restoreImportItemAfterFailedMaterialize возвращает элемент в прежнее
// состояние, если задание не создано: иначе подтверждённый элемент без задания
// нельзя было бы обработать повторно.
func (s *Service) restoreImportItemAfterFailedMaterialize(ctx context.Context, itemID uuid.UUID, previous ImportQueueItem) error {
	current, err := s.repo.GetImportItem(ctx, s.db, itemID)
	if err != nil {
		return fmt.Errorf("прочитать элемент импорта после ошибки: %w", err)
	}
	if current.Status != ImportItemVerified || current.TaskID != nil {
		return nil
	}
	previous.UpdatedAt = s.clock.Now()
	if err := s.repo.UpdateImportItem(ctx, s.db, &previous); err != nil {
		return fmt.Errorf("восстановить элемент импорта после ошибки: %w", err)
	}

	return nil
}

// MaterializeImportItem создаёт черновик задания из подтверждённого элемента.
func (s *Service) MaterializeImportItem(ctx context.Context, itemID uuid.UUID, actor *uuid.UUID) (*Task, error) {
	item, err := s.repo.GetImportItem(ctx, s.db, itemID)
	if err != nil {
		return nil, err
	}
	if item.TaskID != nil {
		return s.repo.GetTask(ctx, s.db, *item.TaskID)
	}
	if item.Status != ImportItemVerified && item.Status != ImportItemMapped {
		return nil, invalid("status", "задание создаётся только из подтверждённого или сопоставленного элемента")
	}
	if item.KimNumberID == nil || item.TopicID == nil {
		return nil, invalid("mapping", "элемент не сопоставлен с номером КИМ и темой")
	}

	job, err := s.repo.GetImportJob(ctx, s.db, item.JobID)
	if err != nil {
		return nil, err
	}
	kesElementID, err := s.resolveKesElementID(ctx, job.ExamYearID, item.KesCodes)
	if err != nil {
		return nil, err
	}
	input, err := materializeInput(*item, job, actor)
	if err != nil {
		return nil, err
	}
	report, err := s.ImportTasks(ctx, []ImportItem{{
		ExamYearID:          input.ExamYearID,
		KimNumberID:         input.KimNumberID,
		TopicID:             input.TopicID,
		KesElementID:        kesElementID,
		Difficulty:          input.Difficulty,
		StatementMD:         input.StatementMD,
		StatementRaw:        input.StatementRaw,
		AnswerSpec:          input.AnswerSpec,
		AnswerDisplay:       input.AnswerDisplay,
		ReferenceSolutionMD: input.ReferenceSolutionMD,
		Source:              input.Source,
		SourceRef:           input.SourceRef,
		CreatedBy:           input.CreatedBy,
		Options:             input.Options,
	}})
	if err != nil {
		return nil, err
	}
	if len(report.Created) == 1 {
		taskID := report.Created[0].TaskID
		item.TaskID = &taskID
		if err := s.SaveImportItem(ctx, item, ImportItemImported); err != nil {
			return nil, err
		}
		return s.repo.GetTask(ctx, s.db, taskID)
	}
	if len(report.Skipped) == 1 {
		taskID := report.Skipped[0].TaskID
		item.TaskID = &taskID
		if err := s.SaveImportItem(ctx, item, ImportItemDuplicate); err != nil {
			return nil, err
		}
		return s.repo.GetTask(ctx, s.db, taskID)
	}
	if len(report.Rejected) == 1 {
		return nil, invalid("import", report.Rejected[0].Reason)
	}

	return nil, invalid("import", "импорт не создал задание")
}

// UpsertExternalTask сохраняет снимок внешнего источника и при необходимости привязку.
func (s *Service) UpsertExternalTask(ctx context.Context, task *ExternalTask) (*ExternalTask, error) {
	if task.ID == uuid.Nil {
		id, err := ids.New()
		if err != nil {
			return nil, err
		}
		task.ID = id
	}
	if task.FetchedAt.IsZero() {
		task.FetchedAt = s.clock.Now()
	}
	task.ContentHash = ContentHash(task.StatementMD)
	if err := s.repo.UpsertExternalTask(ctx, s.db, task); err != nil {
		return nil, err
	}

	return task, nil
}

// CreateExternalMatch сохраняет предложенную привязку снимка.
func (s *Service) CreateExternalMatch(ctx context.Context, match *ExternalTaskMatch) (*ExternalTaskMatch, error) {
	if match.Status == "" {
		match.Status = ExternalMatchProposed
	}
	if !match.Status.Valid() {
		return nil, invalid("status", "неизвестное состояние привязки")
	}
	if !match.Method.Valid() {
		return nil, invalid("method", "неизвестный способ сопоставления")
	}
	if match.Score < 0 || match.Score > 1 {
		return nil, invalid("score", "оценка сходства должна быть от 0 до 1")
	}
	if match.ID == uuid.Nil {
		id, err := ids.New()
		if err != nil {
			return nil, err
		}
		match.ID = id
	}
	now := s.clock.Now()
	match.CreatedAt = now
	match.UpdatedAt = now
	if err := s.repo.CreateExternalMatch(ctx, s.db, match); err != nil {
		return nil, err
	}

	return match, nil
}

// DecideExternalMatch принимает или отклоняет привязку снимка.
func (s *Service) DecideExternalMatch(ctx context.Context, id uuid.UUID, decision ExternalMatchStatus, decidedBy *uuid.UUID) (*ExternalTaskMatch, error) {
	if decision != ExternalMatchAccepted && decision != ExternalMatchRejected {
		return nil, invalid("status", "решение должно быть принято или отклонено")
	}
	match, err := s.repo.GetExternalMatch(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	if err := s.repo.SetExternalMatchStatus(ctx, s.db, id, decision, decidedBy, now); err != nil {
		return nil, err
	}
	match.Status = decision
	match.DecidedBy = decidedBy
	match.UpdatedAt = now

	return match, nil
}

// ListExternalMatches возвращает привязки элемента.
func (s *Service) ListExternalMatches(ctx context.Context, itemID uuid.UUID) ([]ExternalTaskMatch, error) {
	return s.repo.ListExternalMatchesByItem(ctx, s.db, itemID)
}

func (s *Service) changeJobStatus(ctx context.Context, id uuid.UUID, allowed []ImportJobStatus, next ImportJobStatus) (*ImportJob, error) {
	job, err := s.repo.GetImportJob(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	permitted := false
	for _, status := range allowed {
		if job.Status == status {
			permitted = true
			break
		}
	}
	if !permitted {
		return nil, invalid("status", fmt.Sprintf("недопустимый переход %s → %s", job.Status, next))
	}
	now := s.clock.Now()
	if next == ImportJobRunning {
		job.LimitReached = false
		job.LastError = ""
	}
	if err := s.repo.SetImportJobStatus(ctx, s.db, id, next, job.LastError, now); err != nil {
		return nil, err
	}
	job.Status = next
	job.UpdatedAt = now
	if next == ImportJobRunning && job.StartedAt == nil {
		job.StartedAt = &now
	}
	if next == ImportJobCancelled {
		job.FinishedAt = &now
	}

	return job, nil
}

func materializeInput(item ImportQueueItem, job *ImportJob, actor *uuid.UUID) (TaskInput, error) {
	input := TaskInput{
		ExamYearID:          job.ExamYearID,
		KimNumberID:         *item.KimNumberID,
		TopicID:             item.TopicID,
		Difficulty:          item.Difficulty,
		StatementMD:         item.StatementMD,
		StatementRaw:        item.StatementRaw,
		AnswerDisplay:       firstNonEmpty(item.AnswerDisplay, item.AnswerCandidate),
		ReferenceSolutionMD: "",
		Source:              item.Source,
		SourceRef:           item.SourceURL,
		CreatedBy:           actor,
	}
	if input.Difficulty == "" {
		input.Difficulty = DifficultyMedium
	}

	if item.AnswerType == string(AnswerTypeExtended) {
		input.AnswerSpec = json.RawMessage(`{"kind":"extended"}`)
		return input, nil
	}
	if !item.AnswerVerified || strings.TrimSpace(item.AnswerCandidate) == "" {
		return TaskInput{}, invalid("answer", "ответ элемента не подтверждён")
	}

	switch item.AnswerType {
	case "choice":
		return materializeChoice(item, input)
	default:
		spec, err := shortAnswerSpec(item.AnswerCandidate)
		if err != nil {
			return TaskInput{}, err
		}
		input.AnswerSpec = spec
		return input, nil
	}
}

func materializeChoice(item ImportQueueItem, input TaskInput) (TaskInput, error) {
	if len(item.Options) < 2 {
		return TaskInput{}, invalid("options", "для задания с выбором нужно не менее двух вариантов")
	}
	correctLabel := strings.TrimSpace(item.AnswerCandidate)
	options := make([]TaskOptionInput, 0, len(item.Options))
	correctID := uuid.Nil
	for index, option := range item.Options {
		id, err := ids.New()
		if err != nil {
			return TaskInput{}, err
		}
		isCorrect := strings.TrimSpace(option.Label) == correctLabel
		if isCorrect {
			correctID = id
		}
		options = append(options, TaskOptionInput{
			ID:        id,
			Position:  index + 1,
			ContentMD: option.ContentMD,
			IsCorrect: isCorrect,
		})
	}
	if correctID == uuid.Nil {
		return TaskInput{}, invalid("answer", "подтверждённый вариант отсутствует среди вариантов задания")
	}
	spec, err := json.Marshal(map[string]any{"kind": "choice", "option_ids": []string{correctID.String()}})
	if err != nil {
		return TaskInput{}, err
	}
	input.AnswerSpec = spec
	input.Options = options

	return input, nil
}

func shortAnswerSpec(candidate string) (json.RawMessage, error) {
	candidate = strings.TrimSpace(candidate)
	if candidate == "" {
		return nil, invalid("answer", "ответ не может быть пустым")
	}
	if isDigitSequence(candidate) {
		spec, err := json.Marshal(map[string]any{
			"kind":          "digits",
			"accepted":      []string{candidate},
			"length":        len([]rune(candidate)),
			"order_matters": true,
		})
		if err != nil {
			return nil, err
		}

		return spec, nil
	}
	kind := "text"
	if looksLikeNumber(candidate) {
		kind = "number"
	}
	spec, err := json.Marshal(map[string]any{"kind": kind, "accepted": []string{candidate}})
	if err != nil {
		return nil, err
	}

	return spec, nil
}

func isDigitSequence(value string) bool {
	runes := []rune(value)
	if len(runes) <= 1 {
		return false
	}
	for _, r := range runes {
		if r < '0' || r > '9' {
			return false
		}
	}

	return true
}

func looksLikeNumber(value string) bool {
	value = strings.ReplaceAll(value, ",", ".")
	value = strings.ReplaceAll(value, " ", "")
	if value == "" {
		return false
	}
	if numerator, denominator, found := strings.Cut(value, "/"); found {
		if strings.Contains(denominator, "/") {
			return false
		}

		return looksLikeDecimal(numerator) && looksLikeDecimal(denominator)
	}

	return looksLikeDecimal(value)
}

func looksLikeDecimal(value string) bool {
	if value == "" {
		return false
	}
	digits := 0
	for index, r := range value {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '-' && index == 0:
		case r == '.':
		default:
			return false
		}
	}

	return digits > 0
}

func withImportDefaults(settings ImportJobSettings) ImportJobSettings {
	if settings.PageSize <= 0 {
		settings.PageSize = 50
	}
	if settings.DelayMS <= 0 {
		settings.DelayMS = 1000
	}
	if settings.MaxAttempts <= 0 {
		settings.MaxAttempts = 3
	}
	if settings.Concurrency <= 0 {
		settings.Concurrency = 1
	}
	if settings.PageFrom <= 0 {
		settings.PageFrom = 1
	}
	if settings.SourceBank == "" {
		settings.SourceBank = ImportBankEGE
	}

	return settings
}

func validateImportSettings(settings ImportJobSettings) error {
	if settings.PageSize < 1 || settings.PageSize > 200 {
		return invalid("page_size", "размер страницы должен быть от 1 до 200")
	}
	if settings.DelayMS < 0 {
		return invalid("delay_ms", "задержка не может быть отрицательной")
	}
	if settings.MaxAttempts < 1 {
		return invalid("max_attempts", "число попыток должно быть положительным")
	}
	if settings.MaxItemsPerDay < 0 {
		return invalid("max_items_per_day", "суточный лимит не может быть отрицательным")
	}
	if settings.Concurrency < 1 {
		return invalid("concurrency", "предел параллельности должен быть положительным")
	}
	if settings.SourceBank != "" && !settings.SourceBank.Valid() {
		return invalid("source_bank", "банк источника должен быть ege или oge")
	}
	if settings.ProjectGUID == "" && settings.ListURL == "" {
		return invalid("project_guid", "укажите проект банка ФИПИ или шаблон ссылки списка")
	}
	if settings.PageFrom < 1 {
		return invalid("page_from", "начальная страница должна быть положительной")
	}
	if settings.PageTo < 0 {
		return invalid("page_to", "конечная страница не может быть отрицательной")
	}
	if settings.PageTo > 0 && settings.PageTo < settings.PageFrom {
		return invalid("page_to", "конечная страница не может быть меньше начальной")
	}

	return nil
}

func canTransitionImportItem(from, to ImportItemStatus) bool {
	if from == to {
		return true
	}
	allowed := map[ImportItemStatus][]ImportItemStatus{
		ImportItemPending:        {ImportItemFetched, ImportItemParsed, ImportItemFailed, ImportItemDuplicate, ImportItemNeedsReview},
		ImportItemFetched:        {ImportItemParsed, ImportItemFailed, ImportItemNeedsReview, ImportItemDuplicate},
		ImportItemParsed:         {ImportItemMapped, ImportItemFailed, ImportItemNeedsReview, ImportItemDuplicate},
		ImportItemMapped:         {ImportItemAwaitingAnswer, ImportItemVerified, ImportItemFailed, ImportItemNeedsReview, ImportItemDuplicate, ImportItemImported},
		ImportItemAwaitingAnswer: {ImportItemVerified, ImportItemNeedsReview, ImportItemFailed, ImportItemImported, ImportItemDuplicate},
		ImportItemVerified:       {ImportItemPending, ImportItemImported, ImportItemFailed, ImportItemDuplicate},
		ImportItemNeedsReview:    {ImportItemVerified, ImportItemImported, ImportItemFailed, ImportItemDuplicate},
		ImportItemFailed:         {ImportItemPending},
		ImportItemImported:       {ImportItemPending},
	}
	for _, candidate := range allowed[from] {
		if candidate == to {
			return true
		}
	}

	return false
}

func dayStart(now time.Time) time.Time {
	utc := now.UTC()

	return time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}

	return ""
}

// ImportReasonCount — причина попадания элемента в ручную проверку.
type ImportReasonCount struct {
	Reason string
	Count  int
}

// ImportReviewReport показывает несопоставленные элементы и причины.
func (s *Service) ImportReviewReport(ctx context.Context, jobID uuid.UUID) ([]ImportReasonCount, error) {
	status := ImportItemNeedsReview
	counts := make(map[string]int)
	var cursor *ImportItemCursor
	for {
		items, err := s.repo.ListImportItems(ctx, s.db, ImportItemFilter{
			JobID: jobID, Cursor: cursor, Status: &status, Limit: 200,
		})
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			reason := strings.TrimSpace(item.ReviewReason)
			if reason == "" {
				reason = "причина не указана"
			}
			counts[reason]++
		}
		if len(items) < 200 {
			break
		}
		last := items[len(items)-1]
		cursor = &ImportItemCursor{UpdatedAt: last.UpdatedAt, ID: last.ID}
	}

	report := make([]ImportReasonCount, 0, len(counts))
	for reason, count := range counts {
		report = append(report, ImportReasonCount{Reason: reason, Count: count})
	}
	sort.Slice(report, func(i, j int) bool {
		if report[i].Count != report[j].Count {
			return report[i].Count > report[j].Count
		}
		return report[i].Reason < report[j].Reason
	})

	return report, nil
}

// AcceptedExternalAnswer возвращает ответ принятого внешнего снимка.
func (s *Service) AcceptedExternalAnswer(ctx context.Context, itemID uuid.UUID) (string, bool, error) {
	matches, err := s.repo.ListExternalMatchesByItem(ctx, s.db, itemID)
	if err != nil {
		return "", false, err
	}
	for _, match := range matches {
		if match.Status != ExternalMatchAccepted {
			continue
		}
		task, err := s.repo.GetExternalTask(ctx, s.db, match.ExternalTaskID)
		if err != nil {
			return "", false, err
		}
		answer := strings.TrimSpace(task.AnswerText)
		if answer != "" {
			return answer, true, nil
		}
	}

	return "", false, nil
}

// SaveImportJob сохраняет состояние и курсор работы.
func (s *Service) SaveImportJob(ctx context.Context, job *ImportJob) error {
	job.UpdatedAt = s.clock.Now()

	return s.repo.UpdateImportJob(ctx, s.db, job)
}

// SetImportJobStatus меняет состояние работы.
func (s *Service) SetImportJobStatus(ctx context.Context, id uuid.UUID, status ImportJobStatus, lastError string) error {
	if !status.Valid() {
		return invalid("status", "неизвестное состояние работы")
	}

	return s.repo.SetImportJobStatus(ctx, s.db, id, status, lastError, s.clock.Now())
}

// FailImportJob помечает выполняющуюся работу завершившейся ошибкой.
// Работа в другом состоянии не меняется: отмена или пауза имеют приоритет.
func (s *Service) FailImportJob(ctx context.Context, id uuid.UUID, reason string) error {
	job, err := s.repo.GetImportJob(ctx, s.db, id)
	if err != nil {
		return err
	}
	if job.Status != ImportJobRunning {
		return nil
	}

	return s.repo.SetImportJobStatus(ctx, s.db, id, ImportJobFailed, reason, s.clock.Now())
}

// GetActiveImportJob возвращает единственную активную работу.
func (s *Service) GetActiveImportJob(ctx context.Context) (*ImportJob, error) {
	return s.repo.GetActiveImportJob(ctx, s.db)
}

// GetExternalTask возвращает снимок внешнего источника.
func (s *Service) GetExternalTask(ctx context.Context, id uuid.UUID) (*ExternalTask, error) {
	return s.repo.GetExternalTask(ctx, s.db, id)
}
