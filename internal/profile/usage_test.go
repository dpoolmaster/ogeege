package profile

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestExamUsage(t *testing.T) {
	env := newTestEnv()
	examID := uuid.Must(uuid.NewV7())
	userID := uuid.Must(uuid.NewV7())

	usage, err := env.service.ExamUsage(context.Background(), examID)
	if err != nil {
		t.Fatalf("проверка использования: %v", err)
	}
	if usage.StudyGoals != 0 {
		t.Fatalf("цели = %d, ожидалось 0", usage.StudyGoals)
	}

	env.repo.goals[userID] = []*StudyGoal{{ID: uuid.Must(uuid.NewV7()), UserID: userID, ExamID: examID}}
	usage, err = env.service.ExamUsage(context.Background(), examID)
	if err != nil {
		t.Fatalf("проверка использования: %v", err)
	}
	if usage.StudyGoals != 1 {
		t.Fatalf("цели = %d, ожидалось 1", usage.StudyGoals)
	}
}

type orderEraser struct {
	order *[]string
}

func (e orderEraser) ErasePII(context.Context, uuid.UUID) error {
	*e.order = append(*e.order, "erase")
	return nil
}

type orderAnonymizer struct {
	order *[]string
}

func (a orderAnonymizer) AnonymizeAccount(context.Context, uuid.UUID) error {
	*a.order = append(*a.order, "anonymize")
	return nil
}

func TestDeleteAccountErasesPIIBeforeAnonymizing(t *testing.T) {
	repo := newFakeRepo()
	order := make([]string, 0, 6)
	clk := &testClock{now: time.Date(2026, time.November, 26, 12, 0, 0, 0, time.UTC)}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	service := NewService(repo, nil, fakeTx{}, clk, orderAnonymizer{order: &order}, logger)
	service.SetPIIErasers(orderEraser{order: &order}, orderEraser{order: &order})

	userID := uuid.Must(uuid.NewV7())
	for i := 0; i < 2; i++ {
		if err := service.DeleteAccount(context.Background(), userID); err != nil {
			t.Fatalf("удаление аккаунта: %v", err)
		}
	}

	want := []string{"erase", "erase", "anonymize", "erase", "erase", "anonymize"}
	if len(order) != len(want) {
		t.Fatalf("порядок = %v, ожидалось %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("порядок = %v, ожидалось %v", order, want)
		}
	}
}
