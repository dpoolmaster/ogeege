package content

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestAnswerSpecRulesNotSet(t *testing.T) {
	tests := []struct {
		name string
		spec string
		want bool
	}{
		{name: "пусто", spec: "", want: true},
		{name: "пробелы", spec: "  ", want: true},
		{name: "пустой объект", spec: `{}`, want: true},
		{name: "пустой kind", spec: `{"kind":""}`, want: true},
		{name: "пробельный kind", spec: `{"kind":"  "}`, want: true},
		{name: "числовой ответ", spec: `{"kind":"number","accepted":["2"]}`},
		{name: "развёрнутый ответ", spec: `{"kind":"extended"}`},
		{name: "некорректный JSON", spec: `{`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := answerSpecRulesNotSet(json.RawMessage(tt.spec))
			if got != tt.want {
				t.Fatalf("answerSpecRulesNotSet(%q) = %v, ожидалось %v", tt.spec, got, tt.want)
			}
			if AnswerSpecRulesNotSet(json.RawMessage(tt.spec)) != tt.want {
				t.Fatal("экспортируемый хелпер должен возвращать то же значение")
			}
		})
	}
}

func incompleteTaskFixture() (validationRepo, TaskInput) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	repo := validationRepo{
		exam:  &Exam{ID: examID, Code: "oge_math", Status: StatusPublished},
		year:  &ExamYear{ID: yearID, ExamID: examID, Year: 2027},
		kim:   &KimNumber{ID: kimID, ExamYearID: yearID, Number: 1, Part: 1, AnswerType: AnswerTypeShort, MaxPrimaryScore: 1},
		topic: &Topic{ID: topicID, ExamID: examID, Code: "1.1", Title: "Тема", NodeType: NodeTopic},
	}
	input := TaskInput{
		ExamYearID: yearID, KimNumberID: kimID, TopicID: &topicID,
		Difficulty: DifficultyMedium, StatementMD: "Условие задания", Source: "fipi",
		AnswerSpec: json.RawMessage(`{}`),
	}

	return repo, input
}

