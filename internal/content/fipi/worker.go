package fipi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
)

// JobProvider возвращает активную работу импорта и фиксирует её ошибку.
type JobProvider interface {
	GetActiveImportJob(ctx context.Context) (*content.ImportJob, error)
	FailImportJob(ctx context.Context, id uuid.UUID, reason string) error
}

// PipelineFactory создаёт конвейер для конкретной работы с её настройками.
type PipelineFactory func(job *content.ImportJob) *Pipeline

// Worker запускает единственную активную работу импорта.
type Worker struct {
	jobs     JobProvider
	factory  PipelineFactory
	interval time.Duration
	logger   *slog.Logger
}

// NewWorker создаёт фоновый обработчик импорта.
func NewWorker(jobs JobProvider, factory PipelineFactory, interval time.Duration, logger *slog.Logger) *Worker {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}

	return &Worker{jobs: jobs, factory: factory, interval: interval, logger: logger}
}

// Run обрабатывает активные работы до отмены контекста.
func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	for {
		if err := w.tick(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			w.logger.Error("обработка импорта завершилась ошибкой", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (w *Worker) tick(ctx context.Context) error {
	job, err := w.jobs.GetActiveImportJob(ctx)
	if errors.Is(err, content.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if job.Status != content.ImportJobRunning {
		return nil
	}

	if err := w.factory(job).Run(ctx, job.ID); err != nil {
		if ctx.Err() != nil {
			return err
		}
		if failErr := w.jobs.FailImportJob(ctx, job.ID, err.Error()); failErr != nil {
			return errors.Join(err, fmt.Errorf("сохранить ошибку работы импорта: %w", failErr))
		}

		return err
	}

	return nil
}
