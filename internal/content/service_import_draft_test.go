package content

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

type importDraftFixture struct {
	repo      *importMismatchRepo
	service   *Service
	job       *ImportJob
	item      ImportQueueItem
	exam      *Exam
	year      *ExamYear
	kim       *KimNumber
	topic     *Topic
	actorID   uuid.UUID
	taskID    uuid.UUID
	statement string
}

func newImportDraftFixture(kimType AnswerType, itemAnswerType string, itemOptions []ImportOption) *importDraftFixture {
	exam := &Exam{ID: uuid.Must(uuid.NewV7()), Code: "oge_math", Title: "ОГЭ математика", Status: StatusPublished}
	year := &ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027, Status: StatusPublished}
	kim := &KimNumber{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Number: 1, Part: 1,
		AnswerType: kimType, MaxPrimaryScore: 1,
	}
	topic := &Topic{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: "1.1", Title: "Числа", NodeType: NodeTopic}
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	job := &ImportJob{
		ID: uuid.Must(uuid.NewV7()), Kind: ImportKindFipiScan, ExamYearID: year.ID,
		Status: ImportJobCompleted, Processed: 1, NeedsReview: 1, CreatedAt: now, UpdatedAt: now,
	}
	item := ImportQueueItem{
		ID: uuid.Must(uuid.NewV7()), JobID: job.ID, ExamYearID: year.ID, Source: "fipi",
		ExternalID: "draft-item-" + uuid.Must(uuid.NewV7()).String(), Status: ImportItemNeedsReview,
		AnswerType: itemAnswerType, KimNumberID: &kim.ID, TopicID: &topic.ID,
		StatementMD: "Вычислите значение выражения", StatementRaw: "raw",
		SourceURL: "https://example.test/item/1", ReviewReason: "ответ не подтверждён источником",
		Options: itemOptions, CreatedAt: now, UpdatedAt: now,
	}
	base := newImportTestRepo()
	base.years[year.ID] = year
	base.jobs[job.ID] = job
	base.items = append(base.items, item)
	repo := &importMismatchRepo{importTestRepo: base, exam: exam, kim: kim, topic: topic}
	service := NewService(repo, nil, fakeTx{}, importFixedClock{now: now}, nil, discardLogger())

	return &importDraftFixture{
		repo: repo, service: service, job: job, item: item, exam: exam, year: year,
		kim: kim, topic: topic, actorID: uuid.Must(uuid.NewV7()),
		taskID: uuid.Must(uuid.NewV7()), statement: "Вычислите значение выражения",
	}
}

func TestCreateTaskDraftFromImportItemAllowedStatuses(t *testing.T) {
	statuses := []ImportItemStatus{
		ImportItemNeedsReview, ImportItemMapped, ImportItemAwaitingAnswer, ImportItemVerified,
	}
	for _, status := range statuses {
		t.Run(string(status), func(t *testing.T) {
			f := newImportDraftFixture(AnswerTypeShort, string(AnswerTypeShort), nil)
			f.item.Status = status
			f.repo.items[0] = f.item
			if status != ImportItemNeedsReview {
				f.job.NeedsReview = 0
			}
			actor := f.actorID

			item, err := f.service.CreateTaskDraftFromImportItem(context.Background(), f.item.ID, &actor)
			if err != nil {
				t.Fatalf("создать черновик: %v", err)
			}
			if item.Status != ImportItemImported || item.TaskID == nil {
				t.Fatalf("элемент = %+v, ожидалось imported с заданием", item)
			}
			if item.ReviewReason != "ответ не подтверждён источником" {
				t.Fatalf("причина проверки потеряна: %q", item.ReviewReason)
			}
			if len(f.repo.tasks) != 1 {
				t.Fatalf("создано заданий = %d, ожидалось 1", len(f.repo.tasks))
			}
			task := f.repo.tasks[0]
			if task.ID != *item.TaskID || !answerSpecRulesNotSet(task.AnswerSpec) {
				t.Fatalf("задание = %+v, ожидался черновик без правил", task)
			}
			if task.AnswerDisplay != "" {
				t.Fatalf("отображаемый ответ = %q, ожидался пустой", task.AnswerDisplay)
			}
			if task.Difficulty != DifficultyMedium {
				t.Fatalf("сложность = %q, ожидалась medium", task.Difficulty)
			}
			if task.TopicID == nil || *task.TopicID != f.topic.ID || task.KimNumberID != f.kim.ID {
				t.Fatalf("сопоставление задания = topic %v kim %s", task.TopicID, task.KimNumberID)
			}
			if task.Source != "fipi" || task.SourceRef != "https://example.test/item/1" || task.StatementRaw != "raw" {
				t.Fatalf("поля источника = %+v", task)
			}
			if task.CreatedBy == nil || *task.CreatedBy != actor {
				t.Fatalf("автор задания = %v", task.CreatedBy)
			}
			if status == ImportItemNeedsReview {
				if f.job.NeedsReview != 0 || f.job.Verified != 1 {
					t.Fatalf("счётчики работы = %+v", f.job)
				}
			} else if f.job.NeedsReview != 0 || f.job.Verified != 0 {
				t.Fatalf("счётчики работы изменились неожиданно: %+v", f.job)
			}
		})
	}
}

