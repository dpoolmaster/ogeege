package progress

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/content"
	"oge-ege/internal/learning"
	"oge-ege/internal/notify"
	"oge-ege/internal/profile"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/mailer"
)

type noopSender struct{}

func (noopSender) Send(context.Context, mailer.Message) error { return nil }

func snapshotAt(sessionID uuid.UUID, finished time.Time, correct *bool) learning.ProgressSnapshot {
	return learning.ProgressSnapshot{
		Sessions: []learning.SessionSnapshot{{
			SessionID: sessionID, Status: learning.SessionCompleted,
			StartedAt: finished.Add(-20 * time.Minute), FinishedAt: &finished,
		}},
		Items: []learning.ItemSnapshot{{SessionID: sessionID, IsCorrect: correct}},
	}
}

func contentYear(examYearID, examID uuid.UUID) content.ExamYear {
	return content.ExamYear{ID: examYearID, ExamID: examID, Status: content.StatusPublished}
}

func contentExam(examID uuid.UUID) content.Exam {
	return content.Exam{ID: examID, Title: "Трек", Subject: "math"}
}

func profileSettings(userID uuid.UUID, weekly bool) profile.Settings {
	return profile.Settings{UserID: userID, EmailNotifications: true, WeeklyReport: weekly}
}

func profileGoal(userID, examID uuid.UUID) profile.StudyGoal {
	return profile.StudyGoal{UserID: userID, ExamID: examID, ExamDate: time.Now().UTC().AddDate(0, 6, 0)}
}

func profileRecord(userID uuid.UUID) profile.Profile {
	return profile.Profile{UserID: userID, Timezone: "UTC"}
}

func accountUser(userID uuid.UUID) auth.User {
	return auth.User{ID: userID, Email: "student@example.ru", Role: auth.RoleStudent}
}

