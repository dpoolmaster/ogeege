package maintenance

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/notify"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
)

const catchUpWindow = 24 * time.Hour

// TxManager выполняет функцию в транзакции.
type TxManager interface {
	WithTx(ctx context.Context, fn func(q db.Querier) error) error
}

// AuditRecorder записывает служебное действие в журнал аудита.
type AuditRecorder interface {
	RecordAudit(ctx context.Context, actor Actor, action, entity string, entityID *uuid.UUID, before, after any) error
}

// AdminRecipients возвращает email активных администраторов.
type AdminRecipients interface {
	ListActiveAdminEmails(ctx context.Context) ([]string, error)
}

// Notifier ставит письмо в outbox.
type Notifier interface {
	Enqueue(ctx context.Context, q db.Querier, msg notify.Message) error
}

// Options содержит зависимости сервиса maintenance.
type Options struct {
	Repository  Repository
	Tx          TxManager
	DB          db.Querier
	Clock       clock.Clock
	Runner      Runner
	FilesRunner FilesRunner
	Audit       AuditRecorder
	Recipients  AdminRecipients
	Notifier    Notifier
	Dir         string
	Logger      *slog.Logger
}

// Service содержит бизнес-логику резервного копирования.
type Service struct {
	repo        Repository
	tx          TxManager
	db          db.Querier
	clock       clock.Clock
	runner      Runner
	filesRunner FilesRunner
	audit       AuditRecorder
	recipients  AdminRecipients
	notifier    Notifier
	dir         string
	logger      *slog.Logger
}

// NewService создаёт сервис резервного копирования.
func NewService(opts Options) *Service {
	return &Service{
		repo:        opts.Repository,
		tx:          opts.Tx,
		db:          opts.DB,
		clock:       opts.Clock,
		runner:      opts.Runner,
		filesRunner: opts.FilesRunner,
		audit:       opts.Audit,
		recipients:  opts.Recipients,
		notifier:    opts.Notifier,
		dir:         opts.Dir,
		logger:      opts.Logger,
	}
}

// GetSettings возвращает настройки резервного копирования заданного типа.
func (s *Service) GetSettings(ctx context.Context, kind BackupKind) (*BackupSettings, error) {
	return s.repo.GetSettings(ctx, s.db, kind)
}

// Availability сообщает, доступно ли резервное копирование заданного типа, и причину недоступности.
func (s *Service) Availability(ctx context.Context, kind BackupKind) (bool, string) {
	if kind == KindFiles {
		if s.filesRunner == nil {
			return false, "не настроен файловый движок резервного копирования"
		}

		return s.filesRunner.Available(ctx)
	}

	return s.runner.Available(ctx)
}

// UpdateSettings сохраняет настройки и пересчитывает время следующего запуска.
func (s *Service) UpdateSettings(ctx context.Context, actor Actor, kind BackupKind, input SettingsInput) (*BackupSettings, error) {
	validated, err := ValidateInput(kind, input)
	if err != nil {
		return nil, err
	}

	before, err := s.repo.GetSettings(ctx, s.db, kind)
	if err != nil {
		return nil, err
	}

	now := s.clock.Now()
	settings := &BackupSettings{
		Kind:          kind,
		Enabled:       validated.Enabled,
		TimeOfDay:     validated.TimeOfDay,
		Timezone:      validated.Timezone,
		RetentionDays: validated.RetentionDays,
		Format:        validated.Format,
		UpdatedAt:     now,
		UpdatedBy:     &actor.ID,
	}
	if settings.Enabled {
		next, err := nextRunAt(now, settings.TimeOfDay, settings.Timezone)
		if err != nil {
			return nil, err
		}
		settings.NextRunAt = &next
	}

	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		return s.repo.UpdateSettings(ctx, q, settings)
	}); err != nil {
		return nil, err
	}

	s.recordAudit(ctx, actor, "update", "backup_settings", nil, before, settings)

	return settings, nil
}

// StartManual создаёт ручной запуск заданного типа в статусе pending.
func (s *Service) StartManual(ctx context.Context, actor Actor, kind BackupKind) (*BackupRun, error) {
	if ok, reason := s.Availability(ctx, kind); !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnavailable, reason)
	}

	now := s.clock.Now()
	id, err := ids.New()
	if err != nil {
		return nil, err
	}

	run := &BackupRun{
		ID:        id,
		Kind:      kind,
		Trigger:   TriggerManual,
		Status:    StatusPending,
		CreatedAt: now,
		CreatedBy: &actor.ID,
	}
	if err := s.repo.InsertRun(ctx, s.db, run); err != nil {
		return nil, err
	}

	s.recordAudit(ctx, actor, "backup_run", "backup_run", &run.ID, nil, run)

	return run, nil
}

