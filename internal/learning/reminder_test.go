package learning

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/notify"
	"oge-ege/internal/profile"
	"oge-ege/internal/shared/db"
)

type reminderRepo struct {
	Repository
	plans         []Plan
	pending       int
	lastWeekStart time.Time
	lastDayOfWeek int
	err           error
}

func (r *reminderRepo) ListActivePlans(context.Context, db.Querier, int) ([]Plan, error) {
	return r.plans, r.err
}

func (r *reminderRepo) CountPendingPlanItems(_ context.Context, _ db.Querier, _ uuid.UUID, weekStart time.Time, dayOfWeek int) (int, error) {
	r.lastWeekStart = weekStart
	r.lastDayOfWeek = dayOfWeek
	return r.pending, r.err
}

type reminderProfiles struct {
	userID   uuid.UUID
	profile  *profile.Profile
	settings *profile.Settings
	err      error
}

func (p *reminderProfiles) GetProfile(_ context.Context, userID uuid.UUID) (*profile.Profile, error) {
	if p.userID != uuid.Nil && userID != p.userID {
		return nil, profile.ErrNotFound
	}
	return p.profile, p.err
}

func (p *reminderProfiles) GetSettings(_ context.Context, userID uuid.UUID) (*profile.Settings, error) {
	if p.userID != uuid.Nil && userID != p.userID {
		return nil, profile.ErrNotFound
	}
	return p.settings, p.err
}

type reminderAccounts struct {
	userID uuid.UUID
	user   *auth.User
	err    error
}

func (a *reminderAccounts) GetUser(_ context.Context, userID uuid.UUID) (*auth.User, error) {
	if a.userID != uuid.Nil && userID != a.userID {
		return nil, errors.New("учётная запись не найдена")
	}
	return a.user, a.err
}

type reminderNotifier struct {
	inApp []notify.InAppMessage
	email []notify.Message
	err   error
}

func (n *reminderNotifier) Enqueue(_ context.Context, _ db.Querier, msg notify.Message) error {
	if n.err != nil {
		return n.err
	}
	for _, existing := range n.email {
		if existing.DedupKey != "" && existing.DedupKey == msg.DedupKey {
			return nil
		}
	}
	n.email = append(n.email, msg)
	return nil
}

func (n *reminderNotifier) EnqueueInApp(_ context.Context, _ db.Querier, msg notify.InAppMessage) error {
	if n.err != nil {
		return n.err
	}
	for _, existing := range n.inApp {
		if existing.DedupKey != "" && existing.DedupKey == msg.DedupKey {
			return nil
		}
	}
	n.inApp = append(n.inApp, msg)
	return nil
}

type reminderFixture struct {
	repo     *reminderRepo
	profiles *reminderProfiles
	accounts *reminderAccounts
	notifier *reminderNotifier
	service  *Service
	userID   uuid.UUID
}

func newReminderFixture(now time.Time, timezone string, pending int, settings *profile.Settings) *reminderFixture {
	userID := uuid.Must(uuid.NewV7())
	repo := &reminderRepo{
		plans:   []Plan{{ID: uuid.Must(uuid.NewV7()), UserID: userID}},
		pending: pending,
	}
	profiles := &reminderProfiles{
		userID:   userID,
		profile:  &profile.Profile{UserID: userID, Timezone: timezone},
		settings: settings,
	}
	accounts := &reminderAccounts{userID: userID, user: &auth.User{ID: userID, Email: "student@example.ru"}}
	notifier := &reminderNotifier{}
	service := NewService(repo, nil, fakeTx{}, trialClock{now: now}, nil, nil, nil, testLogger())
	service.EnableNotifications(profiles, accounts, notifier, 18)

	return &reminderFixture{
		repo: repo, profiles: profiles, accounts: accounts, notifier: notifier, service: service, userID: userID,
	}
}

func TestProcessSessionReminders(t *testing.T) {
	now := time.Date(2026, time.December, 9, 15, 0, 0, 0, time.UTC)

	tests := []struct {
		name        string
		timezone    string
		hour        int
		pending     int
		settings    *profile.Settings
		wantInApp   int
		wantEmail   int
		wantProcess int
	}{
		{
			name:        "напоминания и email включены",
			timezone:    "UTC",
			hour:        15,
			pending:     2,
			settings:    &profile.Settings{SessionReminders: true, EmailNotifications: true},
			wantInApp:   1,
			wantEmail:   1,
			wantProcess: 1,
		},
		{
			name:        "напоминания отключены",
			timezone:    "UTC",
			hour:        15,
			pending:     2,
			settings:    &profile.Settings{SessionReminders: false, EmailNotifications: true},
			wantProcess: 0,
		},
		{
			name:        "email отключён, напоминания включены",
			timezone:    "UTC",
			hour:        15,
			pending:     2,
			settings:    &profile.Settings{SessionReminders: true, EmailNotifications: false},
			wantInApp:   1,
			wantProcess: 1,
		},
		{
			name:        "нет пунктов на сегодня",
			timezone:    "UTC",
			hour:        15,
			pending:     0,
			settings:    &profile.Settings{SessionReminders: true, EmailNotifications: true},
			wantProcess: 0,
		},
		{
			name:        "не локальный час",
			timezone:    "UTC",
			hour:        16,
			pending:     2,
			settings:    &profile.Settings{SessionReminders: true, EmailNotifications: true},
			wantProcess: 0,
		},
		{
			name:        "граница часового пояса",
			timezone:    "Asia/Vladivostok",
			hour:        1,
			pending:     3,
			settings:    &profile.Settings{SessionReminders: true, EmailNotifications: true},
			wantInApp:   1,
			wantEmail:   1,
			wantProcess: 1,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newReminderFixture(now, test.timezone, test.pending, test.settings)
			fixture.service.reminderHour = test.hour

			processed, err := fixture.service.ProcessSessionReminders(context.Background())
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if processed != test.wantProcess {
				t.Fatalf("обработано %d, ожидалось %d", processed, test.wantProcess)
			}
			if len(fixture.notifier.inApp) != test.wantInApp {
				t.Fatalf("in-app = %d, ожидалось %d", len(fixture.notifier.inApp), test.wantInApp)
			}
			if len(fixture.notifier.email) != test.wantEmail {
				t.Fatalf("email = %d, ожидалось %d", len(fixture.notifier.email), test.wantEmail)
			}
		})
	}
}

