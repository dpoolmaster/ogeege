package content

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type taskChangesTestRepo struct {
	Repository
	tasks    map[uuid.UUID]*Task
	options  map[uuid.UUID][]TaskOption
	years    map[uuid.UUID]*ExamYear
	kims     map[uuid.UUID]*KimNumber
	topics   map[uuid.UUID]*Topic
	kimLinks map[string]bool
	changes  []*TaskChange
	versions []*TaskVersion
	synced   []syncedImportMapping
}

type syncedImportMapping struct {
	taskID      uuid.UUID
	kimNumberID uuid.UUID
	topicID     *uuid.UUID
}

func newTaskChangesTestRepo() *taskChangesTestRepo {
	return &taskChangesTestRepo{
		tasks:    make(map[uuid.UUID]*Task),
		options:  make(map[uuid.UUID][]TaskOption),
		years:    make(map[uuid.UUID]*ExamYear),
		kims:     make(map[uuid.UUID]*KimNumber),
		topics:   make(map[uuid.UUID]*Topic),
		kimLinks: make(map[string]bool),
	}
}

func (r *taskChangesTestRepo) LinkKimTopic(kimID, topicID uuid.UUID) {
	r.kimLinks[kimID.String()+"|"+topicID.String()] = true
}

func (r *taskChangesTestRepo) GetTask(_ context.Context, _ db.Querier, id uuid.UUID) (*Task, error) {
	task, ok := r.tasks[id]
	if !ok {
		return nil, ErrNotFound
	}
	copied := *task

	return &copied, nil
}

func (r *taskChangesTestRepo) SyncImportItemTaskMapping(
	_ context.Context, _ db.Querier, taskID, kimNumberID uuid.UUID, topicID *uuid.UUID,
) error {
	var copied *uuid.UUID
	if topicID != nil {
		value := *topicID
		copied = &value
	}
	r.synced = append(r.synced, syncedImportMapping{taskID: taskID, kimNumberID: kimNumberID, topicID: copied})

	return nil
}

func (r *taskChangesTestRepo) ListTaskOptions(_ context.Context, _ db.Querier, taskID uuid.UUID) ([]TaskOption, error) {
	return append([]TaskOption(nil), r.options[taskID]...), nil
}

func (r *taskChangesTestRepo) DeleteTaskAIFillMarks(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *taskChangesTestRepo) UpdateTask(_ context.Context, _ db.Querier, task *Task) error {
	copied := *task
	r.tasks[task.ID] = &copied

	return nil
}

func (r *taskChangesTestRepo) ReplaceTaskOptions(_ context.Context, _ db.Querier, taskID uuid.UUID, options []TaskOption) error {
	r.options[taskID] = append([]TaskOption(nil), options...)

	return nil
}

func (r *taskChangesTestRepo) LockKimNumber(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *taskChangesTestRepo) GetExamYear(_ context.Context, _ db.Querier, id uuid.UUID) (*ExamYear, error) {
	year, ok := r.years[id]
	if !ok {
		return nil, ErrNotFound
	}

	return year, nil
}

func (r *taskChangesTestRepo) GetKimNumber(_ context.Context, _ db.Querier, id uuid.UUID) (*KimNumber, error) {
	kim, ok := r.kims[id]
	if !ok {
		return nil, ErrNotFound
	}

	return kim, nil
}

func (r *taskChangesTestRepo) GetTopic(_ context.Context, _ db.Querier, id uuid.UUID) (*Topic, error) {
	topic, ok := r.topics[id]
	if !ok {
		return nil, ErrNotFound
	}

	return topic, nil
}

func (r *taskChangesTestRepo) GetKimTopic(_ context.Context, _ db.Querier, kimID, topicID uuid.UUID) (*KimTopic, error) {
	if !r.kimLinks[kimID.String()+"|"+topicID.String()] {
		return nil, ErrNotFound
	}

	return &KimTopic{KimNumberID: kimID, TopicID: topicID, Weight: 1}, nil
}

func (r *taskChangesTestRepo) CreateTaskVersion(_ context.Context, _ db.Querier, version *TaskVersion) error {
	copied := *version
	r.versions = append(r.versions, &copied)

	return nil
}

