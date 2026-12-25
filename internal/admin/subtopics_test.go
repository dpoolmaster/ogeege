package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/auth"
	"oge-ege/internal/content"
)

// subtopicContent — тестовый контент-админ с поддержкой генерации подтем.
type subtopicContent struct {
	ContentAdmin
	topic      *content.Topic
	prompt     *content.SubtopicPrompt
	promptErr  error
	replaced   *content.SubtopicReplacement
	replaceErr error
	created    *content.ExamInput
	updated    *content.ExamInput
	rawAnswer  string
}

func (f *subtopicContent) GetTopic(_ context.Context, id uuid.UUID) (*content.Topic, error) {
	if f.topic == nil || f.topic.ID != id {
		return nil, content.ErrNotFound
	}

	return f.topic, nil
}

func (f *subtopicContent) BuildSubtopicPrompt(context.Context, uuid.UUID) (*content.SubtopicPrompt, error) {
	if f.promptErr != nil {
		return nil, f.promptErr
	}
	if f.prompt == nil {
		return nil, content.ErrSubtopicGenerationUnavailable
	}

	return f.prompt, nil
}

func (f *subtopicContent) ReplaceSubtopicsFromText(_ context.Context, _ uuid.UUID, raw string) (*content.SubtopicReplacement, error) {
	f.rawAnswer = raw
	if f.replaceErr != nil {
		return nil, f.replaceErr
	}
	if f.replaced == nil {
		return &content.SubtopicReplacement{Created: 2}, nil
	}

	return f.replaced, nil
}

func (f *subtopicContent) CreateExam(_ context.Context, in content.ExamInput) (*content.Exam, error) {
	f.created = &in

	return &content.Exam{
		ID: uuid.Must(uuid.NewV7()), Code: in.Code, Title: in.Title, Subject: in.Subject,
		SubtopicPromptFile: in.SubtopicPromptFile, TheoryPromptFile: in.TheoryPromptFile, TargetGrade: in.TargetGrade,
	}, nil
}

func (f *subtopicContent) UpdateExam(_ context.Context, id uuid.UUID, in content.ExamInput) (*content.Exam, error) {
	f.updated = &in

	return &content.Exam{
		ID: id, Code: in.Code, Title: in.Title, Subject: in.Subject,
		SubtopicPromptFile: in.SubtopicPromptFile, TheoryPromptFile: in.TheoryPromptFile, TargetGrade: in.TargetGrade,
	}, nil
}

func (f *subtopicContent) GetExam(_ context.Context, id uuid.UUID) (*content.Exam, error) {
	return &content.Exam{ID: id, Code: "oge_math", Title: "ОГЭ", Subject: "math"}, nil
}

// fakeGenerator — фиктивная генерация текста.
type fakeGenerator struct {
	result     *ai.GenerateTextResult
	err        error
	prompt     string
	operations []string
}

func (f *fakeGenerator) GenerateText(_ context.Context, operation, prompt string, _ uuid.UUID) (*ai.GenerateTextResult, error) {
	f.operations = append(f.operations, operation)
	f.prompt = prompt
	if f.err != nil {
		return nil, f.err
	}

	return f.result, nil
}

func TestSubtopicGenerationRoleMatrix(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	roles := []struct {
		name    string
		role    auth.Role
		wantErr bool
	}{
		{name: "методист", role: auth.RoleMethodist},
		{name: "администратор", role: auth.RoleAdmin},
		{name: "ученик", role: auth.RoleStudent, wantErr: true},
		{name: "родитель", role: auth.RoleParent, wantErr: true},
	}

	for _, tt := range roles {
		t.Run(tt.name, func(t *testing.T) {
			contentAdmin := &subtopicContent{
				topic:  &content.Topic{ID: topicID, NodeType: content.NodeTopic},
				prompt: &content.SubtopicPrompt{PromptFile: "prompts/x.md", Text: "промпт"},
			}
			service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
			service.SetTextGenerator(&fakeGenerator{result: &ai.GenerateTextResult{Content: "[]"}})
			actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: tt.role}

			_, err := service.PrepareSubtopicPrompt(context.Background(), actor, topicID)
			if tt.wantErr {
				if !errors.Is(err, ErrForbidden) {
					t.Fatalf("ожидалась ошибка доступа, получено %v", err)
				}

				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
		})
	}
}

