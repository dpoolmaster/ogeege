package admin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/content"
	"oge-ege/internal/shared/markdown"
)

// theoryBatchRunState — изменяемое состояние пакетного запуска под мьютексом сервиса.
type theoryBatchRunState struct {
	topicID    uuid.UUID
	actor      Actor
	regenerate bool
	status     TheoryBatchStatus
	errText    string
	startedAt  time.Time
	updatedAt  time.Time
	items      []*theoryBatchItemState
}

type theoryBatchItemState struct {
	topicID    uuid.UUID
	title      string
	code       string
	orderIndex int
	status     TheoryBatchItemStatus
	errText    string
	versionID  *uuid.UUID
}

// StartSubtopicsTheoryGeneration запускает фоновую последовательную генерацию
// теории для подтем крупной темы. В обычном режиме обрабатываются только
// подтемы без теории, в режиме перегенерации — все подтемы.
func (s *Service) StartSubtopicsTheoryGeneration(ctx context.Context, actor Actor, topicID uuid.UUID, regenerate bool) (*TheoryBatchRun, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}
	if s.text == nil {
		return nil, errors.New("генерация текста не настроена")
	}

	topic, err := s.content.GetTopic(ctx, topicID)
	if err != nil {
		return nil, err
	}
	if topic.NodeType != content.NodeTopic {
		return nil, &content.ValidationError{
			Field: "topic_id", Message: "пакетная генерация теории доступна только для крупной темы",
		}
	}

	exam, err := s.content.GetExam(ctx, topic.ExamID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(exam.TheoryPromptFile) == "" {
		return nil, content.ErrTheoryGenerationUnavailable
	}

	subtopics, err := s.content.ListSubtopics(ctx, topicID)
	if err != nil {
		return nil, err
	}
	if len(subtopics) == 0 {
		return nil, &content.ValidationError{
			Field: "topic_id", Message: "у крупной темы нет подтем для генерации теории",
		}
	}

	hasPending := false
	items := make([]*theoryBatchItemState, 0, len(subtopics))
	for _, subtopic := range subtopics {
		status := TheoryBatchItemPending
		if !regenerate && subtopic.HasTheory {
			status = TheoryBatchItemSkipped
		} else {
			hasPending = true
		}
		items = append(items, &theoryBatchItemState{
			topicID: subtopic.ID, title: subtopic.Title, code: subtopic.Code,
			orderIndex: subtopic.OrderIndex, status: status,
		})
	}
	if !regenerate && !hasPending {
		return nil, &content.ValidationError{
			Field: "topic_id", Message: "генерировать нечего: у всех подтем уже есть теория",
		}
	}

	now := s.clock.Now()
	run := &theoryBatchRunState{
		topicID: topicID, actor: actor, regenerate: regenerate, status: TheoryBatchRunning,
		startedAt: now, updatedAt: now, items: items,
	}

	s.theoryBatchMu.Lock()
	if s.theoryBatches == nil {
		s.theoryBatches = make(map[uuid.UUID]*theoryBatchRunState)
	}
	if existing, ok := s.theoryBatches[topicID]; ok && existing.status == TheoryBatchRunning {
		s.theoryBatchMu.Unlock()
		return nil, fmt.Errorf("пакетная генерация теории подтем уже выполняется: %w", content.ErrConflict)
	}
	s.theoryBatches[topicID] = run
	snapshot := snapshotTheoryBatchRun(run)
	s.theoryBatchMu.Unlock()

	// Отмена HTTP-запроса или закрытие окна не должны прерывать пакет:
	// результаты сохраняются в БД по каждой подтеме.
	go s.runTheoryBatch(context.WithoutCancel(ctx), run)

	return snapshot, nil
}

