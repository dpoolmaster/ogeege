package learning

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"oge-ege/internal/shared/db"
)

// TestProgressSnapshotQueriesIntegration проверяет, что выборки снимка
// возвращают данные только владельца и только выбранного учебного года,
// а в снимок попадают лишь итоговые статусы ответов.
func TestProgressSnapshotQueriesIntegration(t *testing.T) {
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

	repo := NewPgRepository()
	owner := uuid.New()
	other := uuid.New()
	examID := uuid.New()
	yearID := uuid.New()
	otherYearID := uuid.New()
	topicID := uuid.New()
	kimID := uuid.New()
	taskID := uuid.New()
	now := time.Now().UTC()

	t.Cleanup(func() {
		background := context.Background()
		_, _ = pool.Exec(background, `DELETE FROM learning.answers WHERE session_item_id IN (SELECT id FROM learning.session_items WHERE session_id IN (SELECT id FROM learning.sessions WHERE user_id = ANY($1)))`, []uuid.UUID{owner, other})
		_, _ = pool.Exec(background, `DELETE FROM learning.session_items WHERE session_id IN (SELECT id FROM learning.sessions WHERE user_id = ANY($1))`, []uuid.UUID{owner, other})
		_, _ = pool.Exec(background, `DELETE FROM learning.session_results WHERE session_id IN (SELECT id FROM learning.sessions WHERE user_id = ANY($1))`, []uuid.UUID{owner, other})
		_, _ = pool.Exec(background, `DELETE FROM learning.sessions WHERE user_id = ANY($1)`, []uuid.UUID{owner, other})
		_, _ = pool.Exec(background, `DELETE FROM learning.study_plans WHERE user_id = ANY($1)`, []uuid.UUID{owner, other})
	})

	ownerSession := insertSnapshotSession(t, ctx, pool, owner, examID, yearID, now)
	otherSession := insertSnapshotSession(t, ctx, pool, other, examID, yearID, now)
	otherYearSession := insertSnapshotSession(t, ctx, pool, owner, examID, otherYearID, now)

	finalStatuses := []AnswerStatus{AnswerChecked, AnswerAIChecked, AnswerReviewed}
	for i, status := range finalStatuses {
		insertSnapshotItem(t, ctx, pool, ownerSession, taskID, topicID, kimID, status, boolPointer(true), now, i+1)
	}
	for i, status := range []AnswerStatus{AnswerSubmitted, AnswerPending, AnswerInReview} {
		insertSnapshotItem(t, ctx, pool, ownerSession, taskID, topicID, kimID, status, nil, now, i+10)
	}
	insertSnapshotItem(t, ctx, pool, otherSession, taskID, topicID, kimID, AnswerChecked, boolPointer(true), now, 1)
	insertSnapshotItem(t, ctx, pool, otherYearSession, taskID, topicID, kimID, AnswerChecked, boolPointer(true), now, 1)

	sessions, err := repo.ListProgressSessions(ctx, pool, owner, yearID)
	if err != nil {
		t.Fatalf("сессии: %v", err)
	}
	if len(sessions) != 1 || sessions[0].SessionID != ownerSession {
		t.Fatalf("сессии = %+v, ожидалась только сессия владельца за год", sessions)
	}

	items, err := repo.ListProgressItems(ctx, pool, owner, yearID)
	if err != nil {
		t.Fatalf("ответы: %v", err)
	}
	if len(items) != len(finalStatuses) {
		t.Fatalf("ответов = %d, ожидалось %d итоговых", len(items), len(finalStatuses))
	}
	for _, item := range items {
		if item.SessionID != ownerSession {
			t.Fatalf("в снимок попал чужой ответ: %+v", item)
		}
		if !isFinalAnswerStatus(item.Status) {
			t.Fatalf("в снимок попал неитоговый статус: %s", item.Status)
		}
	}
}

func insertSnapshotSession(t *testing.T, ctx context.Context, pool *pgxpool.Pool, userID, examID, yearID uuid.UUID, now time.Time) uuid.UUID {
	t.Helper()

	id := uuid.New()
	if _, err := pool.Exec(ctx, `
INSERT INTO learning.sessions (id, user_id, exam_id, exam_year_id, kind, status, started_at, finished_at, score_primary, created_at)
VALUES ($1, $2, $3, $4, 'practice', 'completed', $5, $6, 10, $5)
`, id, userID, examID, yearID, now.Add(-time.Hour), now); err != nil {
		t.Fatalf("вставить сессию: %v", err)
	}

	return id
}

func insertSnapshotItem(
	t *testing.T,
	ctx context.Context,
	pool *pgxpool.Pool,
	sessionID, taskID, topicID, kimID uuid.UUID,
	status AnswerStatus,
	correct *bool,
	now time.Time,
	position int,
) {
	t.Helper()

	itemID := uuid.New()
	snapshot := fmt.Sprintf(`{"kim_number_id":"%s","topic_id":"%s"}`, kimID, topicID)
	if _, err := pool.Exec(ctx, `
INSERT INTO learning.session_items (id, session_id, position, task_id, task_snapshot, max_points, status)
VALUES ($1, $2, $3, $4, $5::jsonb, 1, 'answered')
`, itemID, sessionID, position, taskID, snapshot); err != nil {
		t.Fatalf("вставить элемент сессии: %v", err)
	}

	var checkedAt *time.Time
	if isFinalAnswerStatus(status) {
		checkedAt = &now
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO learning.answers (id, session_item_id, raw_answer, normalized_answer, status, is_correct, awarded_points, check_kind, checked_at, created_at)
VALUES ($1, $2, '1', '1', $3, $4, $5, 'auto', $6, $7)
`, uuid.New(), itemID, string(status), correct, awardedPoints(correct), checkedAt, now); err != nil {
		t.Fatalf("вставить ответ: %v", err)
	}
}

func awardedPoints(correct *bool) float64 {
	if correct != nil && *correct {
		return 1
	}

	return 0
}