func TestSubtopicGenerationWritesAudit(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	contentAdmin := &subtopicContent{
		topic:  &content.Topic{ID: topicID, NodeType: content.NodeTopic},
		prompt: &content.SubtopicPrompt{PromptFile: "prompts/x.md", Text: "промпт"},
	}
	repo := &fakeAuditRepo{}
	service := newAdminService(contentAdmin, newFakeUsers(), repo)
	service.SetTextGenerator(&fakeGenerator{result: &ai.GenerateTextResult{Content: "[{}]", Model: "test"}})
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	if _, err := service.PrepareSubtopicPrompt(context.Background(), actor, topicID); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if _, err := service.GenerateSubtopics(context.Background(), actor, topicID); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if _, err := service.ApplySubtopics(context.Background(), actor, topicID, `[{"code":"a","title":"A","order_index":1}]`); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(repo.entries) != 3 {
		t.Fatalf("записей аудита = %d, ожидалось 3", len(repo.entries))
	}
	wantActions := []string{"prepare_subtopics_prompt", "generate_subtopics", "replace_subtopics"}
	for index, want := range wantActions {
		if repo.entries[index].Action != want {
			t.Fatalf("действие %d = %q, ожидалось %q", index, repo.entries[index].Action, want)
		}
	}
}

func TestSubtopicGenerationPassesPromptToGenerator(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	contentAdmin := &subtopicContent{
		topic:  &content.Topic{ID: topicID, NodeType: content.NodeTopic},
		prompt: &content.SubtopicPrompt{PromptFile: "prompts/x.md", Text: "готовый промпт"},
	}
	generator := &fakeGenerator{result: &ai.GenerateTextResult{Content: "[]"}}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	service.SetTextGenerator(generator)

	if _, err := service.GenerateSubtopics(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, topicID); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if generator.prompt != "готовый промпт" {
		t.Fatalf("промпт = %q", generator.prompt)
	}
	if len(generator.operations) != 1 || generator.operations[0] != ai.TemplateGenerateSubtopics {
		t.Fatalf("операция = %v", generator.operations)
	}
}

func TestSubtopicGenerationDisabled(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	service := newAdminService(&subtopicContent{topic: &content.Topic{ID: topicID}}, newFakeUsers(), &fakeAuditRepo{})

	_, err := service.GenerateSubtopics(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, topicID)
	if err == nil {
		t.Fatal("ожидалась ошибка: генерация не настроена")
	}
}

func TestSubtopicHandlerSuccess(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	topicID := uuid.Must(uuid.NewV7())
	contentAdmin := &subtopicContent{
		topic:    &content.Topic{ID: topicID, NodeType: content.NodeTopic},
		prompt:   &content.SubtopicPrompt{PromptFile: "prompts/x.md", Text: "промпт"},
		replaced: &content.SubtopicReplacement{Created: 3, ReleasedKimLinks: 2, ReleasedKesLinks: 1},
	}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	service.SetTextGenerator(&fakeGenerator{result: &ai.GenerateTextResult{Content: "[]", Model: "test"}})
	router := newAdminRouter(methodist, contentAdmin, service)

	rec := perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/subtopics/prompt", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}

	rec = perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/subtopics/generate", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}

	rec = perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/subtopics/apply", `{"answer":"[{\"code\":\"a\"}]"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	if contentAdmin.rawAnswer == "" {
		t.Fatal("ответ не передан в сервис")
	}
}

func TestSubtopicHandlerValidation(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	topicID := uuid.Must(uuid.NewV7())
	contentAdmin := &subtopicContent{topic: &content.Topic{ID: topicID, NodeType: content.NodeTopic}}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	service.SetTextGenerator(&fakeGenerator{result: &ai.GenerateTextResult{Content: "[]"}})
	router := newAdminRouter(methodist, contentAdmin, service)

	rec := perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/subtopics/apply", `{"answer":"   "}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
}

func TestSubtopicHandlerPromptUnavailable(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	topicID := uuid.Must(uuid.NewV7())
	contentAdmin := &subtopicContent{
		topic:     &content.Topic{ID: topicID, NodeType: content.NodeTopic},
		promptErr: content.ErrSubtopicGenerationUnavailable,
	}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	router := newAdminRouter(methodist, contentAdmin, service)

	rec := perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/subtopics/prompt", "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
}

func TestSubtopicHandlerConflict(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	topicID := uuid.Must(uuid.NewV7())
	contentAdmin := &subtopicContent{
		topic: &content.Topic{ID: topicID, NodeType: content.NodeTopic},
		replaceErr: &content.DeleteConflictError{
			Message: "Нельзя заменить подтемы: есть связанные данные",
			Related: []content.RelatedObject{{Kind: content.RelatedTasks, Filter: "topic_id", ID: topicID, Count: 1}},
		},
	}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	router := newAdminRouter(methodist, contentAdmin, service)

	rec := perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/subtopics/apply", `{"answer":"[{}]"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
}

func TestSubtopicHandlerCodeConflict(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	topicID := uuid.Must(uuid.NewV7())
	contentAdmin := &subtopicContent{
		topic: &content.Topic{ID: topicID, NodeType: content.NodeTopic},
		replaceErr: &content.CodeConflictError{
			Field:   "items[0].code",
			Message: `код "1.2" уже занят другой темой трека`,
		},
	}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	router := newAdminRouter(methodist, contentAdmin, service)

	rec := perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/subtopics/apply", `{"answer":"[{}]"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}

	var envelope struct {
		Error struct {
			Code   string            `json:"code"`
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("разобрать ответ: %v", err)
	}
	if envelope.Error.Code != "conflict" {
		t.Fatalf("код ошибки = %q", envelope.Error.Code)
	}
	if envelope.Error.Fields["items[0].code"] == "" {
		t.Fatalf("поле ошибки не указано: %s", rec.Body.String())
	}
}

func TestSubtopicHandlerAIErrors(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	topicID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "AI отключён", err: ai.ErrDisabled, want: http.StatusServiceUnavailable},
		{name: "бюджет исчерпан", err: ai.ErrBudgetExhausted, want: http.StatusTooManyRequests},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			contentAdmin := &subtopicContent{
				topic:  &content.Topic{ID: topicID, NodeType: content.NodeTopic},
				prompt: &content.SubtopicPrompt{PromptFile: "prompts/x.md", Text: "промпт"},
			}
			service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
			service.SetTextGenerator(&fakeGenerator{err: tt.err})
			router := newAdminRouter(methodist, contentAdmin, service)

			rec := perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/subtopics/generate", "")
			if rec.Code != tt.want {
				t.Fatalf("статус = %d, ожидалось %d, тело = %s", rec.Code, tt.want, rec.Body.String())
			}
		})
	}
}

