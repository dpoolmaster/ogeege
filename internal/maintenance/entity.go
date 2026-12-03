// Package maintenance реализует служебные действия администратора,
// включая резервное копирование базы данных.
package maintenance

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	// ErrNotFound возвращается, когда запись резервного копирования отсутствует.
	ErrNotFound = errors.New("запись не найдена")
	// ErrActiveRun возвращается, когда уже есть активный запуск резервного копирования.
	ErrActiveRun = errors.New("резервное копирование уже выполняется")
	// ErrUnavailable возвращается, когда резервное копирование недоступно из-за окружения.
	ErrUnavailable = errors.New("резервное копирование недоступно")
	// ErrFileUnavailable возвращается, когда файл резервной копии отсутствует или удалён.
	ErrFileUnavailable = errors.New("файл резервной копии недоступен")
)

// BackupKind — тип резервного копирования.
type BackupKind string

const (
	// KindDatabase — резервное копирование базы данных.
	KindDatabase BackupKind = "database"
	// KindFiles — резервное копирование файлового хранилища.
	KindFiles BackupKind = "files"
)

// Valid сообщает, допустим ли тип резервного копирования.
func (k BackupKind) Valid() bool {
	return k == KindDatabase || k == KindFiles
}

// Title возвращает человекочитаемое название типа.
func (k BackupKind) Title() string {
	switch k {
	case KindFiles:
		return "файлы S3"
	default:
		return "база данных"
	}
}

// BackupTrigger — причина создания запуска.
type BackupTrigger string

const (
	// TriggerManual — запуск, инициированный администратором.
	TriggerManual BackupTrigger = "manual"
	// TriggerScheduled — запуск по расписанию или при догоне.
	TriggerScheduled BackupTrigger = "scheduled"
)

// Valid сообщает, допустим ли триггер.
func (t BackupTrigger) Valid() bool {
	return t == TriggerManual || t == TriggerScheduled
}

// BackupStatus — состояние запуска резервного копирования.
type BackupStatus string

const (
	// StatusPending — запуск ожидает обработки.
	StatusPending BackupStatus = "pending"
	// StatusRunning — запуск выполняется.
	StatusRunning BackupStatus = "running"
	// StatusSucceeded — запуск завершился успешно.
	StatusSucceeded BackupStatus = "succeeded"
	// StatusFailed — запуск завершился ошибкой.
	StatusFailed BackupStatus = "failed"
	// StatusInterrupted — запуск прерван остановкой приложения.
	StatusInterrupted BackupStatus = "interrupted"
)

// Valid сообщает, допустим ли статус.
func (s BackupStatus) Valid() bool {
	switch s {
	case StatusPending, StatusRunning, StatusSucceeded, StatusFailed, StatusInterrupted:
		return true
	default:
		return false
	}
}

// Active сообщает, является ли запуск активным.
func (s BackupStatus) Active() bool {
	return s == StatusPending || s == StatusRunning
}

// Actor — администратор, выполняющий действие.
type Actor struct {
	ID   uuid.UUID
	Role string
	IP   string
}

// BackupSettings — настройки резервного копирования.
type BackupSettings struct {
	Kind          BackupKind
	Enabled       bool
	TimeOfDay     string
	Timezone      string
	RetentionDays int
	Format        string
	NextRunAt     *time.Time
	UpdatedAt     time.Time
	UpdatedBy     *uuid.UUID
}

// SettingsInput — входные данные изменения настроек.
type SettingsInput struct {
	Enabled       bool
	TimeOfDay     string
	Timezone      string
	RetentionDays int
	Format        string
}

// BackupRun — запуск резервного копирования.
type BackupRun struct {
	ID            uuid.UUID
	Kind          BackupKind
	Trigger       BackupTrigger
	Status        BackupStatus
	CreatedAt     time.Time
	StartedAt     *time.Time
	FinishedAt    *time.Time
	SizeBytes     *int64
	ObjectCount   int64
	FileName      string
	Error         string
	CreatedBy     *uuid.UUID
	FileDeletedAt *time.Time
}

// Duration возвращает длительность завершённого запуска.
func (r BackupRun) Duration() time.Duration {
	if r.StartedAt == nil || r.FinishedAt == nil {
		return 0
	}

	return r.FinishedAt.Sub(*r.StartedAt)
}

// ValidationError описывает ошибку валидации настроек.
type ValidationError struct {
	Field   string
	Message string
}

// Error реализует error.
func (e *ValidationError) Error() string {
	return e.Message
}

// ValidateInput проверяет настройки и возвращает нормализованное значение.
func ValidateInput(kind BackupKind, input SettingsInput) (SettingsInput, error) {
	if !kind.Valid() {
		return input, &ValidationError{Field: "kind", Message: "неизвестный тип резервного копирования"}
	}

	input.TimeOfDay = strings.TrimSpace(input.TimeOfDay)
	input.Timezone = strings.TrimSpace(input.Timezone)
	input.Format = strings.ToLower(strings.TrimSpace(input.Format))

	if kind == KindFiles {
		input.Format = FormatCustom
	} else if input.Format == "" {
		input.Format = FormatCustom
	}

	if input.RetentionDays <= 0 {
		return input, &ValidationError{Field: "retention_days", Message: "срок хранения должен быть положительным"}
	}
	if _, err := parseTimeOfDay(input.TimeOfDay); err != nil {
		return input, &ValidationError{Field: "time_of_day", Message: "время должно быть в формате ЧЧ:ММ"}
	}
	if _, err := time.LoadLocation(input.Timezone); err != nil {
		return input, &ValidationError{Field: "timezone", Message: "неизвестный часовой пояс"}
	}
	if kind == KindDatabase && input.Format != FormatCustom && input.Format != FormatPlain {
		return input, &ValidationError{Field: "format", Message: "формат должен быть custom или plain"}
	}

	return input, nil
}

func parseTimeOfDay(value string) (time.Time, error) {
	parsed, err := time.Parse("15:04", value)
	if err != nil {
		return time.Time{}, err
	}

	return parsed, nil
}
