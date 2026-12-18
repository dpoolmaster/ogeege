package learning

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func TestTheoryRoutesRedirectAnonymous(t *testing.T) {
	handler := newTestHandler(&fakeService{})
	topicID := uuid.New()
	itemID := uuid.New()

	tests := []struct {
		name   string
		method string
		path   string
		params gin.Params
		body   string
		call   func(*gin.Context)
	}{
		{
			name: "каталог", method: http.MethodGet, path: "/app/theory",
			call: handler.ShowTheoryCatalog,
		},
		{
			name: "читалка", method: http.MethodGet, path: "/app/theory/" + topicID.String(),
			params: gin.Params{{Key: "topicID", Value: topicID.String()}},
			call:   handler.ShowTheory,
		},
		{
			name: "отметка", method: http.MethodPost, path: "/app/theory/" + topicID.String() + "/complete",
			params: gin.Params{{Key: "topicID", Value: topicID.String()}},
			body:   "plan_item_id=" + itemID.String(),
			call:   handler.SubmitCompleteTheory,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body io.Reader
			if tt.body != "" {
				body = strings.NewReader(tt.body)
			}
			context, recorder := testContext(tt.method, tt.path, body)
			context.Params = tt.params
			tt.call(context)
			context.Writer.WriteHeaderNow()
			if recorder.Code != http.StatusSeeOther {
				t.Fatalf("статус = %d, ожидался 303", recorder.Code)
			}
			if recorder.Header().Get("Location") != "/login" {
				t.Fatalf("редирект = %q", recorder.Header().Get("Location"))
			}
		})
	}
}

func TestShowTheoryCatalog(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	handler := newTestHandler(&fakeService{theoryCatalog: TheoryCatalogView{
		Exams:             []TheoryExamOption{{Code: "oge", Title: "ОГЭ математика"}},
		SelectedExamCode:  "oge",
		SelectedExamTitle: "ОГЭ математика",
		Groups: []TheoryCatalogGroupView{{
			Title: "Номер КИМ 1",
			Items: []TheoryCatalogItemView{{TopicID: topicID, Title: "Дроби", Hierarchy: []string{"Алгебра"}}},
		}},
	}})
	context, recorder := testContext(http.MethodGet, "/app/theory", nil)
	withUser(context)

	handler.ShowTheoryCatalog(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("статус = %d", recorder.Code)
	}
	body := recorder.Body.String()
	for _, part := range []string{"ОГЭ математика", "Номер КИМ 1", "Дроби", "/app/theory/" + topicID.String()} {
		if !strings.Contains(body, part) {
			t.Fatalf("каталог не содержит %q: %s", part, body)
		}
	}
}

func TestShowTheoryAvailable(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	handler := newTestHandler(&fakeService{theoryReader: TheoryReaderView{
		Available:    true,
		TopicID:      topicID,
		TopicTitle:   "Квадратные уравнения",
		ContentMD:    "## Формула\n\nКорень $x^2$.",
		PracticeHref: "/app/practice?topic=" + topicID.String(),
		PlanItemID:   &itemID,
	}})
	context, recorder := testContext(http.MethodGet, "/app/theory/"+topicID.String()+"?plan="+itemID.String(), nil)
	withUser(context)
	context.Params = gin.Params{{Key: "topicID", Value: topicID.String()}}

	handler.ShowTheory(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("статус = %d", recorder.Code)
	}
	body := recorder.Body.String()
	for _, part := range []string{"id=\"formula\"", "href=\"#formula\"", "Закрепить практикой", "Отметить и перейти к практике", "/app/theory/" + topicID.String() + "/complete"} {
		if !strings.Contains(body, part) {
			t.Fatalf("читалка не содержит %q: %s", part, body)
		}
	}
}

func TestShowTheoryUnavailable(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	handler := newTestHandler(&fakeService{theoryReader: TheoryReaderView{
		TopicID:      topicID,
		PracticeHref: "/app/practice?topic=" + topicID.String(),
	}})
	context, recorder := testContext(http.MethodGet, "/app/theory/"+topicID.String(), nil)
	withUser(context)
	context.Params = gin.Params{{Key: "topicID", Value: topicID.String()}}

	handler.ShowTheory(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("статус = %d", recorder.Code)
	}
	body := recorder.Body.String()
	for _, part := range []string{"Теория недоступна", "/app/practice?topic=" + topicID.String(), "В каталог теории"} {
		if !strings.Contains(body, part) {
			t.Fatalf("состояние отсутствия не содержит %q: %s", part, body)
		}
	}
}

func TestSubmitCompleteTheoryRedirectsToPractice(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	service := &fakeService{}
	handler := newTestHandler(service)
	context, recorder := testContext(http.MethodPost, "/app/theory/"+topicID.String()+"/complete", strings.NewReader("plan_item_id="+itemID.String()))
	withUser(context)
	context.Params = gin.Params{{Key: "topicID", Value: topicID.String()}}

	handler.SubmitCompleteTheory(context)
	context.Writer.WriteHeaderNow()

	if recorder.Code != http.StatusSeeOther {
		t.Fatalf("статус = %d", recorder.Code)
	}
	if recorder.Header().Get("Location") != "/app/practice?topic="+topicID.String() {
		t.Fatalf("редирект = %q", recorder.Header().Get("Location"))
	}
	if len(service.completedTheoryIDs) != 1 || service.completedTheoryIDs[0] != itemID {
		t.Fatalf("отмеченные пункты = %v", service.completedTheoryIDs)
	}
}

func TestSubmitCompleteTheoryRejectsWrongKind(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	handler := newTestHandler(&fakeService{completeTheoryErr: ErrNotTheoryItem})
	context, recorder := testContext(http.MethodPost, "/app/theory/"+topicID.String()+"/complete", strings.NewReader("plan_item_id="+itemID.String()))
	withUser(context)
	context.Params = gin.Params{{Key: "topicID", Value: topicID.String()}}

	handler.SubmitCompleteTheory(context)

	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("статус = %d, ожидался 422", recorder.Code)
	}
}

func TestShowPracticePreselectsTopic(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	planID := uuid.Must(uuid.NewV7())
	handler := newTestHandler(&fakeService{practiceData: PracticeStartData{
		Available: true,
		Choices: []PracticeChoice{
			{Value: "topic:" + topicID.String(), Label: "Тема: Дроби"},
			{Value: "plan:" + planID.String(), Label: "План: 16.11.2026 — Дроби"},
		},
	}})

	tests := []struct {
		name    string
		query   string
		wantVal string
	}{
		{name: "предвыбор темы", query: "?topic=" + topicID.String(), wantVal: "topic:" + topicID.String()},
		{name: "параметр плана не сломан", query: "?plan=" + planID.String(), wantVal: "plan:" + planID.String()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			context, recorder := testContext(http.MethodGet, "/app/practice"+tt.query, nil)
			withUser(context)

			handler.ShowPractice(context)

			if recorder.Code != http.StatusOK {
				t.Fatalf("статус = %d", recorder.Code)
			}
			body := recorder.Body.String()
			if !strings.Contains(body, `value="`+tt.wantVal+`" selected`) {
				t.Fatalf("выбор %q не предвыбран: %s", tt.wantVal, body)
			}
		})
	}
}
