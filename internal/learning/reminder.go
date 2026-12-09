package learning

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"oge-ege/internal/notify"
	"oge-ege/internal/shared/db"
)

const reminderBatchSize = 500

// ProcessSessionReminders ставит напоминания ученикам, у которых на текущую
// локальную дату есть невыполненные пункты активного плана.
func (s *Service) ProcessSessionReminders(ctx context.Context) (int, error) {
	if s.profiles == nil || s.accounts == nil || s.notifier == nil {
		return 0, nil
	}

	plans, err := s.repo.ListActivePlans(ctx, s.db, reminderBatchSize)
	if err != nil {
		return 0, fmt.Errorf("выбрать активные планы для напоминаний: %w", err)
	}

	processed := 0
	for _, plan := range plans {
		created, err := s.processSessionReminder(ctx, plan)
		if err != nil {
			s.logger.Error("ошибка напоминания о сессии", "error", err)
			continue
		}
		if created {
			processed++
		}
	}

	return processed, nil
}

func (s *Service) processSessionReminder(ctx context.Context, plan Plan) (bool, error) {
	studentProfile, err := s.profiles.GetProfile(ctx, plan.UserID)
	if err != nil {
		return false, fmt.Errorf("прочитать профиль ученика: %w", err)
	}

	location, err := time.LoadLocation(studentProfile.Timezone)
	if err != nil {
		location = time.UTC
	}
	localNow := s.clock.Now().In(location)
	if localNow.Hour() != s.reminderHour {
		return false, nil
	}

	settings, err := s.profiles.GetSettings(ctx, plan.UserID)
	if err != nil {
		return false, fmt.Errorf("прочитать настройки ученика: %w", err)
	}
	if !settings.SessionReminders {
		return false, nil
	}

	weekStart := localWeekStart(localNow)
	dayOfWeek := isoDayOfWeek(localNow)
	count, err := s.repo.CountPendingPlanItems(ctx, s.db, plan.UserID, weekStart, dayOfWeek)
	if err != nil {
		return false, fmt.Errorf("посчитать пункты плана: %w", err)
	}
	if count == 0 {
		return false, nil
	}

	account, err := s.accounts.GetUser(ctx, plan.UserID)
	if err != nil {
		return false, fmt.Errorf("прочитать учётную запись: %w", err)
	}

	link := "/app/plan"
	payload := map[string]any{"count": count, "link": link}
	dedupKey := fmt.Sprintf("session_reminder:%s:%s", plan.UserID, localNow.Format(dateLayout))

	err = s.tx.WithTx(ctx, func(q db.Querier) error {
		if err := s.notifier.EnqueueInApp(ctx, q, notify.InAppMessage{
			UserID:   plan.UserID,
			Template: notify.TemplateCodeSessionReminder,
			Payload:  payload,
			Link:     link,
			DedupKey: dedupKey,
		}); err != nil {
			return err
		}

		if !settings.EmailNotifications {
			return nil
		}

		return s.notifier.Enqueue(ctx, q, notify.Message{
			UserID:    plan.UserID,
			Channel:   notify.ChannelEmail,
			Recipient: account.Email,
			Template:  notify.TemplateCodeSessionReminder,
			Payload:   payload,
			DedupKey:  dedupKey,
		})
	})
	if err != nil {
		return false, fmt.Errorf("поставить напоминание: %w", err)
	}

	return true, nil
}

// localWeekStart возвращает понедельник локальной недели как дату UTC.
func localWeekStart(local time.Time) time.Time {
	year, month, day := local.Date()
	date := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	weekday := int(date.Weekday())
	if weekday == 0 {
		weekday = 7
	}

	return date.AddDate(0, 0, -(weekday - 1))
}

// isoDayOfWeek возвращает номер дня недели от понедельника (1) до воскресенья (7).
func isoDayOfWeek(local time.Time) int {
	weekday := int(local.Weekday())
	if weekday == 0 {
		return 7
	}

	return weekday
}

// ReminderWorker периодически ставит напоминания о сессиях.
type ReminderWorker struct {
	service  *Service
	interval time.Duration
	logger   *slog.Logger
}

// NewReminderWorker создаёт воркер напоминаний.
func NewReminderWorker(service *Service, interval time.Duration, logger *slog.Logger) *ReminderWorker {
	return &ReminderWorker{service: service, interval: interval, logger: logger}
}

// Run запускает цикл напоминаний до отмены контекста.
func (w *ReminderWorker) Run(ctx context.Context) {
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

func (w *ReminderWorker) process(ctx context.Context) {
	processed, err := w.service.ProcessSessionReminders(ctx)
	if err != nil {
		w.logger.Error("ошибка обработки напоминаний", "error", err)
		return
	}
	if processed > 0 {
		w.logger.Info("поставлены напоминания о сессиях", "count", processed)
	}
}
