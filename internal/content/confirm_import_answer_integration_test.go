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

func TestConfirmImportItemAnswerCreatesTaskIntegration(t *testing.T) {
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
	exam := createExam(t, ctx, service, "it_confirm_answer_"+uuid.Must(uuid.NewV7()).String())
	year := createYear(t, ctx, service, exam.ID)
	topic := createNestedTopic(t, ctx, service, exam.ID, "confirm-answer", "Ручное подтверждение")
	kim := createKim(t, ctx, service, year.ID, 1, 1, AnswerTypeShort, 1)

	now := clock.New().Now()
	job := &ImportJob{
		ID: uuid.Must(uuid.NewV7()), Kind: ImportKindFipiScan, ExamYearID: year.ID,
		Status: ImportJobCompleted, CreatedAt: now,
	}
	if err := service.repo.CreateImportJob(ctx, tx, job); err != nil {
		t.Fatalf("создать работу импорта: %v", err)
	}

	item := ImportQueueItem{
		ID: uuid.Must(uuid.NewV7()), JobID: job.ID, ExamYearID: year.ID, Source: "fipi",
		ExternalID: "confirm-" + uuid.Must(uuid.NewV7()).String(), Status: ImportItemNeedsReview,
		AnswerType: string(AnswerTypeShort), KesCodes: []string{}, Images: []ImportImage{}, Options: []ImportOption{},
		KimNumberID: &kim.ID, TopicID: &topic.ID, StatementMD: "Вычислите значение выражения",
		ReviewReason: "ответ не подтверждён источником", CreatedAt: now,
	}
	if err := service.repo.CreateImportItems(ctx, tx, []ImportQueueItem{item}); err != nil {
		t.Fatalf("сохранить элемент импорта: %v", err)
	}

	if _, err := service.ConfirmImportItemAnswer(ctx, item.ID, "  ", nil); err == nil {
		t.Fatal("пустой ответ должен отклоняться")
	}

	confirmed, err := service.ConfirmImportItemAnswer(ctx, item.ID, "42", nil)
	if err != nil {
		t.Fatalf("подтвердить ответ: %v", err)
	}
	if confirmed.TaskID == nil {
		t.Fatal("после подтверждения у элемента не появилось задание")
	}
	if confirmed.Status != ImportItemImported {
		t.Fatalf("статус элемента = %s, ожидался imported", confirmed.Status)
	}

	task, err := service.repo.GetTask(ctx, tx, *confirmed.TaskID)
	if err != nil {
		t.Fatalf("прочитать задание: %v", err)
	}
	var spec struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(task.AnswerSpec, &spec); err != nil {
		t.Fatalf("разобрать answer_spec: %v", err)
	}
	if spec.Kind != "digits" {
		t.Fatalf("тип проверки = %s", spec.Kind)
	}
	if task.TopicID == nil || *task.TopicID != topic.ID {
		t.Fatalf("тема задания = %v", task.TopicID)
	}
}
