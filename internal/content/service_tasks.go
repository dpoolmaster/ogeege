package content

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"oge-ege/internal/grading"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
	"oge-ege/internal/shared/storage"
)

// CreateTask создаёт черновик задания.
func (s *Service) CreateTask(ctx context.Context, in TaskInput) (*Task, error) {
	return s.createTask(ctx, in, false)
}

func (s *Service) createTask(ctx context.Context, in TaskInput, allowIncomplete bool) (*Task, error) {
	id, err := ids.New()
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	task := &Task{
		ID:                  id,
		ExamYearID:          in.ExamYearID,
		KimNumberID:         in.KimNumberID,
		TopicID:             in.TopicID,
		KesElementID:        in.KesElementID,
		Difficulty:          in.Difficulty,
		StatementMD:         strings.TrimSpace(in.StatementMD),
		StatementRaw:        strings.TrimSpace(in.StatementRaw),
		AnswerSpec:          in.AnswerSpec,
		AnswerDisplay:       strings.TrimSpace(in.AnswerDisplay),
		ReferenceSolutionMD: strings.TrimSpace(in.ReferenceSolutionMD),
		Source:              strings.TrimSpace(in.Source),
		SourceRef:           strings.TrimSpace(in.SourceRef),
		Status:              StatusDraft,
		IsPublic:            false,
		ContentHash:         TaskContentHash(in.StatementMD, in.Options),
		Version:             1,
		CreatedBy:           in.CreatedBy,
		CreatedAt:           now,
		UpdatedAt:           now,
	}

	options, err := buildTaskOptions(task.ID, in.Options)
	if err != nil {
		return nil, err
	}
	task.Options = options

	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		if err := s.repo.LockKimNumber(ctx, q, in.KimNumberID); err != nil {
			return err
		}
		if err := s.validateTask(ctx, q, in, false, allowIncomplete); err != nil {
			return err
		}
		if err := s.repo.CreateTask(ctx, q, task); err != nil {
			return err
		}

		return s.repo.ReplaceTaskOptions(ctx, q, task.ID, options)
	}); err != nil {
		return nil, err
	}

	return task, nil
}

// UpdateTask изменяет задание, сохраняя версию опубликованного задания и
// записывая человекочитаемую дельту в журнал изменений в той же транзакции.
func (s *Service) UpdateTask(ctx context.Context, id uuid.UUID, in TaskInput, actor *TaskChangeActor) (*Task, error) {
	now := s.clock.Now()
	var updated Task
	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		task, err := s.repo.GetTask(ctx, q, id)
		if err != nil {
			return err
		}
		oldOptions, err := s.repo.ListTaskOptions(ctx, q, id)
		if err != nil {
			return err
		}
		task.Options = oldOptions

		updated = *task
		updated.KimNumberID = in.KimNumberID
		updated.TopicID = in.TopicID
		updated.KesElementID = in.KesElementID
		updated.Difficulty = in.Difficulty
		updated.StatementMD = strings.TrimSpace(in.StatementMD)
		updated.StatementRaw = strings.TrimSpace(in.StatementRaw)
		updated.AnswerSpec = in.AnswerSpec
		updated.AnswerDisplay = strings.TrimSpace(in.AnswerDisplay)
		updated.ReferenceSolutionMD = strings.TrimSpace(in.ReferenceSolutionMD)
		updated.Source = strings.TrimSpace(in.Source)
		updated.SourceRef = strings.TrimSpace(in.SourceRef)
		updated.ContentHash = TaskContentHash(in.StatementMD, in.Options)
		updated.UpdatedAt = now
		options, err := buildTaskOptions(task.ID, in.Options)
		if err != nil {
			return err
		}
		updated.Options = options

		var versionID uuid.UUID
		if task.Status == StatusPublished {
			versionID, err = ids.New()
			if err != nil {
				return err
			}
			updated.Version = task.Version + 1
		}

		if err := s.repo.LockKimNumber(ctx, q, in.KimNumberID); err != nil {
			return err
		}
		allowIncomplete := task.Status == StatusDraft && answerSpecRulesNotSet(task.AnswerSpec)
		if err := s.validateTask(ctx, q, in, task.Status == StatusPublished, allowIncomplete); err != nil {
			return err
		}
		if task.Status == StatusPublished {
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
		}
		if err := s.repo.UpdateTask(ctx, q, &updated); err != nil {
			return err
		}
		if err := s.repo.SyncImportItemTaskMapping(ctx, q, updated.ID, updated.KimNumberID, updated.TopicID); err != nil {
			return err
		}
		if err := s.repo.ReplaceTaskOptions(ctx, q, task.ID, options); err != nil {
			return err
		}
		if err := s.repo.DeleteTaskAIFillMarks(ctx, q, task.ID); err != nil {
			return err
		}
		clearTaskAIFillMarks(&updated)

		return recordTaskChange(ctx, s.repo, q, *task, updated, TaskChangeUpdate, actor, now)
	}); err != nil {
		return nil, err
	}

	return &updated, nil
}

