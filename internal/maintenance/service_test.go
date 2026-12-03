package maintenance

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/notify"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

type testClock struct {
	now time.Time
}

func (c *testClock) Now() time.Time { return c.now }

var _ clock.Clock = (*testClock)(nil)

type testTx struct{}

func (testTx) WithTx(_ context.Context, fn func(q db.Querier) error) error {
	return fn(nil)
}

type fakeRepo struct {
	settings  map[BackupKind]BackupSettings
	runs      map[uuid.UUID]*BackupRun
	insertErr error
	updateErr error
}

func newFakeRepo(settings BackupSettings) *fakeRepo {
	settings.Kind = KindDatabase
	return &fakeRepo{
		settings: map[BackupKind]BackupSettings{
			KindDatabase: settings,
			KindFiles: {
				Kind:          KindFiles,
				Enabled:       false,
				TimeOfDay:     "03:30",
				Timezone:      "Europe/Moscow",
				RetentionDays: 30,
				Format:        FormatCustom,
				UpdatedAt:     settings.UpdatedAt,
			},
		},
		runs: make(map[uuid.UUID]*BackupRun),
	}
}

func (r *fakeRepo) setDB(update func(settings *BackupSettings)) {
	settings := r.settings[KindDatabase]
	update(&settings)
	r.settings[KindDatabase] = settings
}

func (r *fakeRepo) setFiles(update func(settings *BackupSettings)) {
	settings := r.settings[KindFiles]
	update(&settings)
	r.settings[KindFiles] = settings
}

func (r *fakeRepo) GetSettings(_ context.Context, _ db.Querier, kind BackupKind) (*BackupSettings, error) {
	settings := r.settings[kind]
	return &settings, nil
}

func (r *fakeRepo) UpdateSettings(_ context.Context, _ db.Querier, settings *BackupSettings) error {
	if r.updateErr != nil {
		return r.updateErr
	}
	r.settings[settings.Kind] = *settings
	return nil
}

func (r *fakeRepo) InsertRun(_ context.Context, _ db.Querier, run *BackupRun) error {
	if r.insertErr != nil {
		return r.insertErr
	}
	if r.hasActiveLocked(run.Kind) {
		return ErrActiveRun
	}
	copyRun := *run
	r.runs[run.ID] = &copyRun
	return nil
}

func (r *fakeRepo) GetRun(_ context.Context, _ db.Querier, id uuid.UUID) (*BackupRun, error) {
	run, ok := r.runs[id]
	if !ok {
		return nil, ErrNotFound
	}
	copyRun := *run
	return &copyRun, nil
}

func (r *fakeRepo) ListRuns(_ context.Context, _ db.Querier, kind BackupKind, cursor *uuid.UUID, limit int) ([]BackupRun, error) {
	runs := make([]BackupRun, 0, len(r.runs))
	for _, run := range r.runs {
		if run.Kind != kind {
			continue
		}
		if cursor != nil && run.ID.String() >= cursor.String() {
			continue
		}
		runs = append(runs, *run)
	}
	sort.Slice(runs, func(i, j int) bool {
		return runs[i].ID.String() > runs[j].ID.String()
	})
	if len(runs) > limit {
		runs = runs[:limit]
	}
	return runs, nil
}

func (r *fakeRepo) ClaimPendingRun(_ context.Context, _ db.Querier, startedAt time.Time) (*BackupRun, error) {
	pending := make([]*BackupRun, 0)
	for _, run := range r.runs {
		if run.Status == StatusPending {
			pending = append(pending, run)
		}
	}
	if len(pending) == 0 {
		return nil, nil
	}
	sort.Slice(pending, func(i, j int) bool {
		return pending[i].CreatedAt.Before(pending[j].CreatedAt)
	})
	run := pending[0]
	run.Status = StatusRunning
	run.StartedAt = &startedAt
	copyRun := *run
	return &copyRun, nil
}

