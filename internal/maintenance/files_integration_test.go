package maintenance

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/storage"
)

type testStorageSource struct {
	store *storage.MinIO
}

func (s testStorageSource) ListObjects(ctx context.Context) ([]ObjectInfo, error) {
	objects, err := s.store.ListObjects(ctx)
	if err != nil {
		return nil, err
	}

	result := make([]ObjectInfo, 0, len(objects))
	for _, object := range objects {
		result = append(result, ObjectInfo{
			Key:         object.Key,
			Size:        object.Size,
			ContentType: object.ContentType,
			ETag:        object.ETag,
		})
	}

	return result, nil
}

func (s testStorageSource) Get(ctx context.Context, key string) (io.ReadCloser, string, error) {
	return s.store.Get(ctx, key)
}

func (s testStorageSource) Bucket() string {
	return s.store.Bucket()
}

func TestFilesBackupIntegration(t *testing.T) {
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}
	endpoint, ok := os.LookupEnv("TEST_S3_ENDPOINT")
	if !ok || endpoint == "" {
		t.Skip("TEST_S3_ENDPOINT не задан")
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL, 0, 4)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
	})

	store, err := storage.NewMinIO(storage.Options{
		Endpoint:  endpoint,
		Bucket:    testEnvOrDefault("TEST_S3_BUCKET", "oge-ege"),
		AccessKey: testEnvOrDefault("TEST_S3_ACCESS_KEY", "minio"),
		SecretKey: testEnvOrDefault("TEST_S3_SECRET_KEY", "minio123"),
		Region:    testEnvOrDefault("TEST_S3_REGION", "us-east-1"),
	})
	if err != nil {
		t.Fatalf("создать клиент хранилища: %v", err)
	}

	key := "tests/" + uuid.Must(uuid.NewV7()).String() + "/object.txt"
	content := []byte("files backup integration")
	if err := store.Put(ctx, key, "text/plain", bytes.NewReader(content), int64(len(content))); err != nil {
		t.Fatalf("загрузить объект: %v", err)
	}
	t.Cleanup(func() {
		_ = store.Delete(context.Background(), key)
	})

	repo := NewPgRepository()
	if _, err := pool.Exec(ctx, `DELETE FROM maintenance.backup_runs`); err != nil {
		t.Fatalf("очистить запуски: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM maintenance.backup_runs`)
	})

	original, err := repo.GetSettings(ctx, pool, KindFiles)
	if err != nil {
		t.Fatalf("прочитать настройки файлов: %v", err)
	}
	t.Cleanup(func() {
		_ = repo.UpdateSettings(context.Background(), pool, original)
	})

	dir := t.TempDir()
	filesRunner := NewFilesRunner(FilesOptions{
		Dir:     dir,
		Source:  testStorageSource{store: store},
		Timeout: time.Minute,
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	service := NewService(Options{
		Repository:  repo,
		Tx:          db.NewTxManager(pool),
		DB:          pool,
		Clock:       clock.New(),
		FilesRunner: filesRunner,
		Audit:       &fakeAudit{},
		Recipients:  &fakeRecipients{},
		Notifier:    &fakeNotifier{},
		Dir:         dir,
		Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: "admin", IP: "127.0.0.1"}
	if _, err := service.UpdateSettings(ctx, actor, KindFiles, SettingsInput{
		Enabled: true, TimeOfDay: "03:30", Timezone: "Europe/Moscow", RetentionDays: 30,
	}); err != nil {
		t.Fatalf("сохранить настройки файлов: %v", err)
	}

	created, err := service.StartManual(ctx, actor, KindFiles)
	if err != nil {
		t.Fatalf("ручной файловый запуск: %v", err)
	}
	if created.Kind != KindFiles {
		t.Fatalf("тип запуска = %q", created.Kind)
	}

	claimed, err := service.ClaimPending(ctx)
	if err != nil || claimed == nil || claimed.ID != created.ID {
		t.Fatalf("захват файлового запуска = %+v, ошибка %v", claimed, err)
	}

	result, err := service.RunDump(ctx, claimed.ID, KindFiles)
	if err != nil {
		t.Fatalf("снимок файлов: %v", err)
	}
	if result.ObjectCount < 1 {
		t.Fatalf("объектов в архиве = %d", result.ObjectCount)
	}
	if err := service.CompleteRun(ctx, claimed.ID, KindFiles, result); err != nil {
		t.Fatalf("завершить файловый запуск: %v", err)
	}

	stored, err := service.GetRun(ctx, claimed.ID)
	if err != nil {
		t.Fatalf("прочитать запуск: %v", err)
	}
	if stored.Status != StatusSucceeded || stored.FileName == "" || stored.ObjectCount < 1 {
		t.Fatalf("запуск = %+v", stored)
	}

	path, _, err := service.BackupFilePath(ctx, KindFiles, claimed.ID)
	if err != nil {
		t.Fatalf("получить архив: %v", err)
	}
	if !archiveContains(t, path, key) {
		t.Fatalf("архив не содержит ключ %q", key)
	}

	if err := service.DeleteFile(ctx, actor, KindFiles, claimed.ID); err != nil {
		t.Fatalf("удалить архив: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("архив не удалён")
	}
	deleted, err := service.GetRun(ctx, claimed.ID)
	if err != nil || deleted.FileDeletedAt == nil {
		t.Fatalf("запуск после удаления = %+v, ошибка %v", deleted, err)
	}

	if _, err := os.Stat(filepath.Join(dir, ".tmp-files-"+claimed.ID.String())); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("временный архив остался после запуска")
	}
}

func archiveContains(t *testing.T, path, key string) bool {
	t.Helper()

	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("открыть архив: %v", err)
	}
	defer func() {
		_ = file.Close()
	}()

	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		t.Fatalf("открыть gzip: %v", err)
	}
	defer func() {
		_ = gzipReader.Close()
	}()

	tarReader := tar.NewReader(gzipReader)
	for {
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			return false
		}
		if err != nil {
			t.Fatalf("прочитать tar: %v", err)
		}
		if header.Name == key {
			return true
		}
	}
}

func testEnvOrDefault(name, fallback string) string {
	if value, ok := os.LookupEnv(name); ok && value != "" {
		return value
	}

	return fallback
}
