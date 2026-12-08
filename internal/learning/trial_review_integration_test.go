package learning

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func TestTrialHistoryAndReviewIntegration(t *testing.T) {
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

	userID := uuid.Must(uuid.NewV7())
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM learning.sessions WHERE user_id = $1`, userID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM learning.topic_mastery WHERE user_id = $1`, userID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM learning.kim_mastery WHERE user_id = $1`, userID)
	})

	provider, _ := trialIntegrationContent()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	service := NewService(NewPgRepository(), pool, db.NewTxManager(pool), clock.New(), &fakeGoalProvider{}, provider, nil, logger)

	session, err := service.StartTrial(ctx, userID, "it_trial")
	if err != nil {
		t.Fatalf("начать пробник: %v", err)
	}
	items, err := service.repo.ListSessionItems(ctx, service.db, session.ID)
	if err != nil {
		t.Fatalf("задания сессии: %v", err)
	}
	if _, err := service.SaveTrialAnswer(ctx, userID, session.ID, items[0].ID, "0"); err != nil {
		t.Fatalf("сохранить неверный ответ: %v", err)
	}
	if _, err := service.SaveTrialAnswer(ctx, userID, session.ID, items[1].ID, "2"); err != nil {
		t.Fatalf("сохранить верный ответ: %v", err)
	}
	if _, err := service.SaveTrialAnswer(ctx, userID, session.ID, items[2].ID, "решение"); err != nil {
		t.Fatalf("сохранить ответ части 2: %v", err)
	}
	if _, err := service.CompleteSession(ctx, userID, session.ID); err != nil {
		t.Fatalf("завершить пробник: %v", err)
	}

	history, err := service.trialHistory(ctx, userID)
	if err != nil {
		t.Fatalf("история пробников: %v", err)
	}
	if len(history) != 1 || history[0].SessionID != session.ID {
		t.Fatalf("история = %+v", history)
	}

	if _, err := service.StartTrial(ctx, userID, "it_trial"); err != nil {
		t.Fatalf("начать незавершённый пробник: %v", err)
	}
	history, err = service.trialHistory(ctx, userID)
	if err != nil {
		t.Fatalf("история пробников: %v", err)
	}
	if len(history) != 1 {
		t.Fatalf("незавершённый пробник попал в историю: %+v", history)
	}

	view, err := service.Result(ctx, userID, session.ID)
	if err != nil {
		t.Fatalf("результат пробника: %v", err)
	}
	if view.Review == nil || view.Review.ErrorCount != 1 || view.Review.PendingCount != 1 || !view.Review.Available {
		t.Fatalf("разбор в результате = %+v", view.Review)
	}

	review, err := service.StartTrialReview(ctx, userID, session.ID)
	if err != nil {
		t.Fatalf("начать разбор: %v", err)
	}
	if review.Kind != SessionKindReview {
		t.Fatalf("вид сессии = %s", review.Kind)
	}
	reviewItems, err := service.repo.ListSessionItems(ctx, service.db, review.ID)
	if err != nil {
		t.Fatalf("задания разбора: %v", err)
	}
	if len(reviewItems) != 1 || reviewItems[0].TaskID != provider.tasks[0].ID {
		t.Fatalf("состав разбора = %+v", reviewItems)
	}

	again, err := service.StartTrialReview(ctx, userID, session.ID)
	if err != nil {
		t.Fatalf("повторный разбор: %v", err)
	}
	if again.ID != review.ID {
		t.Fatalf("создан дубликат разбора: %s != %s", again.ID, review.ID)
	}

	if _, err := service.CompleteSession(ctx, userID, review.ID); err != nil {
		t.Fatalf("завершить разбор: %v", err)
	}

	provider.tasks[0].Status = content.StatusDraft
	view, err = service.Result(ctx, userID, session.ID)
	if err != nil {
		t.Fatalf("результат пробника: %v", err)
	}
	if view.Review == nil || view.Review.UnavailableCount != 1 || view.Review.Available {
		t.Fatalf("недоступное задание не учтено: %+v", view.Review)
	}

	if _, err := service.StartTrialReview(ctx, userID, session.ID); !errors.Is(err, ErrNoReviewTasks) {
		t.Fatalf("ошибка = %v, ожидалась ErrNoReviewTasks", err)
	}

	if _, err := service.StartTrialReview(ctx, uuid.Must(uuid.NewV7()), session.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("чужой разбор: %v", err)
	}
}