func (r *taskChangesTestRepo) SetTaskStatus(_ context.Context, _ db.Querier, id uuid.UUID, status Status, isPublic bool, now time.Time) error {
	task, ok := r.tasks[id]
	if !ok {
		return ErrNotFound
	}
	task.Status = status
	task.IsPublic = isPublic
	task.UpdatedAt = now

	return nil
}

func (r *taskChangesTestRepo) UpdateTaskTopic(_ context.Context, _ db.Querier, id, topicID uuid.UUID, version int, now time.Time) error {
	task, ok := r.tasks[id]
	if !ok {
		return ErrNotFound
	}
	copied := topicID
	task.TopicID = &copied
	task.Version = version
	task.UpdatedAt = now

	return nil
}

func (r *taskChangesTestRepo) InsertTaskChange(_ context.Context, _ db.Querier, change *TaskChange) error {
	copied := *change
	copied.Changes = append([]TaskChangeField(nil), change.Changes...)
	r.changes = append(r.changes, &copied)

	return nil
}

func (r *taskChangesTestRepo) ListTasks(_ context.Context, _ db.Querier, _ TaskFilter) ([]Task, error) {
	result := make([]Task, 0, len(r.tasks))
	for _, task := range r.tasks {
		result = append(result, *task)
	}

	return result, nil
}

func (r *taskChangesTestRepo) ListDeleteBlockers(context.Context, db.Querier, DeleteTarget, uuid.UUID) ([]RelatedObject, error) {
	return nil, nil
}

func (r *taskChangesTestRepo) CreateTask(_ context.Context, _ db.Querier, task *Task) error {
	copied := *task
	r.tasks[task.ID] = &copied

	return nil
}

func (r *taskChangesTestRepo) DeleteTask(_ context.Context, _ db.Querier, id uuid.UUID) error {
	delete(r.tasks, id)
	delete(r.options, id)

	return nil
}

func (r *taskChangesTestRepo) ListTaskChanges(_ context.Context, _ db.Querier, _ uuid.UUID, _ *TaskChangeCursor, _ int) ([]TaskChange, error) {
	return nil, nil
}

func TestListTaskChangesQueryUsesKeysetPagination(t *testing.T) {
	for _, fragment := range []string{
		"FROM content.task_changes",
		"(created_at, id) < ($2::timestamptz, $3::uuid)",
		"ORDER BY created_at DESC, id DESC",
		"LIMIT $4",
	} {
		if !strings.Contains(listTaskChangesQuery, fragment) {
			t.Fatalf("запрос истории не содержит %q", fragment)
		}
	}
	if got := normalizeTaskChangeLimit(0); got != 10 {
		t.Fatalf("лимит по умолчанию = %d, ожидалось 10", got)
	}
	if got := normalizeTaskChangeLimit(500); got != 100 {
		t.Fatalf("максимальный лимит = %d, ожидалось 100", got)
	}
}

