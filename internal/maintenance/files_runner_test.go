package maintenance

import (
	"archive/tar"
	"compress/gzip"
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
)

type fakeObjectSource struct {
	objects map[string][]byte
	types   map[string]string
	bucket  string
	listErr error
	getErr  error
}

func (s *fakeObjectSource) ListObjects(context.Context) ([]ObjectInfo, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	keys := make([]string, 0, len(s.objects))
	for key := range s.objects {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	objects := make([]ObjectInfo, 0, len(keys))
	for _, key := range keys {
		objects = append(objects, ObjectInfo{
			Key:         key,
			Size:        int64(len(s.objects[key])),
			ContentType: s.types[key],
			ETag:        "etag-" + key,
		})
	}

	return objects, nil
}

func (s *fakeObjectSource) Get(_ context.Context, key string) (io.ReadCloser, string, error) {
	if s.getErr != nil {
		return nil, "", s.getErr
	}
	data, ok := s.objects[key]
	if !ok {
		return nil, "", errors.New("объект не найден")
	}

	return io.NopCloser(strings.NewReader(string(data))), s.types[key], nil
}

func (s *fakeObjectSource) Bucket() string {
	return s.bucket
}

func newFilesRunner(t *testing.T, source ObjectSource) (*FilesSnapshotRunner, string) {
	t.Helper()

	dir := t.TempDir()
	runner := NewFilesRunner(FilesOptions{
		Dir:     dir,
		Source:  source,
		Timeout: 5 * time.Second,
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	return runner, dir
}

func readArchive(t *testing.T, path string) map[string][]byte {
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
	entries := make(map[string][]byte)
	for {
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("прочитать tar: %v", err)
		}
		data, err := io.ReadAll(tarReader)
		if err != nil {
			t.Fatalf("прочитать запись %q: %v", header.Name, err)
		}
		entries[header.Name] = data
	}

	return entries
}

func TestFilesRunnerSnapshot(t *testing.T) {
	source := &fakeObjectSource{
		objects: map[string][]byte{
			"tasks/a.png": []byte("first"),
			"tasks/b.jpg": []byte("second"),
		},
		types:  map[string]string{"tasks/a.png": "image/png", "tasks/b.jpg": "image/jpeg"},
		bucket: "oge-ege",
	}
	runner, dir := newFilesRunner(t, source)

	result, err := runner.Run(context.Background(), uuid.Must(uuid.NewV7()))
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if !strings.HasPrefix(result.FileName, "files-") || !strings.HasSuffix(result.FileName, ".tar.gz") {
		t.Fatalf("имя архива = %q", result.FileName)
	}
	if result.ObjectCount != 2 {
		t.Fatalf("объектов = %d", result.ObjectCount)
	}

	path := filepath.Join(dir, result.FileName)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("архив не создан: %v", err)
	}
	if info.Size() != result.SizeBytes {
		t.Fatalf("размер = %d, ожидался %d", info.Size(), result.SizeBytes)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("права архива = %o", info.Mode().Perm())
	}

	entries := readArchive(t, path)
	if string(entries["tasks/a.png"]) != "first" || string(entries["tasks/b.jpg"]) != "second" {
		t.Fatalf("содержимое архива = %v", entries)
	}
	manifestData, ok := entries[filesManifestName]
	if !ok {
		t.Fatal("манифест отсутствует")
	}
	manifestText := string(manifestData)
	for _, want := range []string{`"bucket": "oge-ege"`, `"object_count": 2`, `"tasks/a.png"`, `"image/png"`} {
		if !strings.Contains(manifestText, want) {
			t.Fatalf("манифест не содержит %q: %s", want, manifestText)
		}
	}

	assertNoTempFiles(t, dir)
}

func TestFilesRunnerEmptyBucket(t *testing.T) {
	source := &fakeObjectSource{objects: map[string][]byte{}, types: map[string]string{}, bucket: "oge-ege"}
	runner, dir := newFilesRunner(t, source)

	result, err := runner.Run(context.Background(), uuid.Must(uuid.NewV7()))
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if result.ObjectCount != 0 {
		t.Fatalf("объектов = %d", result.ObjectCount)
	}

	entries := readArchive(t, filepath.Join(dir, result.FileName))
	if len(entries) != 1 {
		t.Fatalf("записей в архиве = %d", len(entries))
	}
	if _, ok := entries[filesManifestName]; !ok {
		t.Fatal("манифест отсутствует")
	}
}

func TestFilesRunnerReadErrorDoesNotPublish(t *testing.T) {
	source := &fakeObjectSource{
		objects: map[string][]byte{"tasks/a.png": []byte("first")},
		types:   map[string]string{"tasks/a.png": "image/png"},
		bucket:  "oge-ege",
		getErr:  errors.New("хранилище оборвало соединение"),
	}
	runner, dir := newFilesRunner(t, source)

	_, err := runner.Run(context.Background(), uuid.Must(uuid.NewV7()))
	if err == nil {
		t.Fatal("ожидалась ошибка")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("после ошибки остались файлы: %v", entries)
	}
}

func TestFilesRunnerUnavailable(t *testing.T) {
	t.Run("хранилище недоступно", func(t *testing.T) {
		source := &fakeObjectSource{listErr: errors.New("connection refused")}
		runner, _ := newFilesRunner(t, source)

		available, reason := runner.Available(context.Background())
		if available || !strings.Contains(reason, "хранилище недоступно") {
			t.Fatalf("available = %t, reason = %q", available, reason)
		}
	})

	t.Run("каталог недоступен", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "not-a-dir")
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		runner := NewFilesRunner(FilesOptions{Dir: file, Source: &fakeObjectSource{}})
		available, reason := runner.Available(context.Background())
		if available || reason == "" {
			t.Fatalf("available = %t, reason = %q", available, reason)
		}
	})
}

func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()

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
