package maintenance

import (
	"time"

	"github.com/google/uuid"
)

type settingsRequest struct {
	Enabled       bool   `json:"enabled"`
	TimeOfDay     string `json:"time_of_day"`
	Timezone      string `json:"timezone"`
	RetentionDays int    `json:"retention_days"`
	Format        string `json:"format"`
}

type settingsResponse struct {
	Kind              string     `json:"kind"`
	Enabled           bool       `json:"enabled"`
	TimeOfDay         string     `json:"time_of_day"`
	Timezone          string     `json:"timezone"`
	RetentionDays     int        `json:"retention_days"`
	Format            string     `json:"format"`
	NextRunAt         *time.Time `json:"next_run_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	Available         bool       `json:"available"`
	UnavailableReason string     `json:"unavailable_reason,omitempty"`
}

type runResponse struct {
	ID              string     `json:"id"`
	Kind            string     `json:"kind"`
	Trigger         string     `json:"trigger"`
	Status          string     `json:"status"`
	CreatedAt       time.Time  `json:"created_at"`
	StartedAt       *time.Time `json:"started_at"`
	FinishedAt      *time.Time `json:"finished_at"`
	DurationSeconds *int64     `json:"duration_seconds"`
	SizeBytes       *int64     `json:"size_bytes"`
	ObjectCount     int64      `json:"object_count"`
	FileName        string     `json:"file_name"`
	Error           string     `json:"error"`
	CreatedBy       *string    `json:"created_by"`
	FileDeletedAt   *time.Time `json:"file_deleted_at"`
}

type runListResponse struct {
	Items      []runResponse `json:"items"`
	NextCursor string        `json:"next_cursor"`
}

func toSettingsResponse(settings *BackupSettings, available bool, reason string) settingsResponse {
	return settingsResponse{
		Kind:              string(settings.Kind),
		Enabled:           settings.Enabled,
		TimeOfDay:         settings.TimeOfDay,
		Timezone:          settings.Timezone,
		RetentionDays:     settings.RetentionDays,
		Format:            settings.Format,
		NextRunAt:         settings.NextRunAt,
		UpdatedAt:         settings.UpdatedAt,
		Available:         available,
		UnavailableReason: reason,
	}
}

func toRunResponse(run BackupRun) runResponse {
	var duration *int64
	if run.StartedAt != nil && run.FinishedAt != nil {
		seconds := int64(run.Duration().Seconds())
		duration = &seconds
	}

	var createdBy *string
	if run.CreatedBy != nil {
		value := run.CreatedBy.String()
		createdBy = &value
	}

	return runResponse{
		ID:              run.ID.String(),
		Kind:            string(run.Kind),
		Trigger:         string(run.Trigger),
		Status:          string(run.Status),
		CreatedAt:       run.CreatedAt,
		StartedAt:       run.StartedAt,
		FinishedAt:      run.FinishedAt,
		DurationSeconds: duration,
		SizeBytes:       run.SizeBytes,
		ObjectCount:     run.ObjectCount,
		FileName:        run.FileName,
		Error:           run.Error,
		CreatedBy:       createdBy,
		FileDeletedAt:   run.FileDeletedAt,
	}
}

func toRunResponses(runs []BackupRun) []runResponse {
	items := make([]runResponse, 0, len(runs))
	for _, run := range runs {
		items = append(items, toRunResponse(run))
	}

	return items
}

func nextRunCursor(runs []BackupRun) string {
	if len(runs) == 0 {
		return ""
	}

	last := runs[len(runs)-1].ID
	if last == uuid.Nil {
		return ""
	}

	return last.String()
}