// SubtopicsTheoryStatus возвращает подтемы крупной темы с признаком теории
// и текущий или последний прогресс пакетной генерации из памяти.
func (s *Service) SubtopicsTheoryStatus(ctx context.Context, actor Actor, topicID uuid.UUID) (*SubtopicsTheoryStatusView, error) {
	if err := requireContent(actor); err != nil {
		return nil, err
	}

	topic, err := s.content.GetTopic(ctx, topicID)
	if err != nil {
		return nil, err
	}
	if topic.NodeType != content.NodeTopic {
		return nil, &content.ValidationError{
			Field: "topic_id", Message: "список подтем доступен только для крупной темы",
		}
	}

	subtopics, err := s.content.ListSubtopics(ctx, topicID)
	if err != nil {
		return nil, err
	}
	view := &SubtopicsTheoryStatusView{
		TopicID:   topicID,
		Subtopics: make([]SubtopicTheoryState, 0, len(subtopics)),
	}
	for _, subtopic := range subtopics {
		view.Subtopics = append(view.Subtopics, SubtopicTheoryState{
			TopicID: subtopic.ID, Title: subtopic.Title, Code: subtopic.Code,
			OrderIndex: subtopic.OrderIndex, HasTheory: subtopic.HasTheory,
		})
		view.Summary.Total++
		if subtopic.HasTheory {
			view.Summary.WithTheory++
		} else {
			view.Summary.WithoutTheory++
		}
	}

	s.theoryBatchMu.Lock()
	if run, ok := s.theoryBatches[topicID]; ok {
		view.Run = snapshotTheoryBatchRun(run)
	}
	s.theoryBatchMu.Unlock()

	return view, nil
}

func (s *Service) runTheoryBatch(ctx context.Context, run *theoryBatchRunState) {
	for {
		item := s.nextTheoryBatchItem(run.topicID)
		if item == nil {
			break
		}

		s.updateTheoryBatchItem(run.topicID, item.topicID, func(state *theoryBatchItemState) {
			state.status = TheoryBatchItemRunning
			state.errText = ""
			state.versionID = nil
		})

		versionID, err := s.processTheoryBatchItem(ctx, run.actor, item, run.regenerate)
		if err != nil {
			if isTheoryBatchSystemError(err) {
				s.failTheoryBatch(run.topicID, item.topicID, err)
				return
			}
			s.updateTheoryBatchItem(run.topicID, item.topicID, func(state *theoryBatchItemState) {
				state.status = TheoryBatchItemError
				state.errText = err.Error()
			})
			continue
		}

		s.updateTheoryBatchItem(run.topicID, item.topicID, func(state *theoryBatchItemState) {
			state.status = TheoryBatchItemDone
			state.errText = ""
			state.versionID = versionID
		})
	}

	s.finishTheoryBatch(run.topicID)
}

func (s *Service) processTheoryBatchItem(ctx context.Context, actor Actor, item *theoryBatchItemState, regenerate bool) (*uuid.UUID, error) {
	prompt, err := s.content.BuildTheoryPrompt(ctx, item.topicID)
	if err != nil {
		return nil, err
	}
	if prompt == nil || strings.TrimSpace(prompt.Text) == "" {
		return nil, errors.New("промпт генерации теории пуст")
	}

	result, err := s.text.GenerateText(ctx, prompt.Text, actor.ID)
	if err != nil {
		return nil, err
	}
	if result == nil || strings.TrimSpace(result.Content) == "" {
		return nil, errors.New("модель вернула пустой ответ")
	}

	topicID := item.topicID
	s.recordAudit(ctx, actor, "generate_theory", "topic", &topicID, nil, promptAudit{
		PromptFile: prompt.PromptFile, Model: result.Model,
	})

	updatedBy := actor.ID
	input := content.TheoryInput{
		TopicID: item.topicID, ContentMD: markdown.NormalizeLaTeX(result.Content), UpdatedBy: &updatedBy,
	}
	var theory *content.Theory
	if regenerate {
		versions, listErr := s.content.ListTheoryVersions(ctx, item.topicID)
		if listErr != nil {
			return nil, fmt.Errorf("получить версии теории подтемы: %w", listErr)
		}
		if len(versions) > 0 && versions[0].Status == content.StatusDraft {
			theory, err = s.UpdateTheory(ctx, actor, versions[0].ID, input)
		} else {
			theory, err = s.CreateTheoryVersion(ctx, actor, input)
		}
	} else {
		theory, err = s.CreateTheoryVersion(ctx, actor, input)
	}
	if err != nil {
		return nil, err
	}
	versionID := theory.ID

	return &versionID, nil
}

