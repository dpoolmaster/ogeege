package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/auth"
	"oge-ege/internal/content"
)

type batchUpdateCall struct {
	ID    uuid.UUID
	Input content.TheoryInput
}

type batchContent struct {
	ContentAdmin
	mu           sync.Mutex
	topics       map[uuid.UUID]*content.Topic
	children     map[uuid.UUID][]*content.Topic
	exams        map[uuid.UUID]*content.Exam
	promptErrors map[uuid.UUID]error
	createErrors map[uuid.UUID]error
	updateErrors map[uuid.UUID]error
	theories     map[uuid.UUID][]*content.Theory
	promptCalls  []uuid.UUID
	createCalls  []content.TheoryInput
	updateCalls  []batchUpdateCall
}

func newBatchContent() *batchContent {
	return &batchContent{
		topics:       make(map[uuid.UUID]*content.Topic),
		children:     make(map[uuid.UUID][]*content.Topic),
		exams:        make(map[uuid.UUID]*content.Exam),
		promptErrors: make(map[uuid.UUID]error),
		createErrors: make(map[uuid.UUID]error),
		updateErrors: make(map[uuid.UUID]error),
		theories:     make(map[uuid.UUID][]*content.Theory),
	}
}

func (c *batchContent) addExam(exam *content.Exam) {
	c.mu.Lock()
	defer c.mu.Unlock()
	copyExam := *exam
	c.exams[exam.ID] = &copyExam
}

func (c *batchContent) addTopic(topic *content.Topic) {
	c.mu.Lock()
	defer c.mu.Unlock()
	copyTopic := *topic
	c.topics[topic.ID] = &copyTopic
}

func (c *batchContent) addSubtopic(parentID uuid.UUID, code, title string, order int, hasTheory bool) uuid.UUID {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := uuid.Must(uuid.NewV7())
	parent := parentID
	topic := &content.Topic{
		ID: id, ParentID: &parent, Code: code, Title: title, OrderIndex: order,
		NodeType: content.NodeSubtopic,
	}
	c.topics[id] = topic
	c.children[parentID] = append(c.children[parentID], topic)
	if hasTheory {
		c.theories[id] = []*content.Theory{{
			ID: uuid.Must(uuid.NewV7()), TopicID: id, ContentMD: "существующая теория",
			Version: 1, Status: content.StatusPublished,
		}}
	}

	return id
}

func (c *batchContent) GetTopic(_ context.Context, id uuid.UUID) (*content.Topic, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	topic, ok := c.topics[id]
	if !ok {
		return nil, content.ErrNotFound
	}
	copyTopic := *topic

	return &copyTopic, nil
}

func (c *batchContent) GetExam(_ context.Context, id uuid.UUID) (*content.Exam, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	exam, ok := c.exams[id]
	if !ok {
		return nil, content.ErrNotFound
	}
	copyExam := *exam

	return &copyExam, nil
}

func (c *batchContent) ListSubtopics(_ context.Context, parentID uuid.UUID) ([]content.Topic, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	items := c.children[parentID]
	result := make([]content.Topic, 0, len(items))
	for _, topic := range items {
		copyTopic := *topic
		copyTopic.HasTheory = len(c.theories[topic.ID]) > 0
		result = append(result, copyTopic)
	}

	return result, nil
}

func (c *batchContent) BuildTheoryPrompt(_ context.Context, topicID uuid.UUID) (*content.TheoryPrompt, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.promptCalls = append(c.promptCalls, topicID)
	if err := c.promptErrors[topicID]; err != nil {
		return nil, err
	}
	title := ""
	if topic, ok := c.topics[topicID]; ok {
		title = topic.Title
	}

	return &content.TheoryPrompt{
		TopicID: topicID, PromptFile: "prompts/theory-generator.md", Text: "промпт: " + title,
	}, nil
}

func (c *batchContent) addTheory(topicID uuid.UUID, status content.Status, contentMD string) content.Theory {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Date(2026, time.November, 26, 12, 0, 0, 0, time.UTC)
	theory := &content.Theory{
		ID: uuid.Must(uuid.NewV7()), TopicID: topicID, ContentMD: contentMD,
		Version: len(c.theories[topicID]) + 1, Status: status,
		CreatedAt: now, UpdatedAt: now,
	}
	c.theories[topicID] = append(c.theories[topicID], theory)

	return *theory
}

func (c *batchContent) ListTheoryVersions(_ context.Context, topicID uuid.UUID) ([]content.Theory, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	versions := c.theories[topicID]
	result := make([]content.Theory, 0, len(versions))
	for index := len(versions) - 1; index >= 0; index-- {
		result = append(result, *versions[index])
	}

	return result, nil
}

func (c *batchContent) GetTheory(_ context.Context, id uuid.UUID) (*content.Theory, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, versions := range c.theories {
		for _, theory := range versions {
			if theory.ID == id {
				copyTheory := *theory

				return &copyTheory, nil
			}
		}
	}

	return nil, content.ErrNotFound
}

func (c *batchContent) CreateTheoryVersion(_ context.Context, in content.TheoryInput) (*content.Theory, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.createCalls = append(c.createCalls, in)
	if err := c.createErrors[in.TopicID]; err != nil {
		return nil, err
	}
	version := len(c.theories[in.TopicID]) + 1
	now := time.Date(2026, time.November, 26, 12, 0, 0, 0, time.UTC)
	theory := &content.Theory{
		ID: uuid.Must(uuid.NewV7()), TopicID: in.TopicID, ContentMD: in.ContentMD,
		Version: version, Status: content.StatusDraft, UpdatedBy: in.UpdatedBy,
		CreatedAt: now, UpdatedAt: now,
	}
	c.theories[in.TopicID] = append(c.theories[in.TopicID], theory)
	copyTheory := *theory

	return &copyTheory, nil
}

func (c *batchContent) UpdateTheory(_ context.Context, id uuid.UUID, in content.TheoryInput) (*content.Theory, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.updateErrors[in.TopicID]; err != nil {
		return nil, err
	}
	for _, versions := range c.theories {
		for _, theory := range versions {
			if theory.ID != id {
				continue
			}
			if theory.Status != content.StatusDraft {
				return nil, fmt.Errorf("изменить опубликованную версию теории: %w", content.ErrConflict)
			}
			c.updateCalls = append(c.updateCalls, batchUpdateCall{ID: id, Input: in})
			now := time.Date(2026, time.November, 26, 12, 5, 0, 0, time.UTC)
			theory.ContentMD = in.ContentMD
			theory.UpdatedBy = in.UpdatedBy
			theory.UpdatedAt = now
			copyTheory := *theory

			return &copyTheory, nil
		}
	}

	return nil, content.ErrNotFound
}

func (c *batchContent) setPromptError(topicID uuid.UUID, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.promptErrors[topicID] = err
}

func (c *batchContent) setCreateError(topicID uuid.UUID, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.createErrors[topicID] = err
}

func (c *batchContent) setUpdateError(topicID uuid.UUID, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.updateErrors[topicID] = err
}

func (c *batchContent) snapshotCreateCalls() []content.TheoryInput {
	c.mu.Lock()
	defer c.mu.Unlock()

	return append([]content.TheoryInput{}, c.createCalls...)
}

func (c *batchContent) snapshotUpdateCalls() []batchUpdateCall {
	c.mu.Lock()
	defer c.mu.Unlock()

	return append([]batchUpdateCall{}, c.updateCalls...)
}

func (c *batchContent) theoriesFor(topicID uuid.UUID) []content.Theory {
	c.mu.Lock()
	defer c.mu.Unlock()
	result := make([]content.Theory, 0, len(c.theories[topicID]))
	for _, theory := range c.theories[topicID] {
		result = append(result, *theory)
	}

	return result
}

type batchGenerator struct {
	mu      sync.Mutex
	prompts []string
	userIDs []uuid.UUID
	handler func(call int, prompt string) (*ai.GenerateTextResult, error)
}

func (g *batchGenerator) GenerateText(_ context.Context, operation, prompt string, userID uuid.UUID) (*ai.GenerateTextResult, error) {
	g.mu.Lock()
	call := len(g.prompts) + 1
	g.prompts = append(g.prompts, prompt)
	g.userIDs = append(g.userIDs, userID)
	handler := g.handler
	g.mu.Unlock()

	if handler != nil {
		return handler(call, prompt)
	}

	return &ai.GenerateTextResult{Content: "Черновик: " + prompt, Model: "test-model"}, nil
}

func (g *batchGenerator) snapshot() ([]string, []uuid.UUID) {
	g.mu.Lock()
	defer g.mu.Unlock()

	return append([]string{}, g.prompts...), append([]uuid.UUID{}, g.userIDs...)
}

func batchFixture(examPrompt string) (*batchContent, uuid.UUID, uuid.UUID) {
	contentAdmin := newBatchContent()
	examID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	contentAdmin.addExam(&content.Exam{
		ID: examID, Code: "oge_math", Title: "ОГЭ", TheoryPromptFile: examPrompt,
	})
	contentAdmin.addTopic(&content.Topic{
		ID: topicID, ExamID: examID, Code: "fractions", Title: "Дроби", NodeType: content.NodeTopic,
	})

	return contentAdmin, examID, topicID
}