func (r *fakeRepo) CompleteRun(_ context.Context, _ db.Querier, id uuid.UUID, finishedAt time.Time, sizeBytes, objectCount int64, fileName string) error {
	run, ok := r.runs[id]
	if !ok {
		return ErrNotFound
	}
	run.Status = StatusSucceeded
	run.FinishedAt = &finishedAt
	run.SizeBytes = &sizeBytes
	run.ObjectCount = objectCount
	run.FileName = fileName
	run.Error = ""
	return nil
}

func (r *fakeRepo) FailRun(_ context.Context, _ db.Querier, id uuid.UUID, finishedAt time.Time, reason string) error {
	run, ok := r.runs[id]
	if !ok {
		return ErrNotFound
	}
	run.Status = StatusFailed
	run.FinishedAt = &finishedAt
	run.Error = reason
	return nil
}

func (r *fakeRepo) MarkInterrupted(_ context.Context, _ db.Querier, finishedAt time.Time) (int, error) {
	count := 0
	for _, run := range r.runs {
		if run.Status == StatusRunning {
			run.Status = StatusInterrupted
			run.FinishedAt = &finishedAt
			count++
		}
	}
	return count, nil
}

func (r *fakeRepo) HasActiveRun(_ context.Context, _ db.Querier, kind BackupKind) (bool, error) {
	return r.hasActiveLocked(kind), nil
}

func (r *fakeRepo) hasActiveLocked(kind BackupKind) bool {
	for _, run := range r.runs {
		if run.Kind == kind && run.Status.Active() {
			return true
		}
	}
	return false
}

func (r *fakeRepo) LastSuccessfulRun(_ context.Context, _ db.Querier, kind BackupKind) (*BackupRun, error) {
	var last *BackupRun
	for _, run := range r.runs {
		if run.Kind != kind || run.Status != StatusSucceeded || run.FileName == "" || run.FileDeletedAt != nil {
			continue
		}
		if last == nil || (run.FinishedAt != nil && last.FinishedAt != nil && run.FinishedAt.After(*last.FinishedAt)) {
			copyRun := *run
			last = &copyRun
		}
	}
	if last == nil {
		return nil, ErrNotFound
	}
	return last, nil
}

func (r *fakeRepo) ExpiredSuccessfulRuns(_ context.Context, _ db.Querier, kind BackupKind, cutoff time.Time, keepID uuid.UUID) ([]BackupRun, error) {
	var runs []BackupRun
	for _, run := range r.runs {
		if run.Kind != kind || run.Status != StatusSucceeded || run.FileName == "" || run.FileDeletedAt != nil || run.ID == keepID {
			continue
		}
		if run.FinishedAt != nil && run.FinishedAt.Before(cutoff) {
			runs = append(runs, *run)
		}
	}
	return runs, nil
}

func (r *fakeRepo) MarkFileDeleted(_ context.Context, _ db.Querier, id uuid.UUID, deletedAt time.Time) (bool, error) {
	run, ok := r.runs[id]
	if !ok || run.FileDeletedAt != nil {
		return false, nil
	}
	run.FileDeletedAt = &deletedAt
	return true, nil
}

type fakeRunner struct {
	available bool
	reason    string
	result    DumpResult
	err       error
	calls     []uuid.UUID
	formats   []string
}

type fakeFilesRunner struct {
	available bool
	reason    string
	result    DumpResult
	err       error
	calls     []uuid.UUID
}

func (r *fakeRunner) Available(context.Context) (bool, string) {
	return r.available, r.reason
}

func (r *fakeRunner) Run(_ context.Context, runID uuid.UUID, format string) (DumpResult, error) {
	r.calls = append(r.calls, runID)
	r.formats = append(r.formats, format)
	return r.result, r.err
}

func (r *fakeFilesRunner) Available(context.Context) (bool, string) {
	return r.available, r.reason
}

func (r *fakeFilesRunner) Run(_ context.Context, runID uuid.UUID) (DumpResult, error) {
	r.calls = append(r.calls, runID)
	return r.result, r.err
}

type auditCall struct {
	action   string
	entity   string
	entityID *uuid.UUID
	before   any
	after    any
}

type fakeAudit struct {
	calls []auditCall
	err   error
}