func isTheoryBatchSystemError(err error) bool {
	return errors.Is(err, ai.ErrDisabled) || errors.Is(err, ai.ErrBudgetExhausted)
}

func (s *Service) nextTheoryBatchItem(topicID uuid.UUID) *theoryBatchItemState {
	s.theoryBatchMu.Lock()
	defer s.theoryBatchMu.Unlock()

	run, ok := s.theoryBatches[topicID]
	if !ok {
		return nil
	}
	for _, item := range run.items {
		if item.status != TheoryBatchItemPending {
			continue
		}
		copyItem := *item

		return &copyItem
	}

	return nil
}

func (s *Service) updateTheoryBatchItem(topicID, itemID uuid.UUID, mutate func(*theoryBatchItemState)) {
	s.theoryBatchMu.Lock()
	defer s.theoryBatchMu.Unlock()

	run, ok := s.theoryBatches[topicID]
	if !ok {
		return
	}
	for _, item := range run.items {
		if item.topicID != itemID {
			continue
		}
		mutate(item)
		run.updatedAt = s.clock.Now()

		return
	}
}

func (s *Service) failTheoryBatch(topicID, itemID uuid.UUID, cause error) {
	s.theoryBatchMu.Lock()
	defer s.theoryBatchMu.Unlock()

	run, ok := s.theoryBatches[topicID]
	if !ok {
		return
	}
	for _, item := range run.items {
		if item.topicID == itemID {
			item.status = TheoryBatchItemError
			item.errText = cause.Error()
			break
		}
	}
	run.status = TheoryBatchFailed
	run.errText = cause.Error()
	run.updatedAt = s.clock.Now()
}

func (s *Service) finishTheoryBatch(topicID uuid.UUID) {
	s.theoryBatchMu.Lock()
	defer s.theoryBatchMu.Unlock()

	run, ok := s.theoryBatches[topicID]
	if !ok {
		return
	}
	status := TheoryBatchCompleted
	for _, item := range run.items {
		if item.status == TheoryBatchItemError {
			status = TheoryBatchCompletedWithErrors
			break
		}
	}
	run.status = status
	run.updatedAt = s.clock.Now()
}

func snapshotTheoryBatchRun(run *theoryBatchRunState) *TheoryBatchRun {
	snapshot := &TheoryBatchRun{
		Status: run.status, Error: run.errText,
		StartedAt: run.startedAt, UpdatedAt: run.updatedAt,
		Items: make([]TheoryBatchItem, 0, len(run.items)),
	}
	counts := TheoryBatchCounts{Total: len(run.items)}
	for _, item := range run.items {
		copyItem := TheoryBatchItem{
			TopicID: item.topicID, Title: item.title, Code: item.code,
			OrderIndex: item.orderIndex, Status: item.status, Error: item.errText,
		}
		if item.versionID != nil {
			id := *item.versionID
			copyItem.VersionID = &id
		}
		switch item.status {
		case TheoryBatchItemPending:
			counts.Pending++
		case TheoryBatchItemRunning:
			counts.Running++
		case TheoryBatchItemDone:
			counts.Done++
		case TheoryBatchItemSkipped:
			counts.Skipped++
		case TheoryBatchItemError:
			counts.Errors++
		}
		snapshot.Items = append(snapshot.Items, copyItem)
	}
	snapshot.Counts = counts

	return snapshot
}
