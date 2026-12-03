package maintenance

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

func TestMaintenanceRepositoryIntegration(t *testing.T) {
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL, 0, 4)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
	})

	repo := NewPgRepository()
	if _, err := pool.Exec(ctx, `DELETE FROM maintenance.backup_runs`); err != nil {
		t.Fatalf("очистить запуски: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM maintenance.backup_runs`)
	})

	original, err := repo.GetSettings(ctx, pool, KindDatabase)
	if err != nil {
		t.Fatalf("прочитать настройки: %v", err)
	}
	t.Cleanup(func() {
		_ = repo.UpdateSettings(context.Background(), pool, original)
	})

	if _, err := pool.Exec(ctx, `
		UPDATE maintenance.backup_settings
		SET enabled = true,
		    time_of_day = '03:00',
		    timezone = 'Europe/Moscow',
		    retention_days = 30,
		    format = 'custom',
		    next_run_at = NULL,
		    updated_at = now(),
		    updated_by = NULL
		WHERE kind = 'database'
	`); err != nil {
		t.Fatalf("сбросить настройки: %v", err)
	}

	defaults, err := repo.GetSettings(ctx, pool, KindDatabase)
	if err != nil {
		t.Fatalf("прочитать настройки: %v", err)
	}
	if !defaults.Enabled || defaults.TimeOfDay != "03:00" || defaults.Timezone != "Europe/Moscow" || defaults.RetentionDays != 30 || defaults.Format != FormatCustom {
		t.Fatalf("настройки по умолчанию = %+v", defaults)
	}

	updated := *defaults
	updated.Enabled = false
	updated.TimeOfDay = "04:30"
	updated.Timezone = "UTC"
	updated.RetentionDays = 14
	updated.Format = FormatPlain
	updated.UpdatedAt = time.Now().UTC()
	if err := repo.UpdateSettings(ctx, pool, &updated); err != nil {
		t.Fatalf("сохранить настройки: %v", err)
	}
	stored, err := repo.GetSettings(ctx, pool, KindDatabase)
	if err != nil {
		t.Fatalf("прочитать настройки: %v", err)
	}
	if stored.Enabled || stored.TimeOfDay != "04:30" || stored.Timezone != "UTC" || stored.RetentionDays != 14 || stored.Format != FormatPlain {
		t.Fatalf("сохранённые настройки = %+v", stored)
	}

	now := time.Now().UTC()
	pending := &BackupRun{
		ID:        uuid.Must(uuid.NewV7()),
		Kind:      KindDatabase,
		Trigger:   TriggerManual,
		Status:    StatusPending,
		CreatedAt: now,
	}
	if err := repo.InsertRun(ctx, pool, pending); err != nil {
		t.Fatalf("создать запуск: %v", err)
	}

	second := &BackupRun{
		ID:        uuid.Must(uuid.NewV7()),
		Kind:      KindDatabase,
		Trigger:   TriggerManual,
		Status:    StatusPending,
		CreatedAt: now.Add(time.Second),
	}
	if err := repo.InsertRun(ctx, pool, second); !errors.Is(err, ErrActiveRun) {
		t.Fatalf("вторая активная строка не отклонена: %v", err)
	}

	active, err := repo.HasActiveRun(ctx, pool, KindDatabase)
	if err != nil || !active {
		t.Fatalf("активный запуск = %t, ошибка %v", active, err)
	}

	claimed, err := repo.ClaimPendingRun(ctx, pool, now.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("захватить запуск: %v", err)
	}
	if claimed == nil || claimed.ID != pending.ID || claimed.Status != StatusRunning || claimed.StartedAt == nil {
		t.Fatalf("захваченный запуск = %+v", claimed)
	}

	again, err := repo.ClaimPendingRun(ctx, pool, now.Add(3*time.Minute))
	if err != nil || again != nil {
		t.Fatalf("повторный захват = %+v, ошибка %v", again, err)
	}

	finished := now.Add(4 * time.Minute)
	if err := repo.CompleteRun(ctx, pool, pending.ID, finished, 4096, 0, "current.dump"); err != nil {
		t.Fatalf("завершить запуск: %v", err)
	}
	storedRun, err := repo.GetRun(ctx, pool, pending.ID)
	if err != nil {
		t.Fatalf("прочитать запуск: %v", err)
	}
	if storedRun.Status != StatusSucceeded || storedRun.SizeBytes == nil || *storedRun.SizeBytes != 4096 || storedRun.FileName != "current.dump" {
		t.Fatalf("завершённый запуск = %+v", storedRun)
	}

	last, err := repo.LastSuccessfulRun(ctx, pool, KindDatabase)
	if err != nil || last.ID != pending.ID {
		t.Fatalf("последняя успешная копия = %+v, ошибка %v", last, err)
	}

	old := &BackupRun{
		ID:        uuid.Must(uuid.NewV7()),
		Kind:      KindDatabase,
		Trigger:   TriggerScheduled,
		Status:    StatusPending,
		CreatedAt: now.Add(-40 * 24 * time.Hour),
	}
	if err := repo.InsertRun(ctx, pool, old); err != nil {
		t.Fatalf("создать старый запуск: %v", err)
	}
	oldFinished := now.Add(-40 * 24 * time.Hour)
	if err := repo.CompleteRun(ctx, pool, old.ID, oldFinished, 1024, 0, "old.dump"); err != nil {
		t.Fatalf("завершить старый запуск: %v", err)
	}

	expired, err := repo.ExpiredSuccessfulRuns(ctx, pool, KindDatabase, now.AddDate(0, 0, -30), pending.ID)
	if err != nil {
		t.Fatalf("выбрать истёкшие: %v", err)
	}
	if len(expired) != 1 || expired[0].ID != old.ID {
		t.Fatalf("истёкшие запуски = %+v", expired)
	}

	changed, err := repo.MarkFileDeleted(ctx, pool, old.ID, now)
	if err != nil || !changed {
		t.Fatalf("отметить файл удалённым = %t, ошибка %v", changed, err)
	}
	changed, err = repo.MarkFileDeleted(ctx, pool, old.ID, now)
	if err != nil || changed {
		t.Fatalf("повторная отметка = %t, ошибка %v", changed, err)
	}

	runs, err := repo.ListRuns(ctx, pool, KindDatabase, nil, 10)
	if err != nil {
		t.Fatalf("список запусков: %v", err)
	}
	if len(runs) != 2 {
		t.Fatalf("запусков = %d", len(runs))
	}
	if runs[0].ID.String() <= runs[1].ID.String() {
		t.Fatal("нарушен обратный порядок запусков")
	}

	cursor := runs[0].ID
	next, err := repo.ListRuns(ctx, pool, KindDatabase, &cursor, 10)
	if err != nil {
		t.Fatalf("страница запусков: %v", err)
	}
	if len(next) != 1 || next[0].ID != runs[1].ID {
		t.Fatalf("вторая страница = %+v", next)
	}

	interrupted := &BackupRun{
		ID:        uuid.Must(uuid.NewV7()),
		Kind:      KindDatabase,
		Trigger:   TriggerScheduled,
		Status:    StatusPending,
		CreatedAt: now.Add(10 * time.Minute),
	}
	if err := repo.InsertRun(ctx, pool, interrupted); err != nil {
		t.Fatalf("создать запуск: %v", err)
	}
	if _, err := repo.ClaimPendingRun(ctx, pool, now.Add(11*time.Minute)); err != nil {
		t.Fatalf("захватить запуск: %v", err)
	}
	count, err := repo.MarkInterrupted(ctx, pool, now.Add(12*time.Minute))
	if err != nil || count != 1 {
		t.Fatalf("прервано = %d, ошибка %v", count, err)
	}
	storedInterrupted, err := repo.GetRun(ctx, pool, interrupted.ID)
	if err != nil || storedInterrupted.Status != StatusInterrupted {
		t.Fatalf("прерванный запуск = %+v, ошибка %v", storedInterrupted, err)
	}

	concurrent := &BackupRun{
		ID:        uuid.Must(uuid.NewV7()),
		Kind:      KindDatabase,
		Trigger:   TriggerScheduled,
		Status:    StatusPending,
		CreatedAt: now.Add(20 * time.Minute),
	}
	if err := repo.InsertRun(ctx, pool, concurrent); err != nil {
		t.Fatalf("создать параллельный запуск: %v", err)
	}

	start := make(chan struct{})
	results := make(chan *BackupRun, 2)
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			run, err := repo.ClaimPendingRun(ctx, pool, now.Add(21*time.Minute))
			errs <- err
			results <- run
		}()
	}
	close(start)

	claimedCount := 0
	var claimErr error
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			claimErr = err
		}
		if <-results != nil {
			claimedCount++
		}
	}
	if claimErr != nil {
		t.Fatalf("параллельный захват: %v", claimErr)
	}
	if claimedCount != 1 {
		t.Fatalf("параллельно захвачено запусков = %d", claimedCount)
	}
}