func (a *fakeAudit) RecordAudit(_ context.Context, _ Actor, action, entity string, entityID *uuid.UUID, before, after any) error {
	a.calls = append(a.calls, auditCall{action: action, entity: entity, entityID: entityID, before: before, after: after})
	return a.err
}

type fakeRecipients struct {
	emails []string
	err    error
}

func (r fakeRecipients) ListActiveAdminEmails(context.Context) ([]string, error) {
	return r.emails, r.err
}

type fakeNotifier struct {
	messages []notify.Message
	err      error
}

func (n *fakeNotifier) Enqueue(_ context.Context, _ db.Querier, msg notify.Message) error {
	n.messages = append(n.messages, msg)
	return n.err
}

type serviceFixture struct {
	repo        *fakeRepo
	runner      *fakeRunner
	filesRunner *fakeFilesRunner
	audit       *fakeAudit
	recipients  *fakeRecipients
	notifier    *fakeNotifier
	clk         *testClock
	service     *Service
	dir         string
}

func newServiceFixture(t *testing.T) *serviceFixture {
	t.Helper()

	dir := t.TempDir()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	fixture := &serviceFixture{
		repo: newFakeRepo(BackupSettings{
			Enabled:       true,
			TimeOfDay:     "03:00",
			Timezone:      "Europe/Moscow",
			RetentionDays: 30,
			Format:        FormatCustom,
			UpdatedAt:     now,
		}),
		runner:      &fakeRunner{available: true},
		filesRunner: &fakeFilesRunner{available: true},
		audit:       &fakeAudit{},
		recipients:  &fakeRecipients{},
		notifier:    &fakeNotifier{},
		clk:         &testClock{now: now},
		dir:         dir,
	}
	fixture.service = NewService(Options{
		Repository:  fixture.repo,
		Tx:          testTx{},
		DB:          nil,
		Clock:       fixture.clk,
		Runner:      fixture.runner,
		FilesRunner: fixture.filesRunner,
		Audit:       fixture.audit,
		Recipients:  fixture.recipients,
		Notifier:    fixture.notifier,
		Dir:         dir,
		Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	return fixture
}

func TestNextRunAt(t *testing.T) {
	tests := []struct {
		name      string
		now       time.Time
		timeOfDay string
		timezone  string
		want      time.Time
	}{
		{
			name:      "текущий день ещё не наступил",
			now:       time.Date(2026, 12, 1, 0, 30, 0, 0, time.UTC),
			timeOfDay: "03:00",
			timezone:  "UTC",
			want:      time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC),
		},
		{
			name:      "переход через полночь",
			now:       time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC),
			timeOfDay: "03:00",
			timezone:  "UTC",
			want:      time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC),
		},
		{
			name:      "смена часового пояса",
			now:       time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC),
			timeOfDay: "03:00",
			timezone:  "Europe/Moscow",
			want:      time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := nextRunAt(tt.now, tt.timeOfDay, tt.timezone)
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if !got.Equal(tt.want) {
				t.Fatalf("nextRunAt = %s, ожидалось %s", got, tt.want)
			}
		})
	}
}

func TestUpdateSettings(t *testing.T) {
	fixture := newServiceFixture(t)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: "admin", IP: "127.0.0.1"}

	settings, err := fixture.service.UpdateSettings(context.Background(), actor, KindDatabase, SettingsInput{
		Enabled:       true,
		TimeOfDay:     "05:30",
		Timezone:      "Europe/Moscow",
		RetentionDays: 10,
	})
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if settings.TimeOfDay != "05:30" || settings.RetentionDays != 10 || settings.NextRunAt == nil {
		t.Fatalf("настройки не сохранены: %+v", settings)
	}
	if len(fixture.audit.calls) != 1 || fixture.audit.calls[0].action != "update" {
		t.Fatalf("аудит не записан: %+v", fixture.audit.calls)
	}

	disabled, err := fixture.service.UpdateSettings(context.Background(), actor, KindDatabase, SettingsInput{
		Enabled:       false,
		TimeOfDay:     "05:30",
		Timezone:      "Europe/Moscow",
		RetentionDays: 10,
	})
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if disabled.NextRunAt != nil {
		t.Fatal("выключенное расписание имеет время следующего запуска")
	}
}