func TestExamPromptFileRoundTrip(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}

	t.Run("сохранение пути", func(t *testing.T) {
		contentAdmin := &subtopicContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/exams",
			`{"code":"oge_math","title":"ОГЭ","subject":"math","subtopic_prompt_file":"prompts/themes-oge-math-rubriks-generator.md"}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if contentAdmin.created == nil || contentAdmin.created.SubtopicPromptFile != "prompts/themes-oge-math-rubriks-generator.md" {
			t.Fatalf("вход = %+v", contentAdmin.created)
		}
	})

	t.Run("очистка пути", func(t *testing.T) {
		contentAdmin := &subtopicContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPatch, "/api/admin/exams/"+uuid.Must(uuid.NewV7()).String(),
			`{"code":"oge_math","title":"ОГЭ","subject":"math","subtopic_prompt_file":""}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if contentAdmin.updated == nil || contentAdmin.updated.SubtopicPromptFile != "" {
			t.Fatalf("вход = %+v", contentAdmin.updated)
		}
	})
}

func TestTopicExtendedFieldsHandler(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	examID := uuid.Must(uuid.NewV7())
	contentAdmin := &topicCaptureContent{}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	router := newAdminRouter(methodist, contentAdmin, service)

	rec := perform(t, router, http.MethodPost, "/api/admin/topics",
		`{"exam_id":"`+examID.String()+`","code":"a","title":"Тема","order_index":1,"target_grade":9,"recommended_grades":[5,9],"content":{"concepts":["a"]}}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	if contentAdmin.created == nil {
		t.Fatal("вход не передан в сервис")
	}
	if contentAdmin.created.TargetGrade == nil || *contentAdmin.created.TargetGrade != 9 {
		t.Fatalf("target_grade = %v", contentAdmin.created.TargetGrade)
	}
	if len(contentAdmin.created.RecommendedGrades) != 2 {
		t.Fatalf("recommended_grades = %v", contentAdmin.created.RecommendedGrades)
	}
	if len(contentAdmin.created.Content) == 0 {
		t.Fatal("content не передан")
	}
}

// topicCaptureContent запоминает вход создания темы и отдаёт расширенные поля.
type topicCaptureContent struct {
	ContentAdmin
	created  *content.TopicInput
	response *content.Topic
}

func (f *topicCaptureContent) CreateTopic(_ context.Context, in content.TopicInput) (*content.Topic, error) {
	f.created = &in
	topic := content.Topic{
		ID: uuid.Must(uuid.NewV7()), ExamID: in.ExamID, Code: in.Code, Title: in.Title,
		OrderIndex: in.OrderIndex, NodeType: content.NodeTopic, TargetGrade: in.TargetGrade,
		RecommendedGrades: in.RecommendedGrades, Content: in.Content,
	}

	return &topic, nil
}

func (f *topicCaptureContent) GetTopic(_ context.Context, _ uuid.UUID) (*content.Topic, error) {
	return f.response, nil
}