func TestTaskChangeDiffOnlySignificantFields(t *testing.T) {
	kimID := uuid.Must(uuid.NewV7())
	oldTopicID := uuid.Must(uuid.NewV7())
	newTopicID := uuid.Must(uuid.NewV7())
	actorID := uuid.Must(uuid.NewV7())
	repo := newTaskChangesTestRepo()
	repo.kims[kimID] = &KimNumber{ID: kimID, Number: 1, Part: 1, Title: "Задание 1"}
	repo.topics[oldTopicID] = &Topic{ID: oldTopicID, Code: "1.1", Title: "Числа"}
	repo.topics[newTopicID] = &Topic{ID: newTopicID, Code: "1.2", Title: "Дроби"}

	before := Task{
		ID: uuid.Must(uuid.NewV7()), KimNumberID: kimID, TopicID: &oldTopicID,
		Difficulty: DifficultyEasy, StatementMD: "Старое условие",
		AnswerSpec:    json.RawMessage(`{"kind":"number","accepted":["2"]}`),
		AnswerDisplay: "2", Source: "seed", Status: StatusDraft, Version: 1,
		StatementRaw: "raw-1", ContentHash: []byte("hash-1"), UpdatedAt: time.Unix(1, 0),
		CreatedBy: &actorID,
		Options: []TaskOption{
			{ID: uuid.Must(uuid.NewV7()), Position: 1, ContentMD: "Первый", IsCorrect: true},
			{ID: uuid.Must(uuid.NewV7()), Position: 2, ContentMD: "Второй"},
		},
	}
	after := before
	after.Difficulty = DifficultyHard
	after.TopicID = &newTopicID
	after.StatementRaw = "raw-2"
	after.ContentHash = []byte("hash-2")
	after.Version = 2
	after.UpdatedAt = time.Unix(2, 0)
	after.CreatedBy = nil
	after.Options = append([]TaskOption(nil), before.Options...)
	after.Options[0].ID = uuid.Must(uuid.NewV7())

	formatter := newTaskChangeFormatter(repo, nil)
	changes, err := formatter.diff(context.Background(), taskSnapshot(before), taskSnapshot(after))
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(changes) != 2 {
		t.Fatalf("изменений = %d, ожидалось 2: %+v", len(changes), changes)
	}
	if changes[0].Field != "topic_id" || changes[0].Before != "1.1. Числа" || changes[0].After != "1.2. Дроби" {
		t.Fatalf("тема в дельте = %+v", changes[0])
	}
	if changes[1].Field != "difficulty" || changes[1].Before != "Лёгкое" || changes[1].After != "Сложное" {
		t.Fatalf("сложность в дельте = %+v", changes[1])
	}

	same, err := formatter.diff(context.Background(), taskSnapshot(before), taskSnapshot(before))
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(same) != 0 {
		t.Fatalf("без изменений дельта должна быть пустой: %+v", same)
	}
}

func TestTaskChangeDiffNormalizesAnswerSpecAndOptions(t *testing.T) {
	optionID := uuid.Must(uuid.NewV7())
	before := Task{
		Difficulty: DifficultyEasy, Status: StatusDraft,
		AnswerSpec: json.RawMessage(`{"kind":"number", "accepted":["2"]}`),
		Options:    []TaskOption{{ID: optionID, Position: 1, ContentMD: "Ответ"}},
	}
	after := before
	after.AnswerSpec = json.RawMessage(`{"accepted":["2"],"kind":"number"}`)
	after.Options = []TaskOption{{ID: uuid.Must(uuid.NewV7()), Position: 1, ContentMD: "Ответ"}}

	changes, err := newTaskChangeFormatter(newTaskChangesTestRepo(), nil).diff(context.Background(), taskSnapshot(before), taskSnapshot(after))
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(changes) != 0 {
		t.Fatalf("семантически равные поля не должны попадать в дельту: %+v", changes)
	}
}

func TestFormatAnswerSpecKinds(t *testing.T) {
	correctID := uuid.Must(uuid.NewV7())
	options := []TaskOption{
		{ID: uuid.Must(uuid.NewV7()), Position: 1, ContentMD: "Неверный"},
		{ID: correctID, Position: 2, ContentMD: "Верный", IsCorrect: true},
	}
	tests := []struct {
		name     string
		spec     string
		contains []string
	}{
		{
			name:     "number",
			spec:     `{"kind":"number","accepted":["2","2,5"],"tolerance":{"type":"absolute","value":0.01},"units":["см"]}`,
			contains: []string{"number", "числовой ответ", "Принятые ответы: 2; 2,5", "абсолютный 0.01", "Единицы: см"},
		},
		{
			name:     "text",
			spec:     `{"kind":"text","accepted":["Москва"],"case_sensitive":true,"ignore_yo":true,"ignore_hyphen":false}`,
			contains: []string{"text", "текстовый ответ", "Учёт регистра: да", "Игнорировать «ё»: да", "Игнорировать дефис: нет"},
		},
		{
			name:     "digits",
			spec:     `{"kind":"digits","accepted":["1324"],"length":4,"order_matters":false}`,
			contains: []string{"digits", "последовательность цифр", "Длина: 4", "Порядок важен: нет"},
		},
		{
			name:     "interval",
			spec:     `{"kind":"interval","accepted":["[-2;3]"]}`,
			contains: []string{"interval", "интервал", "Принятые ответы: [-2;3]"},
		},
		{
			name:     "choice",
			spec:     fmt.Sprintf(`{"kind":"choice","option_ids":["%s"]}`, correctID),
			contains: []string{"choice", "выбор варианта", "2. Верный"},
		},
		{
			name:     "extended",
			spec:     `{"kind":"extended"}`,
			contains: []string{"extended", "развёрнутый ответ"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			formatted := formatAnswerSpec(json.RawMessage(tt.spec), options)
			for _, fragment := range tt.contains {
				if !strings.Contains(formatted, fragment) {
					t.Fatalf("формат %q не содержит %q", formatted, fragment)
				}
			}
			if tt.name == "choice" && strings.Contains(formatted, correctID.String()) {
				t.Fatalf("формат choice не должен содержать UUID: %q", formatted)
			}
		})
	}
}