func TestValidateTaskIncompleteDraftRules(t *testing.T) {
	repo, input := incompleteTaskFixture()
	service := NewService(&repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	tests := []struct {
		name            string
		input           TaskInput
		forPublish      bool
		allowIncomplete bool
		wantError       bool
	}{
		{name: "черновик без правил разрешён", input: input, allowIncomplete: true},
		{name: "обычное создание без правил отклоняется", input: input, wantError: true},
		{name: "публикация без правил отклоняется", input: input, forPublish: true, allowIncomplete: true, wantError: true},
		{name: "черновик с выбранным choice без правильного отклоняется", input: withField(input, func(in *TaskInput) {
			in.AnswerSpec = json.RawMessage(`{"kind":"choice"}`)
			in.Options = []TaskOptionInput{
				{ID: uuid.Must(uuid.NewV7()), Position: 1, ContentMD: "А"},
				{ID: uuid.Must(uuid.NewV7()), Position: 2, ContentMD: "Б"},
			}
		}), allowIncomplete: true, wantError: true},
		{name: "черновик с вариантами без правил разрешён", input: withField(input, func(in *TaskInput) {
			in.AnswerSpec = json.RawMessage(`{}`)
			in.Options = []TaskOptionInput{
				{ID: uuid.Must(uuid.NewV7()), Position: 1, ContentMD: "А"},
				{ID: uuid.Must(uuid.NewV7()), Position: 2, ContentMD: "Б"},
			}
		}), allowIncomplete: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := service.validateTask(context.Background(), service.db, tt.input, tt.forPublish, tt.allowIncomplete)
			if tt.wantError {
				var validation *ValidationError
				if !errors.As(err, &validation) || validation.Field != "answer_spec" && validation.Field != "options" {
					t.Fatalf("ошибка = %v, ожидалась ошибка правил или вариантов", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
		})
	}
}

func TestValidateTaskOptionsIncompleteDraft(t *testing.T) {
	first := uuid.Must(uuid.NewV7())
	second := uuid.Must(uuid.NewV7())
	options := []TaskOptionInput{
		{ID: first, Position: 1, ContentMD: "Первый"},
		{ID: second, Position: 2, ContentMD: "Второй"},
	}

	tests := []struct {
		name    string
		spec    string
		options []TaskOptionInput
		wantErr bool
	}{
		{name: "пустые правила и варианты без правильного", spec: `{}`, options: options},
		{name: "пустая строка правил", spec: ``, options: options},
		{name: "пустой kind", spec: `{"kind":""}`, options: options},
		{name: "choice без правильного отклоняется", spec: `{"kind":"choice"}`, options: options, wantErr: true},
		{name: "choice с правильным без option_ids отклоняется", spec: `{"kind":"choice"}`, options: []TaskOptionInput{
			{ID: first, Position: 1, ContentMD: "Первый", IsCorrect: true},
			{ID: second, Position: 2, ContentMD: "Второй"},
		}, wantErr: true},
		{name: "варианты для другого типа отклоняются", spec: `{"kind":"number","accepted":["2"]}`, options: options, wantErr: true},
		{name: "структурные ошибки остаются ошибками", spec: `{}`, options: []TaskOptionInput{
			{ID: first, Position: 1, ContentMD: ""},
			{ID: second, Position: 2, ContentMD: "Второй"},
		}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateTaskOptions(json.RawMessage(tt.spec), tt.options)
			if tt.wantErr && err == nil {
				t.Fatal("ожидалась ошибка")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
		})
	}
}

func newIncompleteTaskRepo() (*taskChangesTestRepo, *ExamYear, *KimNumber, *Topic) {
	repo := newTaskChangesTestRepo()
	examID := uuid.Must(uuid.NewV7())
	year := &ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: examID, Year: 2027}
	kim := &KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Number: 1, Part: 1, AnswerType: AnswerTypeShort, MaxPrimaryScore: 1}
	topic := &Topic{ID: uuid.Must(uuid.NewV7()), ExamID: examID, Code: "1.1", Title: "Тема", NodeType: NodeTopic}
	repo.years[year.ID] = year
	repo.kims[kim.ID] = kim
	repo.topics[topic.ID] = topic
	repo.LinkKimTopic(kim.ID, topic.ID)

	return repo, year, kim, topic
}

func TestCreateTaskRejectsMissingAnswerRules(t *testing.T) {
	repo, year, kim, topic := newIncompleteTaskRepo()
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	_, err := service.CreateTask(context.Background(), TaskInput{
		ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: &topic.ID,
		Difficulty: DifficultyMedium, StatementMD: "Условие", Source: "fipi",
		AnswerSpec: json.RawMessage(`{}`),
	})
	var validation *ValidationError
	if !errors.As(err, &validation) || validation.Field != "answer_spec" {
		t.Fatalf("ошибка = %v, ожидалась ошибка answer_spec", err)
	}
	if len(repo.tasks) != 0 {
		t.Fatalf("задание создано без правил: %+v", repo.tasks)
	}
}

func TestUpdateTaskIncompleteRules(t *testing.T) {
	repo, year, kim, topic := newIncompleteTaskRepo()
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
	baseInput := TaskInput{
		ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: &topic.ID,
		Difficulty: DifficultyMedium, StatementMD: "Условие", Source: "fipi",
		AnswerSpec: json.RawMessage(`{}`),
	}

	t.Run("сохраняет неполный черновик без правил", func(t *testing.T) {
		task := &Task{
			ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, KimNumberID: kim.ID,
			TopicID: &topic.ID, Difficulty: DifficultyMedium, StatementMD: "Старое условие",
			Source: "fipi", AnswerSpec: json.RawMessage(`{}`), Status: StatusDraft, Version: 1,
		}
		repo.tasks[task.ID] = task
		updated, err := service.UpdateTask(context.Background(), task.ID, baseInput, nil)
		if err != nil {
			t.Fatalf("сохранить черновик: %v", err)
		}
		if !answerSpecRulesNotSet(updated.AnswerSpec) {
			t.Fatalf("правила неожиданно заданы: %s", updated.AnswerSpec)
		}
		if updated.StatementMD != "Условие" {
			t.Fatalf("условие = %q", updated.StatementMD)
		}
	})

	t.Run("нельзя убрать правила у полного задания", func(t *testing.T) {
		task := &Task{
			ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, KimNumberID: kim.ID,
			TopicID: &topic.ID, Difficulty: DifficultyMedium, StatementMD: "Условие",
			Source: "fipi", AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["2"]}`),
			Status: StatusDraft, Version: 1,
		}
		repo.tasks[task.ID] = task
		_, err := service.UpdateTask(context.Background(), task.ID, baseInput, nil)
		var validation *ValidationError
		if !errors.As(err, &validation) || validation.Field != "answer_spec" {
			t.Fatalf("ошибка = %v, ожидалась ошибка answer_spec", err)
		}
		if string(repo.tasks[task.ID].AnswerSpec) != `{"kind":"number","accepted":["2"]}` {
			t.Fatal("правила полного задания изменены")
		}
	})

	t.Run("можно задать правила в неполном черновике", func(t *testing.T) {
		task := &Task{
			ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, KimNumberID: kim.ID,
			TopicID: &topic.ID, Difficulty: DifficultyMedium, StatementMD: "Условие",
			Source: "fipi", AnswerSpec: json.RawMessage(`{}`), Status: StatusDraft, Version: 1,
		}
		repo.tasks[task.ID] = task
		input := baseInput
		input.AnswerSpec = json.RawMessage(`{"kind":"number","accepted":["2"]}`)
		updated, err := service.UpdateTask(context.Background(), task.ID, input, nil)
		if err != nil {
			t.Fatalf("задать правила: %v", err)
		}
		if string(updated.AnswerSpec) != `{"kind":"number","accepted":["2"]}` {
			t.Fatalf("правила = %s", updated.AnswerSpec)
		}
	})
}

func TestUpdateTaskSyncsLinkedImportItemMapping(t *testing.T) {
	repo, year, kim, topic := newIncompleteTaskRepo()
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
	task := &Task{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, KimNumberID: kim.ID,
		TopicID: &topic.ID, Difficulty: DifficultyMedium, StatementMD: "Условие",
		Source: "fipi", AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["2"]}`),
		Status: StatusDraft, Version: 1,
	}
	repo.tasks[task.ID] = task
	newTopic := &Topic{ID: uuid.Must(uuid.NewV7()), ExamID: year.ExamID, Code: "1.2", Title: "Новая тема", NodeType: NodeTopic}
	repo.topics[newTopic.ID] = newTopic
	repo.LinkKimTopic(kim.ID, newTopic.ID)

	input := TaskInput{
		ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: &newTopic.ID,
		Difficulty: DifficultyMedium, StatementMD: "Условие", Source: "fipi",
		AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["2"]}`),
	}
	if _, err := service.UpdateTask(context.Background(), task.ID, input, nil); err != nil {
		t.Fatalf("обновить задание: %v", err)
	}
	if len(repo.synced) != 1 {
		t.Fatalf("вызовов синхронизации = %d", len(repo.synced))
	}
	synced := repo.synced[0]
	if synced.taskID != task.ID || synced.kimNumberID != kim.ID || synced.topicID == nil || *synced.topicID != newTopic.ID {
		t.Fatalf("синхронизировано = %+v", synced)
	}
}

func TestPublishTaskRejectsMissingAnswerRules(t *testing.T) {
	repo, year, kim, topic := newIncompleteTaskRepo()
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
	task := &Task{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, KimNumberID: kim.ID,
		TopicID: &topic.ID, Difficulty: DifficultyMedium, StatementMD: "Условие",
		Source: "fipi", AnswerSpec: json.RawMessage(`{}`), Status: StatusDraft, Version: 1,
	}
	repo.tasks[task.ID] = task

	_, err := service.PublishTask(context.Background(), task.ID, nil)
	var validation *ValidationError
	if !errors.As(err, &validation) || validation.Field != "answer_spec" {
		t.Fatalf("ошибка = %v, ожидалась ошибка answer_spec", err)
	}
	if repo.tasks[task.ID].Status != StatusDraft {
		t.Fatal("неполное задание не должно публиковаться")
	}
}
