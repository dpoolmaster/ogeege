package content

import (
	"context"
	"encoding/json"
	"math/rand"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func TestDrawingReferencesIntegration(t *testing.T) {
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

	service := NewService(NewPgRepository(), tx, txOnly{tx: tx}, clock.New(), rand.New(rand.NewSource(1)), discardLogger())
	exam := createExam(t, ctx, service, "it_drawing_refs_"+uuid.Must(uuid.NewV7()).String())
	year := createYear(t, ctx, service, exam.ID)
	kim := createKim(t, ctx, service, year.ID, 1, 1, AnswerTypeShort, 1)
	topic := createNestedTopic(t, ctx, service, exam.ID, "drawings", "Рисунки")
	if _, err := service.SetKimTopics(ctx, kim.ID, []KimTopicInput{{TopicID: topic.ID, Weight: 1}}); err != nil {
		t.Fatalf("связать тему: %v", err)
	}

	drawingID := uuid.Must(uuid.NewV7())
	drawingURL := "/drawings/" + drawingID.String() + ".svg"
	markdown := "![Рисунок](" + drawingURL + ")"

	if _, err := service.CreateTheoryVersion(ctx, TheoryInput{TopicID: topic.ID, ContentMD: "Теория " + markdown}); err != nil {
		t.Fatalf("создать теорию: %v", err)
	}

	optionID := uuid.Must(uuid.NewV7())
	otherOptionID := uuid.Must(uuid.NewV7())
	task, err := service.CreateTask(ctx, TaskInput{
		ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: &topic.ID,
		Difficulty: DifficultyEasy, StatementMD: "Условие " + markdown,
		ReferenceSolutionMD: "Решение " + markdown,
		AnswerSpec:          json.RawMessage(`{"kind":"choice","option_ids":["` + optionID.String() + `"]}`),
		Source:              "seed",
		Options: []TaskOptionInput{
			{ID: optionID, Position: 1, ContentMD: "Вариант " + markdown, IsCorrect: true},
			{ID: otherOptionID, Position: 2, ContentMD: "Другой вариант"},
		},
	})
	if err != nil {
		t.Fatalf("создать задание: %v", err)
	}
	if _, err := service.PublishTask(ctx, task.ID); err != nil {
		t.Fatalf("опубликовать задание: %v", err)
	}
	if _, err := service.UpdateTask(ctx, task.ID, TaskInput{
		ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: &topic.ID,
		Difficulty: DifficultyEasy, StatementMD: "Новое условие",
		ReferenceSolutionMD: "Новое решение",
		AnswerSpec:          json.RawMessage(`{"kind":"choice","option_ids":["` + optionID.String() + `"]}`),
		Source:              "seed",
		Options: []TaskOptionInput{
			{ID: optionID, Position: 1, ContentMD: "Новый вариант", IsCorrect: true},
			{ID: otherOptionID, Position: 2, ContentMD: "Другой вариант"},
		},
	}); err != nil {
		t.Fatalf("обновить задание: %v", err)
	}

	secondOptionID := uuid.Must(uuid.NewV7())
	if _, err := service.CreateTask(ctx, TaskInput{
		ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: &topic.ID,
		Difficulty: DifficultyEasy, StatementMD: "Текущее условие " + markdown,
		ReferenceSolutionMD: "Текущее решение " + markdown,
		AnswerSpec:          json.RawMessage(`{"kind":"choice","option_ids":["` + secondOptionID.String() + `"]}`),
		Source:              "seed",
		Options: []TaskOptionInput{
			{ID: secondOptionID, Position: 1, ContentMD: "Текущий вариант " + markdown, IsCorrect: true},
			{ID: uuid.Must(uuid.NewV7()), Position: 2, ContentMD: "Другой вариант"},
		},
	}); err != nil {
		t.Fatalf("создать второе задание: %v", err)
	}

	references, err := service.DrawingReferences(ctx, drawingURL)
	if err != nil {
		t.Fatalf("проверить ссылки: %v", err)
	}
	got := make(map[string]int)
	for _, ref := range references {
		got[ref.Kind+":"+ref.Field] += ref.Count
	}
	for _, key := range []string{
		RelatedTheory + ":content_md",
		RelatedTasks + ":statement_md",
		RelatedTasks + ":reference_solution_md",
		RelatedTaskOptions + ":content_md",
		RelatedTaskVersions + ":statement_md",
		RelatedTaskVersions + ":reference_solution_md",
	} {
		if got[key] == 0 {
			t.Fatalf("нет ссылки %s: %+v", key, got)
		}
	}

	otherURL := "/drawings/" + uuid.Must(uuid.NewV7()).String() + ".svg"
	empty, err := service.DrawingReferences(ctx, otherURL)
	if err != nil {
		t.Fatalf("проверить отсутствие ссылок: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("ожидалось пусто, получено %+v", empty)
	}
}