func TestCreateTaskDraftFromImportItemChoiceKeepsOptionsWithoutCorrect(t *testing.T) {
	f := newImportDraftFixture(AnswerTypeShort, "choice", []ImportOption{
		{Label: "1", ContentMD: "Первый вариант"},
		{Label: "2", ContentMD: "Второй вариант"},
	})
	f.item.AnswerCandidate = "1"
	f.repo.items[0] = f.item

	item, err := f.service.CreateTaskDraftFromImportItem(context.Background(), f.item.ID, nil)
	if err != nil {
		t.Fatalf("создать черновик choice: %v", err)
	}
	if item.Status != ImportItemImported || item.TaskID == nil || len(f.repo.tasks) != 1 {
		t.Fatalf("элемент = %+v, заданий = %d", item, len(f.repo.tasks))
	}
	task := f.repo.tasks[0]
	if !answerSpecRulesNotSet(task.AnswerSpec) || task.AnswerDisplay != "" {
		t.Fatalf("черновик choice = %+v", task)
	}
	if len(task.Options) != 2 {
		t.Fatalf("вариантов = %d, ожидалось 2", len(task.Options))
	}
	for index, option := range task.Options {
		if option.Position != index+1 || option.IsCorrect || option.ContentMD == "" {
			t.Fatalf("вариант %d = %+v", index, option)
		}
	}
}

func TestCreateTaskDraftFromImportItemExtendedGetsRules(t *testing.T) {
	f := newImportDraftFixture(AnswerTypeExtended, string(AnswerTypeExtended), []ImportOption{
		{Label: "1", ContentMD: "Лишний вариант"},
	})
	f.item.AnswerDisplay = "Ответ"
	f.repo.items[0] = f.item

	item, err := f.service.CreateTaskDraftFromImportItem(context.Background(), f.item.ID, nil)
	if err != nil {
		t.Fatalf("создать черновик extended: %v", err)
	}
	if item.TaskID == nil || len(f.repo.tasks) != 1 {
		t.Fatalf("элемент = %+v", item)
	}
	task := f.repo.tasks[0]
	kind, err := answerSpecKind(task.AnswerSpec)
	if err != nil || kind != "extended" {
		t.Fatalf("правила extended = %s, ошибка %v", task.AnswerSpec, err)
	}
	if task.AnswerDisplay != "Ответ" || len(task.Options) != 0 {
		t.Fatalf("задание extended = %+v", task)
	}
}

func TestCreateTaskDraftFromImportItemEmptyAnswerTypeMeansShort(t *testing.T) {
	f := newImportDraftFixture(AnswerTypeShort, "", nil)
	item, err := f.service.CreateTaskDraftFromImportItem(context.Background(), f.item.ID, nil)
	if err != nil {
		t.Fatalf("создать черновик: %v", err)
	}
	if item.Status != ImportItemImported || item.TaskID == nil {
		t.Fatalf("элемент = %+v", item)
	}
}