func waitForBatchRun(t *testing.T, service *Service, actor Actor, topicID uuid.UUID, ready func(*TheoryBatchRun) bool) *TheoryBatchRun {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		view, err := service.SubtopicsTheoryStatus(context.Background(), actor, topicID)
		if err != nil {
			t.Fatalf("получить статус: %v", err)
		}
		if view.Run != nil && ready(view.Run) {
			return view.Run
		}
		if time.Now().After(deadline) {
			t.Fatalf("не дождались состояния пакета: %+v", view.Run)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitForBatchFinished(t *testing.T, service *Service, actor Actor, topicID uuid.UUID) *TheoryBatchRun {
	t.Helper()

	return waitForBatchRun(t, service, actor, topicID, func(run *TheoryBatchRun) bool {
		return run.Status != TheoryBatchRunning
	})
}

func TestSubtopicsTheoryStartValidation(t *testing.T) {
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	t.Run("недостаточно прав", func(t *testing.T) {
		for _, role := range []auth.Role{auth.RoleStudent, auth.RoleParent} {
			contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
			service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
			service.SetTextGenerator(&batchGenerator{})
			restricted := Actor{ID: uuid.Must(uuid.NewV7()), Role: role}

			if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), restricted, topicID, false); !errors.Is(err, ErrForbidden) {
				t.Fatalf("запуск ролью %s: ошибка = %v, ожидалась ErrForbidden", role, err)
			}
			if _, err := service.SubtopicsTheoryStatus(context.Background(), restricted, topicID); !errors.Is(err, ErrForbidden) {
				t.Fatalf("статус ролью %s: ошибка = %v, ожидалась ErrForbidden", role, err)
			}
		}
	})

	t.Run("генератор не настроен", func(t *testing.T) {
		contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
		contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, false)
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})

		if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, false); err == nil {
			t.Fatal("ожидалась ошибка отсутствия генератора")
		}
	})

	t.Run("узел не крупная тема", func(t *testing.T) {
		contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
		contentAdmin.mu.Lock()
		contentAdmin.topics[topicID].NodeType = content.NodeSection
		contentAdmin.mu.Unlock()
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(&batchGenerator{})

		_, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, false)
		var validation *content.ValidationError
		if !errors.As(err, &validation) || validation.Field != "topic_id" {
			t.Fatalf("ошибка = %v, ожидалась ошибка валидации topic_id", err)
		}
		_, err = service.SubtopicsTheoryStatus(context.Background(), actor, topicID)
		if !errors.As(err, &validation) || validation.Field != "topic_id" {
			t.Fatalf("ошибка статуса = %v, ожидалась ошибка валидации topic_id", err)
		}
	})

	t.Run("нет файла промпта трека", func(t *testing.T) {
		contentAdmin, _, topicID := batchFixture("")
		contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, false)
		generator := &batchGenerator{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(generator)

		if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, false); !errors.Is(err, content.ErrTheoryGenerationUnavailable) {
			t.Fatalf("ошибка = %v, ожидалась ErrTheoryGenerationUnavailable", err)
		}
		if prompts, _ := generator.snapshot(); len(prompts) != 0 {
			t.Fatalf("модель вызвана при отсутствии файла промпта: %v", prompts)
		}
	})

	t.Run("нет подтем", func(t *testing.T) {
		contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(&batchGenerator{})

		_, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, false)
		var validation *content.ValidationError
		if !errors.As(err, &validation) || validation.Field != "topic_id" || !strings.Contains(validation.Message, "нет подтем") {
			t.Fatalf("ошибка = %v, ожидалась ошибка отсутствия подтем", err)
		}
	})

	t.Run("все подтемы уже с теорией", func(t *testing.T) {
		contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
		contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, true)
		contentAdmin.addSubtopic(topicID, "fractions.decimal", "Десятичные дроби", 2, true)
		generator := &batchGenerator{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(generator)

		_, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, false)
		var validation *content.ValidationError
		if !errors.As(err, &validation) || validation.Field != "topic_id" || !strings.Contains(validation.Message, "генерировать нечего") {
			t.Fatalf("ошибка = %v, ожидалась ошибка «генерировать нечего»", err)
		}
		if prompts, _ := generator.snapshot(); len(prompts) != 0 {
			t.Fatalf("модель вызвана без незаполненных подтем: %v", prompts)
		}
	})
}

func TestSubtopicsTheoryRegenerationStart(t *testing.T) {
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	t.Run("все подтемы уже с теорией запускаются повторно", func(t *testing.T) {
		contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
		contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, true)
		contentAdmin.addSubtopic(topicID, "fractions.decimal", "Десятичные дроби", 2, true)
		generator := &batchGenerator{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(generator)

		run, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, true)
		if err != nil {
			t.Fatalf("запуск перегенерации: %v", err)
		}
		if run.Status != TheoryBatchRunning || run.Counts.Total != 2 || run.Counts.Pending != 2 || run.Counts.Skipped != 0 {
			t.Fatalf("ответ запуска = %+v", run)
		}
		final := waitForBatchFinished(t, service, actor, topicID)
		if final.Status != TheoryBatchCompleted || final.Counts.Done != 2 || final.Counts.Skipped != 0 {
			t.Fatalf("итоговый статус = %+v", final)
		}
		if prompts, _ := generator.snapshot(); len(prompts) != 2 {
			t.Fatalf("вызовов модели = %d, ожидалось 2", len(prompts))
		}
	})

	t.Run("без подтем перегенерация отклоняется", func(t *testing.T) {
		contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
		generator := &batchGenerator{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(generator)

		_, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, true)
		var validation *content.ValidationError
		if !errors.As(err, &validation) || validation.Field != "topic_id" || !strings.Contains(validation.Message, "нет подтем") {
			t.Fatalf("ошибка = %v, ожидалась ошибка отсутствия подтем", err)
		}
		if prompts, _ := generator.snapshot(); len(prompts) != 0 {
			t.Fatalf("модель вызвана без подтем: %v", prompts)
		}
	})

	t.Run("проверки роли и файла промпта сохраняются", func(t *testing.T) {
		contentAdmin, _, topicID := batchFixture("")
		contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, true)
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(&batchGenerator{})

		if _, err := service.StartSubtopicsTheoryGeneration(context.Background(),
			Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleStudent}, topicID, true); !errors.Is(err, ErrForbidden) {
			t.Fatalf("перегенерация учеником: ошибка = %v, ожидалась ErrForbidden", err)
		}
		if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, true); !errors.Is(err, content.ErrTheoryGenerationUnavailable) {
			t.Fatalf("перегенерация без промпта: ошибка = %v, ожидалась ErrTheoryGenerationUnavailable", err)
		}
	})
}

func TestSubtopicsTheoryRegenerationStartConflict(t *testing.T) {
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
	contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
	contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, true)
	contentAdmin.addSubtopic(topicID, "fractions.decimal", "Десятичные дроби", 2, false)

	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseBatch := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseBatch)
	generator := &batchGenerator{handler: func(_ int, _ string) (*ai.GenerateTextResult, error) {
		<-release

		return &ai.GenerateTextResult{Content: "Черновик", Model: "test-model"}, nil
	}}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	service.SetTextGenerator(generator)

	if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, true); err != nil {
		t.Fatalf("первый запуск перегенерации: %v", err)
	}
	if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, false); !errors.Is(err, content.ErrConflict) {
		t.Fatalf("обычный запуск во время перегенерации: ошибка = %v, ожидался конфликт", err)
	}
	releaseBatch()
	waitForBatchFinished(t, service, actor, topicID)
}

