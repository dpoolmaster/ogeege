package maintenance

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	filesBackupPrefix = "files"
	filesManifestName = "manifest.json"
)

// ObjectInfo описывает объект файлового хранилища.
type ObjectInfo struct {
	Key         string
	Size        int64
	ContentType string
	ETag        string
}

// ObjectSource перечисляет и читает объекты хранилища.
// Интерфейс объявляет потребитель, реализацию предоставляет storage.MinIO.
type ObjectSource interface {
	ListObjects(ctx context.Context) ([]ObjectInfo, error)
	Get(ctx context.Context, key string) (io.ReadCloser, string, error)
	Bucket() string
}

// FilesRunner выполняет снимок файлового хранилища.
type FilesRunner interface {
	Available(ctx context.Context) (bool, string)
	Run(ctx context.Context, runID uuid.UUID) (DumpResult, error)
}

// FilesOptions содержит настройки снимка файлового хранилища.
type FilesOptions struct {
	Dir     string
	Source  ObjectSource
	Timeout time.Duration
	Logger  *slog.Logger
}

// FilesSnapshotRunner создаёт архив объектов S3-совместимого хранилища.
type FilesSnapshotRunner struct {
	dir     string
	source  ObjectSource
	timeout time.Duration
	logger  *slog.Logger
	dirErr  error
}

// NewFilesRunner создаёт runner и best-effort подготавливает каталог.
func NewFilesRunner(opts FilesOptions) *FilesSnapshotRunner {
	dir := strings.TrimSpace(opts.Dir)
	runner := &FilesSnapshotRunner{
		dir:     dir,
		source:  opts.Source,
		timeout: opts.Timeout,
		logger:  opts.Logger,
	}
	runner.dirErr = ensureBackupDir(dir)

	return runner
}

// Available сообщает, доступно ли файловое копирование, и причину недоступности.
func (r *FilesSnapshotRunner) Available(ctx context.Context) (bool, string) {
	if ok, reason := r.localAvailable(); !ok {
		return false, reason
	}

	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if _, err := r.source.ListObjects(checkCtx); err != nil {
		return false, "хранилище недоступно: " + trimReason(err.Error())
	}

	return true, ""
}

func (r *FilesSnapshotRunner) localAvailable() (bool, string) {
	if r.dirErr != nil {
		return false, r.dirErr.Error()
	}
	if r.source == nil {
		return false, "не настроен источник файлового хранилища"
	}
	if free, err := availableSpace(r.dir); err == nil && free < minFreeBytes {
		return false, "недостаточно свободного места в каталоге резервных копий"
	}

	return true, ""
}

