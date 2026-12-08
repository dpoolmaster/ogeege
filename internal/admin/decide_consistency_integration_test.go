package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/learning"
	"oge-ege/internal/review"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

// TestDecideReviewConsistencyIntegration проверяет, что решение методиста
// применяется к очереди и учебному циклу согласованно: параллельные разные
// решения по одной работе дают ровно одно сохранённое решение.
func TestDecideReviewConsistencyIntegration(t *testing.T) {
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL, 0, 4)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(pool.Close)

	userID := uuid.Must(uuid.NewV7())
	sessionID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	answerID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	now := time.Now().UTC()

	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM learning.sessions WHERE user_id = $1`, userID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM learning.topic_mastery WHERE user_id = $1`, userID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM learning.kim_mastery WHERE user_id = $1`, userID)
	})

	snapshot, err := json.Marshal(learning.TaskSnapshot{
		TaskID: uuid.Must(uuid.NewV7()), KimNumberID: kimID, TopicID: &topicID, MaxPoints: 2,
		Difficulty: "medium", StatementMD: "Задание",
		AnswerSpec: json.RawMessage(`{"kind":"extended"}`), ReferenceSolutionMD: "## Эталон",
		Rubric: []learning.RubricCriterionSnapshot{{Code: "C1", Description: "Решение", MaxPoints: 2}},
	})
	if err != nil {
		t.Fatalf("снимок: %v", err)
	}

	if _, err := pool.Exec(ctx, `
INSERT INTO learning.sessions (id, user_id, exam_id, exam_year_id, kind, status, started_at, finished_at, created_at)
VALUES ($1, $2, $3, $4, 'practice', 'completed', $5, $5, $5)
`, sessionID, userID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), now); err != nil {
		t.Fatalf("вставить сессию: %v", err)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO learning.session_items (id, session_id, position, task_id, task_snapshot, max_points, status)
VALUES ($1, $2, 1, $3, $4::jsonb, 2, 'answered')
`, itemID, sessionID, uuid.Must(uuid.NewV7()), string(snapshot)); err != nil {
		t.Fatalf("вставить задание: %v", err)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO learning.answers (id, session_item_id, raw_answer, normalized_answer, status, awarded_points, check_kind, created_at)
VALUES ($1, $2, 'решение', '', 'in_review', 0, 'extended', $3)
`, answerID, itemID, now); err != nil {
		t.Fatalf("вставить ответ: %v", err)
	}

	queueItem := &review.QueueItem{
		ID: uuid.Must(uuid.NewV7()), Kind: review.KindLowConfidence, RefID: answerID,
		Priority: review.PriorityNeedsHuman, Status: review.StatusPending,
		Snapshot: json.RawMessage(`{}`), AIDraft: json.RawMessage(`{"awarded_points":1}`),
		MaxPoints: 2, CreatedAt: now, UpdatedAt: now,
	}
	if created, err := review.NewPgRepository().InsertQueue(ctx, pool, queueItem); err != nil || !created {
		t.Fatalf("поставить работу: %v, created=%v", err, created)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM review.decisions WHERE queue_id = $1`, queueItem.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM review.queue WHERE id = $1`, queueItem.ID)
	})

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	reviewService := review.NewService(review.NewPgRepository(), pool, db.NewTxManager(pool), clock.New(), 48, logger)
	learningService := learning.NewService(learning.NewPgRepository(), pool, db.NewTxManager(pool), clock.New(), nil, nil, nil, logger)
	service := NewService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{}, pool, db.NewTxManager(pool), clock.New(), logger)
	service.ConfigureIntegrations(nil, reviewService, learningService)

	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
	points := []float64{2, 0}
	var wg sync.WaitGroup
	errs := make(chan error, len(points))
	for _, value := range points {
		wg.Add(1)
		go func(awarded float64) {
			defer wg.Done()
			_, err := service.DecideReview(context.Background(), actor, queueItem.ID, awarded, "решение", nil)
			errs <- err
		}(value)
	}
	wg.Wait()
	close(errs)

	success, conflicts := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, review.ErrConflict):
			conflicts++
		default:
			t.Fatalf("неожиданная ошибка: %v", err)
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatalf("успешных = %d, конфликтов = %d, ожидалось 1 и 1", success, conflicts)
	}

	var decisions int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM review.decisions WHERE queue_id = $1`, queueItem.ID).Scan(&decisions); err != nil {
		t.Fatalf("посчитать решения: %v", err)
	}
	if decisions != 1 {
		t.Fatalf("решений = %d, ожидалось 1", decisions)
	}
	storedQueue, err := reviewService.Get(ctx, queueItem.ID)
	if err != nil || storedQueue.Status != review.StatusDecided {
		t.Fatalf("работа = %+v, ошибка = %v", storedQueue, err)
	}
	storedAnswer, err := learning.NewPgRepository().GetAnswer(ctx, pool, answerID)
	if err != nil {
		t.Fatalf("ответ: %v", err)
	}
	if storedAnswer.Status != learning.AnswerReviewed {
		t.Fatalf("ответ не закрыт решением: %+v", storedAnswer)
	}
	masteryList, err := learning.NewPgRepository().ListTopicMastery(ctx, pool, userID)
	if err != nil {
		t.Fatalf("освоение: %v", err)
	}
	attempts := 0
	for _, item := range masteryList {
		if item.TopicID == topicID {
			attempts = item.Attempts
		}
	}
	if attempts != 1 {
		t.Fatalf("попыток = %d, ожидалось ровно 1", attempts)
	}
}
