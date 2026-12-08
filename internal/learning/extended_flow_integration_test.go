package learning

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"oge-ege/internal/ai"
	"oge-ege/internal/content"
	"oge-ege/internal/profile"
	"oge-ege/internal/review"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func openIntegrationPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}
	pool, err := db.Open(context.Background(), databaseURL, 0, 4)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(pool.Close)

	return pool
}

func cleanupUser(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID) {
	t.Helper()
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `DELETE FROM learning.sessions WHERE user_id = $1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM learning.topic_mastery WHERE user_id = $1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM learning.kim_mastery WHERE user_id = $1`, userID)
	})
}

// extendedPracticeContent готовит трек с коротким номером и двумя
// развёрнутыми номерами одной темы.
func extendedPracticeContent() (*fakeContentProvider, uuid.UUID, [2]uuid.UUID) {
	provider, yearID := trialIntegrationContent()
	topicID := provider.topics[0].ID
	secondExtended := content.KimNumber{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, Number: 4, Part: 2,
		AnswerType: content.AnswerTypeExtended, MaxPrimaryScore: 2,
	}
	secondTask := content.Task{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, KimNumberID: secondExtended.ID, TopicID: &topicID,
		Difficulty: content.DifficultyMedium, StatementMD: "Четвёртое",
		AnswerSpec: json.RawMessage(`{"kind":"extended"}`), Status: content.StatusPublished, IsPublic: true, Version: 1,
	}
	provider.kims = append(provider.kims, secondExtended)
	provider.tasks = append(provider.tasks, secondTask)

	var extended [2]uuid.UUID
	index := 0
	for i := range provider.tasks {
		if string(provider.tasks[i].AnswerSpec) != `{"kind":"extended"}` {
			continue
		}
		provider.tasks[i].ReferenceSolutionMD = "## Эталон"
		if index < len(extended) {
			extended[index] = provider.tasks[i].ID
			index++
		}
	}
	provider.rubrics = []content.Rubric{
		{
			ID: uuid.Must(uuid.NewV7()), KimNumberID: provider.kims[2].ID, ExamYearID: yearID, Version: 1,
			Criteria: content.RubricCriteria{{Code: "C1", Description: "Решение", MaxPoints: 2}},
			Status:   content.StatusPublished,
		},
		{
			ID: uuid.Must(uuid.NewV7()), KimNumberID: secondExtended.ID, ExamYearID: yearID, Version: 1,
			Criteria: content.RubricCriteria{{Code: "C1", Description: "Решение", MaxPoints: 2}},
			Status:   content.StatusPublished,
		},
	}
	provider.units = []uuid.UUID{topicID}

	return provider, yearID, extended
}

func startExtendedPractice(t *testing.T, service *Service, userID uuid.UUID) (*Session, map[uuid.UUID]uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	provider := service.content.(*fakeContentProvider)
	topicID := provider.topics[0].ID
	session, err := service.StartPractice(ctx, userID, PracticeInput{TopicID: &topicID})
	if err != nil {
		t.Fatalf("начать практику: %v", err)
	}
	items, err := service.repo.ListSessionItems(ctx, service.db, session.ID)
	if err != nil {
		t.Fatalf("задания: %v", err)
	}
	byTask := make(map[uuid.UUID]uuid.UUID, len(items))
	for _, item := range items {
		byTask[item.TaskID] = item.ID
	}

	return session, byTask
}

