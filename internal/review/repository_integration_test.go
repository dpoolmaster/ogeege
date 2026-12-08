package review

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

func TestRepositoryIntegration(t *testing.T) {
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

	repo := NewPgRepository()
	now := time.Now().UTC()
	answerID := uuid.Must(uuid.NewV7())
	sla := now.Add(time.Hour)
	item := &QueueItem{
		ID: uuid.Must(uuid.NewV7()), Kind: KindLowConfidence, RefID: answerID, Priority: PriorityNeedsHuman,
		Status: StatusPending, Snapshot: json.RawMessage(`{"statement":"x"}`), AIDraft: json.RawMessage(`{"awarded_points":1}`),
		MaxPoints: 2, SLAAt: &sla, CreatedAt: now, UpdatedAt: now,
	}
	created, err := repo.InsertQueue(ctx, tx, item)
	if err != nil || !created {
		t.Fatalf("поставить работу: %v, created=%v", err, created)
	}
	created, err = repo.InsertQueue(ctx, tx, item)
	if err != nil || created {
		t.Fatalf("повтор создал дубликат: %v", err)
	}

	reviewer := uuid.Must(uuid.NewV7())
	assigned, err := repo.Assign(ctx, tx, item.ID, reviewer, now)
	if err != nil || assigned.Status != StatusAssigned || assigned.AssigneeID == nil || *assigned.AssigneeID != reviewer {
		t.Fatalf("назначение = %+v, ошибка = %v", assigned, err)
	}
	if _, err := repo.Assign(ctx, tx, item.ID, uuid.Must(uuid.NewV7()), now); err == nil {
		t.Fatal("повторная выдача другому методисту должна отклоняться")
	}

	decision := &Decision{
		ID: uuid.Must(uuid.NewV7()), QueueID: item.ID, ReviewerID: reviewer, AwardedPoints: 2,
		Comment: "принято", ChangedFromAI: true, CreatedAt: now,
	}
	created, err = repo.InsertDecision(ctx, tx, decision)
	if err != nil || !created {
		t.Fatalf("сохранить решение: %v", err)
	}
	if err := repo.MarkDecided(ctx, tx, item.ID, now); err != nil {
		t.Fatalf("закрыть работу: %v", err)
	}
	loaded, err := repo.GetQueue(ctx, tx, item.ID)
	if err != nil || loaded.Status != StatusDecided {
		t.Fatalf("работа = %+v, ошибка = %v", loaded, err)
	}

	appeal := &Appeal{
		ID: uuid.Must(uuid.NewV7()), AnswerID: answerID, UserID: uuid.Must(uuid.NewV7()),
		Comment: "не согласен", Status: "pending", CreatedAt: now,
	}
	if err := repo.InsertAppeal(ctx, tx, appeal); err != nil {
		t.Fatalf("создать апелляцию: %v", err)
	}
	active, err := repo.GetActiveAppeal(ctx, tx, answerID)
	if err != nil || active.ID != appeal.ID {
		t.Fatalf("апелляция = %+v, ошибка = %v", active, err)
	}
	if err := repo.MarkAppealDecided(ctx, tx, appeal.ID, now); err != nil {
		t.Fatalf("закрыть апелляцию: %v", err)
	}
}