// Run создаёт архив во временный файл и публикует его после успеха.
func (r *FilesSnapshotRunner) Run(ctx context.Context, runID uuid.UUID) (DumpResult, error) {
	if ok, reason := r.localAvailable(); !ok {
		return DumpResult{}, errors.New(reason)
	}

	timeout := r.timeout
	if timeout <= 0 {
		timeout = time.Hour
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	objects, err := r.source.ListObjects(runCtx)
	if err != nil {
		return DumpResult{}, fmt.Errorf("перечислить объекты хранилища: %w", err)
	}

	tempPath := filepath.Join(r.dir, ".tmp-files-"+runID.String())
	file, err := os.OpenFile(tempPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return DumpResult{}, fmt.Errorf("создать временный файл архива: %w", err)
	}
	cleanup := func() {
		_ = file.Close()
		_ = os.Remove(tempPath)
	}

	gzipWriter := gzip.NewWriter(file)
	tarWriter := tar.NewWriter(gzipWriter)

	if err := r.writeObjects(runCtx, tarWriter, objects); err != nil {
		_ = tarWriter.Close()
		_ = gzipWriter.Close()
		cleanup()
		return DumpResult{}, err
	}
	if err := writeManifest(tarWriter, r.source.Bucket(), objects); err != nil {
		_ = tarWriter.Close()
		_ = gzipWriter.Close()
		cleanup()
		return DumpResult{}, err
	}

	closeErr := tarWriter.Close()
	if closeErr == nil {
		closeErr = gzipWriter.Close()
	}
	if closeErr == nil {
		closeErr = file.Close()
	}
	if closeErr != nil {
		_ = os.Remove(tempPath)
		return DumpResult{}, fmt.Errorf("завершить архив: %w", closeErr)
	}

	info, err := os.Stat(tempPath)
	if err != nil {
		_ = os.Remove(tempPath)
		return DumpResult{}, fmt.Errorf("проверить размер архива: %w", err)
	}

	fileName := filesBackupFileName(runID, time.Now().UTC())
	finalPath := filepath.Join(r.dir, fileName)
	if err := os.Rename(tempPath, finalPath); err != nil {
		_ = os.Remove(tempPath)
		return DumpResult{}, fmt.Errorf("опубликовать файл архива: %w", err)
	}

	return DumpResult{FileName: fileName, SizeBytes: info.Size(), ObjectCount: int64(len(objects))}, nil
}

func (r *FilesSnapshotRunner) writeObjects(ctx context.Context, tarWriter *tar.Writer, objects []ObjectInfo) error {
	for i := range objects {
		object := &objects[i]
		if err := ctx.Err(); err != nil {
			return err
		}

		reader, contentType, err := r.source.Get(ctx, object.Key)
		if err != nil {
			return fmt.Errorf("прочитать объект %q: %w", object.Key, err)
		}
		if contentType != "" {
			object.ContentType = contentType
		}

		header := &tar.Header{
			Name:    object.Key,
			Mode:    0o600,
			Size:    object.Size,
			ModTime: time.Now().UTC(),
		}
		if err := tarWriter.WriteHeader(header); err != nil {
			_ = reader.Close()
			return fmt.Errorf("записать заголовок объекта %q: %w", object.Key, err)
		}
		written, copyErr := io.Copy(tarWriter, reader)
		closeErr := reader.Close()
		if copyErr != nil {
			return fmt.Errorf("записать объект %q: %w", object.Key, copyErr)
		}
		if closeErr != nil {
			return fmt.Errorf("закрыть объект %q: %w", object.Key, closeErr)
		}
		if written != object.Size {
			return fmt.Errorf("размер объекта %q изменился во время снимка", object.Key)
		}
	}

	return nil
}

type manifestObject struct {
	Key         string `json:"key"`
	Size        int64  `json:"size"`
	ContentType string `json:"content_type"`
	ETag        string `json:"etag"`
}

type manifest struct {
	GeneratedAt time.Time        `json:"generated_at"`
	Bucket      string           `json:"bucket"`
	ObjectCount int              `json:"object_count"`
	Objects     []manifestObject `json:"objects"`
}

func writeManifest(tarWriter *tar.Writer, bucket string, objects []ObjectInfo) error {
	doc := manifest{
		GeneratedAt: time.Now().UTC(),
		Bucket:      bucket,
		ObjectCount: len(objects),
		Objects:     make([]manifestObject, 0, len(objects)),
	}
	for _, object := range objects {
		doc.Objects = append(doc.Objects, manifestObject(object))
	}

	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("сформировать манифест архива: %w", err)
	}

	header := &tar.Header{
		Name:    filesManifestName,
		Mode:    0o600,
		Size:    int64(len(data)),
		ModTime: time.Now().UTC(),
	}
	if err := tarWriter.WriteHeader(header); err != nil {
		return fmt.Errorf("записать заголовок манифеста: %w", err)
	}
	if _, err := tarWriter.Write(data); err != nil {
		return fmt.Errorf("записать манифест: %w", err)
	}

	return nil
}

func filesBackupFileName(runID uuid.UUID, now time.Time) string {
	id := runID.String()
	if len(id) > runPrefixLength {
		id = id[:runPrefixLength]
	}

	return fmt.Sprintf("%s-%s-%s.tar.gz", filesBackupPrefix, now.Format("20060102T150405Z"), id)
}
