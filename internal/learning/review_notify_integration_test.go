package learning

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"oge-ege/internal/auth"
	"oge-ege/internal/content"
	"oge-ege/internal/notify"
	"oge-ege/internal/profile"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

// TestReviewResultNotificationIntegration проверяет переход pending_review -> final:
// уведомление не создаётся, пока есть ожидающие ответы, и не дублируется.
func TestReviewResultNotificationIntegration(t *testing.T) {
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

	for _, emailEnabled := range []bool{true, false} {
		name := "email включён"
		if !emailEnabled {
			name = "email отключён"
		}
		t.Run(name, func(t *testing.T) {
			userID := uuid.Must(uuid.NewV7())
			t.Cleanup(func() {
				_, _ = pool.Exec(context.Background(), `DELETE FROM learning.sessions WHERE user_id = $1`, userID)
				_, _ = pool.Exec(context.Background(), `DELETE FROM learning.topic_mastery WHERE user_id = $1`, userID)
				_, _ = pool.Exec(context.Background(), `DELETE FROM learning.kim_mastery WHERE user_id = $1`, userID)
				_, _ = pool.Exec(context.Background(), `DELETE FROM notify.inapp WHERE user_id = $1`, userID)
				_, _ = pool.Exec(context.Background(), `DELETE FROM notify.outbox WHERE user_id = $1`, userID)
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

			txManager := db.NewTxManager(pool)
			notifyService := notify.NewService(notify.NewPgRepository(), txManager, nil, clock.New(), testLogger())
			service := NewService(
				NewPgRepository(), pool, txManager, clock.New(),
				&fakeGoalProvider{goal: &profile.StudyGoal{ExamID: provider.exam.ID}}, provider, nil, testLogger(),
			)
			service.EnableNotifications(
				&reminderProfiles{
					userID:   userID,
					profile:  &profile.Profile{UserID: userID, Timezone: "UTC"},
					settings: &profile.Settings{SessionReminders: true, EmailNotifications: emailEnabled},
				},
				&reminderAccounts{userID: userID, user: &auth.User{ID: userID, Email: "student@example.ru"}},
				notifyService,
				18,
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
				t.Fatalf("сохранить ответ: %v", err)
			}
			if _, err := service.CompleteSession(ctx, userID, session.ID); err != nil {
				t.Fatalf("завершить: %v", err)
			}

			result, err := service.repo.GetSessionResult(ctx, service.db, session.ID)
			if err != nil {
				t.Fatalf("результат: %v", err)
			}
			if result.Status != ResultPendingReview {
				t.Fatalf("статус = %q, ожидался pending_review", result.Status)
			}
			if count := countRows(t, ctx, pool, `SELECT count(*) FROM notify.inapp WHERE user_id = $1`, userID); count != 0 {
				t.Fatalf("до проверки создано %d in-app уведомлений", count)
			}

			answer, err := service.repo.GetAnswerByItem(ctx, service.db, extendedItemID)
			if err != nil {
				t.Fatalf("ответ: %v", err)
			}
			if err := service.ApplyDecision(ctx, answer.ID, 2, "верно", []CriterionAward{{Code: "C1", Points: 2}}); err != nil {
				t.Fatalf("решение: %v", err)
			}

			result, err = service.repo.GetSessionResult(ctx, service.db, session.ID)
			if err != nil || result.Status != ResultFinal {
				t.Fatalf("результат после решения = %+v, ошибка %v", result, err)
			}

			if count := countRows(t, ctx, pool, `SELECT count(*) FROM notify.inapp WHERE user_id = $1`, userID); count != 1 {
				t.Fatalf("in-app уведомлений = %d, ожидалось 1", count)
			}
			var code, link string
			if err := pool.QueryRow(ctx, `SELECT code, link FROM notify.inapp WHERE user_id = $1`, userID).Scan(&code, &link); err != nil {
				t.Fatalf("прочитать уведомление: %v", err)
			}
			if code != notify.TemplateCodeReviewResult {
				t.Fatalf("код = %q", code)
			}
			wantLink := "/app/practice/" + session.ID.String() + "/result"
			if link != wantLink {
				t.Fatalf("ссылка = %q, ожидалась %q", link, wantLink)
			}

			wantEmail := 0
			if emailEnabled {
				wantEmail = 1
			}
			if count := countRows(t, ctx, pool, `SELECT count(*) FROM notify.outbox WHERE user_id = $1 AND template = $2`, userID, notify.TemplateCodeReviewResult); count != wantEmail {
				t.Fatalf("email-уведомлений = %d, ожидалось %d", count, wantEmail)
			}

			// Повторное применение решения не создаёт дубль.
			if err := service.ApplyDecision(ctx, answer.ID, 2, "верно", []CriterionAward{{Code: "C1", Points: 2}}); err != nil {
				t.Fatalf("повторное решение: %v", err)
			}
			if count := countRows(t, ctx, pool, `SELECT count(*) FROM notify.inapp WHERE user_id = $1`, userID); count != 1 {
				t.Fatalf("после повтора in-app = %d", count)
			}
			if count := countRows(t, ctx, pool, `SELECT count(*) FROM notify.outbox WHERE user_id = $1`, userID); count != wantEmail {
				t.Fatalf("после повтора email = %d", count)
			}
		})
	}
}

func countRows(t *testing.T, ctx context.Context, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var count int
	if err := pool.QueryRow(ctx, query, args...).Scan(&count); err != nil {
		t.Fatalf("посчитать строки: %v", err)
	}
	return count
}
