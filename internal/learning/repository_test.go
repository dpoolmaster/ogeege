package learning

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

type sessionRow struct {
	values []any
}

func (r sessionRow) Scan(dest ...any) error {
	if len(dest) != len(r.values) {
		return fmt.Errorf("получено %d значений, ожидалось %d", len(r.values), len(dest))
	}

	for index, value := range r.values {
		switch target := dest[index].(type) {
		case *uuid.UUID:
			*target = value.(uuid.UUID)
		case **uuid.UUID:
			*target = value.(*uuid.UUID)
		case *string:
			*target = value.(string)
		case *SessionStatus:
			*target = value.(SessionStatus)
		case *time.Time:
			*target = value.(time.Time)
		case **time.Time:
			*target = value.(*time.Time)
		case **float64:
			*target = value.(*float64)
		default:
			return fmt.Errorf("неподдерживаемый тип %T", dest[index])
		}
	}

	return nil
}

func TestScanSessionExamYear(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	sessionID := uuid.Must(uuid.NewV7())
	userID := uuid.Must(uuid.NewV7())
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	score := 12.5

	tests := []struct {
		name       string
		examYearID *uuid.UUID
		wantYearID *uuid.UUID
	}{
		{name: "год зафиксирован", examYearID: &yearID, wantYearID: &yearID},
		{name: "старая сессия без года", examYearID: nil, wantYearID: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			row := sessionRow{values: []any{
				sessionID, userID, examID, tt.examYearID, "diagnostic", (*uuid.UUID)(nil),
				SessionInProgress, now, (*time.Time)(nil), (*time.Time)(nil),
				&score, (*uuid.UUID)(nil), now,
			}}

			session, err := scanSession(row)
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if session.ID != sessionID || session.UserID != userID || session.ExamID != examID {
				t.Fatalf("сессия = %+v", session)
			}
			if tt.wantYearID == nil {
				if session.ExamYearID != nil {
					t.Fatalf("exam_year_id = %s, ожидался NULL", session.ExamYearID)
				}
				return
			}
			if session.ExamYearID == nil || *session.ExamYearID != *tt.wantYearID {
				t.Fatalf("exam_year_id = %v, ожидался %s", session.ExamYearID, tt.wantYearID)
			}
		})
	}
}
