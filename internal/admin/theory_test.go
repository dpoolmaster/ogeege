package admin

import (
	"context"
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

type theoryContent struct {
	ContentAdmin
	topic     *content.Topic
	prompt    *content.TheoryPrompt
	promptErr error
}

func (f *theoryContent) BuildTheoryPrompt(context.Context, uuid.UUID) (*content.TheoryPrompt, error) {
	if f.promptErr != nil {
		return nil, f.promptErr
	}
	if f.prompt == nil {
		return nil, content.ErrTheoryGenerationUnavailable
	}

	return f.prompt, nil
}

func (f *theoryContent) GetTopic(context.Context, uuid.UUID) (*content.Topic, error) {
	return f.topic, nil
}

type theoryGenerator struct {
	result     *ai.GenerateTextResult
	err        error
	prompt     string
	userID     uuid.UUID
	operations []string
}

func (g *theoryGenerator) GenerateText(_ context.Context, operation, prompt string, userID uuid.UUID) (*ai.GenerateTextResult, error) {
	g.operations = append(g.operations, operation)
	g.prompt = prompt
	g.userID = userID
	if g.err != nil {
		return nil, g.err
	}

	return g.result, nil
}

func TestTheoryGenerationRoleMatrix(t *testing.T) {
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
			contentAdmin := &theoryContent{
				topic:  &content.Topic{ID: topicID, NodeType: content.NodeTopic},
				prompt: &content.TheoryPrompt{PromptFile: "prompts/theory-generator.md", Text: "промпт"},
			}
			service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
			service.SetTextGenerator(&theoryGenerator{result: &ai.GenerateTextResult{Content: "теория"}})
			actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: tt.role}

			_, err := service.PrepareTheoryPrompt(context.Background(), actor, topicID)
			if tt.wantErr {
				if !errors.Is(err, ErrForbidden) {
					t.Fatalf("ожидалась ошибка доступа, получено %v", err)
				}
			} else if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}

			_, err = service.GenerateTheory(context.Background(), actor, topicID)
			if tt.wantErr {
				if !errors.Is(err, ErrForbidden) {
					t.Fatalf("ожидалась ошибка доступа, получено %v", err)
				}
			} else if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
		})
	}
}

func TestTheoryGenerationUnavailable(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	contentAdmin := &theoryContent{promptErr: content.ErrTheoryGenerationUnavailable}
	generator := &theoryGenerator{result: &ai.GenerateTextResult{Content: "теория"}}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	service.SetTextGenerator(generator)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	if _, err := service.PrepareTheoryPrompt(context.Background(), actor, topicID); !errors.Is(err, content.ErrTheoryGenerationUnavailable) {
		t.Fatalf("ошибка = %v, ожидалась ErrTheoryGenerationUnavailable", err)
	}
	if _, err := service.GenerateTheory(context.Background(), actor, topicID); !errors.Is(err, content.ErrTheoryGenerationUnavailable) {
		t.Fatalf("ошибка = %v, ожидалась ErrTheoryGenerationUnavailable", err)
	}
	if generator.prompt != "" {
		t.Fatal("при недоступном промпте модель не должна вызываться")
	}
}

