package maintenance

import (
	"errors"
	"testing"
	"time"
)

func TestValidateInput(t *testing.T) {
	tests := []struct {
		name      string
		input     SettingsInput
		wantField string
	}{
		{
			name:  "корректные настройки",
			input: SettingsInput{Enabled: true, TimeOfDay: "03:00", Timezone: "Europe/Moscow", RetentionDays: 30},
		},
		{
			name:      "пустое время",
			input:     SettingsInput{Enabled: true, TimeOfDay: "", Timezone: "Europe/Moscow", RetentionDays: 30},
			wantField: "time_of_day",
		},
		{
			name:      "некорректное время",
			input:     SettingsInput{Enabled: true, TimeOfDay: "25:99", Timezone: "Europe/Moscow", RetentionDays: 30},
			wantField: "time_of_day",
		},
		{
			name:      "неизвестный пояс",
			input:     SettingsInput{Enabled: true, TimeOfDay: "03:00", Timezone: "Mars/Olympus", RetentionDays: 30},
			wantField: "timezone",
		},
		{
			name:      "неположительный срок",
			input:     SettingsInput{Enabled: true, TimeOfDay: "03:00", Timezone: "Europe/Moscow", RetentionDays: 0},
			wantField: "retention_days",
		},
		{
			name:      "неизвестный формат",
			input:     SettingsInput{Enabled: true, TimeOfDay: "03:00", Timezone: "Europe/Moscow", RetentionDays: 30, Format: "tar"},
			wantField: "format",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			validated, err := ValidateInput(KindDatabase, tt.input)
			if tt.wantField == "" {
				if err != nil {
					t.Fatalf("неожиданная ошибка: %v", err)
				}
				if validated.TimeOfDay != tt.input.TimeOfDay || validated.Timezone != tt.input.Timezone {
					t.Fatalf("настройки изменились: %+v", validated)
				}
				return
			}

			var validationErr *ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("ожидалась ошибка валидации, получено %v", err)
			}
			if validationErr.Field != tt.wantField {
				t.Fatalf("поле ошибки = %q, ожидалось %q", validationErr.Field, tt.wantField)
			}
		})
	}
}

func TestBackupKindValidation(t *testing.T) {
	for _, kind := range []BackupKind{KindDatabase, KindFiles} {
		if !kind.Valid() {
			t.Fatalf("тип %q отвергнут", kind)
		}
	}
	if BackupKind("other").Valid() {
		t.Fatal("неизвестный тип признан допустимым")
	}
}

func TestValidateFilesInputIgnoresFormat(t *testing.T) {
	validated, err := ValidateInput(KindFiles, SettingsInput{
		Enabled: true, TimeOfDay: "03:30", Timezone: "Europe/Moscow", RetentionDays: 30, Format: "tar",
	})
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if validated.Format != FormatCustom {
		t.Fatalf("формат = %q", validated.Format)
	}
}

func TestTriggerAndStatusValidation(t *testing.T) {
	if !TriggerManual.Valid() || !TriggerScheduled.Valid() {
		t.Fatal("допустимые триггеры отвергнуты")
	}
	if BackupTrigger("other").Valid() {
		t.Fatal("неизвестный триггер признан допустимым")
	}

	for _, status := range []BackupStatus{StatusPending, StatusRunning, StatusSucceeded, StatusFailed, StatusInterrupted} {
		if !status.Valid() {
			t.Fatalf("статус %q отвергнут", status)
		}
	}
	if BackupStatus("other").Valid() {
		t.Fatal("неизвестный статус признан допустимым")
	}
	if !StatusPending.Active() || !StatusRunning.Active() || StatusSucceeded.Active() {
		t.Fatal("неверное определение активного статуса")
	}
}

func TestBackupRunDuration(t *testing.T) {
	started := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	finished := started.Add(90 * time.Second)
	run := BackupRun{StartedAt: &started, FinishedAt: &finished}
	if run.Duration() != 90*time.Second {
		t.Fatalf("длительность = %s", run.Duration())
	}
	if (BackupRun{}).Duration() != 0 {
		t.Fatal("незавершённый запуск имеет длительность")
	}
}