func TestRunDumpUsesConfiguredFormat(t *testing.T) {
	fixture := newServiceFixture(t)
	fixture.repo.setDB(func(settings *BackupSettings) { settings.Format = FormatPlain })

	runID := uuid.Must(uuid.NewV7())
	if _, err := fixture.service.RunDump(context.Background(), runID, KindDatabase); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(fixture.runner.formats) != 1 || fixture.runner.formats[0] != FormatPlain {
		t.Fatalf("форматы запуска = %v", fixture.runner.formats)
	}
}

func TestStartManual(t *testing.T) {
	t.Run("недоступно", func(t *testing.T) {
		fixture := newServiceFixture(t)
		fixture.runner.available = false
		fixture.runner.reason = "pg_dump не найден"
		_, err := fixture.service.StartManual(context.Background(), Actor{ID: uuid.Must(uuid.NewV7())}, KindDatabase)
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("ожидалась ErrUnavailable, получено %v", err)
		}
	})

	t.Run("активный запуск", func(t *testing.T) {
		fixture := newServiceFixture(t)
		fixture.repo.runs[uuid.Must(uuid.NewV7())] = &BackupRun{Kind: KindDatabase, Status: StatusRunning}
		_, err := fixture.service.StartManual(context.Background(), Actor{ID: uuid.Must(uuid.NewV7())}, KindDatabase)
		if !errors.Is(err, ErrActiveRun) {
			t.Fatalf("ожидалась ErrActiveRun, получено %v", err)
		}
	})

	t.Run("успешное создание", func(t *testing.T) {
		fixture := newServiceFixture(t)
		actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: "admin"}
		run, err := fixture.service.StartManual(context.Background(), actor, KindDatabase)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if run.Status != StatusPending || run.Trigger != TriggerManual || run.CreatedBy == nil || *run.CreatedBy != actor.ID {
			t.Fatalf("неверный запуск: %+v", run)
		}
		if len(fixture.audit.calls) != 1 || fixture.audit.calls[0].action != "backup_run" || fixture.audit.calls[0].entityID == nil || *fixture.audit.calls[0].entityID != run.ID {
			t.Fatalf("аудит запуска не записан: %+v", fixture.audit.calls)
		}
	})
}

func TestRunDue(t *testing.T) {
	t.Run("расписание выключено", func(t *testing.T) {
		fixture := newServiceFixture(t)
		past := fixture.clk.now.Add(-time.Hour)
		fixture.repo.setDB(func(settings *BackupSettings) {
			settings.Enabled = false
			settings.NextRunAt = &past
		})
		if err := fixture.service.RunDue(context.Background()); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(fixture.repo.runs) != 0 {
			t.Fatal("создан запуск при выключенном расписании")
		}
	})

	t.Run("время ещё не наступило", func(t *testing.T) {
		fixture := newServiceFixture(t)
		future := fixture.clk.now.Add(time.Hour)
		fixture.repo.setDB(func(settings *BackupSettings) { settings.NextRunAt = &future })
		if err := fixture.service.RunDue(context.Background()); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(fixture.repo.runs) != 0 {
			t.Fatal("создан запуск раньше времени")
		}
	})

	t.Run("активный запуск покрывает расписание", func(t *testing.T) {
		fixture := newServiceFixture(t)
		past := fixture.clk.now.Add(-time.Hour)
		fixture.repo.setDB(func(settings *BackupSettings) { settings.NextRunAt = &past })
		fixture.repo.runs[uuid.Must(uuid.NewV7())] = &BackupRun{Kind: KindDatabase, Status: StatusRunning}
		if err := fixture.service.RunDue(context.Background()); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(fixture.repo.runs) != 1 {
			t.Fatalf("создан второй запуск, всего %d", len(fixture.repo.runs))
		}
		if fixture.repo.settings[KindDatabase].NextRunAt == nil || !fixture.repo.settings[KindDatabase].NextRunAt.After(fixture.clk.now) {
			t.Fatal("время следующего запуска не перенесено")
		}
	})

	t.Run("создаёт плановый запуск", func(t *testing.T) {
		fixture := newServiceFixture(t)
		past := fixture.clk.now.Add(-time.Hour)
		fixture.repo.setDB(func(settings *BackupSettings) { settings.NextRunAt = &past })
		if err := fixture.service.RunDue(context.Background()); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(fixture.repo.runs) != 1 {
			t.Fatalf("запусков = %d", len(fixture.repo.runs))
		}
		for _, run := range fixture.repo.runs {
			if run.Trigger != TriggerScheduled || run.Status != StatusPending {
				t.Fatalf("неверный плановый запуск: %+v", run)
			}
		}
	})
}