func TestExtendedPracticePartialResultAndIntervalsIntegration(t *testing.T) {
	ctx := context.Background()
	pool := openIntegrationPool(t)
	userID := uuid.Must(uuid.NewV7())
	cleanupUser(t, pool, userID)

	provider, _, extended := extendedPracticeContent()
	shortTask := provider.tasks[0]
	service := NewService(NewPgRepository(), pool, db.NewTxManager(pool), clock.New(),
		&fakeGoalProvider{goal: &profile.StudyGoal{ExamID: provider.exam.ID}}, provider, nil, testLogger())

	session, byTask := startExtendedPractice(t, service, userID)
	if _, err := service.SaveAnswer(ctx, userID, session.ID, byTask[shortTask.ID], "1"); err != nil {
		t.Fatalf("ответ части 1: %v", err)
	}
	for _, taskID := range extended {
		if _, err := service.SaveAnswer(ctx, userID, session.ID, byTask[taskID], "решение"); err != nil {
			t.Fatalf("ответ части 2: %v", err)
		}
	}
	if _, err := service.CompleteSession(ctx, userID, session.ID); err != nil {
		t.Fatalf("завершить практику: %v", err)
	}

	result, err := service.repo.GetSessionResult(ctx, service.db, session.ID)
	if err != nil {
		t.Fatalf("результат: %v", err)
	}
	if result.Status != ResultPendingReview || result.PrimaryScore != 1 {
		t.Fatalf("предварительный результат = %+v", result)
	}
	topicMastery := loadTopicMastery(t, service, userID, provider.topics[0].ID)
	if topicMastery.NextReviewAt != nil {
		t.Fatal("интервал не должен рассчитываться, пока часть 2 не проверена")
	}

	answers := loadAnswersByItem(t, service, session.ID)
	if err := service.ApplyDecision(ctx, answers[byTask[extended[0]]].ID, 2, "верно", nil); err != nil {
		t.Fatalf("первое решение: %v", err)
	}
	result, err = service.repo.GetSessionResult(ctx, service.db, session.ID)
	if err != nil {
		t.Fatalf("результат после первого решения: %v", err)
	}
	if result.Status != ResultPendingReview || result.PrimaryScore != 3 {
		t.Fatalf("частичный результат = %+v", result)
	}
	var payload breakdownPayload
	if err := json.Unmarshal(result.Breakdown, &payload); err != nil {
		t.Fatalf("разобрать разбивку: %v", err)
	}
	seenReviewed := false
	for _, entry := range payload.Items {
		if entry.Status == AnswerReviewed && entry.Awarded == 2 {
			seenReviewed = true
		}
	}
	if !seenReviewed {
		t.Fatalf("проверенный ответ не виден до проверки последнего: %s", result.Breakdown)
	}

	answers = loadAnswersByItem(t, service, session.ID)
	if err := service.ApplyDecision(ctx, answers[byTask[extended[1]]].ID, 0, "неверно", nil); err != nil {
		t.Fatalf("второе решение: %v", err)
	}
	result, err = service.repo.GetSessionResult(ctx, service.db, session.ID)
	if err != nil {
		t.Fatalf("итоговый результат: %v", err)
	}
	if result.Status != ResultFinal || result.PrimaryScore != 3 {
		t.Fatalf("итоговый результат = %+v", result)
	}
	topicMastery = loadTopicMastery(t, service, userID, provider.topics[0].ID)
	if topicMastery.NextReviewAt == nil || topicMastery.IntervalDays != defaultIntervalDays {
		t.Fatalf("интервал неудачи = %+v", topicMastery)
	}
	if topicMastery.Attempts != 3 {
		t.Fatalf("попыток = %d, ожидалось 3", topicMastery.Attempts)
	}

	answers = loadAnswersByItem(t, service, session.ID)
	if err := service.ApplyDecision(ctx, answers[byTask[extended[1]]].ID, 1, "частично", nil); err != nil {
		t.Fatalf("повторное решение: %v", err)
	}
	topicMastery = loadTopicMastery(t, service, userID, provider.topics[0].ID)
	if topicMastery.Attempts != 3 {
		t.Fatalf("повторное решение не должно учитывать попытку: %+v", topicMastery)
	}
	if topicMastery.IntervalDays != defaultIntervalDays {
		t.Fatalf("аудит не должен пересчитывать интервал: %+v", topicMastery)
	}
}

