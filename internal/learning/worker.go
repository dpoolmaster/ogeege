package learning

import (
	"context"
	"log/slog"
	"time"
)

// Worker периодически завершает пробники с истёкшим дедлайном.
type Worker struct {
	service  *Service
	interval time.Duration
	logger   *slog.Logger
}

// NewWorker создаёт воркер дедлайнов сессий.
func NewWorker(service *Service, interval time.Duration, logger *slog.Logger) *Worker {
	return &Worker{service: service, interval: interval, logger: logger}
}

// Run запускает цикл завершения до отмены контекста.
func (w *Worker) Run(ctx context.Context) {
	w.process(ctx)

	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.process(ctx)
		}
	}
}

func (w *Worker) process(ctx context.Context) {
	completed, err := w.service.CompleteExpiredTrials(ctx)
	if err != nil {
		w.logger.Error("ошибка завершения пробников по дедлайну", "error", err)
		return
	}
	if completed > 0 {
		w.logger.Info("завершены пробники по дедлайну", "count", completed)
	}

	processed, err := w.service.ProcessPendingExtended(ctx)
	if err != nil {
		w.logger.Error("ошибка проверки части 2", "error", err)
		return
	}
	if processed > 0 {
		w.logger.Info("обработаны ответы части 2", "count", processed)
	}
}