func TestEnsureCatchUp(t *testing.T) {
	t.Run("нет успешной копии", func(t *testing.T) {
		fixture := newServiceFixture(t)
		if err := fixture.service.EnsureCatchUp(context.Background()); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(fixture.repo.runs) != 1 {
			t.Fatalf("запусков = %d", len(fixture.repo.runs))
		}
	})

	t.Run("свежая успешная копия", func(t *testing.T) {
		fixture := newServiceFixture(t)
		finished := fixture.clk.now.Add(-time.Hour)
		fixture.repo.runs[uuid.Must(uuid.NewV7())] = &BackupRun{Kind: KindDatabase,
			Status: StatusSucceeded, FileName: "fresh.dump", FinishedAt: &finished,
		}
		if err := fixture.service.EnsureCatchUp(context.Background()); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(fixture.repo.runs) != 1 {
			t.Fatal("создан лишний запуск при свежей копии")
		}
	})

	t.Run("повторный вызов не создаёт запуск", func(t *testing.T) {
		fixture := newServiceFixture(t)
		if err := fixture.service.EnsureCatchUp(context.Background()); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if err := fixture.service.EnsureCatchUp(context.Background()); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(fixture.repo.runs) != 1 {
			t.Fatalf("запусков = %d", len(fixture.repo.runs))
		}
	})

	t.Run("копия старше 24 часов", func(t *testing.T) {
		fixture := newServiceFixture(t)
		finished := fixture.clk.now.Add(-48 * time.Hour)
		fixture.repo.runs[uuid.Must(uuid.NewV7())] = &BackupRun{Kind: KindDatabase,
			Status: StatusSucceeded, FileName: "old.dump", FinishedAt: &finished,
		}
		if err := fixture.service.EnsureCatchUp(context.Background()); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(fixture.repo.runs) != 2 {
			t.Fatalf("запусков = %d", len(fixture.repo.runs))
		}
	})
}

func TestFailRunNotification(t *testing.T) {
	started := time.Date(2026, 12, 1, 11, 0, 0, 0, time.UTC)
	newRun := func(fixture *serviceFixture) *BackupRun {
		run := &BackupRun{Kind: KindDatabase,
			ID:        uuid.Must(uuid.NewV7()),
			Status:    StatusRunning,
			StartedAt: &started,
		}
		fixture.repo.runs[run.ID] = run
		return run
	}

	t.Run("письмо активным администраторам", func(t *testing.T) {
		fixture := newServiceFixture(t)
		fixture.recipients.emails = []string{"admin1@example.ru", "admin2@example.ru"}
		run := newRun(fixture)

		if err := fixture.service.FailRun(context.Background(), run.ID, "pg_dump завершился ошибкой"); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if fixture.repo.runs[run.ID].Status != StatusFailed {
			t.Fatal("статус запуска не изменён")
		}
		if len(fixture.notifier.messages) != 2 {
			t.Fatalf("писем = %d", len(fixture.notifier.messages))
		}
		msg := fixture.notifier.messages[0]
		if msg.Template != notify.TemplateCodeBackupFailure {
			t.Fatalf("шаблон = %q", msg.Template)
		}
		if msg.DedupKey != "backup:"+run.ID.String()+":admin1@example.ru" {
			t.Fatalf("DedupKey = %q", msg.DedupKey)
		}
		payload := msg.Payload
		if payload["run_id"] != run.ID.String() || payload["reason"] != "pg_dump завершился ошибкой" {
			t.Fatalf("payload = %+v", payload)
		}
		if payload["kind"] != string(KindDatabase) || payload["kind_title"] != "база данных" {
			t.Fatalf("тип в payload = %+v", payload)
		}
		if _, ok := payload["password"]; ok {
			t.Fatal("payload содержит пароль")
		}
	})

	t.Run("нет администраторов", func(t *testing.T) {
		fixture := newServiceFixture(t)
		run := newRun(fixture)
		if err := fixture.service.FailRun(context.Background(), run.ID, "ошибка"); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(fixture.notifier.messages) != 0 {
			t.Fatal("письмо отправлено без администраторов")
		}
	})

	t.Run("ошибка постановки письма не меняет статус", func(t *testing.T) {
		fixture := newServiceFixture(t)
		fixture.recipients.emails = []string{"admin@example.ru"}
		fixture.notifier.err = errors.New("outbox недоступен")
		run := newRun(fixture)
		if err := fixture.service.FailRun(context.Background(), run.ID, "ошибка"); err != nil {
			t.Fatalf("ошибка отправки изменила результат: %v", err)
		}
		if fixture.repo.runs[run.ID].Status != StatusFailed {
			t.Fatal("статус запуска не ошибочный")
		}
	})

	t.Run("прерывание не уведомляет", func(t *testing.T) {
		fixture := newServiceFixture(t)
		fixture.recipients.emails = []string{"admin@example.ru"}
		run := newRun(fixture)
		if err := fixture.service.MarkInterrupted(context.Background()); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if fixture.repo.runs[run.ID].Status != StatusInterrupted {
			t.Fatal("запуск не помечен прерванным")
		}
		if len(fixture.notifier.messages) != 0 {
			t.Fatal("отправлено уведомление о прерывании")
		}
	})
}