func TestConcurrentDecisionsCountEachVerdictOnceIntegration(t *testing.T) {
	ctx := context.Background()
	pool := openIntegrationPool(t)
	userID := uuid.Must(uuid.NewV7())
	cleanupUser(t, pool, userID)

	provider, _, extended := extendedPracticeContent()
	shortTaskID := provider.tasks[0].ID
	service := NewService(NewPgRepository(), pool, db.NewTxManager(pool), clock.New(),
		&fakeGoalProvider{goal: &profile.StudyGoal{ExamID: provider.exam.ID}}, provider, nil, testLogger())

	session, byTask := startExtendedPractice(t, service, userID)
	if _, err := service.SaveAnswer(ctx, userID, session.ID, byTask[shortTaskID], "1"); err != nil {
		t.Fatalf("ответ части 1: %v", err)
	}
	for _, taskID := range extended {
		if _, err := service.SaveAnswer(ctx, userID, session.ID, byTask[taskID], "решение"); err != nil {
			t.Fatalf("ответ части 2: %v", err)
		}
	}
	if _, err := service.CompleteSession(ctx, userID, session.ID); err != nil {
		t.Fatalf("завершить практику: %v", err)
	}
	answers := loadAnswersByItem(t, service, session.ID)

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, taskID := range extended {
		answerID := answers[byTask[taskID]].ID
		wg.Add(1)
		go func(id uuid.UUID) {
			defer wg.Done()
			errs <- service.ApplyDecision(context.Background(), id, 2, "верно", nil)
		}(answerID)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("параллельное решение: %v", err)
		}
	}

	topicMastery := loadTopicMastery(t, service, userID, provider.topics[0].ID)
	if topicMastery.Attempts != 3 {
		t.Fatalf("попыток = %d, ожидалось 3 без потерь и повторов", topicMastery.Attempts)
	}
	result, err := service.repo.GetSessionResult(ctx, service.db, session.ID)
	if err != nil {
		t.Fatalf("результат: %v", err)
	}
	if result.Status != ResultFinal || result.PrimaryScore != 5 {
		t.Fatalf("итоговый результат = %+v", result)
	}
}

func TestOldReviewSessionPendingAnswerIntegration(t *testing.T) {
	ctx := context.Background()
	pool := openIntegrationPool(t)
	userID := uuid.Must(uuid.NewV7())
	cleanupUser(t, pool, userID)

	provider, _ := trialIntegrationContent()
	var extendedKimID uuid.UUID
	for _, kim := range provider.kims {
		if kim.AnswerType == content.AnswerTypeExtended {
			extendedKimID = kim.ID
		}
	}
	snapshot, err := json.Marshal(TaskSnapshot{
		TaskID: provider.tasks[2].ID, KimNumberID: extendedKimID, TopicID: &provider.topics[0].ID,
		MaxPoints: 2, Difficulty: "medium", StatementMD: "Задание",
		AnswerSpec: json.RawMessage(`{"kind":"extended"}`), ReferenceSolutionMD: "## Эталон",
		Rubric:        []RubricCriterionSnapshot{{Code: "C1", Description: "Решение", MaxPoints: 2}},
		AutoCheckable: true,
	})
	if err != nil {
		t.Fatalf("снимок: %v", err)
	}

	sessionID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	answerID := uuid.Must(uuid.NewV7())
	finishedAt := time.Now().UTC().Add(-24 * time.Hour)
	if _, err := pool.Exec(ctx, `
INSERT INTO learning.sessions (id, user_id, exam_id, exam_year_id, kind, status, started_at, finished_at, created_at)
VALUES ($1, $2, $3, $4, 'review', 'completed', $5, $5, $5)
`, sessionID, userID, provider.exam.ID, provider.year.ID, finishedAt); err != nil {
		t.Fatalf("вставить сессию: %v", err)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO learning.session_items (id, session_id, position, task_id, task_snapshot, max_points, status)
VALUES ($1, $2, 1, $3, $4::jsonb, 2, 'answered')
`, itemID, sessionID, provider.tasks[2].ID, string(snapshot)); err != nil {
		t.Fatalf("вставить задание: %v", err)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO learning.answers (id, session_item_id, raw_answer, normalized_answer, status, awarded_points, check_kind, created_at)
VALUES ($1, $2, 'решение', '', 'pending', 0, 'extended', $3)
`, answerID, itemID, finishedAt); err != nil {
		t.Fatalf("вставить ответ: %v", err)
	}

	aiProvider := &fakeAI{result: &ai.ExtendedCheckResult{
		Verdict: "correct", AwardedPoints: 2, MaxPoints: 2, Confidence: 0.9,
		Criteria: []ai.CriterionScore{{Code: "C1", Points: 2}},
	}}
	service := NewServiceWithProviders(NewPgRepository(), pool, db.NewTxManager(pool), clock.New(),
		&fakeGoalProvider{goal: &profile.StudyGoal{ExamID: provider.exam.ID}}, provider,
		aiProvider, &fakeReview{}, nil, testLogger())
	service.ConfigureAI(0.85, 0.6, 0)

	processed, err := service.ProcessPendingExtended(ctx)
	if err != nil {
		t.Fatalf("обработать старую сессию: %v", err)
	}
	if processed != 1 {
		t.Fatalf("обработано = %d, ожидался 1", processed)
	}
	answer, err := service.repo.GetAnswer(ctx, service.db, answerID)
	if err != nil {
		t.Fatalf("ответ: %v", err)
	}
	if answer.Status != AnswerAIChecked || answer.AwardedPoints != 2 {
		t.Fatalf("ответ после проверки = %+v", answer)
	}
	result, err := service.repo.GetSessionResult(ctx, service.db, sessionID)
	if err != nil {
		t.Fatalf("результат: %v", err)
	}
	if result.Status != ResultFinal || result.PrimaryScore != 2 {
		t.Fatalf("результат старой сессии = %+v", result)
	}
}

