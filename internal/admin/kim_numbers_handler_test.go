package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/content"
)

type kimNumbersContent struct {
	ContentAdmin
	numbers            []content.KimNumber
	topicCodes         []content.KimTopicCode
	fopCodes           []content.KimFopCode
	filterYear         *uuid.UUID
	fopCodesErr        error
	listNumbersCalls   int
	listTopicCodesCall int
	listFopCodesCalls  int
}

func (f *kimNumbersContent) ListKimNumbers(_ context.Context, filter content.KimNumberFilter) ([]content.KimNumber, error) {
	f.listNumbersCalls++
	f.filterYear = filter.ExamYearID
	return f.numbers, nil
}

func (f *kimNumbersContent) ListKimTopicCodes(_ context.Context, _ *uuid.UUID) ([]content.KimTopicCode, error) {
	f.listTopicCodesCall++
	return f.topicCodes, nil
}

func (f *kimNumbersContent) ListKimFopCodes(_ context.Context, examYearID *uuid.UUID) ([]content.KimFopCode, error) {
	f.listFopCodesCalls++
	f.filterYear = examYearID
	return f.fopCodes, f.fopCodesErr
}

func TestKimNumbersHandlerReturnsFopCodes(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	examYearID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	draftTopicID := uuid.Must(uuid.NewV7())
	fake := &kimNumbersContent{
		numbers: []content.KimNumber{{
			ID: kimID, ExamYearID: examYearID, Number: 1, Part: 1,
			AnswerType: content.AnswerTypeShort, MaxPrimaryScore: 1,
		}},
		topicCodes: []content.KimTopicCode{
			{
				KimNumberID: kimID, TopicID: topicID, Code: "146.4.2.1",
				TheoryState: content.TheoryStatePublished,
			},
			{
				KimNumberID: kimID, TopicID: draftTopicID, Code: "146.4.2.2",
				TheoryState: content.TheoryStatePublishedWithDraft,
			},
		},
		fopCodes: []content.KimFopCode{
			{
				KimNumberID: kimID, Code: "146.4.2.1", Title: "Натуральные числа",
				Hierarchy: []content.KimFopHierarchyNode{
					{ID: uuid.Must(uuid.NewV7()), NodeType: content.FopNodeChapter, Code: "146", Title: "Глава 146", Depth: 0},
					{ID: uuid.Must(uuid.NewV7()), NodeType: content.FopNodeSection, Code: "146.4.2.1", Title: "Натуральные числа", Depth: 1, IsTarget: true},
					{
						ID: uuid.Must(uuid.NewV7()), NodeType: content.FopNodeParagraph, Text: "Определение",
						Depth: 2, IsLeaf: true,
						TopicLinks: []content.KimTopicLink{
							{TopicID: topicID, Code: "146.4.2.1", TheoryState: content.TheoryStatePublished},
							{TopicID: draftTopicID, Code: "146.4.2.2", TheoryState: content.TheoryStatePublishedWithDraft},
						},
					},
					{ID: uuid.Must(uuid.NewV7()), NodeType: content.FopNodeParagraph, Text: "Без связей", Depth: 2, IsLeaf: true},
				},
			},
			{KimNumberID: kimID, Code: "146.4.2.2", Title: "Дроби"},
		},
	}
	service := newAdminService(fake, newFakeUsers(), &fakeAuditRepo{})
	router := newAdminRouter(methodist, fake, service)

	rec := perform(t, router, http.MethodGet, "/api/admin/kim-numbers?exam_year_id="+examYearID.String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Items []kimNumberResponse `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("ответ не JSON: %v", err)
	}
	if len(body.Items) != 1 || len(body.Items[0].FopCodes) != 2 {
		t.Fatalf("номера КИМ = %+v", body.Items)
	}
	if len(body.Items[0].TopicLinks) != 2 || body.Items[0].TopicLinks[0] != (kimTopicLinkResponse{
		TopicID: topicID, Code: "146.4.2.1", TheoryState: "published",
	}) || body.Items[0].TopicLinks[1] != (kimTopicLinkResponse{
		TopicID: draftTopicID, Code: "146.4.2.2", TheoryState: "published_with_draft",
	}) {
		t.Fatalf("ссылки тем = %+v", body.Items[0].TopicLinks)
	}
	if body.Items[0].FopCodes[0].Code != "146.4.2.1" || body.Items[0].FopCodes[0].Title != "Натуральные числа" ||
		body.Items[0].FopCodes[1].Code != "146.4.2.2" || body.Items[0].FopCodes[1].Title != "Дроби" {
		t.Fatalf("коды ФОП = %+v", body.Items[0].FopCodes)
	}
	hierarchy := body.Items[0].FopCodes[0].Hierarchy
	if len(hierarchy) != 4 || hierarchy[0].NodeType != "chapter" || hierarchy[0].Code != "146" ||
		hierarchy[0].IsLeaf || hierarchy[0].TopicLinks == nil || len(hierarchy[0].TopicLinks) != 0 ||
		hierarchy[1].Code != "146.4.2.1" || hierarchy[1].Title != "Натуральные числа" ||
		!hierarchy[1].IsTarget || hierarchy[1].Depth != 1 || hierarchy[1].IsLeaf ||
		hierarchy[2].NodeType != "paragraph" || hierarchy[2].Text != "Определение" || hierarchy[2].Depth != 2 ||
		!hierarchy[2].IsLeaf || len(hierarchy[2].TopicLinks) != 2 ||
		hierarchy[2].TopicLinks[0] != (kimTopicLinkResponse{TopicID: topicID, Code: "146.4.2.1", TheoryState: "published"}) ||
		hierarchy[2].TopicLinks[1] != (kimTopicLinkResponse{TopicID: draftTopicID, Code: "146.4.2.2", TheoryState: "published_with_draft"}) ||
		hierarchy[3].Text != "Без связей" || !hierarchy[3].IsLeaf ||
		hierarchy[3].TopicLinks == nil || len(hierarchy[3].TopicLinks) != 0 {
		t.Fatalf("иерархия кода ФОП = %+v", hierarchy)
	}
	if fake.filterYear == nil || *fake.filterYear != examYearID {
		t.Fatalf("фильтр года не передан в выборку кодов ФОП: %v", fake.filterYear)
	}
	if fake.listNumbersCalls != 1 || fake.listTopicCodesCall != 1 || fake.listFopCodesCalls != 1 {
		t.Fatalf("вызовов выборок = %d/%d/%d, ожидалось по одному", fake.listNumbersCalls, fake.listTopicCodesCall, fake.listFopCodesCalls)
	}
}