func TestApplyRetention(t *testing.T) {
	fixture := newServiceFixture(t)
	oldTime := fixture.clk.now.AddDate(0, 0, -40)
	recentTime := fixture.clk.now.AddDate(0, 0, -1)

	oldFile := filepath.Join(fixture.dir, "old.dump")
	keepFile := filepath.Join(fixture.dir, "keep.dump")
	if err := os.WriteFile(oldFile, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keepFile, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	oldRun := &BackupRun{Kind: KindDatabase, ID: uuid.Must(uuid.NewV7()), Status: StatusSucceeded, FileName: "old.dump", FinishedAt: &oldTime}
	keepRun := &BackupRun{Kind: KindDatabase, ID: uuid.Must(uuid.NewV7()), Status: StatusSucceeded, FileName: "keep.dump", FinishedAt: &recentTime}
	fixture.repo.runs[oldRun.ID] = oldRun
	fixture.repo.runs[keepRun.ID] = keepRun

	fixture.service.applyRetention(context.Background(), KindDatabase)

	if _, err := os.Stat(oldFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("старый файл не удалён")
	}
	if fixture.repo.runs[oldRun.ID].FileDeletedAt == nil {
		t.Fatal("старый запуск не помечен удалённым")
	}
	if _, err := os.Stat(keepFile); err != nil {
		t.Fatal("свежий файл удалён")
	}
	if fixture.repo.runs[keepRun.ID].FileDeletedAt != nil {
		t.Fatal("свежий запуск помечен удалённым")
	}
}

func TestApplyRetentionKeepsOnlyOldSuccess(t *testing.T) {
	fixture := newServiceFixture(t)
	oldTime := fixture.clk.now.AddDate(0, 0, -40)
	oldFile := filepath.Join(fixture.dir, "only.dump")
	if err := os.WriteFile(oldFile, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := &BackupRun{Kind: KindDatabase, ID: uuid.Must(uuid.NewV7()), Status: StatusSucceeded, FileName: "only.dump", FinishedAt: &oldTime}
	fixture.repo.runs[run.ID] = run

	fixture.service.applyRetention(context.Background(), KindDatabase)

	if _, err := os.Stat(oldFile); err != nil {
		t.Fatal("единственная успешная копия удалена")
	}
}

func TestDeleteFile(t *testing.T) {
	fixture := newServiceFixture(t)
	file := filepath.Join(fixture.dir, "backup.dump")
	if err := os.WriteFile(file, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	finished := fixture.clk.now
	run := &BackupRun{Kind: KindDatabase, ID: uuid.Must(uuid.NewV7()), Status: StatusSucceeded, FileName: "backup.dump", FinishedAt: &finished}
	fixture.repo.runs[run.ID] = run
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: "admin"}

	if err := fixture.service.DeleteFile(context.Background(), actor, KindDatabase, run.ID); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("файл не удалён")
	}
	if fixture.repo.runs[run.ID].FileDeletedAt == nil {
		t.Fatal("запуск не помечен")
	}
	if len(fixture.audit.calls) != 1 || fixture.audit.calls[0].action != "delete_file" {
		t.Fatalf("аудит удаления не записан: %+v", fixture.audit.calls)
	}

	if err := fixture.service.DeleteFile(context.Background(), actor, KindDatabase, run.ID); err != nil {
		t.Fatalf("повторное удаление вернуло ошибку: %v", err)
	}
	if len(fixture.audit.calls) != 1 {
		t.Fatal("повторное удаление записало аудит")
	}
}

func TestBackupFilePathRejectsTraversal(t *testing.T) {
	fixture := newServiceFixture(t)
	finished := fixture.clk.now

	for _, name := range []string{"../secret.dump", "/etc/passwd", ".."} {
		run := &BackupRun{Kind: KindDatabase, ID: uuid.Must(uuid.NewV7()), Status: StatusSucceeded, FileName: name, FinishedAt: &finished}
		fixture.repo.runs[run.ID] = run
		if _, _, err := fixture.service.BackupFilePath(context.Background(), KindDatabase, run.ID); !errors.Is(err, ErrFileUnavailable) {
			t.Fatalf("путь %q не отклонён: %v", name, err)
		}
	}
}

func TestBackupFilePathSuccess(t *testing.T) {
	fixture := newServiceFixture(t)
	file := filepath.Join(fixture.dir, "ok.dump")
	if err := os.WriteFile(file, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	finished := fixture.clk.now
	run := &BackupRun{Kind: KindDatabase, ID: uuid.Must(uuid.NewV7()), Status: StatusSucceeded, FileName: "ok.dump", FinishedAt: &finished}
	fixture.repo.runs[run.ID] = run

	path, name, err := fixture.service.BackupFilePath(context.Background(), KindDatabase, run.ID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if !strings.HasSuffix(path, "ok.dump") || name != "ok.dump" {
		t.Fatalf("путь = %q, имя = %q", path, name)
	}
}

func TestRunDumpDispatchesByKind(t *testing.T) {
	fixture := newServiceFixture(t)
	databaseRun := uuid.Must(uuid.NewV7())
	filesRun := uuid.Must(uuid.NewV7())

	if _, err := fixture.service.RunDump(context.Background(), databaseRun, KindDatabase); err != nil {
		t.Fatalf("дамп базы: %v", err)
	}
	if _, err := fixture.service.RunDump(context.Background(), filesRun, KindFiles); err != nil {
		t.Fatalf("снимок файлов: %v", err)
	}

	if len(fixture.runner.calls) != 1 || fixture.runner.calls[0] != databaseRun {
		t.Fatalf("вызовы DumpRunner = %v", fixture.runner.calls)
	}
	if len(fixture.filesRunner.calls) != 1 || fixture.filesRunner.calls[0] != filesRun {
		t.Fatalf("вызовы FilesRunner = %v", fixture.filesRunner.calls)
	}
}

func TestKindsAreIndependent(t *testing.T) {
	t.Run("расписание файлов не зависит от базы", func(t *testing.T) {
		fixture := newServiceFixture(t)
		past := fixture.clk.now.Add(-time.Hour)
		fixture.repo.setDB(func(settings *BackupSettings) {
			settings.Enabled = false
			settings.NextRunAt = &past
		})
		fixture.repo.setFiles(func(settings *BackupSettings) {
			settings.Enabled = true
			settings.NextRunAt = &past
		})

		if err := fixture.service.RunDue(context.Background()); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}

		var databaseRuns, filesRuns int
		for _, run := range fixture.repo.runs {
			switch run.Kind {
			case KindDatabase:
				databaseRuns++
			case KindFiles:
				filesRuns++
			}
		}
		if databaseRuns != 0 || filesRuns != 1 {
			t.Fatalf("запуски: database=%d files=%d", databaseRuns, filesRuns)
		}
	})

	t.Run("активный файловый запуск не блокирует базу", func(t *testing.T) {
		fixture := newServiceFixture(t)
		fixture.repo.runs[uuid.Must(uuid.NewV7())] = &BackupRun{Kind: KindFiles, Status: StatusRunning}
		actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: "admin"}

		if _, err := fixture.service.StartManual(context.Background(), actor, KindDatabase); err != nil {
			t.Fatalf("ручной запуск базы отклонён: %v", err)
		}
		if _, err := fixture.service.StartManual(context.Background(), actor, KindFiles); !errors.Is(err, ErrActiveRun) {
			t.Fatalf("активный файловый запуск не учтён: %v", err)
		}
	})

	t.Run("сбой файлов не меняет запуски базы", func(t *testing.T) {
		fixture := newServiceFixture(t)
		fixture.recipients.emails = []string{"admin@example.ru"}
		filesRun := &BackupRun{Kind: KindFiles, ID: uuid.Must(uuid.NewV7()), Status: StatusRunning}
		databaseRun := &BackupRun{Kind: KindDatabase, ID: uuid.Must(uuid.NewV7()), Status: StatusRunning}
		fixture.repo.runs[filesRun.ID] = filesRun
		fixture.repo.runs[databaseRun.ID] = databaseRun

		if err := fixture.service.FailRun(context.Background(), filesRun.ID, "ошибка хранилища"); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if fixture.repo.runs[filesRun.ID].Status != StatusFailed {
			t.Fatal("файловый запуск не ошибочный")
		}
		if fixture.repo.runs[databaseRun.ID].Status != StatusRunning {
			t.Fatal("статус запуска базы изменён")
		}
		if len(fixture.notifier.messages) != 1 {
			t.Fatalf("писем = %d", len(fixture.notifier.messages))
		}
		if fixture.notifier.messages[0].Payload["kind"] != string(KindFiles) {
			t.Fatalf("тип в письме = %+v", fixture.notifier.messages[0].Payload)
		}
	})
}

func TestCompleteRunRetentionPerKind(t *testing.T) {
	fixture := newServiceFixture(t)
	oldTime := fixture.clk.now.AddDate(0, 0, -40)

	databaseFile := filepath.Join(fixture.dir, "database-old.dump")
	filesFile := filepath.Join(fixture.dir, "files-old.tar.gz")
	if err := os.WriteFile(databaseFile, []byte("db"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filesFile, []byte("files"), 0o600); err != nil {
		t.Fatal(err)
	}
	databaseOldID := uuid.Must(uuid.NewV7())
	filesOldID := uuid.Must(uuid.NewV7())
	fixture.repo.runs[databaseOldID] = &BackupRun{
		ID: databaseOldID, Kind: KindDatabase, Status: StatusSucceeded, FileName: "database-old.dump", FinishedAt: &oldTime,
	}
	fixture.repo.runs[filesOldID] = &BackupRun{
		ID: filesOldID, Kind: KindFiles, Status: StatusSucceeded, FileName: "files-old.tar.gz", FinishedAt: &oldTime,
	}

	newRunID := uuid.Must(uuid.NewV7())
	fixture.repo.runs[newRunID] = &BackupRun{ID: newRunID, Kind: KindFiles, Status: StatusRunning}

	if err := fixture.service.CompleteRun(context.Background(), newRunID, KindFiles, DumpResult{
		FileName: "files-new.tar.gz", SizeBytes: 10, ObjectCount: 3,
	}); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	if _, err := os.Stat(databaseFile); err != nil {
		t.Fatal("ретеншен файлов удалил архив базы")
	}
	if _, err := os.Stat(filesFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("ретеншен файлов не удалил старый файловый архив")
	}
	if fixture.repo.runs[newRunID].ObjectCount != 3 {
		t.Fatalf("число объектов = %d", fixture.repo.runs[newRunID].ObjectCount)
	}
}