func TestSubtopicsTheoryRegenerationSavesByLatestVersion(t *testing.T) {
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
	type seed struct {
		status content.Status
		text   string
	}
	tests := []struct {
		name        string
		seeds       []seed
		wantUpdate  bool
		wantVersion int
	}{
		{
			name: "последняя версия черновик",
			seeds: []seed{
				{status: content.StatusPublished, text: "опубликованная версия"},
				{status: content.StatusDraft, text: "старый черновик"},
			},
			wantUpdate: true,
		},
		{
			name: "последняя версия опубликована",
			seeds: []seed{
				{status: content.StatusDraft, text: "старый черновик под опубликованной"},
				{status: content.StatusPublished, text: "опубликованная версия"},
			},
			wantVersion: 3,
		},
		{
			name: "последняя версия архивная",
			seeds: []seed{
				{status: content.StatusDraft, text: "старый черновик"},
				{status: content.StatusPublished, text: "опубликованная версия"},
				{status: content.StatusArchived, text: "архивная версия"},
			},
			wantVersion: 4,
		},
		{
			name:        "версий нет",
			wantVersion: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
			subtopicID := contentAdmin.addSubtopic(topicID, "fractions.common", "Подтема", 1, false)
			seeds := make([]content.Theory, 0, len(tt.seeds))
			for _, item := range tt.seeds {
				seeds = append(seeds, contentAdmin.addTheory(subtopicID, item.status, item.text))
			}
			repo := &fakeAuditRepo{}
			generator := &batchGenerator{}
			service := newAdminService(contentAdmin, newFakeUsers(), repo)
			service.SetTextGenerator(generator)

			if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, true); err != nil {
				t.Fatalf("запуск перегенерации: %v", err)
			}
			final := waitForBatchFinished(t, service, actor, topicID)
			if final.Status != TheoryBatchCompleted || final.Counts.Total != 1 || final.Counts.Done != 1 {
				t.Fatalf("итоговый статус = %+v", final)
			}
			if final.Items[0].VersionID == nil {
				t.Fatalf("элемент прогресса без версии = %+v", final.Items[0])
			}
			wantContent := "Черновик: промпт: Подтема"

			saved := contentAdmin.theoriesFor(subtopicID)
			if tt.wantUpdate {
				if len(saved) != len(seeds) {
					t.Fatalf("версий теории = %d, ожидалось %d", len(saved), len(seeds))
				}
				updateCalls := contentAdmin.snapshotUpdateCalls()
				if len(updateCalls) != 1 || len(contentAdmin.snapshotCreateCalls()) != 0 {
					t.Fatalf("обновлений = %+v, созданий = %+v", updateCalls, contentAdmin.snapshotCreateCalls())
				}
				latestSeed := seeds[len(seeds)-1]
				if updateCalls[0].ID != latestSeed.ID || updateCalls[0].Input.TopicID != subtopicID {
					t.Fatalf("вызов обновления = %+v", updateCalls[0])
				}
				if updateCalls[0].Input.UpdatedBy == nil || *updateCalls[0].Input.UpdatedBy != actor.ID ||
					updateCalls[0].Input.ContentMD != wantContent {
					t.Fatalf("данные обновления = %+v", updateCalls[0].Input)
				}
				for index, seedTheory := range seeds[:len(seeds)-1] {
					if saved[index].ID != seedTheory.ID || saved[index].Version != seedTheory.Version ||
						saved[index].Status != seedTheory.Status || saved[index].ContentMD != seedTheory.ContentMD {
						t.Fatalf("старая версия %d изменилась: было %+v, стало %+v", index, seedTheory, saved[index])
					}
				}
				updated := saved[len(saved)-1]
				if updated.ID != latestSeed.ID || updated.Version != latestSeed.Version ||
					updated.Status != content.StatusDraft || updated.ContentMD != wantContent ||
					updated.UpdatedBy == nil || *updated.UpdatedBy != actor.ID {
					t.Fatalf("обновлённый черновик = %+v", updated)
				}
				if *final.Items[0].VersionID != latestSeed.ID {
					t.Fatalf("версия в прогрессе = %s, ожидалась %s", *final.Items[0].VersionID, latestSeed.ID)
				}
				assertTheoryBatchAudit(t, repo, actor, subtopicID, "update", latestSeed.ID)
			} else {
				if len(saved) != len(seeds)+1 {
					t.Fatalf("версий теории = %d, ожидалось %d", len(saved), len(seeds)+1)
				}
				createCalls := contentAdmin.snapshotCreateCalls()
				if len(createCalls) != 1 || len(contentAdmin.snapshotUpdateCalls()) != 0 {
					t.Fatalf("созданий = %+v, обновлений = %+v", createCalls, contentAdmin.snapshotUpdateCalls())
				}
				if createCalls[0].TopicID != subtopicID || createCalls[0].ContentMD != wantContent ||
					createCalls[0].UpdatedBy == nil || *createCalls[0].UpdatedBy != actor.ID {
					t.Fatalf("данные создания = %+v", createCalls[0])
				}
				for index, seedTheory := range seeds {
					if saved[index].ID != seedTheory.ID || saved[index].Version != seedTheory.Version ||
						saved[index].Status != seedTheory.Status || saved[index].ContentMD != seedTheory.ContentMD {
						t.Fatalf("существующая версия %d изменилась: было %+v, стало %+v", index, seedTheory, saved[index])
					}
				}
				created := saved[len(saved)-1]
				if created.Version != tt.wantVersion || created.Status != content.StatusDraft ||
					created.ContentMD != wantContent || created.UpdatedBy == nil || *created.UpdatedBy != actor.ID {
					t.Fatalf("новый черновик = %+v", created)
				}
				if *final.Items[0].VersionID != created.ID {
					t.Fatalf("версия в прогрессе = %s, ожидалась %s", *final.Items[0].VersionID, created.ID)
				}
				assertTheoryBatchAudit(t, repo, actor, subtopicID, "create", created.ID)
			}
		})
	}
}

func assertTheoryBatchAudit(t *testing.T, repo *fakeAuditRepo, actor Actor, topicID uuid.UUID, saveAction string, versionID uuid.UUID) {
	t.Helper()
	if len(repo.entries) != 2 {
		t.Fatalf("записей аудита = %d, ожидалось 2: %+v", len(repo.entries), repo.entries)
	}
	generateEntry := repo.entries[0]
	if generateEntry.Action != "generate_theory" || generateEntry.Entity != "topic" ||
		generateEntry.EntityID == nil || *generateEntry.EntityID != topicID ||
		generateEntry.ActorID != actor.ID || generateEntry.ActorRole != string(actor.Role) {
		t.Fatalf("аудит генерации = %+v", generateEntry)
	}
	saveEntry := repo.entries[1]
	if saveEntry.Action != saveAction || saveEntry.Entity != "theory" ||
		saveEntry.EntityID == nil || *saveEntry.EntityID != versionID ||
		saveEntry.ActorID != actor.ID || saveEntry.ActorRole != string(actor.Role) {
		t.Fatalf("аудит сохранения = %+v", saveEntry)
	}
}

func TestSubtopicsTheoryRegenerationItemErrorsDoNotChangeDraft(t *testing.T) {
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
	tests := []struct {
		name            string
		wantErr         string
		wantGoodContent string
		prepare         func(contentAdmin *batchContent, topicID uuid.UUID) *batchGenerator
	}{
		{
			name:            "ошибка сборки промпта",
			wantErr:         "не задан целевой класс",
			wantGoodContent: "Черновик: промпт: Успешная",
			prepare: func(contentAdmin *batchContent, topicID uuid.UUID) *batchGenerator {
				contentAdmin.setPromptError(topicID, &content.ValidationError{
					Field: "target_grade", Message: "не задан целевой класс",
				})

				return &batchGenerator{}
			},
		},
		{
			name:            "пустой ответ модели",
			wantErr:         "пустой ответ",
			wantGoodContent: "Новый текст",
			prepare: func(_ *batchContent, _ uuid.UUID) *batchGenerator {
				return &batchGenerator{handler: func(_ int, prompt string) (*ai.GenerateTextResult, error) {
					if strings.Contains(prompt, "Ошибочная") {
						return &ai.GenerateTextResult{Content: "  ", Model: "test-model"}, nil
					}

					return &ai.GenerateTextResult{Content: "Новый текст", Model: "test-model"}, nil
				}}
			},
		},
		{
			name:            "ошибка сохранения",
			wantErr:         "сохранение не удалось",
			wantGoodContent: "Черновик: промпт: Успешная",
			prepare: func(contentAdmin *batchContent, topicID uuid.UUID) *batchGenerator {
				contentAdmin.setUpdateError(topicID, errors.New("сохранение не удалось"))

				return &batchGenerator{}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
			badID := contentAdmin.addSubtopic(topicID, "fractions.bad", "Ошибочная", 1, false)
			badSeed := contentAdmin.addTheory(badID, content.StatusDraft, "старый черновик")
			goodID := contentAdmin.addSubtopic(topicID, "fractions.good", "Успешная", 2, false)
			goodSeed := contentAdmin.addTheory(goodID, content.StatusDraft, "черновик второй")
			generator := tt.prepare(contentAdmin, badID)
			service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
			service.SetTextGenerator(generator)

			if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, true); err != nil {
				t.Fatalf("запуск перегенерации: %v", err)
			}
			final := waitForBatchFinished(t, service, actor, topicID)
			if final.Status != TheoryBatchCompletedWithErrors ||
				final.Counts.Total != 2 || final.Counts.Done != 1 || final.Counts.Errors != 1 {
				t.Fatalf("итоговый статус = %+v", final)
			}
			items := make(map[uuid.UUID]TheoryBatchItem, len(final.Items))
			for _, item := range final.Items {
				items[item.TopicID] = item
			}
			badItem := items[badID]
			if badItem.Status != TheoryBatchItemError ||
				!strings.Contains(strings.ToLower(badItem.Error), strings.ToLower(tt.wantErr)) ||
				badItem.VersionID != nil {
				t.Fatalf("ошибочная подтема = %+v, ожидалась ошибка %q", badItem, tt.wantErr)
			}
			goodItem := items[goodID]
			if goodItem.Status != TheoryBatchItemDone || goodItem.VersionID == nil || *goodItem.VersionID != goodSeed.ID {
				t.Fatalf("успешная подтема = %+v", goodItem)
			}

			badSaved := contentAdmin.theoriesFor(badID)
			if len(badSaved) != 1 || badSaved[0].ID != badSeed.ID || badSaved[0].Version != badSeed.Version ||
				badSaved[0].Status != content.StatusDraft || badSaved[0].ContentMD != "старый черновик" {
				t.Fatalf("черновик ошибочной подтемы изменился: было %+v, стало %+v", badSeed, badSaved)
			}
			updateCalls := contentAdmin.snapshotUpdateCalls()
			if len(updateCalls) != 1 || updateCalls[0].ID != goodSeed.ID {
				t.Fatalf("обновления = %+v, ожидалось только обновление успешной подтемы", updateCalls)
			}
			goodSaved := contentAdmin.theoriesFor(goodID)
			if len(goodSaved) != 1 || goodSaved[0].ID != goodSeed.ID ||
				goodSaved[0].ContentMD != tt.wantGoodContent {
				t.Fatalf("черновик успешной подтемы = %+v", goodSaved)
			}
		})
	}
}

