package learning

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/profile"
	"oge-ege/internal/shared/db"
)

func TestProcessSessionRemindersIntegration(t *testing.T) {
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

	seed := func(userID uuid.UUID, weekStart time.Time, dayOfWeek int) {
		t.Helper()
		planID := uuid.Must(uuid.NewV7())
		weekID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())
		examID := uuid.Must(uuid.NewV7())
		examDate := weekStart.AddDate(0, 0, 60)

		if _, err := pool.Exec(ctx, `
INSERT INTO learning.study_plans (id, user_id, exam_id, exam_date, target_score, weekly_minutes, status, version, created_at, updated_at)
VALUES ($1, $2, $3, $4, 50, 300, 'active', 1, now(), now())`,
			planID, userID, examID, examDate); err != nil {
			t.Fatalf("создать план: %v", err)
		}
		if _, err := pool.Exec(ctx, `
INSERT INTO learning.plan_weeks (id, plan_id, week_start, phase, goals_json)
VALUES ($1, $2, $3, 'practice', '{}'::jsonb)`, weekID, planID, weekStart); err != nil {
			t.Fatalf("создать неделю: %v", err)
		}
		if _, err := pool.Exec(ctx, `
INSERT INTO learning.plan_items (id, week_id, day_of_week, kind, task_count, status)
VALUES ($1, $2, $3, 'practice', 5, 'pending')`, itemID, weekID, dayOfWeek); err != nil {
			t.Fatalf("создать пункт: %v", err)
		}
	}

	newService := func(now time.Time, timezone string, hour int, notifier *reminderNotifier) (*Service, uuid.UUID) {
		userID := uuid.Must(uuid.NewV7())
		t.Cleanup(func() {
			_, _ = pool.Exec(context.Background(), `DELETE FROM learning.study_plans WHERE user_id = $1`, userID)
		})
		service := NewService(NewPgRepository(), pool, db.NewTxManager(pool), trialClock{now: now}, nil, nil, nil, testLogger())
		service.EnableNotifications(
			&reminderProfiles{
				userID:   userID,
				profile:  &profile.Profile{UserID: userID, Timezone: timezone},
				settings: &profile.Settings{SessionReminders: true, EmailNotifications: true},
			},
			&reminderAccounts{userID: userID, user: &auth.User{ID: userID, Email: "student@example.ru"}},
			notifier,
			hour,
		)
		return service, userID
	}

	t.Run("пункт на сегодня даёт одно напоминание и не дублируется", func(t *testing.T) {
		now := time.Date(2026, time.December, 9, 18, 0, 0, 0, time.UTC)
		notifier := &reminderNotifier{}
		service, userID := newService(now, "UTC", 18, notifier)
		seed(userID, time.Date(2026, time.December, 7, 0, 0, 0, 0, time.UTC), 3)

		if _, err := service.ProcessSessionReminders(ctx); err != nil {
			t.Fatalf("первый запуск: %v", err)
		}
		if _, err := service.ProcessSessionReminders(ctx); err != nil {
			t.Fatalf("повторный запуск: %v", err)
		}

		if len(notifier.inApp) != 1 || len(notifier.email) != 1 {
			t.Fatalf("напоминания: in-app=%d email=%d", len(notifier.inApp), len(notifier.email))
		}
	})

	t.Run("граница часового пояса выбирает локальную дату", func(t *testing.T) {
		// 15:00 UTC — это 01:00 следующего дня во Владивостоке (UTC+10).
		now := time.Date(2026, time.December, 9, 15, 0, 0, 0, time.UTC)
		notifier := &reminderNotifier{}
		service, userID := newService(now, "Asia/Vladivostok", 1, notifier)
		// Локальная дата — 10 декабря (четверг), поэтому пункт должен быть на день 4.
		seed(userID, time.Date(2026, time.December, 7, 0, 0, 0, 0, time.UTC), 4)

		if _, err := service.ProcessSessionReminders(ctx); err != nil {
			t.Fatalf("ошибка: %v", err)
		}
		if len(notifier.inApp) != 1 {
			t.Fatalf("in-app = %d", len(notifier.inApp))
		}
		want := "session_reminder:" + userID.String() + ":2026-12-10"
		if notifier.inApp[0].DedupKey != want {
			t.Fatalf("dedup = %q, ожидался %q", notifier.inApp[0].DedupKey, want)
		}
	})
}
