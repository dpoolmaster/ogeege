package learning

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/content"
	"oge-ege/internal/profile"
	"oge-ege/internal/review"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

type fakeAI struct {
	result *ai.ExtendedCheckResult
}

func (f *fakeAI) CheckExtended(_ context.Context, in ai.ExtendedCheckInput) (*ai.ExtendedCheckResult, error) {
	if in.MaxPoints == 2 && len(in.Criteria) == 1 && in.Criteria[0].MaxPoints == 2 {
		return f.result, nil
	}

	return &ai.ExtendedCheckResult{
		Verdict: "incorrect", AwardedPoints: 0, MaxPoints: in.MaxPoints, Confidence: 0.9,
		Criteria: []ai.CriterionScore{},
	}, nil
}

func (f *fakeAI) ExplainError(context.Context, ai.ExplainInput) (string, error) { return "", nil }
func (f *fakeAI) SessionSummary(context.Context, ai.SummaryInput) (string, error) {
	return "", nil
}

type fakeReview struct {
	items   []review.QueueItem
	appeals []review.Appeal
}

func (f *fakeReview) Enqueue(_ context.Context, in review.EnqueueInput) (*review.QueueItem, bool, error) {
	for i := range f.items {
		if f.items[i].Kind == in.Kind && f.items[i].RefID == in.RefID {
			return &f.items[i], false, nil
		}
	}
	item := review.QueueItem{
		ID: uuid.Must(uuid.NewV7()), Kind: in.Kind, RefID: in.RefID, Status: review.StatusPending,
		Snapshot: in.Snapshot, AIDraft: in.AIDraft, MaxPoints: in.MaxPoints,
	}
	f.items = append(f.items, item)

	return &item, true, nil
}
func (f *fakeReview) EnqueueAppeal(_ context.Context, in review.AppealInput) (*review.Appeal, *review.QueueItem, error) {
	for _, appeal := range f.appeals {
		if appeal.AnswerID == in.AnswerID && appeal.Status == "pending" {
			return nil, nil, review.ErrConflict
		}
	}
	appeal := review.Appeal{
		ID: uuid.Must(uuid.NewV7()), AnswerID: in.AnswerID, UserID: in.UserID,
		Comment: in.Comment, Status: "pending",
	}
	f.appeals = append(f.appeals, appeal)
	item, _, err := f.Enqueue(context.Background(), review.EnqueueInput{
		Kind: review.KindAppeal, RefID: in.AnswerID, Snapshot: in.Snapshot, MaxPoints: in.MaxPoints,
	})

	return &appeal, item, err
}
func (f *fakeReview) Get(_ context.Context, id uuid.UUID) (*review.QueueItem, error) {
	for i := range f.items {
		if f.items[i].ID == id {
			return &f.items[i], nil
		}
	}
	return nil, review.ErrNotFound
}
func (f *fakeReview) ListByRef(_ context.Context, refID uuid.UUID) ([]review.QueueItem, error) {
	var result []review.QueueItem
	for _, item := range f.items {
		if item.RefID == refID {
			result = append(result, item)
		}
	}
	return result, nil
}
func (f *fakeReview) ActiveAppeal(_ context.Context, answerID uuid.UUID) (*review.Appeal, error) {
	for _, appeal := range f.appeals {
		if appeal.AnswerID == answerID && appeal.Status == "pending" {
			return &appeal, nil
		}
	}
	return nil, review.ErrNotFound
}