func TestSubtopicsTheoryRegenerationSystemAIErrorStopsBatch(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{name: "AI отключён", err: ai.ErrDisabled},
		{name: "бюджет исчерпан", err: fmt.Errorf("вызов модели: %w", ai.ErrBudgetExhausted)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
			contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
			firstID := contentAdmin.addSubtopic(topicID, "fractions.one", "Первая", 1, false)
			firstSeed := contentAdmin.addTheory(firstID, content.StatusDraft, "старый черновик первой")
			secondID := contentAdmin.addSubtopic(topicID, "fractions.two", "Вторая", 2, false)
			secondSeed := contentAdmin.addTheory(secondID, content.StatusDraft, "старый черновик второй")
			thirdID := contentAdmin.addSubtopic(topicID, "fractions.three", "Третья", 3, false)
			thirdSeed := contentAdmin.addTheory(thirdID, content.StatusDraft, "старый черновик третьей")

			generator := &batchGenerator{handler: func(call int, _ string) (*ai.GenerateTextResult, error) {
				if call == 1 {
					return &ai.GenerateTextResult{Content: "Новый черновик первой", Model: "test-model"}, nil
				}

				return nil, tt.err
			}}
			service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
			service.SetTextGenerator(generator)

			if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, true); err != nil {
				t.Fatalf("запуск перегенерации: %v", err)
			}
			final := waitForBatchFinished(t, service, actor, topicID)
			if final.Status != TheoryBatchFailed || !strings.Contains(final.Error, tt.err.Error()) {
				t.Fatalf("итоговый статус = %q, ошибка = %q", final.Status, final.Error)
			}
			if final.Counts.Total != 3 || final.Counts.Done != 1 || final.Counts.Errors != 1 || final.Counts.Pending != 1 {
				t.Fatalf("счётчики = %+v", final.Counts)
			}
			if final.Items[0].TopicID != firstID || final.Items[0].Status != TheoryBatchItemDone ||
				final.Items[1].TopicID != secondID || final.Items[1].Status != TheoryBatchItemError ||
				final.Items[2].TopicID != thirdID || final.Items[2].Status != TheoryBatchItemPending {
				t.Fatalf("элементы прогресса = %+v", final.Items)
			}

			firstSaved := contentAdmin.theoriesFor(firstID)
			if len(firstSaved) != 1 || firstSaved[0].ID != firstSeed.ID ||
				firstSaved[0].ContentMD != "Новый черновик первой" {
				t.Fatalf("первая подтема = %+v", firstSaved)
			}
			for _, seed := range []content.Theory{secondSeed, thirdSeed} {
				saved := contentAdmin.theoriesFor(seed.TopicID)
				if len(saved) != 1 || saved[0].ID != seed.ID || saved[0].ContentMD != seed.ContentMD {
					t.Fatalf("необработанная подтема изменилась: было %+v, стало %+v", seed, saved)
				}
			}
		})
	}
}

func TestSubtopicsTheoryRegenerationRepeatProcessesAll(t *testing.T) {
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
	contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
	flakyID := contentAdmin.addSubtopic(topicID, "fractions.flaky", "Нестабильная", 1, false)
	flakySeed := contentAdmin.addTheory(flakyID, content.StatusDraft, "старый черновик нестабильной")
	stableID := contentAdmin.addSubtopic(topicID, "fractions.stable", "Стабильная", 2, false)
	stableSeed := contentAdmin.addTheory(stableID, content.StatusDraft, "старый черновик стабильной")

	var callsMu sync.Mutex
	callsByTitle := make(map[string]int)
	generator := &batchGenerator{handler: func(_ int, prompt string) (*ai.GenerateTextResult, error) {
		callsMu.Lock()
		callsByTitle[prompt]++
		call := callsByTitle[prompt]
		callsMu.Unlock()
		if strings.Contains(prompt, "Нестабильная") && call == 1 {
			return &ai.GenerateTextResult{Content: " ", Model: "test-model"}, nil
		}

		return &ai.GenerateTextResult{Content: "Новый текст: " + prompt, Model: "test-model"}, nil
	}}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	service.SetTextGenerator(generator)

	if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, true); err != nil {
		t.Fatalf("первый запуск перегенерации: %v", err)
	}
	first := waitForBatchFinished(t, service, actor, topicID)
	if first.Status != TheoryBatchCompletedWithErrors ||
		first.Counts.Total != 2 || first.Counts.Done != 1 || first.Counts.Errors != 1 {
		t.Fatalf("первый запуск = %+v", first)
	}
	flakyAfterFirst := contentAdmin.theoriesFor(flakyID)
	if len(flakyAfterFirst) != 1 || flakyAfterFirst[0].ID != flakySeed.ID ||
		flakyAfterFirst[0].ContentMD != flakySeed.ContentMD {
		t.Fatalf("черновик нестабильной после ошибки = %+v", flakyAfterFirst)
	}
	stableAfterFirst := contentAdmin.theoriesFor(stableID)
	if len(stableAfterFirst) != 1 || stableAfterFirst[0].ID != stableSeed.ID ||
		stableAfterFirst[0].ContentMD != "Новый текст: промпт: Стабильная" {
		t.Fatalf("черновик стабильной после первого запуска = %+v", stableAfterFirst)
	}

	if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, true); err != nil {
		t.Fatalf("повторный запуск перегенерации: %v", err)
	}
	second := waitForBatchFinished(t, service, actor, topicID)
	if second.Status != TheoryBatchCompleted ||
		second.Counts.Total != 2 || second.Counts.Done != 2 ||
		second.Counts.Skipped != 0 || second.Counts.Errors != 0 {
		t.Fatalf("повторный запуск = %+v", second)
	}
	if prompts, _ := generator.snapshot(); len(prompts) != 4 {
		t.Fatalf("вызовов модели = %d, ожидалось 4", len(prompts))
	}
	flakyAfterSecond := contentAdmin.theoriesFor(flakyID)
	if len(flakyAfterSecond) != 1 || flakyAfterSecond[0].ID != flakySeed.ID ||
		flakyAfterSecond[0].ContentMD != "Новый текст: промпт: Нестабильная" {
		t.Fatalf("черновик нестабильной после повтора = %+v", flakyAfterSecond)
	}
	stableAfterSecond := contentAdmin.theoriesFor(stableID)
	if len(stableAfterSecond) != 1 || stableAfterSecond[0].ID != stableSeed.ID ||
		stableAfterSecond[0].ContentMD != "Новый текст: промпт: Стабильная" {
		t.Fatalf("черновик стабильной после повтора = %+v", stableAfterSecond)
	}
}

func TestSubtopicsTheoryStartConflict(t *testing.T) {
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
	contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
	contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, false)
	contentAdmin.addSubtopic(topicID, "fractions.decimal", "Десятичные дроби", 2, false)

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseBatch := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseBatch)

	generator := &batchGenerator{handler: func(call int, _ string) (*ai.GenerateTextResult, error) {
		if call == 1 {
			started <- struct{}{}
			<-release
		}

		return &ai.GenerateTextResult{Content: "Черновик", Model: "test-model"}, nil
	}}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	service.SetTextGenerator(generator)

	first, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, false)
	if err != nil {
		t.Fatalf("запуск: %v", err)
	}
	if first.Status != TheoryBatchRunning || first.Counts.Total != 2 || first.Counts.Pending != 2 {
		t.Fatalf("ответ запуска = %+v", first)
	}

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("модель не была вызвана")
	}

	_, err = service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, false)
	if !errors.Is(err, content.ErrConflict) || !strings.Contains(err.Error(), "уже выполняется") {
		t.Fatalf("повторный запуск: ошибка = %v, ожидался конфликт", err)
	}

	view, err := service.SubtopicsTheoryStatus(context.Background(), actor, topicID)
	if err != nil {
		t.Fatalf("статус во время выполнения: %v", err)
	}
	if view.Run == nil || view.Run.Status != TheoryBatchRunning || view.Run.Items[0].Status != TheoryBatchItemRunning {
		t.Fatalf("статус во время выполнения = %+v", view.Run)
	}

	releaseBatch()
	final := waitForBatchFinished(t, service, actor, topicID)
	if final.Status != TheoryBatchCompleted {
		t.Fatalf("итоговый статус = %q, ожидался %q", final.Status, TheoryBatchCompleted)
	}
	if prompts, _ := generator.snapshot(); len(prompts) != 2 {
		t.Fatalf("вызовов модели = %d, ожидалось 2", len(prompts))
	}
}

func TestSubtopicsTheoryStatusSummaryAndMemoryLoss(t *testing.T) {
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
	contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
	contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, true)
	contentAdmin.addSubtopic(topicID, "fractions.decimal", "Десятичные дроби", 2, false)
	contentAdmin.addSubtopic(topicID, "fractions.percent", "Проценты", 3, false)
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	service.SetTextGenerator(&batchGenerator{})

	initial, err := service.SubtopicsTheoryStatus(context.Background(), actor, topicID)
	if err != nil {
		t.Fatalf("статус: %v", err)
	}
	if initial.Run != nil {
		t.Fatalf("до запуска прогресс = %+v", initial.Run)
	}
	if initial.Summary.Total != 3 || initial.Summary.WithTheory != 1 || initial.Summary.WithoutTheory != 2 {
		t.Fatalf("сводка = %+v", initial.Summary)
	}
	if len(initial.Subtopics) != 3 || !initial.Subtopics[0].HasTheory ||
		initial.Subtopics[1].HasTheory || initial.Subtopics[2].HasTheory {
		t.Fatalf("подтемы = %+v", initial.Subtopics)
	}
	if initial.Subtopics[0].Code != "fractions.common" || initial.Subtopics[1].OrderIndex != 2 {
		t.Fatalf("порядок подтем = %+v", initial.Subtopics)
	}

	if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, false); err != nil {
		t.Fatalf("запуск: %v", err)
	}
	final := waitForBatchFinished(t, service, actor, topicID)
	if final.Status != TheoryBatchCompleted {
		t.Fatalf("статус = %q", final.Status)
	}
	if final.Counts.Total != 3 || final.Counts.Done != 2 || final.Counts.Skipped != 1 || final.Counts.Errors != 0 {
		t.Fatalf("счётчики = %+v", final.Counts)
	}
	if final.Items[0].Status != TheoryBatchItemSkipped || final.Items[0].VersionID != nil {
		t.Fatalf("пропущенная подтема = %+v", final.Items[0])
	}
	for _, index := range []int{1, 2} {
		if final.Items[index].Status != TheoryBatchItemDone || final.Items[index].VersionID == nil {
			t.Fatalf("обработанная подтема %d = %+v", index, final.Items[index])
		}
	}

	// Последний завершённый запуск остаётся в памяти до следующего запуска.
	last, err := service.SubtopicsTheoryStatus(context.Background(), actor, topicID)
	if err != nil {
		t.Fatalf("статус после завершения: %v", err)
	}
	if last.Run == nil || last.Run.Status != TheoryBatchCompleted {
		t.Fatalf("последний запуск = %+v", last.Run)
	}
	if last.Summary.WithTheory != 3 || last.Summary.WithoutTheory != 0 {
		t.Fatalf("сводка после завершения = %+v", last.Summary)
	}

	// Сервер перезапущен: живого прогресса нет, но сводка читается из БД.
	restarted := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	afterRestart, err := restarted.SubtopicsTheoryStatus(context.Background(), actor, topicID)
	if err != nil {
		t.Fatalf("статус после перезапуска: %v", err)
	}
	if afterRestart.Run != nil {
		t.Fatalf("после потери памяти прогресс = %+v", afterRestart.Run)
	}
	if afterRestart.Summary.Total != 3 || afterRestart.Summary.WithTheory != 3 || afterRestart.Summary.WithoutTheory != 0 {
		t.Fatalf("сводка после перезапуска = %+v", afterRestart.Summary)
	}
}