// RunDue создаёт плановые запуски, если наступило время расписания любого типа.
func (s *Service) RunDue(ctx context.Context) error {
	var errs []error
	for _, kind := range []BackupKind{KindDatabase, KindFiles} {
		if err := s.runDue(ctx, kind); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", kind, err))
		}
	}

	return errors.Join(errs...)
}

func (s *Service) runDue(ctx context.Context, kind BackupKind) error {
	settings, err := s.repo.GetSettings(ctx, s.db, kind)
	if err != nil {
		return err
	}
	if !settings.Enabled {
		return nil
	}

	now := s.clock.Now()
	if settings.NextRunAt == nil {
		return s.persistNextRun(ctx, settings, now)
	}
	if settings.NextRunAt.After(now) {
		return nil
	}

	next, err := nextRunAt(now, settings.TimeOfDay, settings.Timezone)
	if err != nil {
		return err
	}

	return s.tx.WithTx(ctx, func(q db.Querier) error {
		active, err := s.repo.HasActiveRun(ctx, q, kind)
		if err != nil {
			return err
		}
		if !active {
			id, err := ids.New()
			if err != nil {
				return err
			}
			run := &BackupRun{
				ID:        id,
				Kind:      kind,
				Trigger:   TriggerScheduled,
				Status:    StatusPending,
				CreatedAt: now,
			}
			if err := s.repo.InsertRun(ctx, q, run); err != nil && !errors.Is(err, ErrActiveRun) {
				return err
			}
		}

		settings.NextRunAt = &next
		settings.UpdatedAt = now

		return s.repo.UpdateSettings(ctx, q, settings)
	})
}

// EnsureCatchUp однократно создаёт догоняющий запуск каждого типа при старте процесса.
func (s *Service) EnsureCatchUp(ctx context.Context) error {
	var errs []error
	for _, kind := range []BackupKind{KindDatabase, KindFiles} {
		if err := s.ensureCatchUp(ctx, kind); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", kind, err))
		}
	}

	return errors.Join(errs...)
}

func (s *Service) ensureCatchUp(ctx context.Context, kind BackupKind) error {
	settings, err := s.repo.GetSettings(ctx, s.db, kind)
	if err != nil {
		return err
	}
	if !settings.Enabled {
		return nil
	}

	active, err := s.repo.HasActiveRun(ctx, s.db, kind)
	if err != nil {
		return err
	}
	if active {
		return nil
	}

	last, err := s.repo.LastSuccessfulRun(ctx, s.db, kind)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if err == nil && last.FinishedAt != nil && last.FinishedAt.After(s.clock.Now().Add(-catchUpWindow)) {
		return nil
	}

	id, err := ids.New()
	if err != nil {
		return err
	}
	run := &BackupRun{
		ID:        id,
		Kind:      kind,
		Trigger:   TriggerScheduled,
		Status:    StatusPending,
		CreatedAt: s.clock.Now(),
	}
	if err := s.repo.InsertRun(ctx, s.db, run); err != nil {
		if errors.Is(err, ErrActiveRun) {
			return nil
		}

		return err
	}

	return nil
}

// ClaimPending атомарно захватывает один ожидающий запуск любого типа.
func (s *Service) ClaimPending(ctx context.Context) (*BackupRun, error) {
	return s.repo.ClaimPendingRun(ctx, s.db, s.clock.Now())
}

// RunDump выполняет резервное копирование захваченного запуска по его типу.
func (s *Service) RunDump(ctx context.Context, runID uuid.UUID, kind BackupKind) (DumpResult, error) {
	if kind == KindFiles {
		if s.filesRunner == nil {
			return DumpResult{}, fmt.Errorf("%w: не настроен файловый движок резервного копирования", ErrUnavailable)
		}

		return s.filesRunner.Run(ctx, runID)
	}

	settings, err := s.repo.GetSettings(ctx, s.db, kind)
	if err != nil {
		return DumpResult{}, err
	}

	return s.runner.Run(ctx, runID, settings.Format)
}