func TestFormatTaskOptionsAndLabels(t *testing.T) {
	options := []TaskOption{
		{Position: 2, ContentMD: "Второй", IsCorrect: true},
		{Position: 1, ContentMD: "Первый"},
	}
	formatted := formatTaskOptions(options)
	if formatted != "1. Первый\n2. Второй (правильный)" {
		t.Fatalf("варианты = %q", formatted)
	}
	if got := kimNumberChangeLabel(KimNumber{Number: 19, Part: 1, Title: "Задание 19"}); got != "Задание 19" {
		t.Fatalf("подпись КИМ = %q", got)
	}
	if got := kimNumberChangeLabel(KimNumber{Number: 19, Part: 1, Title: "Графики"}); got != "№19. Графики" {
		t.Fatalf("подпись КИМ = %q", got)
	}
	if got := kimNumberChangeLabel(KimNumber{Number: 5, Part: 2}); got != "№5 (часть 2)" {
		t.Fatalf("подпись КИМ = %q", got)
	}
}

func newTaskChangeServiceFixture() (*taskChangesTestRepo, *Task, *TaskChangeActor) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	newTopicID := uuid.Must(uuid.NewV7())
	taskID := uuid.Must(uuid.NewV7())
	repo := newTaskChangesTestRepo()
	repo.years[yearID] = &ExamYear{ID: yearID, ExamID: examID, Year: 2026, Status: StatusPublished}
	repo.kims[kimID] = &KimNumber{ID: kimID, ExamYearID: yearID, Number: 1, Part: 1, AnswerType: AnswerTypeShort, MaxPrimaryScore: 1, Title: "Задание 1"}
	repo.topics[topicID] = &Topic{ID: topicID, ExamID: examID, Code: "1.1", Title: "Числа", NodeType: NodeSubtopic}
	repo.topics[newTopicID] = &Topic{ID: newTopicID, ExamID: examID, Code: "1.2", Title: "Дроби", NodeType: NodeSubtopic}
	repo.LinkKimTopic(kimID, topicID)
	repo.LinkKimTopic(kimID, newTopicID)
	task := &Task{
		ID: taskID, ExamYearID: yearID, KimNumberID: kimID, TopicID: &topicID,
		Difficulty: DifficultyEasy, StatementMD: "Условие задания",
		AnswerSpec:    json.RawMessage(`{"kind":"number","accepted":["2"]}`),
		AnswerDisplay: "2", Source: "seed", Status: StatusDraft, Version: 1,
	}
	repo.tasks[taskID] = task
	actor := &TaskChangeActor{ID: uuid.Must(uuid.NewV7()), Role: "methodist"}

	return repo, task, actor
}

func taskInputFromTask(task Task) TaskInput {
	return TaskInput{
		ExamYearID: task.ExamYearID, KimNumberID: task.KimNumberID, TopicID: task.TopicID,
		Difficulty: task.Difficulty, StatementMD: task.StatementMD, AnswerSpec: task.AnswerSpec,
		AnswerDisplay: task.AnswerDisplay, ReferenceSolutionMD: task.ReferenceSolutionMD,
		Source: task.Source, SourceRef: task.SourceRef, Options: taskOptionsInput(task.Options),
	}
}