func TestSubtopicsTheoryGenerationSequenceAndAudit(t *testing.T) {
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
	contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
	contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, true)
	secondID := contentAdmin.addSubtopic(topicID, "fractions.decimal", "Десятичные дроби", 2, false)
	thirdID := contentAdmin.addSubtopic(topicID, "fractions.percent", "Проценты", 3, false)
	repo := &fakeAuditRepo{}
	generator := &batchGenerator{}
	service := newAdminService(contentAdmin, newFakeUsers(), repo)
	service.SetTextGenerator(generator)

	if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, false); err != nil {
		t.Fatalf("запуск: %v", err)
	}
	final := waitForBatchFinished(t, service, actor, topicID)
	if final.Status != TheoryBatchCompleted {
		t.Fatalf("статус = %q, ошибка = %q", final.Status, final.Error)
	}

	prompts, userIDs := generator.snapshot()
	wantPrompts := []string{"промпт: Десятичные дроби", "промпт: Проценты"}
	if len(prompts) != len(wantPrompts) {
		t.Fatalf("промпты = %v, ожидались %v", prompts, wantPrompts)
	}
	for index, want := range wantPrompts {
		if prompts[index] != want || userIDs[index] != actor.ID {
			t.Fatalf("вызов %d: промпт = %q, userID = %s", index, prompts[index], userIDs[index])
		}
	}

	createCalls := contentAdmin.snapshotCreateCalls()
	if len(createCalls) != 2 {
		t.Fatalf("созданий версий = %d, ожидалось 2", len(createCalls))
	}
	if createCalls[0].TopicID != secondID || createCalls[1].TopicID != thirdID {
		t.Fatalf("порядок создания = %+v", createCalls)
	}
	for index, input := range createCalls {
		if input.UpdatedBy == nil || *input.UpdatedBy != actor.ID {
			t.Fatalf("актор создания %d = %v", index, input.UpdatedBy)
		}
		if !strings.Contains(input.ContentMD, "Черновик") {
			t.Fatalf("текст черновика %d = %q", index, input.ContentMD)
		}
	}

	secondTheories := contentAdmin.theoriesFor(secondID)
	thirdTheories := contentAdmin.theoriesFor(thirdID)
	if len(secondTheories) != 1 || len(thirdTheories) != 1 {
		t.Fatalf("версии теорий: вторая = %+v, третья = %+v", secondTheories, thirdTheories)
	}
	for _, theory := range []content.Theory{secondTheories[0], thirdTheories[0]} {
		if theory.Status != content.StatusDraft || theory.Version != 1 {
			t.Fatalf("черновик = %+v", theory)
		}
	}
	if final.Items[1].VersionID == nil || *final.Items[1].VersionID != secondTheories[0].ID ||
		final.Items[2].VersionID == nil || *final.Items[2].VersionID != thirdTheories[0].ID {
		t.Fatalf("идентификаторы версий в прогрессе = %+v", final.Items)
	}

	if len(repo.entries) != 4 {
		t.Fatalf("записей аудита = %d, ожидалось 4: %+v", len(repo.entries), repo.entries)
	}
	wantAudit := []struct {
		action   string
		entity   string
		entityID uuid.UUID
	}{
		{action: "generate_theory", entity: "topic", entityID: secondID},
		{action: "create", entity: "theory", entityID: secondTheories[0].ID},
		{action: "generate_theory", entity: "topic", entityID: thirdID},
		{action: "create", entity: "theory", entityID: thirdTheories[0].ID},
	}
	for index, want := range wantAudit {
		entry := repo.entries[index]
		if entry.Action != want.action || entry.Entity != want.entity ||
			entry.EntityID == nil || *entry.EntityID != want.entityID {
			t.Fatalf("аудит %d = %+v, ожидалось %+v", index, entry, want)
		}
		if entry.ActorID != actor.ID || entry.ActorRole != string(actor.Role) {
			t.Fatalf("актор аудита %d = %s/%s", index, entry.ActorID, entry.ActorRole)
		}
	}
	for _, index := range []int{0, 2} {
		after := string(repo.entries[index].After)
		if !strings.Contains(after, `"prompt_file":"prompts/theory-generator.md"`) ||
			!strings.Contains(after, `"model":"test-model"`) {
			t.Fatalf("аудит генерации %d = %s", index, after)
		}
	}
}

func TestSubtopicsTheoryGenerationNormalizesLaTeX(t *testing.T) {
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
	contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
	subtopicID := contentAdmin.addSubtopic(topicID, "fractions.percent", "Проценты", 1, false)
	generator := &batchGenerator{handler: func(int, string) (*ai.GenerateTextResult, error) {
		return &ai.GenerateTextResult{
			Content: `Скидка 50%: $50%$, $$100% = 1$$ и уже $50\%$.`,
			Model:   "test-model",
		}, nil
	}}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	service.SetTextGenerator(generator)

	if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, false); err != nil {
		t.Fatalf("запуск: %v", err)
	}
	final := waitForBatchFinished(t, service, actor, topicID)
	if final.Status != TheoryBatchCompleted {
		t.Fatalf("статус = %q, ошибка = %q", final.Status, final.Error)
	}

	want := `Скидка 50%: $50\%$, $$100\% = 1$$ и уже $50\%$.`
	createCalls := contentAdmin.snapshotCreateCalls()
	if len(createCalls) != 1 || createCalls[0].ContentMD != want {
		t.Fatalf("созданная версия = %+v, ожидался текст %q", createCalls, want)
	}
	saved := contentAdmin.theoriesFor(subtopicID)
	if len(saved) != 1 || saved[0].ContentMD != want {
		t.Fatalf("сохранённая теория = %+v", saved)
	}
}

func TestSubtopicsTheoryGenerationRetriesInvalidFormulas(t *testing.T) {
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
	contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
	subtopicID := contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, false)
	repo := &fakeAuditRepo{}
	generator := &batchGenerator{handler: func(_ int, prompt string) (*ai.GenerateTextResult, error) {
		if strings.Contains(prompt, "Исправление разметки формул") {
			return &ai.GenerateTextResult{Content: `$\frac{1}{2}$`, Model: "test-model"}, nil
		}

		return &ai.GenerateTextResult{Content: `[\frac{1}{2}]`, Model: "test-model"}, nil
	}}
	service := newAdminService(contentAdmin, newFakeUsers(), repo)
	service.SetTextGenerator(generator)

	if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, false); err != nil {
		t.Fatalf("запуск: %v", err)
	}
	final := waitForBatchFinished(t, service, actor, topicID)
	if final.Status != TheoryBatchCompleted || final.Counts.Total != 1 || final.Counts.Done != 1 || final.Counts.Errors != 0 {
		t.Fatalf("итоговый статус = %+v", final)
	}
	prompts, _ := generator.snapshot()
	if len(prompts) != 2 {
		t.Fatalf("вызовов модели = %d, ожидалось 2", len(prompts))
	}
	if !strings.Contains(prompts[1], "квадратных скобках") || !strings.Contains(prompts[1], "$...$") {
		t.Fatalf("повторный промпт = %q", prompts[1])
	}
	createCalls := contentAdmin.snapshotCreateCalls()
	if len(createCalls) != 1 || createCalls[0].TopicID != subtopicID || createCalls[0].ContentMD != `$\frac{1}{2}$` {
		t.Fatalf("создания версий = %+v", createCalls)
	}
	saved := contentAdmin.theoriesFor(subtopicID)
	if len(saved) != 1 || saved[0].Status != content.StatusDraft || saved[0].ContentMD != `$\frac{1}{2}$` {
		t.Fatalf("сохранённая теория = %+v", saved)
	}
	if len(repo.entries) != 3 {
		t.Fatalf("записей аудита = %d, ожидалось 3: %+v", len(repo.entries), repo.entries)
	}
	for index := 0; index < 2; index++ {
		entry := repo.entries[index]
		if entry.Action != "generate_theory" || entry.EntityID == nil || *entry.EntityID != subtopicID || entry.ActorID != actor.ID {
			t.Fatalf("аудит попытки %d = %+v", index, entry)
		}
	}
	if repo.entries[2].Action != "create" || repo.entries[2].Entity != "theory" {
		t.Fatalf("аудит сохранения = %+v", repo.entries[2])
	}
}