func TestTheoryGenerationWritesAudit(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	contentAdmin := &theoryContent{
		topic:  &content.Topic{ID: topicID, NodeType: content.NodeSubtopic},
		prompt: &content.TheoryPrompt{PromptFile: "prompts/theory-generator.md", Text: "готовый промпт"},
	}
	repo := &fakeAuditRepo{}
	generator := &theoryGenerator{result: &ai.GenerateTextResult{Content: "теория", Model: "test-model"}}
	service := newAdminService(contentAdmin, newFakeUsers(), repo)
	service.SetTextGenerator(generator)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	if _, err := service.PrepareTheoryPrompt(context.Background(), actor, topicID); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if _, err := service.GenerateTheory(context.Background(), actor, topicID); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if generator.prompt != "готовый промпт" {
		t.Fatalf("промпт = %q", generator.prompt)
	}
	if generator.userID != actor.ID {
		t.Fatalf("userID = %s, ожидался %s", generator.userID, actor.ID)
	}
	if len(generator.operations) != 1 || generator.operations[0] != ai.TemplateGenerateTheory {
		t.Fatalf("операция = %v", generator.operations)
	}
	if len(repo.entries) != 2 {
		t.Fatalf("записей аудита = %d, ожидалось 2", len(repo.entries))
	}
	wantActions := []string{"prepare_theory_prompt", "generate_theory"}
	for index, want := range wantActions {
		entry := repo.entries[index]
		if entry.Action != want {
			t.Fatalf("действие %d = %q, ожидалось %q", index, entry.Action, want)
		}
		if entry.ActorID != actor.ID || entry.Entity != "topic" || entry.EntityID == nil || *entry.EntityID != topicID {
			t.Fatalf("запись аудита %d = %+v", index, entry)
		}
	}
	if !strings.Contains(string(repo.entries[0].After), `"prompt_file":"prompts/theory-generator.md"`) {
		t.Fatalf("в аудите подготовки нет файла промпта: %s", repo.entries[0].After)
	}
	if !strings.Contains(string(repo.entries[1].After), `"model":"test-model"`) {
		t.Fatalf("в аудите генерации нет модели: %s", repo.entries[1].After)
	}
}