func TestExtendedReviewIntegration(t *testing.T) {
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
	var extendedTask *content.Task
	for i := range provider.tasks {
		if provider.tasks[i].AnswerSpec != nil && string(provider.tasks[i].AnswerSpec) == `{"kind":"extended"}` {
			provider.tasks[i].ReferenceSolutionMD = "## Эталон\n\n$1 + 1 = 2$"
			extendedTask = &provider.tasks[i]
		}
	}
	if extendedTask == nil {
		t.Fatal("в контенте нет задания части 2")
	}
	provider.rubrics = []content.Rubric{{
		ID: uuid.Must(uuid.NewV7()), KimNumberID: extendedTask.KimNumberID, ExamYearID: yearID, Version: 1,
		Criteria: content.RubricCriteria{{Code: "C1", Description: "Решение", MaxPoints: 2}},
		Status:   content.StatusPublished,
	}}

	aiProvider := &fakeAI{result: &ai.ExtendedCheckResult{
		Verdict: "correct", AwardedPoints: 2, MaxPoints: 2, Confidence: 0.9,
		Criteria: []ai.CriterionScore{{Code: "C1", Points: 2}}, Comment: "верно",
	}}
	reviewProvider := &fakeReview{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	service := NewServiceWithProviders(
		NewPgRepository(), pool, db.NewTxManager(pool), clock.New(), &fakeGoalProvider{}, provider,
		aiProvider, reviewProvider, nil, logger,
	)
	service.ConfigureAI(0.85, 0.6, 0)

	session, err := service.StartTrial(ctx, userID, "it_trial")
	if err != nil {
		t.Fatalf("начать пробник: %v", err)
	}
	items, err := service.repo.ListSessionItems(ctx, service.db, session.ID)
	if err != nil {
		t.Fatalf("задания: %v", err)
	}
	if _, err := service.SaveTrialAnswer(ctx, userID, session.ID, items[0].ID, "1"); err != nil {
		t.Fatalf("ответ части 1: %v", err)
	}
	if _, err := service.SaveTrialAnswer(ctx, userID, session.ID, items[2].ID, "решение"); err != nil {
		t.Fatalf("ответ части 2: %v", err)
	}
	if _, err := service.CompleteSession(ctx, userID, session.ID); err != nil {
		t.Fatalf("завершить: %v", err)
	}

	processed, err := service.ProcessPendingExtended(ctx)
	if err != nil || processed < 1 {
		t.Fatalf("обработано = %d, ошибка = %v", processed, err)
	}
	answers, err := service.repo.ListAnswers(ctx, service.db, session.ID)
	if err != nil {
		t.Fatalf("ответы: %v", err)
	}
	var extendedAnswer Answer
	for _, answer := range answers {
		if answer.SessionItemID == items[2].ID {
			extendedAnswer = answer
		}
	}
	if extendedAnswer.Status != AnswerAIChecked || extendedAnswer.AwardedPoints != 2 {
		t.Fatalf("ответ части 2 = %+v", extendedAnswer)
	}
	result, err := service.repo.GetSessionResult(ctx, service.db, session.ID)
	if err != nil {
		t.Fatalf("результат: %v", err)
	}
	if result.Status != ResultFinal || result.PrimaryScore != 3 || result.TestScore == nil || *result.TestScore != 36 {
		t.Fatalf("результат = %+v", result)
	}

	processed, err = service.ProcessPendingExtended(ctx)
	if err != nil || processed != 0 {
		t.Fatalf("повторная обработка = %d, ошибка = %v", processed, err)
	}

	if err := service.ApplyDecision(ctx, extendedAnswer.ID, 1, "частично", []CriterionAward{{Code: "C1", Points: 1}}); err != nil {
		t.Fatalf("решение методиста: %v", err)
	}
	result, err = service.repo.GetSessionResult(ctx, service.db, session.ID)
	if err != nil || result.PrimaryScore != 2 {
		t.Fatalf("результат после решения = %+v, ошибка = %v", result, err)
	}
	answer, err := service.repo.GetAnswer(ctx, service.db, extendedAnswer.ID)
	if err != nil || answer.Status != AnswerReviewed || answer.AwardedPoints != 1 {
		t.Fatalf("ответ после решения = %+v, ошибка = %v", answer, err)
	}

	if _, err := service.SubmitAppeal(ctx, userID, session.ID, items[2].ID, "прошу пересмотреть"); err != nil {
		t.Fatalf("апелляция: %v", err)
	}
	if _, err := service.SubmitAppeal(ctx, userID, session.ID, items[2].ID, "ещё раз"); err != ErrAppealExists {
		t.Fatalf("повторная апелляция: %v", err)
	}
}

func TestPendingExtendedPracticeIntegration(t *testing.T) {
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
	var extendedTaskID uuid.UUID
	for i := range provider.tasks {
		if provider.tasks[i].AnswerSpec != nil && string(provider.tasks[i].AnswerSpec) == `{"kind":"extended"}` {
			provider.tasks[i].ReferenceSolutionMD = "## Эталон"
			extendedTaskID = provider.tasks[i].ID
			provider.rubrics = []content.Rubric{{
				ID: uuid.Must(uuid.NewV7()), KimNumberID: provider.tasks[i].KimNumberID, ExamYearID: yearID, Version: 1,
				Criteria: content.RubricCriteria{{Code: "C1", Description: "Решение", MaxPoints: 2}},
				Status:   content.StatusPublished,
			}}
		}
	}
	if extendedTaskID == uuid.Nil {
		t.Fatal("в контенте нет задания части 2")
	}
	topicID := provider.topics[0].ID
	provider.units = []uuid.UUID{topicID}

	service := NewService(
		NewPgRepository(), pool, db.NewTxManager(pool), clock.New(),
		&fakeGoalProvider{goal: &profile.StudyGoal{ExamID: provider.exam.ID}}, provider, nil, testLogger(),
	)

	session, err := service.StartPractice(ctx, userID, PracticeInput{TopicID: &topicID})
	if err != nil {
		t.Fatalf("начать практику: %v", err)
	}
	items, err := service.repo.ListSessionItems(ctx, service.db, session.ID)
	if err != nil {
		t.Fatalf("задания: %v", err)
	}
	var extendedItemID uuid.UUID
	for _, item := range items {
		if item.TaskID == extendedTaskID {
			extendedItemID = item.ID
		}
	}
	if extendedItemID == uuid.Nil {
		t.Fatal("развёрнутое задание не попало в практику")
	}
	if _, err := service.SaveAnswer(ctx, userID, session.ID, extendedItemID, "решение"); err != nil {
		t.Fatalf("сохранить развёрнутый ответ: %v", err)
	}
	if _, err := service.CompleteSession(ctx, userID, session.ID); err != nil {
		t.Fatalf("завершить практику: %v", err)
	}

	pending, err := service.repo.ListPendingExtendedAnswers(ctx, service.db, 100)
	if err != nil {
		t.Fatalf("выбрать ожидающие ответы: %v", err)
	}
	for _, item := range pending {
		if item.Item.SessionID == session.ID && item.Answer.SessionItemID == extendedItemID {
			if item.Session.Kind != SessionKindPractice {
				t.Fatalf("вид сессии = %q, ожидалась практика", item.Session.Kind)
			}
			return
		}
	}
	t.Fatal("ответ практики должен попадать в очередь проверки части 2")
}