// GetTask возвращает задание.
func (s *Service) GetTask(ctx context.Context, id uuid.UUID) (*Task, error) {
	task, err := s.repo.GetTask(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	options, err := s.repo.ListTaskOptions(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	task.Options = options

	return task, nil
}

// GetTaskByHashInYear возвращает задание учебного года по хешу условия.
func (s *Service) GetTaskByHashInYear(ctx context.Context, examYearID uuid.UUID, hash []byte) (*Task, error) {
	return s.repo.GetTaskByHashInYear(ctx, s.db, examYearID, hash)
}

// ListTasks возвращает страницу заданий.
func (s *Service) ListTasks(ctx context.Context, filter TaskFilter) ([]Task, error) {
	tasks, err := s.repo.ListTasks(ctx, s.db, filter)
	if err != nil {
		return nil, err
	}
	if err := s.attachTaskOptions(ctx, tasks); err != nil {
		return nil, err
	}

	return tasks, nil
}

// ListTasksPage возвращает страницу заданий и общее число записей по фильтру.
func (s *Service) ListTasksPage(ctx context.Context, filter TaskFilter) ([]Task, int, error) {
	tasks, err := s.repo.ListTasksPage(ctx, s.db, filter)
	if err != nil {
		return nil, 0, err
	}
	total, err := s.repo.CountTasks(ctx, s.db, filter)
	if err != nil {
		return nil, 0, err
	}
	if err := s.attachTaskOptions(ctx, tasks); err != nil {
		return nil, 0, err
	}

	return tasks, total, nil
}

// CountTasks возвращает число заданий, соответствующих фильтру.
func (s *Service) CountTasks(ctx context.Context, filter TaskFilter) (int, error) {
	return s.repo.CountTasks(ctx, s.db, filter)
}

func (s *Service) attachTaskOptions(ctx context.Context, tasks []Task) error {
	for index := range tasks {
		options, err := s.repo.ListTaskOptions(ctx, s.db, tasks[index].ID)
		if err != nil {
			return err
		}
		tasks[index].Options = options
	}

	return nil
}

// ListPublicTasks возвращает опубликованные публичные задания.
func (s *Service) ListPublicTasks(ctx context.Context, filter TaskFilter) ([]Task, error) {
	return s.repo.ListPublicTasks(ctx, s.db, filter)
}

// ListDemoTasks выбирает от 5 до 7 проверяемых заданий демо-диагностики.
// На каждый номер КИМ попадает не более одного задания; задания опубликованных
// пробников исключаются.
func (s *Service) ListDemoTasks(ctx context.Context, examYearID uuid.UUID, limit int) ([]Task, error) {
	if limit < 5 {
		limit = 5
	}
	if limit > 7 {
		limit = 7
	}

	tasks, err := s.repo.ListPublicTasks(ctx, s.db, TaskFilter{
		ExamYearID:           &examYearID,
		Kinds:                grading.PublicKinds(),
		ExcludePublishedMock: true,
		Limit:                200,
	})
	if err != nil {
		return nil, err
	}

	s.shuffler.Shuffle(len(tasks), func(i, j int) {
		tasks[i], tasks[j] = tasks[j], tasks[i]
	})

	seen := make(map[uuid.UUID]struct{}, len(tasks))
	result := make([]Task, 0, limit)
	for _, task := range tasks {
		if _, ok := seen[task.KimNumberID]; ok {
			continue
		}
		seen[task.KimNumberID] = struct{}{}
		result = append(result, task)
		if len(result) == limit {
			break
		}
	}

	if len(result) < limit {
		return nil, ErrInsufficient
	}

	return result, nil
}

// PublishTask публикует задание после проверки.
func (s *Service) PublishTask(ctx context.Context, id uuid.UUID, actor *TaskChangeActor) (*Task, error) {
	now := s.clock.Now()
	var updated Task
	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		task, err := s.repo.GetTask(ctx, q, id)
		if err != nil {
			return err
		}
		options, err := s.repo.ListTaskOptions(ctx, q, id)
		if err != nil {
			return err
		}
		task.Options = options
		in := TaskInput{
			ExamYearID:          task.ExamYearID,
			KimNumberID:         task.KimNumberID,
			TopicID:             task.TopicID,
			KesElementID:        task.KesElementID,
			Difficulty:          task.Difficulty,
			StatementMD:         task.StatementMD,
			AnswerSpec:          task.AnswerSpec,
			AnswerDisplay:       task.AnswerDisplay,
			ReferenceSolutionMD: task.ReferenceSolutionMD,
			Source:              task.Source,
			SourceRef:           task.SourceRef,
			CreatedBy:           task.CreatedBy,
			Options:             taskOptionsInput(task.Options),
		}
		if err := s.repo.LockKimNumber(ctx, q, task.KimNumberID); err != nil {
			return err
		}
		if err := s.validateTask(ctx, q, in, true, false); err != nil {
			return err
		}
		if err := s.repo.SetTaskStatus(ctx, q, id, StatusPublished, true, now); err != nil {
			return err
		}
		if err := s.repo.DeleteTaskAIFillMarks(ctx, q, id); err != nil {
			return err
		}

		next := *task
		next.Status = StatusPublished
		next.IsPublic = true
		next.UpdatedAt = now
		clearTaskAIFillMarks(&next)
		if err := recordTaskChange(ctx, s.repo, q, *task, next, TaskChangePublish, actor, now); err != nil {
			return err
		}
		updated = next

		return nil
	}); err != nil {
		return nil, err
	}

	return &updated, nil
}

