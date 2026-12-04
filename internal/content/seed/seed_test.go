package seed

import (
	"testing"
	"time"
)

func TestTracksHaveImportPreset(t *testing.T) {
	for _, track := range tracks {
		t.Run(track.code, func(t *testing.T) {
			if !track.sourceBank.Valid() {
				t.Fatalf("банк источника = %q", track.sourceBank)
			}
			if track.projectGUID == "" {
				t.Fatal("не задан проект банка")
			}
		})
	}
}

func TestExamYearForDate(t *testing.T) {
	tests := []struct {
		name string
		date time.Time
		want int
	}{
		{name: "август", date: time.Date(2026, time.August, 31, 12, 0, 0, 0, time.UTC), want: 2026},
		{name: "сентябрь", date: time.Date(2026, time.September, 1, 0, 0, 0, 0, time.UTC), want: 2027},
		{name: "ноябрь", date: time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC), want: 2027},
		{name: "январь", date: time.Date(2027, time.January, 15, 12, 0, 0, 0, time.UTC), want: 2027},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := examYearForDate(test.date); got != test.want {
				t.Fatalf("год экзамена = %d, ожидалось %d", got, test.want)
			}
		})
	}
}