func TestCreateTaskDraftFromImportItemIdempotent(t *testing.T) {
	f := newImportDraftFixture(AnswerTypeShort, string(AnswerTypeShort), nil)
	existing := Task{ID: f.taskID, ExamYearID: f.year.ID, Status: StatusDraft, AnswerSpec: json.RawMessage(`{}`)}
	f.repo.tasks = append(f.repo.tasks, existing)
	taskID := existing.ID
	f.item.TaskID = &taskID
	f.item.Status = ImportItemImported
	f.repo.items[0] = f.item
	f.job.NeedsReview = 0
	f.job.Verified = 1

	item, err := f.service.CreateTaskDraftFromImportItem(context.Background(), f.item.ID, nil)
	if err != nil {
		t.Fatalf("повторный вызов: %v", err)
	}
	if item.TaskID == nil || *item.TaskID != existing.ID {
		t.Fatalf("идентификатор задания = %v, ожидался %s", item.TaskID, existing.ID)
	}
	if len(f.repo.tasks) != 1 || f.repo.created {
		t.Fatalf("создано новое задание: tasks=%d created=%v", len(f.repo.tasks), f.repo.created)
	}
	if f.job.NeedsReview != 0 || f.job.Verified != 1 {
		t.Fatalf("счётчики изменены повторным вызовом: %+v", f.job)
	}
}