// ArchiveTask переводит задание в архив, фиксируя смену статуса в журнале.
func (s *Service) ArchiveTask(ctx context.Context, id uuid.UUID, actor *TaskChangeActor) (*Task, error) {
	now := s.clock.Now()
	var updated Task
	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		task, err := s.repo.GetTask(ctx, q, id)
		if err != nil {
			return err
		}
		if err := s.repo.SetTaskStatus(ctx, q, id, StatusArchived, false, now); err != nil {
			return err
		}
		if err := s.repo.DeleteTaskAIFillMarks(ctx, q, id); err != nil {
			return err
		}

		next := *task
		next.Status = StatusArchived
		next.IsPublic = false
		next.UpdatedAt = now
		clearTaskAIFillMarks(&next)
		if err := recordTaskChange(ctx, s.repo, q, *task, next, TaskChangeArchive, actor, now); err != nil {
			return err
		}
		updated = next

		return nil
	}); err != nil {
		return nil, err
	}

	return &updated, nil
}

// DraftTask возвращает задание в черновик, снимая его с публикации.
func (s *Service) DraftTask(ctx context.Context, id uuid.UUID, actor *TaskChangeActor) (*Task, error) {
	task, err := s.repo.GetTask(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	if task.Status == StatusDraft {
		return task, nil
	}

	blockers, err := s.deleteBlockers(ctx, DeleteTargetTask, id)
	if err != nil {
		return nil, err
	}
	// Вариант и элемент импорта лишь ссылаются на задание, а не используют его:
	// возврат в черновик ничего не удаляет, поэтому блокировать может только
	// фактическое использование задания (например, в сессиях учеников).
	blockers = withoutKinds(blockers, RelatedVariants, RelatedImportItems)
	if len(blockers) > 0 {
		return nil, &DeleteConflictError{
			Message: "Нельзя вернуть задание в черновик: оно используется",
			Related: blockers,
		}
	}

	now := s.clock.Now()
	var updated Task
	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		current, err := s.repo.GetTask(ctx, q, id)
		if err != nil {
			return err
		}
		if err := s.repo.SetTaskStatus(ctx, q, id, StatusDraft, false, now); err != nil {
			return err
		}
		if err := s.repo.DeleteTaskAIFillMarks(ctx, q, id); err != nil {
			return err
		}

		next := *current
		next.Status = StatusDraft
		next.IsPublic = false
		next.UpdatedAt = now
		clearTaskAIFillMarks(&next)
		if err := recordTaskChange(ctx, s.repo, q, *current, next, TaskChangeDraft, actor, now); err != nil {
			return err
		}
		updated = next

		return nil
	}); err != nil {
		return nil, err
	}

	return &updated, nil
}