func TestSubtopicsTheoryDoubleFormulaErrorDoesNotSaveDraft(t *testing.T) {
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	t.Run("обычная генерация", func(t *testing.T) {
		contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
		badID := contentAdmin.addSubtopic(topicID, "fractions.bad", "Ошибочная", 1, false)
		goodID := contentAdmin.addSubtopic(topicID, "fractions.good", "Успешная", 2, false)
		generator := &batchGenerator{handler: func(_ int, prompt string) (*ai.GenerateTextResult, error) {
			if strings.Contains(prompt, "Ошибочная") {
				return &ai.GenerateTextResult{Content: `Найдите [x^2]`, Model: "test-model"}, nil
			}

			return &ai.GenerateTextResult{Content: `Найдите $x^2$`, Model: "test-model"}, nil
		}}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(generator)

		if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, false); err != nil {
			t.Fatalf("запуск: %v", err)
		}
		final := waitForBatchFinished(t, service, actor, topicID)
		if final.Status != TheoryBatchCompletedWithErrors ||
			final.Counts.Total != 2 || final.Counts.Done != 1 || final.Counts.Errors != 1 {
			t.Fatalf("итоговый статус = %+v", final)
		}
		items := make(map[uuid.UUID]TheoryBatchItem, len(final.Items))
		for _, item := range final.Items {
			items[item.TopicID] = item
		}
		badItem := items[badID]
		if badItem.Status != TheoryBatchItemError || badItem.VersionID != nil ||
			!strings.Contains(badItem.Error, "квадратных скобках") {
			t.Fatalf("ошибочная подтема = %+v", badItem)
		}
		if items[goodID].Status != TheoryBatchItemDone || items[goodID].VersionID == nil {
			t.Fatalf("успешная подтема = %+v", items[goodID])
		}
		prompts, _ := generator.snapshot()
		if len(prompts) != 3 {
			t.Fatalf("вызовов модели = %d, ожидалось 3", len(prompts))
		}
		if len(contentAdmin.theoriesFor(badID)) != 0 {
			t.Fatal("при двойной ошибке черновик не должен создаваться")
		}
		createCalls := contentAdmin.snapshotCreateCalls()
		if len(createCalls) != 1 || createCalls[0].TopicID != goodID || createCalls[0].ContentMD != `Найдите $x^2$` {
			t.Fatalf("создания версий = %+v", createCalls)
		}
	})

	t.Run("перегенерация не меняет черновик", func(t *testing.T) {
		contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
		badID := contentAdmin.addSubtopic(topicID, "fractions.bad", "Ошибочная", 1, false)
		badSeed := contentAdmin.addTheory(badID, content.StatusDraft, "старый черновик")
		goodID := contentAdmin.addSubtopic(topicID, "fractions.good", "Успешная", 2, false)
		generator := &batchGenerator{handler: func(_ int, prompt string) (*ai.GenerateTextResult, error) {
			if strings.Contains(prompt, "Ошибочная") {
				return &ai.GenerateTextResult{Content: `Найдите [x^2]`, Model: "test-model"}, nil
			}

			return &ai.GenerateTextResult{Content: `Найдите $x^2$`, Model: "test-model"}, nil
		}}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(generator)

		if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, true); err != nil {
			t.Fatalf("запуск перегенерации: %v", err)
		}
		final := waitForBatchFinished(t, service, actor, topicID)
		if final.Status != TheoryBatchCompletedWithErrors ||
			final.Counts.Total != 2 || final.Counts.Done != 1 || final.Counts.Errors != 1 {
			t.Fatalf("итоговый статус = %+v", final)
		}
		items := make(map[uuid.UUID]TheoryBatchItem, len(final.Items))
		for _, item := range final.Items {
			items[item.TopicID] = item
		}
		if items[badID].Status != TheoryBatchItemError || items[badID].VersionID != nil {
			t.Fatalf("ошибочная подтема = %+v", items[badID])
		}
		badSaved := contentAdmin.theoriesFor(badID)
		if len(badSaved) != 1 || badSaved[0].ID != badSeed.ID ||
			badSaved[0].Version != badSeed.Version || badSaved[0].ContentMD != badSeed.ContentMD ||
			badSaved[0].Status != content.StatusDraft {
			t.Fatalf("черновик ошибочной подтемы изменился: было %+v, стало %+v", badSeed, badSaved)
		}
		goodSaved := contentAdmin.theoriesFor(goodID)
		if len(goodSaved) != 1 || goodSaved[0].ContentMD != `Найдите $x^2$` {
			t.Fatalf("черновик успешной подтемы = %+v", goodSaved)
		}
		if updateCalls := contentAdmin.snapshotUpdateCalls(); len(updateCalls) != 0 {
			t.Fatalf("при двойной ошибке черновик не должен обновляться: %+v", updateCalls)
		}
	})
}

func TestSubtopicsTheoryItemErrorsDoNotStopBatch(t *testing.T) {
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
	contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
	promptErrorID := contentAdmin.addSubtopic(topicID, "fractions.prompt", "Ошибка промпта", 1, false)
	emptyID := contentAdmin.addSubtopic(topicID, "fractions.empty", "Пустой ответ", 2, false)
	latexID := contentAdmin.addSubtopic(topicID, "fractions.latex", "Невалидный LaTeX", 3, false)
	saveID := contentAdmin.addSubtopic(topicID, "fractions.save", "Ошибка сохранения", 4, false)
	timeoutID := contentAdmin.addSubtopic(topicID, "fractions.timeout", "Таймаут", 5, false)
	okID := contentAdmin.addSubtopic(topicID, "fractions.ok", "Успешная подтема", 6, false)

	contentAdmin.setPromptError(promptErrorID, &content.ValidationError{
		Field: "target_grade", Message: "не задан целевой класс",
	})
	contentAdmin.setCreateError(latexID, &content.ValidationError{
		Field: "content_md", Message: "невалидный LaTeX",
	})
	contentAdmin.setCreateError(saveID, errors.New("сохранение не удалось"))

	generator := &batchGenerator{handler: func(_ int, prompt string) (*ai.GenerateTextResult, error) {
		switch {
		case strings.Contains(prompt, "Пустой ответ"):
			return &ai.GenerateTextResult{Content: "   ", Model: "test-model"}, nil
		case strings.Contains(prompt, "Таймаут"):
			return nil, ai.ErrTimeout
		default:
			return &ai.GenerateTextResult{Content: "Текст с формулой $x^2$", Model: "test-model"}, nil
		}
	}}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	service.SetTextGenerator(generator)

	if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, false); err != nil {
		t.Fatalf("запуск: %v", err)
	}
	final := waitForBatchFinished(t, service, actor, topicID)
	if final.Status != TheoryBatchCompletedWithErrors {
		t.Fatalf("статус = %q, ожидался %q", final.Status, TheoryBatchCompletedWithErrors)
	}
	if final.Counts.Total != 6 || final.Counts.Done != 1 || final.Counts.Errors != 5 ||
		final.Counts.Pending != 0 || final.Counts.Skipped != 0 || final.Counts.Running != 0 {
		t.Fatalf("счётчики = %+v", final.Counts)
	}

	items := make(map[uuid.UUID]TheoryBatchItem, len(final.Items))
	for _, item := range final.Items {
		items[item.TopicID] = item
	}
	wantErrors := map[uuid.UUID]string{
		promptErrorID: "не задан целевой класс",
		emptyID:       "пустой ответ",
		latexID:       "невалидный LaTeX",
		saveID:        "сохранение не удалось",
		timeoutID:     "таймаут",
	}
	for topicIDValue, wantText := range wantErrors {
		item := items[topicIDValue]
		if item.Status != TheoryBatchItemError ||
			!strings.Contains(strings.ToLower(item.Error), strings.ToLower(wantText)) ||
			item.VersionID != nil {
			t.Fatalf("элемент с ошибкой = %+v, ожидался текст %q", item, wantText)
		}
	}
	okItem := items[okID]
	if okItem.Status != TheoryBatchItemDone || okItem.VersionID == nil {
		t.Fatalf("успешная подтема = %+v", okItem)
	}

	if prompts, _ := generator.snapshot(); len(prompts) != 5 {
		t.Fatalf("вызовов модели = %d, ожидалось 5", len(prompts))
	}
	createCalls := contentAdmin.snapshotCreateCalls()
	if len(createCalls) != 3 || createCalls[0].TopicID != latexID ||
		createCalls[1].TopicID != saveID || createCalls[2].TopicID != okID {
		t.Fatalf("вызовы сохранения = %+v", createCalls)
	}
	if got := contentAdmin.theoriesFor(okID); len(got) != 1 || got[0].Status != content.StatusDraft {
		t.Fatalf("сохранённая теория = %+v", got)
	}
	if len(contentAdmin.theoriesFor(latexID)) != 0 || len(contentAdmin.theoriesFor(saveID)) != 0 {
		t.Fatal("при ошибке сохранения версия не должна создаваться")
	}
}

func TestSubtopicsTheorySystemAIErrorStopsBatch(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{name: "AI отключён", err: ai.ErrDisabled},
		{name: "бюджет исчерпан", err: fmt.Errorf("вызов модели: %w", ai.ErrBudgetExhausted)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
			contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
			firstID := contentAdmin.addSubtopic(topicID, "fractions.one", "Первая", 1, false)
			secondID := contentAdmin.addSubtopic(topicID, "fractions.two", "Вторая", 2, false)
			thirdID := contentAdmin.addSubtopic(topicID, "fractions.three", "Третья", 3, false)

			generator := &batchGenerator{handler: func(call int, _ string) (*ai.GenerateTextResult, error) {
				if call == 1 {
					return &ai.GenerateTextResult{Content: "Черновик первой", Model: "test-model"}, nil
				}

				return nil, tt.err
			}}
			service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
			service.SetTextGenerator(generator)

			if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, false); err != nil {
				t.Fatalf("запуск: %v", err)
			}
			final := waitForBatchFinished(t, service, actor, topicID)
			if final.Status != TheoryBatchFailed {
				t.Fatalf("статус = %q, ожидался %q", final.Status, TheoryBatchFailed)
			}
			if !strings.Contains(final.Error, tt.err.Error()) {
				t.Fatalf("причина = %q, ожидалась %q", final.Error, tt.err.Error())
			}
			if final.Counts.Total != 3 || final.Counts.Done != 1 || final.Counts.Errors != 1 ||
				final.Counts.Pending != 1 || final.Counts.Running != 0 {
				t.Fatalf("счётчики = %+v", final.Counts)
			}
			if final.Items[0].TopicID != firstID || final.Items[0].Status != TheoryBatchItemDone ||
				final.Items[0].VersionID == nil {
				t.Fatalf("первая подтема = %+v", final.Items[0])
			}
			if final.Items[1].TopicID != secondID || final.Items[1].Status != TheoryBatchItemError ||
				!strings.Contains(final.Items[1].Error, tt.err.Error()) {
				t.Fatalf("вторая подтема = %+v", final.Items[1])
			}
			if final.Items[2].TopicID != thirdID || final.Items[2].Status != TheoryBatchItemPending ||
				final.Items[2].VersionID != nil {
				t.Fatalf("третья подтема = %+v", final.Items[2])
			}

			if prompts, _ := generator.snapshot(); len(prompts) != 2 {
				t.Fatalf("вызовов модели = %d, ожидалось 2", len(prompts))
			}
			createCalls := contentAdmin.snapshotCreateCalls()
			if len(createCalls) != 1 || createCalls[0].TopicID != firstID {
				t.Fatalf("создания версий = %+v", createCalls)
			}
			if saved := contentAdmin.theoriesFor(firstID); len(saved) != 1 || saved[0].Status != content.StatusDraft {
				t.Fatalf("сохранённый черновик = %+v", saved)
			}
			if len(contentAdmin.theoriesFor(secondID)) != 0 || len(contentAdmin.theoriesFor(thirdID)) != 0 {
				t.Fatal("при системной ошибке незавершённые подтемы не должны сохраняться")
			}
		})
	}
}

