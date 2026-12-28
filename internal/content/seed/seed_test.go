package seed

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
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

func TestDemoTaskTopic(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	other := uuid.Must(uuid.NewV7())

	tests := []struct {
		name  string
		links []content.KimTopic
		want  uuid.UUID
		ok    bool
	}{
		{
			name:  "связей нет",
			links: nil,
			ok:    false,
		},
		{
			name:  "берётся первая связанная тема",
			links: []content.KimTopic{{TopicID: topicID}, {TopicID: other}},
			want:  topicID,
			ok:    true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := demoTaskTopic(test.links)
			if ok != test.ok {
				t.Fatalf("признак найденной темы = %v, ожидалось %v", ok, test.ok)
			}
			if got != test.want {
				t.Fatalf("тема демонстрационного задания = %s, ожидалось %s", got, test.want)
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

func TestReferenceSolutionFilledForShortAnswer(t *testing.T) {
	short := content.KimNumber{Number: 1, AnswerType: content.AnswerTypeShort}
	if strings.TrimSpace(referenceSolution(short)) == "" {
		t.Fatal("для короткого ответа эталонное решение не заполняется")
	}
	extended := content.KimNumber{Number: 20, AnswerType: content.AnswerTypeExtended}
	if strings.TrimSpace(referenceSolution(extended)) == "" {
		t.Fatal("для развёрнутого ответа эталонное решение не заполняется")
	}
}