func TestTheoryGenerationNormalizesLaTeX(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	contentAdmin := &theoryContent{
		topic:  &content.Topic{ID: topicID, NodeType: content.NodeSubtopic},
		prompt: &content.TheoryPrompt{PromptFile: "prompts/theory-generator.md", Text: "промпт"},
	}
	generator := &theoryGenerator{result: &ai.GenerateTextResult{
		Content: `Скидка 50%: $50%$, $$100% = 1$$ и уже $50\%$.`,
		Model:   "test-model",
	}}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	service.SetTextGenerator(generator)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	result, err := service.GenerateTheory(context.Background(), actor, topicID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	want := `Скидка 50%: $50\%$, $$100\% = 1$$ и уже $50\%$.`
	if result.Content != want {
		t.Fatalf("текст = %q, ожидалось %q", result.Content, want)
	}
	if generator.result.Content != `Скидка 50%: $50%$, $$100% = 1$$ и уже $50\%$.` {
		t.Fatalf("исходный ответ модели изменён: %q", generator.result.Content)
	}
}

type sequenceTheoryGenerator struct {
	responses  []ai.GenerateTextResult
	errs       []error
	prompts    []string
	userIDs    []uuid.UUID
	operations []string
}

func (g *sequenceTheoryGenerator) GenerateText(_ context.Context, operation, prompt string, userID uuid.UUID) (*ai.GenerateTextResult, error) {
	index := len(g.prompts)
	g.operations = append(g.operations, operation)
	g.prompts = append(g.prompts, prompt)
	g.userIDs = append(g.userIDs, userID)
	if index < len(g.errs) && g.errs[index] != nil {
		return nil, g.errs[index]
	}
	if index >= len(g.responses) {
		return nil, errors.New("неожиданный вызов модели")
	}
	result := g.responses[index]

	return &result, nil
}

func TestTheoryGenerationRetriesInvalidFormulas(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	contentAdmin := &theoryContent{
		topic:  &content.Topic{ID: topicID, NodeType: content.NodeSubtopic},
		prompt: &content.TheoryPrompt{PromptFile: "prompts/theory-generator.md", Text: "готовый промпт"},
	}
	repo := &fakeAuditRepo{}
	generator := &sequenceTheoryGenerator{responses: []ai.GenerateTextResult{
		{Content: "Найдите [x^2]", Model: "test-model"},
		{Content: "Найдите $x^2$", Model: "test-model"},
	}}
	service := newAdminService(contentAdmin, newFakeUsers(), repo)
	service.SetTextGenerator(generator)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	result, err := service.GenerateTheory(context.Background(), actor, topicID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if result.Content != "Найдите $x^2$" {
		t.Fatalf("текст = %q", result.Content)
	}
	if len(generator.prompts) != 2 {
		t.Fatalf("вызовов модели = %d, ожидалось 2", len(generator.prompts))
	}
	if generator.prompts[0] != "готовый промпт" {
		t.Fatalf("первый промпт = %q", generator.prompts[0])
	}
	for _, want := range []string{"готовый промпт", "квадратных скобках", "$...$"} {
		if !strings.Contains(generator.prompts[1], want) {
			t.Fatalf("в повторном промпте нет %q: %s", want, generator.prompts[1])
		}
	}
	for _, userID := range generator.userIDs {
		if userID != actor.ID {
			t.Fatalf("userID = %s, ожидался %s", userID, actor.ID)
		}
	}
	if len(repo.entries) != 2 {
		t.Fatalf("записей аудита = %d, ожидалось 2", len(repo.entries))
	}
	for index, entry := range repo.entries {
		if entry.Action != "generate_theory" || entry.Entity != "topic" ||
			entry.EntityID == nil || *entry.EntityID != topicID || entry.ActorID != actor.ID {
			t.Fatalf("запись аудита %d = %+v", index, entry)
		}
	}
}

func TestTheoryGenerationRejectsAfterSecondInvalidResponse(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	contentAdmin := &theoryContent{
		topic:  &content.Topic{ID: topicID, NodeType: content.NodeSubtopic},
		prompt: &content.TheoryPrompt{PromptFile: "prompts/theory-generator.md", Text: "промпт"},
	}
	repo := &fakeAuditRepo{}
	generator := &sequenceTheoryGenerator{responses: []ai.GenerateTextResult{
		{Content: `Найдите [x^2]`, Model: "test-model"},
		{Content: `Найдите [\frac{1}{2}]`, Model: "test-model"},
	}}
	service := newAdminService(contentAdmin, newFakeUsers(), repo)
	service.SetTextGenerator(generator)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	result, err := service.GenerateTheory(context.Background(), actor, topicID)
	if result != nil {
		t.Fatalf("при ошибке возвращён результат: %+v", result)
	}
	var validationErr *content.ValidationError
	if !errors.As(err, &validationErr) || validationErr.Field != "statement_md" {
		t.Fatalf("ошибка = %v, ожидалась ошибка валидации statement_md", err)
	}
	if !strings.Contains(validationErr.Message, "квадратных скобках") {
		t.Fatalf("сообщение ошибки = %q", validationErr.Message)
	}
	if len(generator.prompts) != 2 {
		t.Fatalf("вызовов модели = %d, ожидалось 2", len(generator.prompts))
	}
	if len(repo.entries) != 2 {
		t.Fatalf("записей аудита = %d, ожидалось 2", len(repo.entries))
	}
}

func TestTheoryGenerationDoesNotRetrySystemErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{name: "таймаут", err: ai.ErrTimeout},
		{name: "AI отключён", err: ai.ErrDisabled},
		{name: "бюджет исчерпан", err: ai.ErrBudgetExhausted},
		{name: "ошибка провайдера", err: errors.New("провайдер недоступен")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			topicID := uuid.Must(uuid.NewV7())
			contentAdmin := &theoryContent{
				topic:  &content.Topic{ID: topicID, NodeType: content.NodeSubtopic},
				prompt: &content.TheoryPrompt{PromptFile: "prompts/theory-generator.md", Text: "промпт"},
			}
			generator := &sequenceTheoryGenerator{errs: []error{tt.err}}
			service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
			service.SetTextGenerator(generator)
			actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

			_, err := service.GenerateTheory(context.Background(), actor, topicID)
			if !errors.Is(err, tt.err) {
				t.Fatalf("ошибка = %v, ожидалась %v", err, tt.err)
			}
			if len(generator.prompts) != 1 {
				t.Fatalf("вызовов модели = %d, автоповтор не должен выполняться", len(generator.prompts))
			}
		})
	}
}

