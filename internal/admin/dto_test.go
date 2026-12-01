package admin

import (
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/content"
)

func TestAttachKimTopicCodes(t *testing.T) {
	first := uuid.Must(uuid.NewV7())
	second := uuid.Must(uuid.NewV7())
	unknown := uuid.Must(uuid.NewV7())

	responses := []kimNumberResponse{{ID: first}, {ID: second}}
	codes := []content.KimTopicCode{
		{KimNumberID: first, Code: "1.2"},
		{KimNumberID: unknown, Code: "9.9"},
		{KimNumberID: first, Code: "1.1"},
		{KimNumberID: second, Code: "2.3"},
	}

	attachKimTopicCodes(responses, codes)

	if len(responses[0].TopicCodes) != 2 || responses[0].TopicCodes[0] != "1.2" || responses[0].TopicCodes[1] != "1.1" {
		t.Fatalf("коды первого номера = %v", responses[0].TopicCodes)
	}
	if len(responses[1].TopicCodes) != 1 || responses[1].TopicCodes[0] != "2.3" {
		t.Fatalf("коды второго номера = %v", responses[1].TopicCodes)
	}
}
