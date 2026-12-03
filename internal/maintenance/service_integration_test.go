package maintenance

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func TestMaintenanceServiceIntegration(t *testing.T) {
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

	dir := t.TempDir()
	script := filepath.Join(dir, "fake-pg-dump")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf 'dumpdata'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	backupDir := filepath.Join(dir, "backups")
	runner := NewDumpRunner(DumpOptions{
		Dir:         backupDir,
		PgDumpPath:  script,
		DatabaseURL: "postgres://user:secret@localhost:5432/oge",
		Timeout:     5 * time.Second,
		Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	audit := &fakeAudit{}
	service := NewService(Options{
		Repository:  repo,
		Tx:          db.NewTxManager(pool),
		DB:          pool,
		Clock:       clock.New(),
		Runner:      runner,
		FilesRunner: &fakeFilesRunner{available: true},
		Audit:       audit,
		Recipients:  &fakeRecipients{},
		Notifier:    &fakeNotifier{},
		Dir:         backupDir,
		Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: "admin", IP: "127.0.0.1"}
	if _, err := service.UpdateSettings(ctx, actor, KindDatabase, SettingsInput{
		Enabled: true, TimeOfDay: "03:00", Timezone: "UTC", RetentionDays: 30,
	}); err != nil {
		t.Fatalf("сохранить настройки: %v", err)
	}

	created, err := service.StartManual(ctx, actor, KindDatabase)
	if err != nil {
		t.Fatalf("ручной запуск: %v", err)
	}
	if created.Status != StatusPending {
		t.Fatalf("статус ручного запуска = %s", created.Status)
	}

	claimed, err := service.ClaimPending(ctx)
	if err != nil || claimed == nil || claimed.ID != created.ID {
		t.Fatalf("захват запуска = %+v, ошибка %v", claimed, err)
	}

	result, err := service.RunDump(ctx, claimed.ID, KindDatabase)
	if err != nil {
		t.Fatalf("выполнить дамп: %v", err)
	}
	if err := service.CompleteRun(ctx, claimed.ID, KindDatabase, result); err != nil {
		t.Fatalf("завершить запуск: %v", err)
	}

	stored, err := service.GetRun(ctx, claimed.ID)
	if err != nil {
		t.Fatalf("прочитать запуск: %v", err)
	}
	if stored.Status != StatusSucceeded || stored.FileName == "" {
		t.Fatalf("запуск = %+v", stored)
	}

	path, _, err := service.BackupFilePath(ctx, KindDatabase, claimed.ID)
	if err != nil {
		t.Fatalf("получить файл: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("прочитать файл: %v", err)
	}
	if string(data) != "dumpdata" {
		t.Fatalf("содержимое файла = %q", data)
	}

	if err := service.DeleteFile(ctx, actor, KindDatabase, claimed.ID); err != nil {
		t.Fatalf("удалить файл: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("файл не удалён")
	}
	deleted, err := service.GetRun(ctx, claimed.ID)
	if err != nil || deleted.FileDeletedAt == nil {
		t.Fatalf("запуск после удаления = %+v, ошибка %v", deleted, err)
	}

	if len(audit.calls) != 3 {
		t.Fatalf("записей аудита = %d, ожидалось 3", len(audit.calls))
	}

	if err := service.EnsureCatchUp(ctx); err != nil {
		t.Fatalf("догон: %v", err)
	}
	runs, err := service.ListRuns(ctx, KindDatabase, nil, 10)
	if err != nil {
		t.Fatalf("список запусков: %v", err)
	}
	if len(runs) != 2 {
		t.Fatalf("запусков после догона = %d", len(runs))
	}

	if err := service.EnsureCatchUp(ctx); err != nil {
		t.Fatalf("повторный догон: %v", err)
	}
	runs, err = service.ListRuns(ctx, KindDatabase, nil, 10)
	if err != nil {
		t.Fatalf("список запусков: %v", err)
	}
	if len(runs) != 2 {
		t.Fatalf("повторный догон создал запуск: %d", len(runs))
	}
}
