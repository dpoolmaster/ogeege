package content

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func TestIncompleteTasksFilterIntegration(t *testing.T) {
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL, 0, 2)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(pool.Close)

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("начать транзакцию: %v", err)
	}
	defer func() {
		_ = tx.Rollback(context.Background())
	}()

	service := NewService(NewPgRepository(), tx, txOnly{tx: tx}, clock.New(), nil, discardLogger())
	exam := createExam(t, ctx, service, "it_incomplete_"+uuid.Must(uuid.NewV7()).String())
	year := createYear(t, ctx, service, exam.ID)
	topic := createNestedTopic(t, ctx, service, exam.ID, "incomplete", "Неполные задания")
	shortKim := createKim(t, ctx, service, year.ID, 1, 1, AnswerTypeShort, 1)
	noRubricKim := createKim(t, ctx, service, year.ID, 2, 2, AnswerTypeExtended, 2)
	withRubricKim := createKim(t, ctx, service, year.ID, 3, 2, AnswerTypeExtended, 2)

	missingReference, err := service.CreateTask(ctx, TaskInput{
		ExamYearID: year.ID, KimNumberID: noRubricKim.ID, TopicID: &topic.ID,
		Difficulty: DifficultyMedium, StatementMD: "Развёрнутое задание без эталона",
		AnswerSpec: json.RawMessage(`{"kind":"extended"}`), Source: "seed",
	})
	if err != nil {
		t.Fatalf("создать задание без эталона: %v", err)
	}
	missingRubric, err := service.CreateTask(ctx, TaskInput{
		ExamYearID: year.ID, KimNumberID: noRubricKim.ID, TopicID: &topic.ID,
		Difficulty: DifficultyMedium, StatementMD: "Развёрнутое задание без рубрики",
		AnswerSpec: json.RawMessage(`{"kind":"extended"}`), Source: "seed",
		ReferenceSolutionMD: "Эталонное решение",
	})
	if err != nil {
		t.Fatalf("создать задание без рубрики: %v", err)
	}
	complete, err := service.CreateTask(ctx, TaskInput{
		ExamYearID: year.ID, KimNumberID: withRubricKim.ID, TopicID: &topic.ID,
		Difficulty: DifficultyMedium, StatementMD: "Полное развёрнутое задание",
		AnswerSpec: json.RawMessage(`{"kind":"extended"}`), Source: "seed",
		ReferenceSolutionMD: "Эталонное решение",
	})
	if err != nil {
		t.Fatalf("создать полное задание: %v", err)
	}
	shortTask := createTask(t, ctx, service, year.ID, shortKim.ID, topic.ID, "Короткое задание")
	draftNoAnswer := &Task{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, KimNumberID: shortKim.ID, TopicID: &topic.ID,
		Difficulty: DifficultyMedium, StatementMD: "Черновик без ответа",
		AnswerSpec: json.RawMessage(`{}`), Source: "fipi", Status: StatusDraft, Version: 1,
		ContentHash: TaskContentHash("Черновик без ответа", nil),
		CreatedAt:   clock.New().Now(), UpdatedAt: clock.New().Now(),
	}
	if err := service.repo.CreateTask(ctx, tx, draftNoAnswer); err != nil {
		t.Fatalf("создать черновик без правил: %v", err)
	}

	rubric, err := service.CreateRubric(ctx, RubricInput{
		KimNumberID: withRubricKim.ID, ExamYearID: year.ID,
		Criteria: RubricCriteria{{Code: "K1", Description: "Решение", MaxPoints: 2}},
	})
	if err != nil {
		t.Fatalf("создать рубрику: %v", err)
	}
	if _, err := service.PublishRubric(ctx, rubric.ID); err != nil {
		t.Fatalf("опубликовать рубрику: %v", err)
	}

	tasks, err := service.ListTasks(ctx, TaskFilter{ExamYearID: &year.ID, Incomplete: true, Limit: 50})
	if err != nil {
		t.Fatalf("список неполных заданий: %v", err)
	}
	found := make(map[uuid.UUID]bool, len(tasks))
	for _, task := range tasks {
		found[task.ID] = true
	}
	if !found[missingReference.ID] {
		t.Fatal("задание без эталона не попало в список неполных")
	}
	if !found[missingRubric.ID] {
		t.Fatal("задание без опубликованной рубрики не попало в список неполных")
	}
	if found[complete.ID] {
		t.Fatal("полное задание попало в список неполных")
	}
	if found[shortTask.ID] {
		t.Fatal("задание с кратким ответом попало в список неполных")
	}
	if !found[draftNoAnswer.ID] {
		t.Fatal("черновик без правил проверки не попал в список неполных")
	}

	all, err := service.ListTasks(ctx, TaskFilter{ExamYearID: &year.ID, Limit: 50})
	if err != nil {
		t.Fatalf("список всех заданий: %v", err)
	}
	flags := make(map[uuid.UUID]bool, len(all))
	for _, task := range all {
		flags[task.ID] = task.HasPublishedRubric
	}
	if !flags[complete.ID] {
		t.Fatal("у полного задания не отмечена опубликованная рубрика")
	}
	if flags[missingRubric.ID] {
		t.Fatal("у задания без рубрики отмечена опубликованная рубрика")
	}
}