// TestWeeklyReportsIntegration проверяет идемпотентность на PostgreSQL:
// повторный запуск не создаёт второй отчёт и второе письмо, а отключённые
// письма не отправляются.
func TestWeeklyReportsIntegration(t *testing.T) {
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

	txManager := db.NewTxManager(pool)
	notifyService := notify.NewService(notify.NewPgRepository(), txManager, noopSender{}, clock.New(), progressTestLogger())
	repo := NewPgRepository()

	enabledUser := uuid.New()
	disabledUser := uuid.New()
	noEmailUser := uuid.New()
	users := []uuid.UUID{enabledUser, disabledUser, noEmailUser}
	t.Cleanup(func() {
		background := context.Background()
		_, _ = pool.Exec(background, `DELETE FROM notify.outbox WHERE user_id = ANY($1)`, users)
		_, _ = pool.Exec(background, `DELETE FROM notify.inapp WHERE user_id = ANY($1)`, users)
		_, _ = pool.Exec(background, `DELETE FROM progress.weekly_reports WHERE user_id = ANY($1)`, users)
		_, _ = pool.Exec(background, `DELETE FROM progress.daily_stats WHERE user_id = ANY($1)`, users)
	})

	// Кандидаты выбираются по агрегатам за прошлую неделю.
	lastWeek := startOfWeek(time.Now().UTC()).AddDate(0, 0, -7)
	for _, userID := range users {
		if _, err := pool.Exec(ctx, `
INSERT INTO progress.daily_stats (user_id, exam_year_id, date, tasks, correct, seconds, sessions)
VALUES ($1, $2, $3, 5, 4, 600, 1)
`, userID, uuid.New(), lastWeek); err != nil {
			t.Fatalf("агрегат: %v", err)
		}
	}

	build := func(userID uuid.UUID, settings profile.Settings) *Service {
		examYearID := uuid.New()
		examID := uuid.New()
		sessionID := uuid.New()
		finished := lastWeek.Add(12 * time.Hour)
		correct := true
		return &Service{
			repo: repo, db: pool, tx: txManager, clock: clock.New(),
			learning: weeklyLearning{snapshot: snapshotAt(sessionID, finished, &correct)},
			content: weeklyContent{
				year:   contentYear(examYearID, examID),
				exam:   contentExam(examID),
				kims:   nil,
				scales: nil,
			},
			settings: weeklySettings{
				settings: settings,
				goal:     profileGoal(userID, examID),
				record:   profileRecord(userID),
			},
			account:  weeklyAccount{user: accountUser(userID)},
			notifier: notifyService,
			baseURL:  "https://example.test",
			logger:   progressTestLogger(),
		}
	}

	enabled := build(enabledUser, profileSettings(enabledUser, true))
	if _, err := enabled.BuildWeeklyReport(ctx, enabledUser, lastWeek); err != nil {
		t.Fatalf("первый отчёт: %v", err)
	}
	if _, err := enabled.BuildWeeklyReport(ctx, enabledUser, lastWeek); err != nil {
		t.Fatalf("второй отчёт: %v", err)
	}

	var reports, messages int
	if err := pool.QueryRow(ctx, `SELECT count(*)::int FROM progress.weekly_reports WHERE user_id = $1`, enabledUser).Scan(&reports); err != nil {
		t.Fatalf("посчитать отчёты: %v", err)
	}
	if reports != 1 {
		t.Fatalf("отчётов = %d, ожидался один", reports)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*)::int FROM notify.outbox WHERE user_id = $1 AND template = $2`, enabledUser, notify.TemplateCodeWeeklyReport).Scan(&messages); err != nil {
		t.Fatalf("посчитать письма: %v", err)
	}
	if messages != 1 {
		t.Fatalf("писем = %d, ожидалось одно", messages)
	}
	var inApp int
	if err := pool.QueryRow(ctx, `SELECT count(*)::int FROM notify.inapp WHERE user_id = $1 AND code = $2`, enabledUser, notify.TemplateCodeWeeklyReport).Scan(&inApp); err != nil {
		t.Fatalf("посчитать in-app: %v", err)
	}
	if inApp != 1 {
		t.Fatalf("in-app = %d, ожидалось одно", inApp)
	}

	disabled := build(disabledUser, profileSettings(disabledUser, false))
	if _, err := disabled.BuildWeeklyReport(ctx, disabledUser, lastWeek); err != nil {
		t.Fatalf("отчёт при выключенных письмах: %v", err)
	}
	var disabledMessages int
	if err := pool.QueryRow(ctx, `SELECT count(*)::int FROM notify.outbox WHERE user_id = $1 AND template = $2`, disabledUser, notify.TemplateCodeWeeklyReport).Scan(&disabledMessages); err != nil {
		t.Fatalf("посчитать письма: %v", err)
	}
	if disabledMessages != 0 {
		t.Fatalf("при отключённых письмах отправлено %d", disabledMessages)
	}
	var disabledInApp int
	if err := pool.QueryRow(ctx, `SELECT count(*)::int FROM notify.inapp WHERE user_id = $1`, disabledUser).Scan(&disabledInApp); err != nil {
		t.Fatalf("посчитать in-app: %v", err)
	}
	if disabledInApp != 1 {
		t.Fatalf("in-app при отключённом отчёте = %d, ожидалось одно", disabledInApp)
	}

	noEmail := build(noEmailUser, profile.Settings{UserID: noEmailUser, EmailNotifications: false, WeeklyReport: true})
	if _, err := noEmail.BuildWeeklyReport(ctx, noEmailUser, lastWeek); err != nil {
		t.Fatalf("отчёт при отключённом email: %v", err)
	}
	var noEmailMessages, noEmailInApp int
	if err := pool.QueryRow(ctx, `SELECT count(*)::int FROM notify.outbox WHERE user_id = $1`, noEmailUser).Scan(&noEmailMessages); err != nil {
		t.Fatalf("посчитать письма: %v", err)
	}
	if noEmailMessages != 0 {
		t.Fatalf("при отключённом email отправлено %d писем", noEmailMessages)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*)::int FROM notify.inapp WHERE user_id = $1`, noEmailUser).Scan(&noEmailInApp); err != nil {
		t.Fatalf("посчитать in-app: %v", err)
	}
	if noEmailInApp != 1 {
		t.Fatalf("in-app при отключённом email = %d, ожидалось одно", noEmailInApp)
	}
}
