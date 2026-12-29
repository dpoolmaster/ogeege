package content

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

// TestSubtopicScenarioIntegration проходит сквозной сценарий «Создать подтемы»:
// сборка промпта, разбор ответа модели и массовая замена подтем.
func TestSubtopicScenarioIntegration(t *testing.T) {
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
	defer func() { _ = tx.Rollback(context.Background()) }()

	service := NewService(NewPgRepository(), tx, txOnly{tx: tx}, clock.New(), rand.New(rand.NewSource(1)), discardLogger())

	exam := createExam(t, ctx, service, "subtopics_scenario_"+uuid.Must(uuid.NewV7()).String())
	exam, err = service.UpdateExam(ctx, exam.ID, ExamInput{
		Code: exam.Code, Title: exam.Title, Subject: exam.Subject,
		SubtopicPromptFile: "prompts/themes-oge-math-rubriks-generator.md",
	})
	if err != nil {
		t.Fatalf("задать файл промпта: %v", err)
	}

	section := createTopic(t, ctx, service, exam.ID, nil, "numbers", "Числа и вычисления")
	topic := createTopic(t, ctx, service, exam.ID, &section.ID, "fractions", "Дроби")

	prompt, err := service.BuildSubtopicPrompt(ctx, topic.ID)
	if err != nil {
		t.Fatalf("собрать промпт: %v", err)
	}
	if !contains(prompt.Text, "Числа и вычисления") || !contains(prompt.Text, "Дроби") {
		t.Fatal("в промпте нет названий раздела и темы")
	}

	answer := `[
		{"code":"fractions/common","title":"Обыкновенные дроби","order_index":1,"recommended_grades":[5,6],"content":{"concepts":["доля"]}},
		{"code":"fractions/decimal","title":"Десятичные дроби","order_index":2}
	]`
	result, err := service.ReplaceSubtopicsFromText(ctx, topic.ID, answer)
	if err != nil {
		t.Fatalf("заменить подтемы: %v", err)
	}
	if result.Created != 2 {
		t.Fatalf("создано = %d, ожидалось 2", result.Created)
	}

	subtopics, err := service.ListTopics(ctx, TopicFilter{ParentID: &topic.ID, Limit: 100})
	if err != nil {
		t.Fatalf("выбрать подтемы: %v", err)
	}
	if len(subtopics) != 2 {
		t.Fatalf("подтем = %d, ожидалось 2", len(subtopics))
	}
	for _, subtopic := range subtopics {
		if subtopic.NodeType != NodeSubtopic {
			t.Fatalf("тип подтемы %q = %q", subtopic.Code, subtopic.NodeType)
		}
		if subtopic.ParentID == nil || *subtopic.ParentID != topic.ID {
			t.Fatalf("родитель подтемы %q = %v", subtopic.Code, subtopic.ParentID)
		}
	}

	// Подтема с заданием блокирует повторную замену, дерево остаётся прежним.
	year := createYear(t, ctx, service, exam.ID)
	kim := createKim(t, ctx, service, year.ID, 1, 1, AnswerTypeShort, 1)
	if _, err := service.SetKimTopics(ctx, kim.ID, []KimTopicInput{{TopicID: subtopics[0].ID, Weight: 1}}); err != nil {
		t.Fatalf("связать подтему с номером КИМ: %v", err)
	}
	task, err := service.CreateTask(ctx, TaskInput{
		ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: &subtopics[0].ID,
		Difficulty:  DifficultyEasy,
		StatementMD: "Вычислите $1/2 + 1/3$",
		AnswerSpec:  json.RawMessage(`{"kind":"number","accepted":["5/6"]}`),
		Source:      "scenario",
	})
	if err != nil {
		t.Fatalf("создать задание: %v", err)
	}
	if _, err := service.PublishTask(ctx, task.ID, nil); err != nil {
		t.Fatalf("опубликовать задание: %v", err)
	}

	_, err = service.ReplaceSubtopicsFromText(ctx, topic.ID, `[{"code":"fractions/only","title":"Единственная","order_index":1}]`)
	var conflict *DeleteConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("ошибка = %v, ожидался конфликт", err)
	}
	if conflict.Related[0].Kind != RelatedTasks {
		t.Fatalf("связанные данные = %+v", conflict.Related)
	}

	remaining, err := service.ListTopics(ctx, TopicFilter{ParentID: &topic.ID, Limit: 100})
	if err != nil {
		t.Fatalf("выбрать подтемы после отказа: %v", err)
	}
	if len(remaining) != 2 {
		t.Fatalf("подтем после отказа = %d, ожидалось 2", len(remaining))
	}
}