// CompleteRun помечает запуск успешным и применяет ретеншен его типа.
func (s *Service) CompleteRun(ctx context.Context, runID uuid.UUID, kind BackupKind, result DumpResult) error {
	now := s.clock.Now()
	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		return s.repo.CompleteRun(ctx, q, runID, now, result.SizeBytes, result.ObjectCount, result.FileName)
	}); err != nil {
		return err
	}

	s.applyRetention(ctx, kind)

	return nil
}

// FailRun помечает запуск ошибочным и уведомляет администраторов.
func (s *Service) FailRun(ctx context.Context, runID uuid.UUID, reason string) error {
	now := s.clock.Now()
	reason = trimReason(reason)
	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		return s.repo.FailRun(ctx, q, runID, now, reason)
	}); err != nil {
		return err
	}

	run, err := s.repo.GetRun(ctx, s.db, runID)
	if err != nil {
		if s.logger != nil {
			s.logger.Error("не удалось прочитать запуск для уведомления", "run_id", runID, "error", err)
		}

		return nil
	}
	s.notifyFailure(ctx, run)

	return nil
}

// MarkInterrupted помечает выполняющиеся запуски прерванными без уведомления.
func (s *Service) MarkInterrupted(ctx context.Context) error {
	_, err := s.repo.MarkInterrupted(ctx, s.db, s.clock.Now())

	return err
}

// ListRuns возвращает страницу запусков заданного типа.
func (s *Service) ListRuns(ctx context.Context, kind BackupKind, cursor *uuid.UUID, limit int) ([]BackupRun, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}

	return s.repo.ListRuns(ctx, s.db, kind, cursor, limit)
}

// GetRun возвращает запуск по идентификатору.
func (s *Service) GetRun(ctx context.Context, id uuid.UUID) (*BackupRun, error) {
	return s.repo.GetRun(ctx, s.db, id)
}

// BackupFilePath возвращает безопасный путь к файлу успешного запуска заданного типа.
func (s *Service) BackupFilePath(ctx context.Context, kind BackupKind, id uuid.UUID) (string, string, error) {
	run, err := s.repo.GetRun(ctx, s.db, id)
	if err != nil {
		return "", "", err
	}
	if run.Kind != kind {
		return "", "", ErrNotFound
	}
	if run.Status != StatusSucceeded || run.FileName == "" || run.FileDeletedAt != nil {
		return "", "", ErrFileUnavailable
	}

	path, err := s.resolveFilePath(run.FileName)
	if err != nil {
		return "", "", err
	}

	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", "", ErrFileUnavailable
	}

	return path, filepath.Base(run.FileName), nil
}

// DeleteFile идемпотентно удаляет файл запуска заданного типа и пишет аудит.
func (s *Service) DeleteFile(ctx context.Context, actor Actor, kind BackupKind, id uuid.UUID) error {
	run, err := s.repo.GetRun(ctx, s.db, id)
	if err != nil {
		return err
	}
	if run.Kind != kind {
		return ErrNotFound
	}
	if run.FileDeletedAt != nil {
		return nil
	}
	if run.Status != StatusSucceeded || run.FileName == "" {
		return ErrFileUnavailable
	}

	path, err := s.resolveFilePath(run.FileName)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("удалить файл резервной копии: %w", err)
	}

	deleted, err := s.repo.MarkFileDeleted(ctx, s.db, id, s.clock.Now())
	if err != nil {
		return err
	}
	if deleted {
		s.recordAudit(ctx, actor, "delete_file", "backup_run", &id, run, nil)
	}

	return nil
}

func (s *Service) persistNextRun(ctx context.Context, settings *BackupSettings, now time.Time) error {
	next, err := nextRunAt(now, settings.TimeOfDay, settings.Timezone)
	if err != nil {
		return err
	}
	settings.NextRunAt = &next
	settings.UpdatedAt = now

	return s.tx.WithTx(ctx, func(q db.Querier) error {
		return s.repo.UpdateSettings(ctx, q, settings)
	})
}

