package content

import (
	"context"
	"math/rand"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

// TestTheoryScenarioIntegration проходит сквозной сценарий подготовки теории:
// поля трека, сборка промпта для подтемы с предком, ответ модели и создание
// черновой версии без изменения существующей опубликованной версии.
func TestTheoryScenarioIntegration(t *testing.T) {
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

	exam := createExam(t, ctx, service, "theory_scenario_"+uuid.Must(uuid.NewV7()).String())
	exam, err = service.UpdateExam(ctx, exam.ID, ExamInput{
		Code: exam.Code, Title: exam.Title, Subject: exam.Subject,
		TheoryPromptFile: "prompts/theory-generator.md",
		TargetGrade:      intPtr(11),
	})
	if err != nil {
		t.Fatalf("задать поля трека: %v", err)
	}
	if exam.TheoryPromptFile != "prompts/theory-generator.md" || exam.TargetGrade == nil || *exam.TargetGrade != 11 {
		t.Fatalf("поля трека не сохранены: %+v", exam)
	}

	section := createTopic(t, ctx, service, exam.ID, nil, "numbers", "Числа и вычисления")
	topic, err := service.CreateTopic(ctx, TopicInput{
		ExamID: exam.ID, ParentID: &section.ID, Code: "fractions", Title: "Дроби", OrderIndex: 1,
		TargetGrade: intPtr(9),
	})
	if err != nil {
		t.Fatalf("создать крупную тему: %v", err)
	}
	subtopic := createTopic(t, ctx, service, exam.ID, &topic.ID, "fractions.common", "Обыкновенные дроби")

	prompt, err := service.BuildTheoryPrompt(ctx, subtopic.ID)
	if err != nil {
		t.Fatalf("собрать промпт: %v", err)
	}
	for _, want := range []string{
		"Числа и вычисления > Дроби > Обыкновенные дроби",
		"ученика 9 класса",
		"fractions.common",
		"Дополнительные сведения о теме не заполнены.",
	} {
		if !strings.Contains(prompt.Text, want) {
			t.Fatalf("в промпте нет %q:\n%s", want, prompt.Text)
		}
	}
	if strings.Contains(prompt.Text, "{{") {
		t.Fatal("в промпте остались плейсхолдеры")
	}

	beforeTheory, err := service.ListTopics(ctx, TopicFilter{ParentID: &topic.ID, Limit: 100})
	if err != nil {
		t.Fatalf("выбрать темы до создания теории: %v", err)
	}
	if len(beforeTheory) != 1 || beforeTheory[0].HasTheory {
		t.Fatalf("до создания теории has_theory = %+v", beforeTheory)
	}

	existing := createTheory(t, ctx, service, subtopic.ID)
	afterTheory, err := service.ListTopics(ctx, TopicFilter{ParentID: &topic.ID, Limit: 100})
	if err != nil {
		t.Fatalf("выбрать темы после создания теории: %v", err)
	}
	if len(afterTheory) != 1 || !afterTheory[0].HasTheory {
		t.Fatalf("после создания теории has_theory = %+v", afterTheory)
	}
	modelAnswer := "## Обыкновенные дроби\n\nДробь $\\frac{a}{b}$ показывает части целого."
	draft, err := service.CreateTheoryVersion(ctx, TheoryInput{TopicID: subtopic.ID, ContentMD: modelAnswer})
	if err != nil {
		t.Fatalf("создать черновик версии: %v", err)
	}
	if draft.Status != StatusDraft || draft.Version != existing.Version+1 || draft.ContentMD != modelAnswer {
		t.Fatalf("черновик = %+v", draft)
	}

	versions, err := service.ListTheoryVersions(ctx, subtopic.ID)
	if err != nil {
		t.Fatalf("выбрать версии: %v", err)
	}
	if len(versions) != 2 {
		t.Fatalf("версий = %d, ожидалось 2", len(versions))
	}
	unchanged, err := service.GetTheory(ctx, existing.ID)
	if err != nil {
		t.Fatalf("прочитать существующую версию: %v", err)
	}
	if unchanged.Status != StatusPublished || unchanged.ContentMD != existing.ContentMD {
		t.Fatalf("существующая версия изменилась: %+v", unchanged)
	}
}
