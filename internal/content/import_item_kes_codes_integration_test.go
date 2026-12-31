package content

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func TestImportItemNilKesCodesIntegration(t *testing.T) {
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
	exam := createExam(t, ctx, service, "it_nil_kes_"+uuid.Must(uuid.NewV7()).String())
	year := createYear(t, ctx, service, exam.ID)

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
		ExternalID: "nil-kes-" + uuid.Must(uuid.NewV7()).String(), Status: ImportItemNeedsReview,
		KesCodes: nil, StatementMD: "Условие без КЭС", CreatedAt: now, UpdatedAt: now,
	}
	if err := service.repo.CreateImportItems(ctx, tx, []ImportQueueItem{item}); err != nil {
		t.Fatalf("создать элемент импорта без КЭС: %v", err)
	}

	stored, err := service.repo.GetImportItem(ctx, tx, item.ID)
	if err != nil {
		t.Fatalf("прочитать элемент импорта: %v", err)
	}
	if len(stored.KesCodes) != 0 {
		t.Fatalf("КЭС созданного элемента = %v, ожидался пустой список", stored.KesCodes)
	}

	stored.KesCodes = nil
	if err := service.repo.UpdateImportItem(ctx, tx, stored); err != nil {
		t.Fatalf("обновить элемент импорта без КЭС: %v", err)
	}
	updated, err := service.repo.GetImportItem(ctx, tx, item.ID)
	if err != nil {
		t.Fatalf("прочитать обновлённый элемент импорта: %v", err)
	}
	if len(updated.KesCodes) != 0 {
		t.Fatalf("КЭС обновлённого элемента = %v, ожидался пустой список", updated.KesCodes)
	}
}