func TestPracticeAppealIntegration(t *testing.T) {
	ctx := context.Background()
	pool := openIntegrationPool(t)
	userID := uuid.Must(uuid.NewV7())
	cleanupUser(t, pool, userID)

	provider, yearID, extended := extendedPracticeContent()
	aiProvider := &fakeAI{result: &ai.ExtendedCheckResult{
		Verdict: "correct", AwardedPoints: 2, MaxPoints: 2, Confidence: 0.9,
		Criteria: []ai.CriterionScore{{Code: "C1", Points: 2}},
	}}
	reviewService := review.NewService(review.NewPgRepository(), pool, db.NewTxManager(pool), clock.New(), 48, testLogger())
	service := NewServiceWithProviders(NewPgRepository(), pool, db.NewTxManager(pool), clock.New(),
		&fakeGoalProvider{goal: &profile.StudyGoal{ExamID: provider.exam.ID}}, provider,
		aiProvider, reviewService, nil, testLogger())
	service.ConfigureAI(0.85, 0.6, 0)
	_ = yearID

	session, byTask := startExtendedPractice(t, service, userID)
	if _, err := service.SaveAnswer(ctx, userID, session.ID, byTask[extended[0]], "решение"); err != nil {
		t.Fatalf("ответ части 2: %v", err)
	}
	if _, err := service.CompleteSession(ctx, userID, session.ID); err != nil {
		t.Fatalf("завершить практику: %v", err)
	}
	if _, err := service.ProcessPendingExtended(ctx); err != nil {
		t.Fatalf("проверка части 2: %v", err)
	}
	answers := loadAnswersByItem(t, service, session.ID)
	answer := answers[byTask[extended[0]]]
	if answer.Status != AnswerAIChecked {
		t.Fatalf("ответ = %+v", answer)
	}

	if _, err := service.SubmitAppeal(ctx, userID, session.ID, byTask[extended[0]], "прошу пересмотреть"); err != nil {
		t.Fatalf("апелляция практики: %v", err)
	}
	if _, err := service.SubmitAppeal(ctx, userID, session.ID, byTask[extended[0]], "ещё раз"); !errors.Is(err, ErrAppealExists) {
		t.Fatalf("повторная апелляция: %v", err)
	}

	if _, err := pool.Exec(ctx, `DELETE FROM review.appeals WHERE answer_id = $1`, answer.ID); err != nil {
		t.Fatalf("удалить апелляцию: %v", err)
	}
	old := time.Now().UTC().Add(-8 * 24 * time.Hour)
	if _, err := pool.Exec(ctx, `UPDATE learning.answers SET reviewed_at = $2 WHERE id = $1`, answer.ID, old); err != nil {
		t.Fatalf("сдвинуть проверку: %v", err)
	}
	if _, err := service.SubmitAppeal(ctx, userID, session.ID, byTask[extended[0]], "поздно"); !errors.Is(err, ErrAppealWindowClosed) {
		t.Fatalf("просроченная апелляция: %v", err)
	}
}