func TestProcessSessionRemindersDeduplicates(t *testing.T) {
	now := time.Date(2026, time.December, 9, 18, 0, 0, 0, time.UTC)
	fixture := newReminderFixture(now, "UTC", 1, &profile.Settings{SessionReminders: true, EmailNotifications: true})

	if _, err := fixture.service.ProcessSessionReminders(context.Background()); err != nil {
		t.Fatalf("первый запуск: %v", err)
	}
	if _, err := fixture.service.ProcessSessionReminders(context.Background()); err != nil {
		t.Fatalf("повторный запуск: %v", err)
	}

	if len(fixture.notifier.inApp) != 1 || len(fixture.notifier.email) != 1 {
		t.Fatalf("дубли: in-app=%d email=%d", len(fixture.notifier.inApp), len(fixture.notifier.email))
	}
	want := "session_reminder:" + fixture.userID.String() + ":2026-12-09"
	if fixture.notifier.inApp[0].DedupKey != want {
		t.Fatalf("dedup = %q, ожидался %q", fixture.notifier.inApp[0].DedupKey, want)
	}
}

func TestProcessSessionRemindersUsesLocalDate(t *testing.T) {
	// 15:00 UTC — это 01:00 следующего дня во Владивостоке (UTC+10).
	now := time.Date(2026, time.December, 9, 15, 0, 0, 0, time.UTC)
	fixture := newReminderFixture(now, "Asia/Vladivostok", 1, &profile.Settings{SessionReminders: true, EmailNotifications: false})
	fixture.service.reminderHour = 1

	if _, err := fixture.service.ProcessSessionReminders(context.Background()); err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if fixture.repo.lastDayOfWeek != 4 {
		t.Fatalf("день недели = %d, ожидался четверг (4)", fixture.repo.lastDayOfWeek)
	}
	wantWeekStart := time.Date(2026, time.December, 7, 0, 0, 0, 0, time.UTC)
	if !fixture.repo.lastWeekStart.Equal(wantWeekStart) {
		t.Fatalf("начало недели = %s, ожидалось %s", fixture.repo.lastWeekStart, wantWeekStart)
	}
	if len(fixture.notifier.inApp) != 1 {
		t.Fatalf("in-app = %d", len(fixture.notifier.inApp))
	}
	if got := fixture.notifier.inApp[0].DedupKey; got != "session_reminder:"+fixture.userID.String()+":2026-12-10" {
		t.Fatalf("dedup = %q", got)
	}
}

func TestProcessSessionRemindersWithoutNotifications(t *testing.T) {
	service := NewService(&reminderRepo{}, nil, fakeTx{}, trialClock{now: time.Now()}, nil, nil, nil, testLogger())
	processed, err := service.ProcessSessionReminders(context.Background())
	if err != nil || processed != 0 {
		t.Fatalf("processed=%d err=%v", processed, err)
	}
}

func TestReminderWorkerStopsOnCancel(t *testing.T) {
	service := NewService(&reminderRepo{}, nil, fakeTx{}, trialClock{now: time.Now()}, nil, nil, nil, testLogger())
	worker := NewReminderWorker(service, time.Hour, testLogger())

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		worker.Run(ctx)
		close(done)
	}()

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("воркер не остановился по отмене контекста")
	}
}

func TestProcessSessionRemindersPropagatesNotifierError(t *testing.T) {
	now := time.Date(2026, time.December, 9, 18, 0, 0, 0, time.UTC)
	fixture := newReminderFixture(now, "UTC", 1, &profile.Settings{SessionReminders: true, EmailNotifications: true})
	fixture.notifier.err = errors.New("сбой отправки")

	processed, err := fixture.service.ProcessSessionReminders(context.Background())
	if err != nil {
		t.Fatalf("ошибка обработки не должна прерывать пачку: %v", err)
	}
	if processed != 0 {
		t.Fatalf("обработано %d", processed)
	}
}
