package admin

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
)

func TestToTaskResponseIncludesAIFillMarks(t *testing.T) {
	failedAt := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	changedAt := failedAt.Add(time.Hour)
	previous := 7
	task := &content.Task{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: uuid.Must(uuid.NewV7()),
		KimNumberID: uuid.Must(uuid.NewV7()), AIFillErrorStep: content.TaskAIFillStepIllustrations,
		AIFillErrorMessage: "нет рисунка", AIFillFailedAt: &failedAt,
		KimChangedAt: &changedAt, PreviousKimNumber: &previous,
	}

	response := toTaskResponse(task)
	data, err := json.Marshal(response)
	if err != nil {
		t.Fatalf("сериализовать ответ: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("разобрать JSON: %v", err)
	}
	for _, field := range []string{
		"ai_fill_error_step", "ai_fill_error_message", "ai_fill_failed_at",
		"kim_changed_at", "previous_kim_number",
	} {
		if _, ok := raw[field]; !ok {
			t.Fatalf("в JSON нет поля %q: %s", field, data)
		}
	}
	if response.AIFillErrorStep != content.TaskAIFillStepIllustrations || response.AIFillErrorMessage != "нет рисунка" ||
		response.AIFillFailedAt == nil || !response.AIFillFailedAt.Equal(failedAt) ||
		response.KimChangedAt == nil || !response.KimChangedAt.Equal(changedAt) ||
		response.PreviousKimNumber == nil || *response.PreviousKimNumber != previous {
		t.Fatalf("DTO меток = %+v", response)
	}
}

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

func TestAttachKimTopicLinks(t *testing.T) {
	first := uuid.Must(uuid.NewV7())
	second := uuid.Must(uuid.NewV7())
	unknown := uuid.Must(uuid.NewV7())
	firstTopic := uuid.Must(uuid.NewV7())
	secondTopic := uuid.Must(uuid.NewV7())
	draftTopic := uuid.Must(uuid.NewV7())

	responses := []kimNumberResponse{{ID: first}, {ID: second}}
	codes := []content.KimTopicCode{
		{KimNumberID: first, TopicID: firstTopic, Code: "1.2", TheoryState: content.TheoryStatePublished},
		{KimNumberID: unknown, TopicID: uuid.Must(uuid.NewV7()), Code: "9.9", TheoryState: content.TheoryStateMissing},
		{KimNumberID: first, TopicID: secondTopic, Code: "1.1", TheoryState: content.TheoryStateEmpty},
		{KimNumberID: first, TopicID: draftTopic, Code: "1.3", TheoryState: content.TheoryStatePublishedWithDraft},
		{KimNumberID: second, TopicID: secondTopic, Code: "2.3", TheoryState: content.TheoryStateUnpublished},
	}

	attachKimTopicLinks(responses, codes)

	wantFirst := []kimTopicLinkResponse{
		{TopicID: firstTopic, Code: "1.2", TheoryState: "published"},
		{TopicID: secondTopic, Code: "1.1", TheoryState: "empty"},
		{TopicID: draftTopic, Code: "1.3", TheoryState: "published_with_draft"},
	}
	if len(responses[0].TopicLinks) != len(wantFirst) {
		t.Fatalf("ссылки первого номера = %+v", responses[0].TopicLinks)
	}
	for i, want := range wantFirst {
		if responses[0].TopicLinks[i] != want {
			t.Fatalf("ссылка первого номера %d = %+v, ожидалось %+v", i, responses[0].TopicLinks[i], want)
		}
	}
	if len(responses[1].TopicLinks) != 1 || responses[1].TopicLinks[0] != (kimTopicLinkResponse{
		TopicID: secondTopic, Code: "2.3", TheoryState: "unpublished",
	}) {
		t.Fatalf("ссылки второго номера = %+v", responses[1].TopicLinks)
	}
	if responses[0].TopicLinks == nil || responses[1].TopicLinks == nil {
		t.Fatal("список ссылок должен быть массивом")
	}
}

func TestAttachKimFopCodes(t *testing.T) {
	first := uuid.Must(uuid.NewV7())
	second := uuid.Must(uuid.NewV7())
	unknown := uuid.Must(uuid.NewV7())
	rootID := uuid.Must(uuid.NewV7())
	nodeID := uuid.Must(uuid.NewV7())
	leafID := uuid.Must(uuid.NewV7())
	emptyLeafID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	draftTopicID := uuid.Must(uuid.NewV7())

	responses := []kimNumberResponse{{ID: first}, {ID: second}}
	codes := []content.KimFopCode{
		{
			KimNumberID: first, Code: "146.4.2.1", Title: "Натуральные числа",
			Hierarchy: []content.KimFopHierarchyNode{
				{ID: rootID, NodeType: content.FopNodeChapter, Code: "146", Title: "Глава 146", Depth: 0},
				{ID: nodeID, NodeType: content.FopNodeSection, Code: "146.4.2.1", Title: "Натуральные числа", Depth: 1, IsTarget: true},
				{
					ID: leafID, NodeType: content.FopNodeParagraph, Text: "Определение", Depth: 2, IsLeaf: true,
					TopicLinks: []content.KimTopicLink{
						{TopicID: topicID, Code: "1.2.3", TheoryState: content.TheoryStatePublished},
						{TopicID: draftTopicID, Code: "1.2.4", TheoryState: content.TheoryStatePublishedWithDraft},
					},
				},
				{ID: emptyLeafID, NodeType: content.FopNodeParagraph, Text: "Без связей", Depth: 2, IsLeaf: true},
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
	if len(hierarchy) != 4 || hierarchy[0].ID != rootID || hierarchy[0].NodeType != string(content.FopNodeChapter) ||
		hierarchy[0].IsLeaf || hierarchy[0].TopicLinks == nil || len(hierarchy[0].TopicLinks) != 0 ||
		hierarchy[1].ID != nodeID || hierarchy[1].Code != "146.4.2.1" || hierarchy[1].Title != "Натуральные числа" ||
		hierarchy[1].Depth != 1 || !hierarchy[1].IsTarget || hierarchy[1].IsLeaf ||
		hierarchy[2].NodeType != string(content.FopNodeParagraph) || hierarchy[2].Text != "Определение" ||
		hierarchy[2].Depth != 2 || !hierarchy[2].IsLeaf ||
		len(hierarchy[2].TopicLinks) != 2 || hierarchy[2].TopicLinks[0] != (kimTopicLinkResponse{
		TopicID: topicID, Code: "1.2.3", TheoryState: "published",
	}) || hierarchy[2].TopicLinks[1] != (kimTopicLinkResponse{
		TopicID: draftTopicID, Code: "1.2.4", TheoryState: "published_with_draft",
	}) ||
		hierarchy[3].Text != "Без связей" || !hierarchy[3].IsLeaf ||
		hierarchy[3].TopicLinks == nil || len(hierarchy[3].TopicLinks) != 0 {
		t.Fatalf("иерархия кода ФОП = %+v", hierarchy)
	}
	if len(responses[1].FopCodes) != 1 || responses[1].FopCodes[0].Code != "146.5.2.1" || responses[1].FopCodes[0].Title != "Числа и вычисления" {
		t.Fatalf("коды ФОП второго номера = %+v", responses[1].FopCodes)
	}
	if responses[0].FopCodes[1].Hierarchy == nil {
		t.Fatal("иерархия без узлов должна быть пустым массивом, а не null")
	}
}