func TestSubtopicsTheoryRetryContinuesUnfilled(t *testing.T) {
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
	contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
	existingID := contentAdmin.addSubtopic(topicID, "fractions.existing", "Тема A", 1, true)
	failingID := contentAdmin.addSubtopic(topicID, "fractions.failing", "Тема B", 2, false)
	doneID := contentAdmin.addSubtopic(topicID, "fractions.done", "Тема C", 3, false)

	existingBefore := contentAdmin.theoriesFor(existingID)
	if len(existingBefore) != 1 {
		t.Fatalf("исходная теория = %+v", existingBefore)
	}

	var callsMu sync.Mutex
	callsByTitle := make(map[string]int)
	generator := &batchGenerator{handler: func(_ int, prompt string) (*ai.GenerateTextResult, error) {
		callsMu.Lock()
		callsByTitle[prompt]++
		call := callsByTitle[prompt]
		callsMu.Unlock()
		if strings.Contains(prompt, "Тема B") && call == 1 {
			return &ai.GenerateTextResult{Content: "  ", Model: "test-model"}, nil
		}

		return &ai.GenerateTextResult{Content: "Черновик: " + prompt, Model: "test-model"}, nil
	}}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	service.SetTextGenerator(generator)

	if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, false); err != nil {
		t.Fatalf("первый запуск: %v", err)
	}
	first := waitForBatchFinished(t, service, actor, topicID)
	if first.Status != TheoryBatchCompletedWithErrors {
		t.Fatalf("статус первого запуска = %q", first.Status)
	}
	promptsAfterFirst, _ := generator.snapshot()
	if len(promptsAfterFirst) != 2 || promptsAfterFirst[0] != "промпт: Тема B" || promptsAfterFirst[1] != "промпт: Тема C" {
		t.Fatalf("промпты первого запуска = %v", promptsAfterFirst)
	}
	if len(contentAdmin.theoriesFor(failingID)) != 0 {
		t.Fatal("ошибочная подтема не должна иметь теорию после первого запуска")
	}
	doneAfterFirst := contentAdmin.theoriesFor(doneID)
	if len(doneAfterFirst) != 1 || doneAfterFirst[0].Status != content.StatusDraft ||
		doneAfterFirst[0].Version != 1 {
		t.Fatalf("черновик первой успешной подтемы = %+v", doneAfterFirst)
	}

	if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, false); err != nil {
		t.Fatalf("повторный запуск: %v", err)
	}
	second := waitForBatchFinished(t, service, actor, topicID)
	if second.Status != TheoryBatchCompleted {
		t.Fatalf("статус повторного запуска = %q, ошибка = %q", second.Status, second.Error)
	}
	if second.Counts.Total != 3 || second.Counts.Skipped != 2 || second.Counts.Done != 1 || second.Counts.Errors != 0 {
		t.Fatalf("счётчики повторного запуска = %+v", second.Counts)
	}
	promptsAfterSecond, _ := generator.snapshot()
	if len(promptsAfterSecond) != 3 || promptsAfterSecond[2] != "промпт: Тема B" {
		t.Fatalf("промпты после повторного запуска = %v", promptsAfterSecond)
	}
	createCalls := contentAdmin.snapshotCreateCalls()
	if len(createCalls) != 2 || createCalls[0].TopicID != doneID || createCalls[1].TopicID != failingID {
		t.Fatalf("создания версий = %+v", createCalls)
	}

	existingAfter := contentAdmin.theoriesFor(existingID)
	if len(existingAfter) != 1 || existingAfter[0].ID != existingBefore[0].ID ||
		existingAfter[0].Status != content.StatusPublished ||
		existingAfter[0].ContentMD != existingBefore[0].ContentMD ||
		existingAfter[0].Version != existingBefore[0].Version {
		t.Fatalf("существующая теория изменилась: было %+v, стало %+v", existingBefore, existingAfter)
	}
	doneAfterSecond := contentAdmin.theoriesFor(doneID)
	if len(doneAfterSecond) != 1 || doneAfterSecond[0].ID != doneAfterFirst[0].ID ||
		doneAfterSecond[0].ContentMD != doneAfterFirst[0].ContentMD ||
		doneAfterSecond[0].Status != content.StatusDraft ||
		doneAfterSecond[0].Version != doneAfterFirst[0].Version {
		t.Fatalf("черновик успешной подтемы изменился: было %+v, стало %+v", doneAfterFirst, doneAfterSecond)
	}
	if created := contentAdmin.theoriesFor(failingID); len(created) != 1 ||
		created[0].Status != content.StatusDraft || created[0].Version != 1 {
		t.Fatalf("теория после повтора = %+v", created)
	}

	_, err := service.StartSubtopicsTheoryGeneration(context.Background(), actor, topicID, false)
	var validation *content.ValidationError
	if !errors.As(err, &validation) || validation.Field != "topic_id" || !strings.Contains(validation.Message, "генерировать нечего") {
		t.Fatalf("запуск после заполнения всех подтем: ошибка = %v", err)
	}
}

func TestSubtopicsTheoryHandlerRegeneration(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}

	t.Run("запуск перегенерации", func(t *testing.T) {
		contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
		contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, true)
		contentAdmin.addSubtopic(topicID, "fractions.decimal", "Десятичные дроби", 2, true)
		generator := &batchGenerator{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(generator)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost,
			"/api/admin/topics/"+topicID.String()+"/theory/subtopics/start", `{"regenerate":true}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус запуска = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var run theoryBatchRunResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &run); err != nil {
			t.Fatalf("разобрать ответ запуска: %v", err)
		}
		if run.Status != string(TheoryBatchRunning) || run.Counts.Total != 2 ||
			run.Counts.Pending != 2 || run.Counts.Skipped != 0 {
			t.Fatalf("ответ запуска = %+v", run)
		}

		actor := Actor{ID: methodist.ID, Role: methodist.Role}
		final := waitForBatchFinished(t, service, actor, topicID)
		if final.Status != TheoryBatchCompleted || final.Counts.Done != 2 || final.Counts.Skipped != 0 {
			t.Fatalf("итоговый статус = %+v", final)
		}
		if prompts, _ := generator.snapshot(); len(prompts) != 2 {
			t.Fatalf("вызовов модели = %d, ожидалось 2", len(prompts))
		}

		rec = perform(t, router, http.MethodGet,
			"/api/admin/topics/"+topicID.String()+"/theory/subtopics/status", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var status subtopicsTheoryStatusResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
			t.Fatalf("разобрать статус: %v", err)
		}
		if status.Run == nil || status.Run.Status != string(TheoryBatchCompleted) ||
			status.Run.Counts.Done != 2 || status.Run.Counts.Skipped != 0 {
			t.Fatalf("прогресс статуса = %+v", status.Run)
		}
	})

	t.Run("явное false запускает обычный режим", func(t *testing.T) {
		contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
		contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, true)
		contentAdmin.addSubtopic(topicID, "fractions.decimal", "Десятичные дроби", 2, false)
		generator := &batchGenerator{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(generator)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost,
			"/api/admin/topics/"+topicID.String()+"/theory/subtopics/start", `{"regenerate":false}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус запуска = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var run theoryBatchRunResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &run); err != nil {
			t.Fatalf("разобрать ответ запуска: %v", err)
		}
		if run.Status != string(TheoryBatchRunning) || run.Counts.Total != 2 ||
			run.Counts.Pending != 1 || run.Counts.Skipped != 1 {
			t.Fatalf("ответ запуска = %+v", run)
		}
		waitForBatchFinished(t, service, Actor{ID: methodist.ID, Role: methodist.Role}, topicID)
		if prompts, _ := generator.snapshot(); len(prompts) != 1 {
			t.Fatalf("вызовов модели = %d, ожидался 1", len(prompts))
		}
	})

	t.Run("ошибки валидации тела", func(t *testing.T) {
		contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
		contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, true)
		generator := &batchGenerator{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(generator)
		router := newAdminRouter(methodist, contentAdmin, service)

		for _, body := range []string{`{`, `{"regenerate":"true"}`, `{"regenerate":1}`, `[]`} {
			rec := perform(t, router, http.MethodPost,
				"/api/admin/topics/"+topicID.String()+"/theory/subtopics/start", body)
			if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "validation_failed") {
				t.Fatalf("тело %s: статус = %d, ответ = %s", body, rec.Code, rec.Body.String())
			}
		}
		if prompts, _ := generator.snapshot(); len(prompts) != 0 {
			t.Fatalf("модель вызвана при ошибке валидации: %v", prompts)
		}
		status, err := service.SubtopicsTheoryStatus(context.Background(), Actor{ID: methodist.ID, Role: methodist.Role}, topicID)
		if err != nil {
			t.Fatalf("статус после ошибок валидации: %v", err)
		}
		if status.Run != nil {
			t.Fatalf("после ошибок валидации запуск создан: %+v", status.Run)
		}
	})

	t.Run("конфликт режимов", func(t *testing.T) {
		tests := []struct {
			name       string
			firstBody  string
			secondBody string
		}{
			{name: "перегенерация во время обычной генерации", firstBody: "", secondBody: `{"regenerate":true}`},
			{name: "обычная генерация во время перегенерации", firstBody: `{"regenerate":true}`, secondBody: ""},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
				contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, true)
				contentAdmin.addSubtopic(topicID, "fractions.decimal", "Десятичные дроби", 2, false)
				release := make(chan struct{})
				var releaseOnce sync.Once
				releaseBatch := func() { releaseOnce.Do(func() { close(release) }) }
				t.Cleanup(releaseBatch)
				generator := &batchGenerator{handler: func(_ int, _ string) (*ai.GenerateTextResult, error) {
					<-release

					return &ai.GenerateTextResult{Content: "Черновик", Model: "test-model"}, nil
				}}
				service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
				service.SetTextGenerator(generator)
				router := newAdminRouter(methodist, contentAdmin, service)

				rec := perform(t, router, http.MethodPost,
					"/api/admin/topics/"+topicID.String()+"/theory/subtopics/start", tt.firstBody)
				if rec.Code != http.StatusOK {
					t.Fatalf("первый запуск: статус = %d, тело = %s", rec.Code, rec.Body.String())
				}
				rec = perform(t, router, http.MethodPost,
					"/api/admin/topics/"+topicID.String()+"/theory/subtopics/start", tt.secondBody)
				if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "уже выполняется") {
					t.Fatalf("повторный запуск: статус = %d, тело = %s", rec.Code, rec.Body.String())
				}
				releaseBatch()
				waitForBatchFinished(t, service, Actor{ID: methodist.ID, Role: methodist.Role}, topicID)
			})
		}
	})
}

