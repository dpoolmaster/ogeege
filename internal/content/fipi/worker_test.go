package fipi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
)

type fakeJobProvider struct {
	job       *content.ImportJob
	failedID  uuid.UUID
	failedMsg string
}

func (f *fakeJobProvider) GetActiveImportJob(context.Context) (*content.ImportJob, error) {
	if f.job == nil {
		return nil, content.ErrNotFound
	}

	return f.job, nil
}

func (f *fakeJobProvider) FailImportJob(_ context.Context, id uuid.UUID, reason string) error {
	f.failedID = id
	f.failedMsg = reason
	f.job = nil

	return nil
}

type failingImportStore struct {
	ImportStore
}

func (failingImportStore) GetImportJob(_ context.Context, id uuid.UUID) (*content.ImportJob, error) {
	return &content.ImportJob{
		ID:       id,
		Status:   content.ImportJobRunning,
		Settings: content.ImportJobSettings{PageSize: 10},
	}, nil
}

func (failingImportStore) DailyLimitReached(context.Context, *content.ImportJob) (bool, string) {
	return false, ""
}

func (failingImportStore) NextImportBatch(context.Context, uuid.UUID, int) ([]content.ImportQueueItem, error) {
	return nil, errors.New("база недоступна")
}

func TestWorkerMarksJobFailedOnPipelineError(t *testing.T) {
	jobID := uuid.Must(uuid.NewV7())
	jobs := &fakeJobProvider{job: &content.ImportJob{ID: jobID, Status: content.ImportJobRunning}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	worker := NewWorker(jobs, func(*content.ImportJob) *Pipeline {
		return NewPipeline(PipelineOptions{Store: failingImportStore{}, Logger: logger})
	}, time.Second, logger)

	if err := worker.tick(context.Background()); err == nil {
		t.Fatal("ожидалась ошибка обработки работы")
	}
	if jobs.failedID != jobID {
		t.Fatalf("ошибка зафиксирована для работы %s, ожидалась %s", jobs.failedID, jobID)
	}
	if jobs.failedMsg == "" {
		t.Fatal("причина ошибки не сохранена")
	}
}

func TestWorkerSkipsNonRunningJob(t *testing.T) {
	jobID := uuid.Must(uuid.NewV7())
	jobs := &fakeJobProvider{job: &content.ImportJob{ID: jobID, Status: content.ImportJobPaused}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	worker := NewWorker(jobs, func(*content.ImportJob) *Pipeline {
		t.Fatal("конвейер не должен запускаться для неактивной работы")
		return nil
	}, time.Second, logger)

	if err := worker.tick(context.Background()); err != nil {
		t.Fatalf("обработка неактивной работы: %v", err)
	}
	if jobs.failedID != uuid.Nil {
		t.Fatal("неактивная работа не должна помечаться ошибкой")
	}
}
