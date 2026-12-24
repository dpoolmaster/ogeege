package content

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

type kimTopicCodeRow struct {
	kimNumberID uuid.UUID
	topicID     uuid.UUID
	code        string
	state       string
}

func (r kimTopicCodeRow) Scan(dest ...any) error {
	if len(dest) != 4 {
		return errors.New("неверное число аргументов Scan")
	}
	*(dest[0].(*uuid.UUID)) = r.kimNumberID
	*(dest[1].(*uuid.UUID)) = r.topicID
	*(dest[2].(*string)) = r.code
	*(dest[3].(*string)) = r.state

	return nil
}

func TestScanKimTopicCode(t *testing.T) {
	kimID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name  string
		state string
		want  TheoryState
	}{
		{name: "опубликована", state: "published", want: TheoryStatePublished},
		{name: "опубликована с черновиком", state: "published_with_draft", want: TheoryStatePublishedWithDraft},
		{name: "пустая", state: "empty", want: TheoryStateEmpty},
		{name: "не опубликована", state: "unpublished", want: TheoryStateUnpublished},
		{name: "теории нет", state: "missing", want: TheoryStateMissing},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := scanKimTopicCode(kimTopicCodeRow{
				kimNumberID: kimID,
				topicID:     topicID,
				code:        "1.2.3",
				state:       tt.state,
			})
			if err != nil {
				t.Fatalf("scanKimTopicCode: %v", err)
			}
			if got.KimNumberID != kimID || got.TopicID != topicID || got.Code != "1.2.3" || got.TheoryState != tt.want {
				t.Fatalf("получено %+v, ожидалось состояние %q", got, tt.want)
			}
		})
	}
}