func TestSubtopicsTheoryHandlerSuccess(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
	contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, true)
	contentAdmin.addSubtopic(topicID, "fractions.decimal", "Десятичные дроби", 2, false)
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	service.SetTextGenerator(&batchGenerator{})
	router := newAdminRouter(methodist, contentAdmin, service)

	rec := perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/theory/subtopics/start", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("статус запуска = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var run theoryBatchRunResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &run); err != nil {
		t.Fatalf("разобрать ответ запуска: %v", err)
	}
	if run.Status != string(TheoryBatchRunning) || run.Counts.Total != 2 ||
		run.Counts.Pending != 1 || run.Counts.Skipped != 1 {
		t.Fatalf("ответ запуска = %+v", run)
	}

	actor := Actor{ID: methodist.ID, Role: methodist.Role}
	waitForBatchFinished(t, service, actor, topicID)

	rec = perform(t, router, http.MethodGet, "/api/admin/topics/"+topicID.String()+"/theory/subtopics/status", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var status subtopicsTheoryStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("разобрать статус: %v", err)
	}
	if status.TopicID != topicID || len(status.Subtopics) != 2 || !status.Subtopics[0].HasTheory ||
		!status.Subtopics[1].HasTheory {
		t.Fatalf("подтемы статуса = %+v", status.Subtopics)
	}
	if status.Summary.Total != 2 || status.Summary.WithTheory != 2 || status.Summary.WithoutTheory != 0 {
		t.Fatalf("сводка статуса = %+v", status.Summary)
	}
	if status.Run == nil || status.Run.Status != string(TheoryBatchCompleted) ||
		status.Run.Counts.Done != 1 || status.Run.Counts.Skipped != 1 {
		t.Fatalf("прогресс статуса = %+v", status.Run)
	}
	if status.Run.Items[0].Status != string(TheoryBatchItemSkipped) ||
		status.Run.Items[1].Status != string(TheoryBatchItemDone) ||
		status.Run.Items[1].VersionID == nil {
		t.Fatalf("элементы прогресса = %+v", status.Run.Items)
	}
}

func TestSubtopicsTheoryHandlerErrors(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "s@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}

	t.Run("запрет ролей", func(t *testing.T) {
		contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
		contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, false)
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(&batchGenerator{})
		router := newAdminRouter(student, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/theory/subtopics/start", "")
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "forbidden") {
			t.Fatalf("запуск учеником: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		rec = perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/theory/subtopics/start", `{"regenerate":true}`)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "forbidden") {
			t.Fatalf("перегенерация учеником: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		rec = perform(t, router, http.MethodGet, "/api/admin/topics/"+topicID.String()+"/theory/subtopics/status", "")
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "forbidden") {
			t.Fatalf("статус учеником: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("нет подтем", func(t *testing.T) {
		contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(&batchGenerator{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/theory/subtopics/start", "")
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "validation_failed") {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("нет файла промпта", func(t *testing.T) {
		contentAdmin, _, topicID := batchFixture("")
		contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, false)
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(&batchGenerator{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/theory/subtopics/start", "")
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "generation_unavailable") {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("генерировать нечего", func(t *testing.T) {
		contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
		contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, true)
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(&batchGenerator{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/theory/subtopics/start", "")
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "генерировать нечего") {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("конфликт во время выполнения", func(t *testing.T) {
		contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
		contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, false)
		contentAdmin.addSubtopic(topicID, "fractions.decimal", "Десятичные дроби", 2, false)
		release := make(chan struct{})
		var releaseOnce sync.Once
		releaseBatch := func() { releaseOnce.Do(func() { close(release) }) }
		t.Cleanup(releaseBatch)
		generator := &batchGenerator{handler: func(_ int, _ string) (*ai.GenerateTextResult, error) {
			<-release

			return &ai.GenerateTextResult{Content: "Черновик", Model: "test-model"}, nil
		}}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(generator)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/theory/subtopics/start", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("первый запуск: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		rec = perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/theory/subtopics/start", "")
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "уже выполняется") {
			t.Fatalf("повторный запуск: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		releaseBatch()
		waitForBatchFinished(t, service, Actor{ID: methodist.ID, Role: methodist.Role}, topicID)
	})
}

func TestSubtopicsTheoryStartRespondsWithoutWaitingModel(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
	contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, false)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseBatch := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseBatch)
	generator := &batchGenerator{handler: func(_ int, _ string) (*ai.GenerateTextResult, error) {
		<-release

		return &ai.GenerateTextResult{Content: "Черновик", Model: "test-model"}, nil
	}}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	service.SetTextGenerator(generator)
	router := newAdminRouter(methodist, contentAdmin, service)

	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		request := httptest.NewRequest(http.MethodPost, "/api/admin/topics/"+topicID.String()+"/theory/subtopics/start", strings.NewReader(""))
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		done <- recorder
	}()

	select {
	case rec := <-done:
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	case <-time.After(2 * time.Second):
		releaseBatch()
		t.Fatal("запуск не ответил без ожидания модели")
	}

	select {
	case <-generatorStarted(generator):
	case <-time.After(2 * time.Second):
		releaseBatch()
		t.Fatal("фоновая генерация не началась")
	}
	releaseBatch()
	waitForBatchFinished(t, service, Actor{ID: methodist.ID, Role: methodist.Role}, topicID)
}

func generatorStarted(generator *batchGenerator) <-chan struct{} {
	result := make(chan struct{}, 1)
	go func() {
		for {
			prompts, _ := generator.snapshot()
			if len(prompts) > 0 {
				result <- struct{}{}
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()

	return result
}

func TestSubtopicsTheoryDTOMapping(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	versionID := uuid.Must(uuid.NewV7())
	now := time.Date(2026, time.November, 26, 12, 0, 0, 0, time.UTC)

	view := &SubtopicsTheoryStatusView{
		TopicID: topicID,
		Subtopics: []SubtopicTheoryState{{
			TopicID: itemID, Title: "Обыкновенные дроби", Code: "fractions.common",
			OrderIndex: 1, HasTheory: true,
		}},
		Summary: SubtopicsTheorySummary{Total: 1, WithTheory: 1, WithoutTheory: 0},
		Run: &TheoryBatchRun{
			Status: TheoryBatchRunning, Error: "", StartedAt: now, UpdatedAt: now,
			Counts: TheoryBatchCounts{Total: 1, Done: 1},
			Items: []TheoryBatchItem{{
				TopicID: itemID, Title: "Обыкновенные дроби", Code: "fractions.common",
				OrderIndex: 1, Status: TheoryBatchItemDone, VersionID: &versionID,
			}},
		},
	}

	response := toSubtopicsTheoryStatusResponse(view)
	data, err := json.Marshal(response)
	if err != nil {
		t.Fatalf("сериализовать ответ: %v", err)
	}
	body := string(data)
	for _, want := range []string{
		`"topic_id":"` + topicID.String() + `"`,
		`"has_theory":true`,
		`"summary":{"total":1,"with_theory":1,"without_theory":0}`,
		`"run":{"status":"running"`,
		`"counts":{"total":1,"pending":0,"running":0,"done":1,"skipped":0,"errors":0}`,
		`"status":"done"`,
		`"version_id":"` + versionID.String() + `"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("в ответе нет %q: %s", want, body)
		}
	}

	runResponse := toTheoryBatchRunResponse(view.Run)
	if runResponse.Status != string(TheoryBatchRunning) || runResponse.Counts.Done != 1 ||
		len(runResponse.Items) != 1 || runResponse.Items[0].VersionID == nil ||
		*runResponse.Items[0].VersionID != versionID {
		t.Fatalf("ответ запуска = %+v", runResponse)
	}
	if runResponse.Items[0].Status != string(TheoryBatchItemDone) {
		t.Fatalf("статус элемента = %q", runResponse.Items[0].Status)
	}
}