func TestCreateTaskDraftFromImportItemDuplicate(t *testing.T) {
	f := newImportDraftFixture(AnswerTypeShort, string(AnswerTypeShort), nil)
	existing := Task{
		ID: f.taskID, ExamYearID: f.year.ID, StatementMD: f.statement,
		ContentHash: TaskContentHash(f.statement, nil), Status: StatusDraft,
		AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["2"]}`),
	}
	f.repo.tasks = append(f.repo.tasks, existing)

	item, err := f.service.CreateTaskDraftFromImportItem(context.Background(), f.item.ID, nil)
	if err != nil {
		t.Fatalf("создать черновик дубликата: %v", err)
	}
	if item.Status != ImportItemDuplicate || item.TaskID == nil || *item.TaskID != existing.ID {
		t.Fatalf("элемент = %+v, ожидался duplicate со ссылкой на существующее задание", item)
	}
	if item.ReviewReason != "ответ не подтверждён источником" {
		t.Fatalf("причина проверки потеряна: %q", item.ReviewReason)
	}
	if len(f.repo.tasks) != 1 || f.repo.created {
		t.Fatalf("создан новый черновик для дубликата: tasks=%d created=%v", len(f.repo.tasks), f.repo.created)
	}
	if f.job.NeedsReview != 0 || f.job.Verified != 1 {
		t.Fatalf("счётчики работы = %+v", f.job)
	}
}

func TestCreateTaskDraftFromImportItemErrors(t *testing.T) {
	tests := []struct {
		name      string
		setup     func(*importDraftFixture)
		wantField string
	}{
		{
			name:      "нет номера КИМ",
			setup:     func(f *importDraftFixture) { f.item.KimNumberID = nil; f.repo.items[0] = f.item },
			wantField: "mapping",
		},
		{
			name:      "нет темы",
			setup:     func(f *importDraftFixture) { f.item.TopicID = nil; f.repo.items[0] = f.item },
			wantField: "mapping",
		},
		{
			name:      "неизвестный тип ответа",
			setup:     func(f *importDraftFixture) { f.item.AnswerType = "unknown"; f.repo.items[0] = f.item },
			wantField: "answer_type",
		},
		{
			name: "номер КИМ не найден",
			setup: func(f *importDraftFixture) {
				missing := uuid.Must(uuid.NewV7())
				f.item.KimNumberID = &missing
				f.repo.items[0] = f.item
			},
			wantField: "kim_number_id",
		},
		{
			name: "номер КИМ другого года",
			setup: func(f *importDraftFixture) {
				f.kim.ExamYearID = uuid.Must(uuid.NewV7())
			},
			wantField: "kim_number_id",
		},
		{
			name: "развёрнутый ответ на коротком номере",
			setup: func(f *importDraftFixture) {
				f.item.AnswerType = string(AnswerTypeExtended)
				f.repo.items[0] = f.item
			},
			wantField: "answer_type",
		},
		{
			name: "короткий ответ на развёрнутом номере",
			setup: func(f *importDraftFixture) {
				f.repo.kim.AnswerType = AnswerTypeExtended
			},
			wantField: "answer_type",
		},
		{
			name: "тема другого трека",
			setup: func(f *importDraftFixture) {
				f.repo.topic.ExamID = uuid.Must(uuid.NewV7())
			},
			wantField: "topic_id",
		},
		{
			name: "тема-раздел",
			setup: func(f *importDraftFixture) {
				f.repo.topic.NodeType = NodeSection
			},
			wantField: "topic_id",
		},
		{
			name:      "пустое условие",
			setup:     func(f *importDraftFixture) { f.item.StatementMD = " "; f.repo.items[0] = f.item },
			wantField: "statement_md",
		},
		{
			name:      "нет источника",
			setup:     func(f *importDraftFixture) { f.item.Source = ""; f.repo.items[0] = f.item },
			wantField: "source",
		},
		{
			name: "недопустимое состояние",
			setup: func(f *importDraftFixture) {
				f.job.NeedsReview = 0
				f.item.Status = ImportItemFailed
				f.repo.items[0] = f.item
			},
			wantField: "status",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newImportDraftFixture(AnswerTypeShort, string(AnswerTypeShort), nil)
			tt.setup(f)
			wantNeedsReview, wantVerified := f.job.NeedsReview, f.job.Verified
			_, err := f.service.CreateTaskDraftFromImportItem(context.Background(), f.item.ID, nil)
			var validation *ValidationError
			if !errors.As(err, &validation) || validation.Field != tt.wantField {
				t.Fatalf("ошибка = %v, ожидалось поле %s", err, tt.wantField)
			}
			if len(f.repo.tasks) != 0 || f.repo.created || f.repo.options {
				t.Fatalf("при ошибке создано задание: tasks=%d created=%v options=%v", len(f.repo.tasks), f.repo.created, f.repo.options)
			}
			stored, getErr := f.repo.GetImportItem(context.Background(), nil, f.item.ID)
			if getErr != nil {
				t.Fatalf("прочитать элемент: %v", getErr)
			}
			if stored.TaskID != nil || stored.Status == ImportItemImported || stored.Status == ImportItemDuplicate {
				t.Fatalf("элемент изменён при ошибке: %+v", stored)
			}
			if f.job.NeedsReview != wantNeedsReview || f.job.Verified != wantVerified {
				t.Fatalf("счётчики изменены при ошибке: %+v", f.job)
			}
		})
	}
}

func TestRetryImportItemDeletesIncompleteDraftWithoutAnswer(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	jobID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	taskID := uuid.Must(uuid.NewV7())
	repo.jobs[jobID] = &ImportJob{ID: jobID, Status: ImportJobCompleted, Processed: 1, Verified: 1}
	repo.tasks = []Task{{ID: taskID, Status: StatusDraft, AnswerSpec: json.RawMessage(`{}`)}}
	repo.items = []ImportQueueItem{{
		ID: itemID, JobID: jobID, Status: ImportItemImported, TaskID: &taskID,
		AnswerVerified: false, AnswerCandidate: "",
	}}
	service := newImportTestService(repo, now)

	item, err := service.RetryImportItem(context.Background(), itemID)
	if err != nil {
		t.Fatalf("повторить импорт неполного черновика: %v", err)
	}
	if item.Status != ImportItemPending || item.TaskID != nil {
		t.Fatalf("элемент = %+v, ожидался pending без задания", item)
	}
	if len(repo.tasks) != 0 {
		t.Fatalf("неполный черновик не удалён: %+v", repo.tasks)
	}
	if repo.items[0].Status != ImportItemPending || repo.items[0].TaskID != nil {
		t.Fatalf("элемент не сохранён: %+v", repo.items[0])
	}
	job := repo.jobs[jobID]
	if job.Processed != 0 || job.Verified != 0 {
		t.Fatalf("счётчики работы = %+v", job)
	}
}