func TestPracticeEndToEndIntegration(t *testing.T) {
	ctx := context.Background()
	pool := openIntegrationPool(t)
	userID := uuid.Must(uuid.NewV7())
	cleanupUser(t, pool, userID)

	provider, _, extended := extendedPracticeContent()
	shortTask := provider.tasks[0]
	aiProvider := &fakeAI{result: &ai.ExtendedCheckResult{
		Verdict: "correct", AwardedPoints: 2, MaxPoints: 2, Confidence: 0.9,
		Criteria: []ai.CriterionScore{{Code: "C1", Points: 2}},
	}}
	service := NewServiceWithProviders(NewPgRepository(), pool, db.NewTxManager(pool), clock.New(),
		&fakeGoalProvider{goal: &profile.StudyGoal{ExamID: provider.exam.ID}}, provider,
		aiProvider, &fakeReview{}, nil, testLogger())
	service.ConfigureAI(0.85, 0.6, 0)

	session, byTask := startExtendedPractice(t, service, userID)
	if _, err := service.SaveAnswer(ctx, userID, session.ID, byTask[shortTask.ID], "1"); err != nil {
		t.Fatalf("ответ части 1: %v", err)
	}
	if _, err := service.SaveAnswer(ctx, userID, session.ID, byTask[extended[0]], "решение"); err != nil {
		t.Fatalf("ответ части 2: %v", err)
	}
	if _, err := service.CompleteSession(ctx, userID, session.ID); err != nil {
		t.Fatalf("завершить практику: %v", err)
	}

	result, err := service.repo.GetSessionResult(ctx, service.db, session.ID)
	if err != nil {
		t.Fatalf("результат: %v", err)
	}
	if result.Status != ResultPendingReview || result.PrimaryScore != 1 {
		t.Fatalf("предварительный результат = %+v", result)
	}
	topicMastery := loadTopicMastery(t, service, userID, provider.topics[0].ID)
	if topicMastery.Attempts != 1 || topicMastery.NextReviewAt != nil {
		t.Fatalf("освоение до проверки = %+v", topicMastery)
	}

	processed, err := service.ProcessPendingExtended(ctx)
	if err != nil || processed != 1 {
		t.Fatalf("воркер: обработано %d, ошибка %v", processed, err)
	}
	result, err = service.repo.GetSessionResult(ctx, service.db, session.ID)
	if err != nil {
		t.Fatalf("итоговый результат: %v", err)
	}
	if result.Status != ResultFinal || result.PrimaryScore != 3 {
		t.Fatalf("итоговый результат = %+v", result)
	}
	topicMastery = loadTopicMastery(t, service, userID, provider.topics[0].ID)
	if topicMastery.Attempts != 2 || topicMastery.NextReviewAt == nil {
		t.Fatalf("освоение и повторение после проверки = %+v", topicMastery)
	}

	view, err := service.Result(ctx, userID, session.ID)
	if err != nil {
		t.Fatalf("результат в кабинете: %v", err)
	}
	if view.Preliminary || view.ReviewStatus != "completed" || view.Part2Awarded != 2 {
		t.Fatalf("вид результата = %+v", view)
	}
	for _, item := range view.Items {
		if item.SessionItemID == byTask[extended[0]] && item.Status != AnswerAIChecked {
			t.Fatalf("статус проверенного ответа = %+v", item)
		}
	}
}

