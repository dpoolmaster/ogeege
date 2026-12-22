package admin

import (
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/content"
)

func TestToTaskResponseCopiesExternalID(t *testing.T) {
	task := &content.Task{
		ID: uuid.Must(uuid.NewV7()), Source: "fipi",
		SourceRef:   "https://ege.fipi.ru/bank/questions.php?qid=45B944",
		ExternalID:  "45B944",
		ExternalURL: "https://ege.fipi.ru/bank/questions.php?search=1&pagesize=10&proj=AC437B34557F88EA4115D2F374B0A07B&qid=45B944",
	}

	response := toTaskResponse(task)

	if response.ExternalID != "45B944" || response.ExternalURL != task.ExternalURL {
		t.Fatalf("ответ = %+v", response)
	}
}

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

func TestAttachKimFopCodes(t *testing.T) {
	first := uuid.Must(uuid.NewV7())
	second := uuid.Must(uuid.NewV7())
	unknown := uuid.Must(uuid.NewV7())
	rootID := uuid.Must(uuid.NewV7())
	nodeID := uuid.Must(uuid.NewV7())

	responses := []kimNumberResponse{{ID: first}, {ID: second}}
	codes := []content.KimFopCode{
		{
			KimNumberID: first, Code: "146.4.2.1", Title: "Натуральные числа",
			Hierarchy: []content.KimFopHierarchyNode{
				{ID: rootID, NodeType: content.FopNodeChapter, Code: "146", Title: "Глава 146", Depth: 0},
				{ID: nodeID, NodeType: content.FopNodeSection, Code: "146.4.2.1", Title: "Натуральные числа", Depth: 1, IsTarget: true},
				{ID: uuid.Must(uuid.NewV7()), NodeType: content.FopNodeParagraph, Text: "Определение", Depth: 2},
			},
		},
		{KimNumberID: unknown, Code: "9.9", Title: "Чужой код"},
		{KimNumberID: first, Code: "146.4.2.2", Title: "Дроби"},
		{KimNumberID: second, Code: "146.5.2.1", Title: "Числа и вычисления"},
	}

	attachKimFopCodes(responses, codes)

	if len(responses[0].FopCodes) != 2 || responses[0].FopCodes[0].Code != "146.4.2.1" ||
		responses[0].FopCodes[0].Title != "Натуральные числа" || responses[0].FopCodes[1].Code != "146.4.2.2" {
		t.Fatalf("коды ФОП первого номера = %+v", responses[0].FopCodes)
	}
	hierarchy := responses[0].FopCodes[0].Hierarchy
	if len(hierarchy) != 3 || hierarchy[0].ID != rootID || hierarchy[0].NodeType != string(content.FopNodeChapter) ||
		hierarchy[1].ID != nodeID || hierarchy[1].Code != "146.4.2.1" || hierarchy[1].Title != "Натуральные числа" ||
		hierarchy[1].Depth != 1 || !hierarchy[1].IsTarget ||
		hierarchy[2].NodeType != string(content.FopNodeParagraph) || hierarchy[2].Text != "Определение" || hierarchy[2].Depth != 2 {
		t.Fatalf("иерархия кода ФОП = %+v", hierarchy)
	}
	if len(responses[1].FopCodes) != 1 || responses[1].FopCodes[0].Code != "146.5.2.1" || responses[1].FopCodes[0].Title != "Числа и вычисления" {
		t.Fatalf("коды ФОП второго номера = %+v", responses[1].FopCodes)
	}
	if responses[0].FopCodes[1].Hierarchy == nil {
		t.Fatal("иерархия без узлов должна быть пустым массивом, а не null")
	}
}
