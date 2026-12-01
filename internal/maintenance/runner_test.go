package maintenance

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func newTestRunner(t *testing.T, script string, timeout time.Duration) (*DumpRunner, string) {
	t.Helper()

	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "fake-pg-dump")
	if err := os.WriteFile(scriptPath, []byte(script), 0o700); err != nil {
		t.Fatalf("записать скрипт: %v", err)
	}

	backupDir := filepath.Join(dir, "backups")
	runner := NewDumpRunner(DumpOptions{
		Dir:         backupDir,
		PgDumpPath:  scriptPath,
		DatabaseURL: "postgres://user:secret@localhost:5432/oge?sslmode=disable",
		Timeout:     timeout,
		Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	return runner, backupDir
}

func TestDumpRunnerSuccess(t *testing.T) {
	runner, dir := newTestRunner(t, "#!/bin/sh\nprintf 'dumpdata'\nexit 0\n", 5*time.Second)

	result, err := runner.Run(context.Background(), uuid.Must(uuid.NewV7()), FormatCustom)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if result.FileName == "" || strings.Contains(result.FileName, string(os.PathSeparator)) {
		t.Fatalf("имя файла не относительное: %q", result.FileName)
	}
	if result.SizeBytes != int64(len("dumpdata")) {
		t.Fatalf("размер = %d", result.SizeBytes)
	}

	path := filepath.Join(dir, result.FileName)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("файл не создан: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("права файла = %o", info.Mode().Perm())
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".tmp-") {
			t.Fatalf("временный файл не удалён: %s", entry.Name())
		}
	}
}

func TestDumpRunnerFailure(t *testing.T) {
	runner, dir := newTestRunner(t, "#!/bin/sh\necho 'dump failed' >&2\nexit 2\n", 5*time.Second)

	_, err := runner.Run(context.Background(), uuid.Must(uuid.NewV7()), FormatCustom)
	if err == nil {
		t.Fatal("ожидалась ошибка")
	}
	if !strings.Contains(err.Error(), "dump failed") {
		t.Fatalf("причина = %q", err.Error())
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("после ошибки остались файлы: %v", entries)
	}
}

func TestDumpRunnerTimeout(t *testing.T) {
	runner, dir := newTestRunner(t, "#!/bin/sh\nsleep 5\n", 100*time.Millisecond)

	started := time.Now()
	_, err := runner.Run(context.Background(), uuid.Must(uuid.NewV7()), FormatCustom)
	if err == nil {
		t.Fatal("ожидалась ошибка таймаута")
	}
	if !strings.Contains(err.Error(), "превышено") {
		t.Fatalf("причина = %q", err.Error())
	}
	if time.Since(started) > 3*time.Second {
		t.Fatal("таймаут не ограничил запуск")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("после таймаута остались файлы: %v", entries)
	}
}

func TestDatabaseConnFromURL(t *testing.T) {
	conn, err := databaseConnFromURL("postgres://user:secret@db.example.ru:5544/oge_ege?sslmode=require")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if conn.host != "db.example.ru" || conn.port != "5544" || conn.user != "user" || conn.password != "secret" || conn.database != "oge_ege" || conn.sslmode != "require" {
		t.Fatalf("соединение = %+v", conn)
	}

	defaults, err := databaseConnFromURL("postgresql://user:secret@localhost/oge_ege")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if defaults.port != "5432" {
		t.Fatalf("порт по умолчанию = %q", defaults.port)
	}

	for _, invalid := range []string{"mysql://user@localhost/db", "postgres:///db", "postgres://user@localhost/"} {
		if _, err := databaseConnFromURL(invalid); err == nil {
			t.Fatalf("URL %q признан корректным", invalid)
		}
	}
}

func TestDumpRunnerPlainFormat(t *testing.T) {
	runner, dir := newTestRunner(t, "#!/bin/sh\nprintf 'SELECT 1;'\n", 5*time.Second)

	result, err := runner.Run(context.Background(), uuid.Must(uuid.NewV7()), FormatPlain)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if !strings.HasSuffix(result.FileName, ".sql") {
		t.Fatalf("имя файла = %q", result.FileName)
	}
	if _, err := os.Stat(filepath.Join(dir, result.FileName)); err != nil {
		t.Fatalf("файл не создан: %v", err)
	}
}

func TestPgDumpArgsExcludePassword(t *testing.T) {
	conn, err := databaseConnFromURL("postgres://user:secret@localhost:5432/oge?sslmode=disable")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	args := pgDumpArgs(conn, FormatCustom)
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "secret") {
		t.Fatalf("пароль попал в аргументы: %s", joined)
	}
	for _, want := range []string{"-Fc", "--no-password", "-h localhost", "-p 5432", "-U user", "-d oge"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("аргументы %q не содержат %q", joined, want)
		}
	}

	plain := strings.Join(pgDumpArgs(conn, FormatPlain), " ")
	if !strings.Contains(plain, "-Fp") {
		t.Fatalf("аргументы plain = %q", plain)
	}
}

func TestDumpRunnerAvailability(t *testing.T) {
	t.Run("бинарь отсутствует", func(t *testing.T) {
		dir := t.TempDir()
		runner := NewDumpRunner(DumpOptions{
			Dir:        dir,
			PgDumpPath: "definitely-not-a-real-pg-dump-binary",
			Timeout:    time.Second,
		})
		available, reason := runner.Available(context.Background())
		if available || !strings.Contains(reason, "pg_dump") {
			t.Fatalf("available = %t, reason = %q", available, reason)
		}
	})

	t.Run("каталог недоступен", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "not-a-dir")
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		runner := NewDumpRunner(DumpOptions{Dir: file, PgDumpPath: "pg_dump", Timeout: time.Second})
		available, reason := runner.Available(context.Background())
		if available || reason == "" {
			t.Fatalf("available = %t, reason = %q", available, reason)
		}
	})

	t.Run("создаёт каталог с правами 0700", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "backups")
		runner := NewDumpRunner(DumpOptions{Dir: dir, PgDumpPath: "pg_dump", Timeout: time.Second})
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("каталог не создан: %v", err)
		}
		if info.Mode().Perm() != 0o700 {
			t.Fatalf("права каталога = %o", info.Mode().Perm())
		}
		_ = runner
	})
}

func TestDumpRunnerRunUnavailable(t *testing.T) {
	dir := t.TempDir()
	runner := NewDumpRunner(DumpOptions{Dir: dir, PgDumpPath: "definitely-not-a-real-pg-dump-binary", Timeout: time.Second})
	_, err := runner.Run(context.Background(), uuid.Must(uuid.NewV7()), FormatCustom)
	if err == nil || !strings.Contains(err.Error(), "pg_dump") {
		t.Fatalf("ожидалась ошибка недоступности, получено %v", err)
	}
}

func TestDumpRunnerReasonTrimming(t *testing.T) {
	reason := strings.Repeat("я", maxReasonLength+20)
	if len(trimReason(reason)) != maxReasonLength {
		t.Fatalf("длина причины = %d", len(trimReason(reason)))
	}
	if trimReason("  текст  ") != "текст" {
		t.Fatal("причина не обрезана по краям")
	}
}

func TestRunFailureReasonTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	<-ctx.Done()
	reason := runFailureReason(ctx, errors.New("signal: killed"), "")
	if !strings.Contains(reason, "превышено") {
		t.Fatalf("причина = %q", reason)
	}
}