func TestTrialScaleSnapshotIntegration(t *testing.T) {
	ctx := context.Background()
	pool := openIntegrationPool(t)
	userID := uuid.Must(uuid.NewV7())
	cleanupUser(t, pool, userID)

	provider, _ := trialIntegrationContent()
	var extendedTaskID uuid.UUID
	for _, task := range provider.tasks {
		if string(task.AnswerSpec) == `{"kind":"extended"}` {
			extendedTaskID = task.ID
		}
	}
	for i := range provider.tasks {
		if provider.tasks[i].ID == extendedTaskID {
			provider.tasks[i].ReferenceSolutionMD = "## Эталон"
		}
	}
	provider.rubrics = []content.Rubric{{
		ID: uuid.Must(uuid.NewV7()), KimNumberID: provider.kims[2].ID, ExamYearID: provider.year.ID, Version: 1,
		Criteria: content.RubricCriteria{{Code: "C1", Description: "Решение", MaxPoints: 2}},
		Status:   content.StatusPublished,
	}}
	aiProvider := &fakeAI{result: &ai.ExtendedCheckResult{
		Verdict: "correct", AwardedPoints: 2, MaxPoints: 2, Confidence: 0.9,
		Criteria: []ai.CriterionScore{{Code: "C1", Points: 2}},
	}}
	service := NewServiceWithProviders(NewPgRepository(), pool, db.NewTxManager(pool), clock.New(),
		&fakeGoalProvider{}, provider, aiProvider, &fakeReview{}, nil, testLogger())
	service.ConfigureAI(0.85, 0.6, 0)

	session, err := service.StartTrial(ctx, userID, "it_trial")
	if err != nil {
		t.Fatalf("начать пробник: %v", err)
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
	if _, err := service.SaveTrialAnswer(ctx, userID, session.ID, items[0].ID, "1"); err != nil {
		t.Fatalf("ответ части 1: %v", err)
	}
	if _, err := service.SaveTrialAnswer(ctx, userID, session.ID, extendedItemID, "решение"); err != nil {
		t.Fatalf("ответ части 2: %v", err)
	}
	if _, err := service.CompleteSession(ctx, userID, session.ID); err != nil {
		t.Fatalf("завершить пробник: %v", err)
	}

	// Действующая шкала меняется после завершения сессии.
	for i := range provider.scales {
		provider.scales[i].TestScore = 999
	}
	answers := loadAnswersByItem(t, service, session.ID)
	if err := service.ApplyDecision(ctx, answers[extendedItemID].ID, 2, "верно", nil); err != nil {
		t.Fatalf("решение методиста: %v", err)
	}
	result, err := service.repo.GetSessionResult(ctx, service.db, session.ID)
	if err != nil {
		t.Fatalf("результат: %v", err)
	}
	if result.Status != ResultFinal || result.TestScore == nil || *result.TestScore != 36 {
		t.Fatalf("перевод по сохранённому снимку = %+v", result)
	}
}

func TestPublishedYearsDiagnosticIntegration(t *testing.T) {
	ctx := context.Background()
	pool := openIntegrationPool(t)
	contentService := content.NewService(content.NewPgRepository(), pool, db.NewTxManager(pool), clock.New(), nil, testLogger())

	for _, code := range []string{"oge_math", "ege_math_profile"} {
		t.Run(code, func(t *testing.T) {
			exam, err := contentService.GetExamByCode(ctx, code)
			if err != nil || exam.Status != content.StatusPublished {
				t.Skipf("опубликованный трек %s не найден: %v", code, err)
			}
			year, err := contentService.GetLatestPublishedExamYear(ctx, exam.ID)
			if err != nil {
				t.Skipf("опубликованный год %s не найден: %v", code, err)
			}
			goals := &fakeGoalProvider{goal: &profile.StudyGoal{
				ExamID: exam.ID, ExamDate: time.Date(year.Year, time.June, 1, 0, 0, 0, 0, time.UTC),
			}}
			service := NewService(NewPgRepository(), pool, db.NewTxManager(pool), clock.New(), goals, contentService, nil, testLogger())

			sample, _, err := service.buildSample(ctx, exam.ID, year)
			if errors.Is(err, ErrInsufficientContent) {
				t.Skipf("%s/%d: фактический каталог не покрывает все короткие номера опубликованными заданиями вне пробников", code, year.Year)
			}
			if err != nil {
				t.Fatalf("диагностика %s/%d недоступна: %v", code, year.Year, err)
			}
			yearID := year.ID
			kims, err := contentService.ListKimNumbers(ctx, content.KimNumberFilter{ExamYearID: &yearID, Limit: contentPageLimit})
			if err != nil {
				t.Fatalf("номера КИМ: %v", err)
			}
			short := make(map[uuid.UUID]bool)
			for _, kim := range kims {
				if kim.AnswerType == content.AnswerTypeShort {
					short[kim.ID] = true
				}
			}
			if len(sample) != len(short) {
				t.Fatalf("%s/%d: заданий = %d, коротких номеров = %d", code, year.Year, len(sample), len(short))
			}
			for _, task := range sample {
				if !short[task.KimNumberID] {
					t.Fatalf("%s/%d: в выборке развёрнутый номер", code, year.Year)
				}
			}
		})
	}
}

func loadTopicMastery(t *testing.T, service *Service, userID, topicID uuid.UUID) TopicMastery {
	t.Helper()
	items, err := service.repo.ListTopicMastery(context.Background(), service.db, userID)
	if err != nil {
		t.Fatalf("освоение темы: %v", err)
	}
	for _, item := range items {
		if item.TopicID == topicID {
			return item
		}
	}

	return TopicMastery{}
}

func loadAnswersByItem(t *testing.T, service *Service, sessionID uuid.UUID) map[uuid.UUID]Answer {
	t.Helper()
	answers, err := service.repo.ListAnswers(context.Background(), service.db, sessionID)
	if err != nil {
		t.Fatalf("ответы: %v", err)
	}
	result := make(map[uuid.UUID]Answer, len(answers))
	for _, answer := range answers {
		result[answer.SessionItemID] = answer
	}

	return result
}