// DeleteTask удаляет черновик задания.
func (s *Service) DeleteTask(ctx context.Context, id uuid.UUID) error {
	task, err := s.repo.GetTask(ctx, s.db, id)
	if err != nil {
		return err
	}
	if task.Status != StatusDraft {
		return &DeleteConflictError{Message: taskDeleteConflictMessage(task.Status)}
	}

	blockers, err := s.deleteBlockers(ctx, DeleteTargetTask, id)
	if err != nil {
		return err
	}
	if len(blockers) > 0 {
		return &DeleteConflictError{
			Message: "Нельзя удалить задание: есть связанные данные",
			Related: blockers,
		}
	}

	return s.repo.DeleteTask(ctx, s.db, id)
}

func withoutKinds(items []RelatedObject, kinds ...string) []RelatedObject {
	excluded := make(map[string]struct{}, len(kinds))
	for _, kind := range kinds {
		excluded[kind] = struct{}{}
	}

	result := make([]RelatedObject, 0, len(items))
	for _, item := range items {
		if _, skip := excluded[item.Kind]; skip {
			continue
		}
		result = append(result, item)
	}

	return result
}

func taskDeleteConflictMessage(status Status) string {
	switch status {
	case StatusPublished:
		return "Нельзя удалить опубликованное задание: удалять можно только черновики. Используйте архивирование."
	case StatusArchived:
		return "Нельзя удалить задание из архива: удалять можно только черновики."
	default:
		return "Нельзя удалить задание: удалять можно только черновики."
	}
}

// ListTaskVersions возвращает историю версий задания.
func (s *Service) ListTaskVersions(ctx context.Context, taskID uuid.UUID) ([]TaskVersion, error) {
	return s.repo.ListTaskVersions(ctx, s.db, taskID)
}

// ListTaskChanges возвращает страницу журнала изменений задания от новых к старым.
func (s *Service) ListTaskChanges(ctx context.Context, taskID uuid.UUID, cursor *TaskChangeCursor, limit int) ([]TaskChange, error) {
	return s.repo.ListTaskChanges(ctx, s.db, taskID, cursor, limit)
}

// AddTaskAttachment сохраняет изображение задания.
func (s *Service) AddTaskAttachment(ctx context.Context, taskID uuid.UUID, in TaskAttachmentInput) (*TaskAttachment, error) {
	if _, err := s.repo.GetTask(ctx, s.db, taskID); err != nil {
		return nil, err
	}
	if in.Kind != "image" {
		return nil, invalid("kind", "поддерживаются только изображения")
	}
	if !storage.ValidImageKey(in.StorageKey) {
		return nil, invalid("storage_key", "некорректный ключ изображения")
	}
	localURL := "/media/" + in.StorageKey
	if strings.TrimSpace(in.URL) != "" && strings.TrimSpace(in.URL) != localURL {
		return nil, invalid("url", "вложение должно храниться локально: внешние адреса не допускаются")
	}
	alt := strings.TrimSpace(in.Alt)
	if alt == "" {
		return nil, invalid("alt", "описание изображения обязательно")
	}

	id, err := ids.New()
	if err != nil {
		return nil, err
	}
	attachment := &TaskAttachment{
		ID:         id,
		TaskID:     taskID,
		Kind:       in.Kind,
		StorageKey: in.StorageKey,
		URL:        localURL,
		Alt:        alt,
		CreatedAt:  s.clock.Now(),
	}

	if err := s.repo.CreateTaskAttachment(ctx, s.db, attachment); err != nil {
		return nil, err
	}

	return attachment, nil
}

