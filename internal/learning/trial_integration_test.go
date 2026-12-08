package learning

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func TestTrialIntegration(t *testing.T) {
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

	provider, yearID := trialIntegrationContent()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	service := NewService(NewPgRepository(), pool, db.NewTxManager(pool), clock.New(), &fakeGoalProvider{}, provider, nil, logger)

	session, err := service.StartTrial(ctx, userID, "it_trial")
	if err != nil {
		t.Fatalf("начать пробник: %v", err)
	}
	if session.DeadlineAt == nil || session.VariantID == nil {
		t.Fatalf("сессия = %+v", session)
	}

	items, err := service.repo.ListSessionItems(ctx, service.db, session.ID)
	if err != nil {
		t.Fatalf("задания сессии: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("заданий = %d", len(items))
	}
	wantPoints := []float64{1, 2, 2}
	for index, item := range items {
		if item.Position != index+1 || item.MaxPoints != wantPoints[index] {
			t.Fatalf("позиция %d = %+v", index+1, item)
		}
	}

	if _, err := service.SaveTrialAnswer(ctx, userID, session.ID, items[0].ID, "1"); err != nil {
		t.Fatalf("сохранить ответ части 1: %v", err)
	}
	if _, err := service.SaveTrialAnswer(ctx, userID, session.ID, items[2].ID, "решение"); err != nil {
		t.Fatalf("сохранить ответ части 2: %v", err)
	}
	answers, err := service.repo.ListAnswers(ctx, service.db, session.ID)
	if err != nil {
		t.Fatalf("ответы сессии: %v", err)
	}
	for _, answer := range answers {
		if answer.Status == AnswerChecked || answer.IsCorrect != nil {
			t.Fatalf("ответ проверен до завершения: %+v", answer)
		}
	}

	result, err := service.CompleteSession(ctx, userID, session.ID)
	if err != nil {
		t.Fatalf("завершить пробник: %v", err)
	}
	if result.PrimaryScore != 1 || result.TestScore == nil || *result.TestScore != 12 || result.Status != ResultPendingReview {
		t.Fatalf("результат = %+v", result)
	}
	var snapshot ScaleSnapshot
	if err := json.Unmarshal(result.ScaleSnapshot, &snapshot); err != nil || snapshot.ExamYearID != yearID {
		t.Fatalf("снимок шкалы = %s, %v", result.ScaleSnapshot, err)
	}

	again, err := service.CompleteSession(ctx, userID, session.ID)
	if err != nil {
		t.Fatalf("повторное завершение: %v", err)
	}
	if again.PrimaryScore != result.PrimaryScore {
		t.Fatalf("повторный результат = %+v", again)
	}
	var resultCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM learning.session_results WHERE session_id = $1`, session.ID).Scan(&resultCount); err != nil {
		t.Fatalf("посчитать результаты: %v", err)
	}
	if resultCount != 1 {
		t.Fatalf("результатов = %d", resultCount)
	}

	answers, err = service.repo.ListAnswers(ctx, service.db, session.ID)
	if err != nil {
		t.Fatalf("ответы после завершения: %v", err)
	}
	statuses := make(map[uuid.UUID]AnswerStatus, len(answers))
	for _, answer := range answers {
		statuses[answer.SessionItemID] = answer.Status
	}
	if statuses[items[0].ID] != AnswerChecked || statuses[items[2].ID] != AnswerPending {
		t.Fatalf("статусы ответов = %+v", statuses)
	}

	second, err := service.StartTrial(ctx, userID, "it_trial")
	if err != nil {
		t.Fatalf("начать второй пробник: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE learning.sessions SET deadline_at = now() - interval '1 minute' WHERE id = $1`, second.ID); err != nil {
		t.Fatalf("сдвинуть дедлайн: %v", err)
	}
	completed, err := service.CompleteExpiredTrials(ctx)
	if err != nil {
		t.Fatalf("воркер дедлайна: %v", err)
	}
	if completed < 1 {
		t.Fatalf("воркер не завершил пробник: %d", completed)
	}
	stored, err := service.repo.GetSession(ctx, service.db, second.ID)
	if err != nil || stored.Status != SessionCompleted {
		t.Fatalf("сессия после воркера = %+v, %v", stored, err)
	}
}

func trialIntegrationContent() (*fakeContentProvider, uuid.UUID) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	now := time.Now().UTC()
	kim1 := content.KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, Number: 1, Part: 1, AnswerType: content.AnswerTypeShort, MaxPrimaryScore: 1}
	kim2 := content.KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, Number: 2, Part: 1, AnswerType: content.AnswerTypeShort, MaxPrimaryScore: 2}
	kim3 := content.KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, Number: 3, Part: 2, AnswerType: content.AnswerTypeExtended, MaxPrimaryScore: 2}
	task1 := content.Task{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, KimNumberID: kim1.ID, TopicID: &topicID, Difficulty: content.DifficultyEasy, StatementMD: "Первое", AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["1"]}`), Status: content.StatusPublished, IsPublic: true, Version: 1}
	task2 := content.Task{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, KimNumberID: kim2.ID, TopicID: &topicID, Difficulty: content.DifficultyEasy, StatementMD: "Второе", AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["2"]}`), Status: content.StatusPublished, IsPublic: true, Version: 1}
	task3 := content.Task{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, KimNumberID: kim3.ID, TopicID: &topicID, Difficulty: content.DifficultyMedium, StatementMD: "Третье", AnswerSpec: json.RawMessage(`{"kind":"extended"}`), Status: content.StatusPublished, IsPublic: true, Version: 1}
	variant := content.Variant{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, Title: "Пробник", Kind: content.VariantMock,
		DurationMinutes: 180, Status: content.StatusPublished, CreatedAt: now,
		Tasks: []content.VariantTask{
			{Position: 1, TaskID: task1.ID, Points: 1},
			{Position: 2, TaskID: task2.ID, Points: 2},
			{Position: 3, TaskID: task3.ID, Points: 2},
		},
	}

	return &fakeContentProvider{
		exam:     content.Exam{ID: examID, Code: "it_trial", Title: "Пробник", Subject: "math", Status: content.StatusPublished},
		year:     content.ExamYear{ID: yearID, ExamID: examID, Year: 2027, DurationMinutes: 180, Status: content.StatusPublished},
		topics:   []content.Topic{{ID: topicID, ExamID: examID, Code: "t", Title: "Тема"}},
		kims:     []content.KimNumber{kim1, kim2, kim3},
		tasks:    []content.Task{task1, task2, task3},
		variants: []content.Variant{variant},
		scales: []content.ScoreScale{
			{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, PrimaryScore: 0, TestScore: 0},
			{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, PrimaryScore: 1, TestScore: 12, Grade: intPointer(4)},
			{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, PrimaryScore: 2, TestScore: 24, Grade: intPointer(4)},
			{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, PrimaryScore: 3, TestScore: 36, Grade: intPointer(5)},
			{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, PrimaryScore: 4, TestScore: 48, Grade: intPointer(5)},
			{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, PrimaryScore: 5, TestScore: 60, Grade: intPointer(5)},
		},
	}, yearID
}