func TestUpdateTaskRecordsOnlyRealChanges(t *testing.T) {
	repo, task, actor := newTaskChangeServiceFixture()
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
	ctx := context.Background()

	input := taskInputFromTask(*task)
	input.Difficulty = DifficultyHard
	input.StatementMD = "Новое условие"
	if _, err := service.UpdateTask(ctx, task.ID, input, actor); err != nil {
		t.Fatalf("обновить задание: %v", err)
	}
	if len(repo.changes) != 1 {
		t.Fatalf("записей журнала = %d, ожидалась 1", len(repo.changes))
	}
	change := repo.changes[0]
	if change.Action != TaskChangeUpdate || change.ActorID != actor.ID || change.ActorRole != actor.Role {
		t.Fatalf("запись журнала = %+v", change)
	}
	if len(change.Changes) != 2 || change.Changes[0].Field != "difficulty" || change.Changes[1].Field != "statement_md" {
		t.Fatalf("дельта = %+v", change.Changes)
	}

	// Повторное сохранение без изменений не создаёт запись.
	if _, err := service.UpdateTask(ctx, task.ID, input, actor); err != nil {
		t.Fatalf("повторно обновить задание: %v", err)
	}
	if len(repo.changes) != 1 {
		t.Fatalf("записей журнала после повторного сохранения = %d", len(repo.changes))
	}

	// Ошибка валидации не создаёт запись.
	invalid := input
	invalid.AnswerSpec = json.RawMessage(`{"kind":"extended"}`)
	if _, err := service.UpdateTask(ctx, task.ID, invalid, actor); err == nil {
		t.Fatal("ожидалась ошибка валидации")
	}
	if len(repo.changes) != 1 {
		t.Fatalf("записей журнала после ошибки валидации = %d", len(repo.changes))
	}
}

func TestTaskTopicAndStatusChangesRecorded(t *testing.T) {
	repo, task, actor := newTaskChangeServiceFixture()
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
	ctx := context.Background()
	newTopicID := uuid.Must(uuid.NewV7())
	_ = newTopicID
	foundNewTopic := false
	for id, topic := range repo.topics {
		if topic.Code == "1.2" {
			newTopicID = id
			foundNewTopic = true
		}
	}
	if !foundNewTopic {
		t.Fatal("новая тема не найдена в тестовом репозитории")
	}

	if _, err := service.SetTaskTopic(ctx, task.ID, newTopicID, actor); err != nil {
		t.Fatalf("принять тему: %v", err)
	}
	if len(repo.changes) != 1 || repo.changes[0].Action != TaskChangeTopicAccept {
		t.Fatalf("журнал после принятия темы = %+v", repo.changes)
	}
	if len(repo.changes[0].Changes) != 1 || repo.changes[0].Changes[0].Field != "topic_id" ||
		repo.changes[0].Changes[0].Before != "1.1. Числа" || repo.changes[0].Changes[0].After != "1.2. Дроби" {
		t.Fatalf("дельта темы = %+v", repo.changes[0].Changes)
	}

	if _, err := service.PublishTask(ctx, task.ID, actor); err != nil {
		t.Fatalf("опубликовать задание: %v", err)
	}
	if len(repo.changes) != 2 || repo.changes[1].Action != TaskChangePublish ||
		len(repo.changes[1].Changes) != 1 || repo.changes[1].Changes[0].Field != "status" ||
		repo.changes[1].Changes[0].Before != "Черновик" || repo.changes[1].Changes[0].After != "Опубликовано" {
		t.Fatalf("журнал после публикации = %+v", repo.changes)
	}

	if _, err := service.PublishTask(ctx, task.ID, actor); err != nil {
		t.Fatalf("повторно опубликовать задание: %v", err)
	}
	if len(repo.changes) != 2 {
		t.Fatalf("повторная публикация добавила запись: %d", len(repo.changes))
	}

	if _, err := service.ArchiveTask(ctx, task.ID, actor); err != nil {
		t.Fatalf("архивировать задание: %v", err)
	}
	if len(repo.changes) != 3 || repo.changes[2].Action != TaskChangeArchive || repo.changes[2].Changes[0].After != "Архив" {
		t.Fatalf("журнал после архивации = %+v", repo.changes)
	}
	if _, err := service.ArchiveTask(ctx, task.ID, actor); err != nil {
		t.Fatalf("повторно архивировать задание: %v", err)
	}
	if len(repo.changes) != 3 {
		t.Fatalf("повторная архивация добавила запись: %d", len(repo.changes))
	}

	if _, err := service.DraftTask(ctx, task.ID, actor); err != nil {
		t.Fatalf("вернуть задание в черновик: %v", err)
	}
	if len(repo.changes) != 4 || repo.changes[3].Action != TaskChangeDraft || repo.changes[3].Changes[0].After != "Черновик" {
		t.Fatalf("журнал после возврата в черновик = %+v", repo.changes)
	}
	if _, err := service.DraftTask(ctx, task.ID, actor); err != nil {
		t.Fatalf("повторно вернуть в черновик: %v", err)
	}
	if len(repo.changes) != 4 {
		t.Fatalf("ранний выход DraftTask добавил запись: %d", len(repo.changes))
	}
}