func (s *Service) applyRetention(ctx context.Context, kind BackupKind) {
	settings, err := s.repo.GetSettings(ctx, s.db, kind)
	if err != nil {
		s.logError("не удалось прочитать настройки для ретеншена", err)
		return
	}

	last, err := s.repo.LastSuccessfulRun(ctx, s.db, kind)
	if errors.Is(err, ErrNotFound) {
		return
	}
	if err != nil {
		s.logError("не удалось найти последнюю успешную копию", err)
		return
	}

	cutoff := s.clock.Now().AddDate(0, 0, -settings.RetentionDays)
	runs, err := s.repo.ExpiredSuccessfulRuns(ctx, s.db, kind, cutoff, last.ID)
	if err != nil {
		s.logError("не удалось выбрать истёкшие копии", err)
		return
	}

	for i := range runs {
		run := runs[i]
		path, err := s.resolveFilePath(run.FileName)
		if err != nil {
			s.logError("некорректный путь копии при ретеншене", err)
			continue
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.logError("не удалось удалить файл копии при ретеншене", err)
			continue
		}

		if _, err := s.repo.MarkFileDeleted(ctx, s.db, run.ID, s.clock.Now()); err != nil {
			s.logError("не удалось отметить файл копии удалённым", err)
		}
	}
}

func (s *Service) notifyFailure(ctx context.Context, run *BackupRun) {
	if s.recipients == nil || s.notifier == nil {
		return
	}

	recipients, err := s.recipients.ListActiveAdminEmails(ctx)
	if err != nil {
		s.logError("не удалось получить получателей уведомления о сбое", err)
		return
	}
	if len(recipients) == 0 {
		if s.logger != nil {
			s.logger.Warn("нет активных администраторов для уведомления о сбое", "run_id", run.ID)
		}
		return
	}

	startedAt := ""
	if run.StartedAt != nil {
		startedAt = run.StartedAt.UTC().Format(time.RFC3339)
	}

	for _, recipient := range recipients {
		msg := notify.Message{
			Channel:   notify.ChannelEmail,
			Recipient: recipient,
			Template:  notify.TemplateCodeBackupFailure,
			Payload: map[string]any{
				"run_id":     run.ID.String(),
				"kind":       string(run.Kind),
				"kind_title": run.Kind.Title(),
				"started_at": startedAt,
				"reason":     trimReason(run.Error),
			},
			DedupKey: fmt.Sprintf("backup:%s:%s", run.ID, recipient),
		}
		if err := s.notifier.Enqueue(ctx, s.db, msg); err != nil {
			s.logError("не удалось поставить уведомление о сбое резервного копирования", err)
		}
	}
}

func (s *Service) resolveFilePath(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || filepath.IsAbs(name) {
		return "", ErrFileUnavailable
	}

	dirAbs, err := filepath.Abs(s.dir)
	if err != nil {
		return "", ErrFileUnavailable
	}
	pathAbs, err := filepath.Abs(filepath.Join(s.dir, filepath.Clean(name)))
	if err != nil {
		return "", ErrFileUnavailable
	}
	if pathAbs != dirAbs && !strings.HasPrefix(pathAbs, dirAbs+string(os.PathSeparator)) {
		return "", ErrFileUnavailable
	}
	if pathAbs == dirAbs {
		return "", ErrFileUnavailable
	}

	return pathAbs, nil
}

func (s *Service) recordAudit(ctx context.Context, actor Actor, action, entity string, entityID *uuid.UUID, before, after any) {
	if s.audit == nil {
		return
	}
	if err := s.audit.RecordAudit(ctx, actor, action, entity, entityID, before, after); err != nil {
		s.logError("не удалось записать аудит служебного действия", err)
	}
}

func (s *Service) logError(message string, err error) {
	if s.logger != nil {
		s.logger.Error(message, "error", err)
	}
}

func nextRunAt(now time.Time, timeOfDay, timezone string) (time.Time, error) {
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return time.Time{}, &ValidationError{Field: "timezone", Message: "неизвестный часовой пояс"}
	}

	parsed, err := parseTimeOfDay(timeOfDay)
	if err != nil {
		return time.Time{}, &ValidationError{Field: "time_of_day", Message: "время должно быть в формате ЧЧ:ММ"}
	}

	nowLocal := now.In(location)
	candidate := time.Date(
		nowLocal.Year(), nowLocal.Month(), nowLocal.Day(),
		parsed.Hour(), parsed.Minute(), 0, 0, location,
	)
	if !candidate.After(nowLocal) {
		candidate = candidate.AddDate(0, 0, 1)
	}

	return candidate.UTC(), nil
}
