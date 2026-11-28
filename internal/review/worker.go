package review

import (
	"context"
	"log/slog"
	"time"
)

// Worker периодически помечает просроченные работы очереди.
type Worker struct {
	service  *Service
	interval time.Duration
	logger   *slog.Logger
}

// NewWorker создаёт воркер эскалации очереди.
func NewWorker(service *Service, interval time.Duration, logger *slog.Logger) *Worker {
	return &Worker{service: service, interval: interval, logger: logger}
}

// Run запускает цикл до отмены контекста.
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
	expired, err := w.service.MarkExpired(ctx)
	if err != nil {
		w.logger.Error("ошибка эскалации очереди проверки", "error", err)
		return
	}
	if expired > 0 {
		w.logger.Info("просроченные работы очереди отмечены", "count", expired)
	}
}