func TestReassignTasksTopicRecordsPerTask(t *testing.T) {
	repo, task, actor := newTaskChangeServiceFixture()
	examID := task.ExamYearID
	_ = examID
	// Второе задание того же трека.
	second := *task
	second.ID = uuid.Must(uuid.NewV7())
	second.StatementMD = "Второе условие"
	repo.tasks[second.ID] = &second

	var targetID uuid.UUID
	for id, topic := range repo.topics {
		if topic.Code == "1.2" {
			targetID = id
		}
	}
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	result, err := service.ReassignTasksTopic(context.Background(), ReassignTasksInput{
		Filter: TaskFilter{}, TargetTopicID: targetID,
	}, actor)
	if err != nil {
		t.Fatalf("переназначить тему: %v", err)
	}
	if result.Updated != 2 || len(repo.changes) != 2 {
		t.Fatalf("результат = %+v, записей = %d", result, len(repo.changes))
	}
	for _, change := range repo.changes {
		if change.Action != TaskChangeTopicReassign || len(change.Changes) != 1 ||
			change.Changes[0].Field != "topic_id" || change.Changes[0].After != "1.2. Дроби" {
			t.Fatalf("запись массового переназначения = %+v", change)
		}
	}
}

func TestImportTasksDoesNotRecordChanges(t *testing.T) {
	exam := &Exam{ID: uuid.Must(uuid.NewV7()), Code: "oge_math", Status: StatusPublished}
	year := &ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027, Status: StatusPublished}
	kim := &KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Number: 1, Part: 1, AnswerType: AnswerTypeShort, MaxPrimaryScore: 1}
	topic := &Topic{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: "numbers", Title: "Числа"}
	base := newImportTestRepo()
	base.years[year.ID] = year
	repo := &importMismatchRepo{importTestRepo: base, exam: exam, kim: kim, topic: topic}
	service := NewService(repo, nil, fakeTx{}, importFixedClock{now: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}, nil, discardLogger())

	report, err := service.ImportTasks(context.Background(), []ImportItem{{
		ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: &topic.ID,
		Difficulty: DifficultyEasy, StatementMD: "Импортированное задание",
		AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["2"]}`), Source: "seed",
	}})
	if err != nil {
		t.Fatalf("импорт: %v", err)
	}
	if len(report.Created) != 1 {
		t.Fatalf("созданные задания = %+v", report.Created)
	}
	if repo.changeRecords != 0 {
		t.Fatalf("импорт записал %d изменений в журнал", repo.changeRecords)
	}
}

func TestCreateDeleteAndActorlessUpdateDoNotRecordChanges(t *testing.T) {
	repo, task, _ := newTaskChangeServiceFixture()
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
	ctx := context.Background()

	if _, err := service.UpdateTask(ctx, task.ID, taskInputFromTask(*task), nil); err != nil {
		t.Fatalf("обновить без актора: %v", err)
	}
	created, err := service.CreateTask(ctx, TaskInput{
		ExamYearID: task.ExamYearID, KimNumberID: task.KimNumberID, TopicID: task.TopicID,
		Difficulty: DifficultyEasy, StatementMD: "Новое задание",
		AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["3"]}`), Source: "seed",
	})
	if err != nil {
		t.Fatalf("создать задание: %v", err)
	}
	if err := service.DeleteTask(ctx, created.ID); err != nil {
		t.Fatalf("удалить черновик: %v", err)
	}
	if len(repo.changes) != 0 {
		t.Fatalf("создание, удаление и служебное изменение не должны писать журнал: %+v", repo.changes)
	}
}
