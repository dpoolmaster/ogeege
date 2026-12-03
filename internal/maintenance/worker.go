package maintenance

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

const interruptTimeout = 10 * time.Second

// WorkerService описывает операции, нужные фоновому воркеру.
type WorkerService interface {
	EnsureCatchUp(ctx context.Context) error
	RunDue(ctx context.Context) error
	ClaimPending(ctx context.Context) (*BackupRun, error)
	RunDump(ctx context.Context, runID uuid.UUID, kind BackupKind) (DumpResult, error)
	CompleteRun(ctx context.Context, runID uuid.UUID, kind BackupKind, result DumpResult) error
	FailRun(ctx context.Context, runID uuid.UUID, reason string) error
	MarkInterrupted(ctx context.Context) error
}

// Worker выполняет расписание и ожидающие запуски резервного копирования.
type Worker struct {
	service  WorkerService
	interval time.Duration
	logger   *slog.Logger
}

// NewWorker создаёт воркер резервного копирования.
func NewWorker(service WorkerService, interval time.Duration, logger *slog.Logger) *Worker {
	if interval <= 0 {
		interval = 30 * time.Second
	}

	return &Worker{service: service, interval: interval, logger: logger}
}

// Run запускает догон при старте и цикл проверки расписания.
func (w *Worker) Run(ctx context.Context) {
	if err := w.service.EnsureCatchUp(ctx); err != nil && ctx.Err() == nil {
		w.logError("не удалось выполнить догон резервного копирования", err)
	}
	if err := w.service.RunDue(ctx); err != nil && ctx.Err() == nil {
		w.logError("не удалось проверить расписание резервного копирования", err)
	}
	w.process(ctx)

	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			w.interrupt()
			return
		case <-ticker.C:
			if err := w.service.RunDue(ctx); err != nil && ctx.Err() == nil {
				w.logError("не удалось проверить расписание резервного копирования", err)
			}
			w.process(ctx)
		}
	}
}

func (w *Worker) process(ctx context.Context) {
	for {
		run, err := w.service.ClaimPending(ctx)
		if err != nil {
			if ctx.Err() == nil {
				w.logError("не удалось захватить запуск резервного копирования", err)
			}
			return
		}
		if run == nil {
			return
		}

		result, err := w.service.RunDump(ctx, run.ID, run.Kind)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			w.runWithTimeout(ctx, func(workCtx context.Context) error {
				return w.service.FailRun(workCtx, run.ID, err.Error())
			})
			continue
		}

		w.runWithTimeout(ctx, func(workCtx context.Context) error {
			return w.service.CompleteRun(workCtx, run.ID, run.Kind, result)
		})
	}
}

func (w *Worker) interrupt() {
	ctx, cancel := context.WithTimeout(context.Background(), interruptTimeout)
	defer cancel()

	if err := w.service.MarkInterrupted(ctx); err != nil {
		w.logError("не удалось пометить запуски прерванными", err)
	}
}

func (w *Worker) runWithTimeout(ctx context.Context, fn func(workCtx context.Context) error) {
	workCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), interruptTimeout)
	defer cancel()

	if err := fn(workCtx); err != nil {
		w.logError("не удалось обновить статус запуска резервного копирования", err)
	}
}

func (w *Worker) logError(message string, err error) {
	if w.logger != nil {
		w.logger.Error(message, "error", err)
	}
}