// ListTaskAttachments возвращает изображения задания.
func (s *Service) ListTaskAttachments(ctx context.Context, taskID uuid.UUID) ([]TaskAttachment, error) {
	return s.repo.ListTaskAttachments(ctx, s.db, taskID)
}

func (s *Service) validateTask(ctx context.Context, q db.Querier, in TaskInput, forPublish, allowIncomplete bool) error {
	year, err := s.repo.GetExamYear(ctx, q, in.ExamYearID)
	if err != nil {
		return invalid("exam_year_id", "учебный год не найден")
	}

	kim, err := s.repo.GetKimNumber(ctx, q, in.KimNumberID)
	if err != nil {
		return invalid("kim_number_id", "номер КИМ не найден")
	}
	if kim.ExamYearID != in.ExamYearID {
		return invalid("kim_number_id", "номер КИМ принадлежит другому учебному году")
	}

	if in.KesElementID != nil {
		if _, err := s.repo.GetKesElementForYear(ctx, q, *in.KesElementID, in.ExamYearID); err != nil {
			if errors.Is(err, ErrNotFound) {
				return invalid("kes_element_id", "элемент кодификатора принадлежит другому учебному году")
			}
			return err
		}
	}

	if !in.Difficulty.Valid() {
		return invalid("difficulty", "неизвестная сложность")
	}
	if _, err := required("statement_md", in.StatementMD); err != nil {
		return err
	}
	if _, err := required("source", in.Source); err != nil {
		return err
	}
	if answerSpecRulesNotSet(in.AnswerSpec) {
		if forPublish || !allowIncomplete {
			return invalid("answer_spec", "правила проверки ответа не заданы")
		}
		if err := validateTaskOptions(in.AnswerSpec, in.Options); err != nil {
			return err
		}
	} else {
		if err := validateAnswerSpec(in.AnswerSpec); err != nil {
			return err
		}
		kind, err := answerSpecKind(in.AnswerSpec)
		if err != nil {
			return invalid("answer_spec", "некорректные правила проверки ответа")
		}
		if !AnswerTypeCompatible(kind, kim.AnswerType) {
			return invalid("answer_spec", "тип проверки не соответствует типу ответа номера КИМ")
		}
		if err := validateTaskOptions(in.AnswerSpec, in.Options); err != nil {
			return err
		}
	}
	if err := validateLaTeX(in.StatementMD); err != nil {
		return err
	}
	if err := validateReferenceSolution(in.ReferenceSolutionMD); err != nil {
		return err
	}

	if in.TopicID == nil {
		if forPublish {
			return invalid("topic_id", "тема обязательна для публикации")
		}
		return nil
	}

	topic, err := s.repo.GetTopic(ctx, q, *in.TopicID)
	if err != nil {
		return invalid("topic_id", "тема не найдена")
	}
	if topic.ExamID != year.ExamID {
		return invalid("topic_id", "тема принадлежит другому треку")
	}
	if topic.NodeType == NodeSection {
		return invalid("topic_id", "раздел не может быть темой задания")
	}

	if forPublish {
		if _, err := s.repo.GetKimTopic(ctx, q, kim.ID, topic.ID); err != nil {
			if errors.Is(err, ErrNotFound) {
				return invalid("topic_id", "тема не связана с номером КИМ")
			}
			return err
		}
	}

	return nil
}

// ListTaskOptions возвращает варианты ответа задания.
func (s *Service) ListTaskOptions(ctx context.Context, taskID uuid.UUID) ([]TaskOption, error) {
	return s.repo.ListTaskOptions(ctx, s.db, taskID)
}
