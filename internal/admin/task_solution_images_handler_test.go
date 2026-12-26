package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/auth"
	"oge-ege/internal/content"
)

func taskSolutionHandlerBody() string {
	return `{"exam_year_id":"` + uuid.Must(uuid.NewV7()).String() + `","kim_number_id":"` +
		uuid.Must(uuid.NewV7()).String() + `","topic_id":"` + uuid.Must(uuid.NewV7()).String() +
		`","difficulty":"medium","statement_md":"Условие с [рисунок 1]","answer_spec":{"kind":"extended"},"answer_display":"2","options":[]}`
}

func TestTaskSolutionHandlerImageErrorKeepsReferenceSolution(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist, Status: auth.StatusActive}
	key := "tasks/" + uuid.Must(uuid.NewV7()).String() + "/" + uuid.Must(uuid.NewV7()).String() + ".png"
	contentAdmin := &taskSolutionTestContent{contextData: &content.TaskSolutionContext{
		AnswerKind: "extended", StatementMD: "Условие с [рисунок 1]",
		Images: []content.TaskSolutionImage{taskSolutionMediaImage(1, key)},
	}}
	generator := &taskSolutionAIFake{}
	service, _ := newTaskSolutionService(contentAdmin, generator)
	store := newFakeSolutionStore()
	store.getErr = errors.New("storage failed")
	service.SetImageStore(store)
	router := newAdminRouter(methodist, contentAdmin, service)

	rec := perform(t, router, http.MethodPost, "/api/admin/tasks/solution", taskSolutionHandlerBody())
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"statement_md"`) || !strings.Contains(rec.Body.String(), "рисунок 1") {
		t.Fatalf("ответ без понятной ошибки изображения: %s", rec.Body.String())
	}
	if len(generator.inputs) != 0 {
		t.Fatal("AI не должен вызываться при ошибке изображения")
	}
	if contentAdmin.createCalls != 0 || contentAdmin.updateCalls != 0 {
		t.Fatal("задание не должно изменяться при ошибке")
	}
	if strings.Contains(rec.Body.String(), "reference_solution_md") || strings.Contains(rec.Body.String(), `"content"`) {
		t.Fatalf("при ошибке не должен возвращаться текст решения: %s", rec.Body.String())
	}
}

func TestTaskSolutionHandlerUnsupportedModel(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist, Status: auth.StatusActive}
	contentAdmin := &taskSolutionTestContent{}
	generator := &taskSolutionAIFake{errs: []error{ai.ErrImagesUnsupported}}
	service, _ := newTaskSolutionService(contentAdmin, generator)
	router := newAdminRouter(methodist, contentAdmin, service)

	rec := perform(t, router, http.MethodPost, "/api/admin/tasks/solution", taskSolutionHandlerBody())
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("разобрать ответ: %v", err)
	}
	if body.Error.Code != "images_unsupported" || !strings.Contains(body.Error.Message, "Поддерживает изображения") {
		t.Fatalf("ошибка = %+v", body.Error)
	}
	if contentAdmin.createCalls != 0 || contentAdmin.updateCalls != 0 {
		t.Fatal("задание не должно изменяться при ошибке модели")
	}
	if strings.Contains(rec.Body.String(), `"content"`) {
		t.Fatalf("решение не должно возвращаться: %s", rec.Body.String())
	}
}
