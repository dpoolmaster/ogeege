package parent

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/notify"
	"oge-ege/internal/profile"
	"oge-ege/internal/progress"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

// TestWeeklyReportCreatesInAppNotification проверяет, что готовность
// недельного отчёта создаёт in-app уведомление родителю без дублей.
func TestWeeklyReportCreatesInAppNotification(t *testing.T) {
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

	parentID := uuid.Must(uuid.NewV7())
	studentID := uuid.Must(uuid.NewV7())
	weekStart := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM parent.weekly_reports WHERE parent_user_id = $1`, parentID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM notify.inapp WHERE user_id = $1`, parentID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM notify.outbox WHERE user_id = $1`, parentID)
	})

	txManager := db.NewTxManager(pool)
	notifyService := notify.NewService(notify.NewPgRepository(), txManager, nil, clock.New(), parentTestLogger())
	service := NewService(
		NewPgRepository(), pool, txManager, clock.New(),
		fakeProgressProvider{weekly: &progress.WeeklySummary{
			WeekStart: weekStart.Format("2006-01-02"),
			Tasks:     10,
			Correct:   7,
			Seconds:   1800,
			Sessions:  3,
			HasData:   true,
		}},
		fakeAccount{user: &auth.User{ID: parentID, Email: "parent@example.ru"}},
		fakeProfile{profile: &profile.Profile{UserID: studentID, Timezone: "UTC"}},
		notifyService,
		"https://example.test",
		parentTestLogger(),
	)
	service.SetInAppFeed(notifyService)

	link := Link{ID: uuid.Must(uuid.NewV7()), ParentUserID: parentID, StudentUserID: studentID, Status: LinkActive}
	inserted, err := service.buildWeeklyReport(ctx, link, weekStart)
	if err != nil {
		t.Fatalf("построить отчёт: %v", err)
	}
	if !inserted {
		t.Fatal("отчёт не сохранён")
	}
	inserted, err = service.buildWeeklyReport(ctx, link, weekStart)
	if err != nil {
		t.Fatalf("повторный отчёт: %v", err)
	}
	if inserted {
		t.Fatal("повторный отчёт не должен создаваться")
	}

	items, _, err := service.InAppNotifications(ctx, parentID, nil, notify.InAppPageSize)
	if err != nil {
		t.Fatalf("лента родителя: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("in-app уведомлений = %d, ожидалось одно", len(items))
	}
	if items[0].Code != notify.TemplateCodeWeeklyReport {
		t.Fatalf("код = %q", items[0].Code)
	}
	wantLink := "/parent/children/" + studentID.String()
	if items[0].Link != wantLink {
		t.Fatalf("ссылка = %q, ожидалась %q", items[0].Link, wantLink)
	}
	if unread, err := service.UnreadInAppCount(ctx, parentID); err != nil || unread != 1 {
		t.Fatalf("непрочитанных = %d, ошибка %v", unread, err)
	}

	var emails int
	if err := pool.QueryRow(ctx, `SELECT count(*)::int FROM notify.outbox WHERE user_id = $1 AND template = $2`, parentID, notify.TemplateCodeWeeklyReport).Scan(&emails); err != nil {
		t.Fatalf("посчитать письма: %v", err)
	}
	if emails != 1 {
		t.Fatalf("писем = %d, ожидалось одно", emails)
	}
}