func TestTheoryHandlerSuccess(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	topicID := uuid.Must(uuid.NewV7())
	contentAdmin := &theoryContent{
		topic:  &content.Topic{ID: topicID, NodeType: content.NodeSubtopic},
		prompt: &content.TheoryPrompt{PromptFile: "prompts/theory-generator.md", Text: "собранный промпт"},
	}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	service.SetTextGenerator(&theoryGenerator{result: &ai.GenerateTextResult{Content: "текст теории", Model: "test"}})
	router := newAdminRouter(methodist, contentAdmin, service)

	rec := perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/theory/prompt", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var promptResp struct {
		PromptFile string `json:"prompt_file"`
		Prompt     string `json:"prompt"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &promptResp); err != nil {
		t.Fatalf("разобрать ответ: %v", err)
	}
	if promptResp.PromptFile != "prompts/theory-generator.md" || promptResp.Prompt != "собранный промпт" {
		t.Fatalf("ответ = %+v", promptResp)
	}

	rec = perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/theory/generate", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var generateResp struct {
		Model  string `json:"model"`
		Answer string `json:"answer"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &generateResp); err != nil {
		t.Fatalf("разобрать ответ: %v", err)
	}
	if generateResp.Model != "test" || generateResp.Answer != "текст теории" {
		t.Fatalf("ответ = %+v", generateResp)
	}
}

func TestTheoryHandlerPromptUnavailableAndValidation(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	topicID := uuid.Must(uuid.NewV7())

	t.Run("нет файла промпта", func(t *testing.T) {
		contentAdmin := &theoryContent{promptErr: content.ErrTheoryGenerationUnavailable}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/theory/prompt", "")
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "generation_unavailable") {
			t.Fatalf("тело = %s", rec.Body.String())
		}
	})

	t.Run("не задан класс", func(t *testing.T) {
		contentAdmin := &theoryContent{promptErr: &content.ValidationError{Field: "target_grade", Message: "не задан целевой класс"}}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/theory/prompt", "")
		if rec.Code != http.StatusUnprocessableEntity {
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
		if envelope.Error.Fields["target_grade"] == "" {
			t.Fatalf("поле ошибки не указано: %s", rec.Body.String())
		}
	})
}

func TestTheoryHandlerAIErrors(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	topicID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "AI отключён", err: ai.ErrDisabled, want: http.StatusServiceUnavailable},
		{name: "AI не настроен", err: ai.ErrNotConfigured, want: http.StatusServiceUnavailable},
		{name: "бюджет исчерпан", err: ai.ErrBudgetExhausted, want: http.StatusTooManyRequests},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			contentAdmin := &theoryContent{
				topic:  &content.Topic{ID: topicID, NodeType: content.NodeTopic},
				prompt: &content.TheoryPrompt{PromptFile: "prompts/theory-generator.md", Text: "промпт"},
			}
			service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
			service.SetTextGenerator(&theoryGenerator{err: tt.err})
			router := newAdminRouter(methodist, contentAdmin, service)

			rec := perform(t, router, http.MethodPost, "/api/admin/topics/"+topicID.String()+"/theory/generate", "")
			if rec.Code != tt.want {
				t.Fatalf("статус = %d, ожидалось %d, тело = %s", rec.Code, tt.want, rec.Body.String())
			}
		})
	}
}

func TestExamTheoryFieldsRoundTrip(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}

	t.Run("сохранение полей", func(t *testing.T) {
		contentAdmin := &subtopicContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/exams",
			`{"code":"oge_math","title":"ОГЭ","subject":"math","theory_prompt_file":"prompts/theory-generator.md","target_grade":9}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if contentAdmin.created == nil || contentAdmin.created.TheoryPromptFile != "prompts/theory-generator.md" ||
			contentAdmin.created.TargetGrade == nil || *contentAdmin.created.TargetGrade != 9 {
			t.Fatalf("вход = %+v", contentAdmin.created)
		}
		var response struct {
			TheoryPromptFile string `json:"theory_prompt_file"`
			TargetGrade      *int   `json:"target_grade"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatalf("разобрать ответ: %v", err)
		}
		if response.TheoryPromptFile != "prompts/theory-generator.md" || response.TargetGrade == nil || *response.TargetGrade != 9 {
			t.Fatalf("ответ = %+v", response)
		}
	})

	t.Run("очистка полей", func(t *testing.T) {
		contentAdmin := &subtopicContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPatch, "/api/admin/exams/"+uuid.Must(uuid.NewV7()).String(),
			`{"code":"oge_math","title":"ОГЭ","subject":"math","theory_prompt_file":"","target_grade":null}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if contentAdmin.updated == nil || contentAdmin.updated.TheoryPromptFile != "" || contentAdmin.updated.TargetGrade != nil {
			t.Fatalf("вход = %+v", contentAdmin.updated)
		}
	})
}
