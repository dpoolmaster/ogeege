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

type taskSolutionTestContent struct {
	ContentAdmin
	contextData  *content.TaskSolutionContext
	contextErr   error
	contextInput content.TaskSolutionInput
	contextCalls int
	createCalls  int
	updateCalls  int
}

func (f *taskSolutionTestContent) BuildTaskSolutionContext(_ context.Context, in content.TaskSolutionInput) (*content.TaskSolutionContext, error) {
	f.contextCalls++
	f.contextInput = in
	if f.contextErr != nil {
		return nil, f.contextErr
	}
	if f.contextData != nil {
		copied := *f.contextData
		return &copied, nil
	}
	return &content.TaskSolutionContext{
		ExamSubject: "math", AnswerType: "extended", AnswerKind: "extended",
		TrackTitle: "ОГЭ математика", SubjectTitle: "Математика", ExamYear: "2025/2026",
		Grade: "9", TopicPath: "Алгебра > Уравнения", KimNumber: 19, KimTitle: "Задание 19",
		KimDescription: "Проверяет квадратные уравнения",
		KimPart:        2, KimAnswerType: "развёрнутый ответ", Difficulty: "среднее",
		StatementMD: in.StatementMD, Options: []string{"Первый вариант", "Второй вариант"},
		AnswerDisplay: in.AnswerDisplay, AnswerRules: "Тип проверки: развёрнутый ответ.",
	}, nil
}

func (f *taskSolutionTestContent) CreateTask(_ context.Context, _ content.TaskInput) (*content.Task, error) {
	f.createCalls++
	return &content.Task{ID: uuid.Must(uuid.NewV7())}, nil
}

func (f *taskSolutionTestContent) UpdateTask(_ context.Context, _ uuid.UUID, _ content.TaskInput, _ *content.TaskChangeActor) (*content.Task, error) {
	f.updateCalls++
	return &content.Task{ID: uuid.Must(uuid.NewV7())}, nil
}

type taskSolutionAIFake struct {
	inputs  []ai.GenerateTaskSolutionInput
	results []*ai.GenerateTaskSolutionResult
	errs    []error
}

func (f *taskSolutionAIFake) GenerateTaskSolution(_ context.Context, in ai.GenerateTaskSolutionInput) (*ai.GenerateTaskSolutionResult, error) {
	f.inputs = append(f.inputs, in)
	index := len(f.inputs) - 1
	if index < len(f.errs) && f.errs[index] != nil {
		return nil, f.errs[index]
	}
	if index < len(f.results) && f.results[index] != nil {
		return f.results[index], nil
	}
	if len(f.results) > 0 && f.results[len(f.results)-1] != nil {
		return f.results[len(f.results)-1], nil
	}
	return &ai.GenerateTaskSolutionResult{Answer: "2; 3", Content: "Готовое решение", Model: "test-model"}, nil
}

func taskSolutionFormFixture() TaskSolutionFormInput {
	topicID := uuid.Must(uuid.NewV7())
	return TaskSolutionFormInput{
		ExamYearID:    uuid.Must(uuid.NewV7()),
		KimNumberID:   uuid.Must(uuid.NewV7()),
		TopicID:       &topicID,
		Difficulty:    content.DifficultyMedium,
		StatementMD:   "Решите уравнение $x^2 - 5x + 6 = 0$.",
		AnswerSpec:    json.RawMessage(`{"kind":"extended"}`),
		AnswerDisplay: "2; 3",
	}
}

func newTaskSolutionService(contentAdmin ContentAdmin, generator TaskSolutionGenerator) (*Service, *fakeAuditRepo) {
	repo := &fakeAuditRepo{}
	service := newAdminService(contentAdmin, newFakeUsers(), repo)
	if generator != nil {
		service.SetTaskSolutionGenerator(generator)
	}
	return service, repo
}

func TestGenerateTaskSolutionAllowsMissingAnswerRules(t *testing.T) {
	contentAdmin := &taskSolutionTestContent{contextData: &content.TaskSolutionContext{
		ExamSubject: "math", AnswerType: "short", AnswerKind: "",
		TrackTitle: "ОГЭ математика", SubjectTitle: "Математика",
		AnswerRules: "Правила проверки ответа не заданы — определи правильный итоговый ответ самостоятельно.",
	}}
	generator := &taskSolutionAIFake{}
	service, repo := newTaskSolutionService(contentAdmin, generator)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist, IP: "127.0.0.1"}
	input := taskSolutionFormFixture()
	input.AnswerSpec = json.RawMessage(`{}`)
	input.AnswerDisplay = ""

	result, err := service.GenerateTaskSolution(context.Background(), actor, input)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if result == nil || result.Answer == "" || result.Content == "" {
		t.Fatalf("результат = %+v", result)
	}
	if len(generator.inputs) != 1 || contentAdmin.contextCalls != 1 {
		t.Fatalf("вызовов AI = %d, content = %d", len(generator.inputs), contentAdmin.contextCalls)
	}
	if string(contentAdmin.contextInput.AnswerSpec) != `{}` {
		t.Fatalf("answer_spec в контексте = %s", contentAdmin.contextInput.AnswerSpec)
	}
	if len(repo.entries) != 1 || !strings.Contains(string(repo.entries[0].After), `"success":true`) {
		t.Fatalf("аудит = %+v", repo.entries)
	}
}

func TestGenerateTaskSolutionSuccessAndAudit(t *testing.T) {
	contentAdmin := &taskSolutionTestContent{}
	templateID := uuid.Must(uuid.NewV7())
	generator := &taskSolutionAIFake{results: []*ai.GenerateTaskSolutionResult{{
		Answer: "2; 3", Content: "Шаг 1. $50%$ ответ: 2; 3.", Model: "test-model", TemplateID: templateID, TemplateVersion: 4,
	}}}
	service, repo := newTaskSolutionService(contentAdmin, generator)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist, IP: "127.0.0.1"}
	input := taskSolutionFormFixture()

	result, err := service.GenerateTaskSolution(context.Background(), actor, input)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if result.Answer != "2; 3" || result.Content != "Шаг 1. $50\\%$ ответ: 2; 3." || result.Model != "test-model" ||
		result.TemplateID != templateID || result.TemplateVersion != 4 {
		t.Fatalf("результат = %+v", result)
	}
	if len(generator.inputs) != 1 {
		t.Fatalf("вызовов AI = %d", len(generator.inputs))
	}
	aiInput := generator.inputs[0]
	if aiInput.UserID != actor.ID || aiInput.Subject != "math" || aiInput.AnswerKind != "extended" ||
		aiInput.SubjectTitle != "Математика" || aiInput.TrackTitle != "ОГЭ математика" ||
		aiInput.TopicPath != "Алгебра > Уравнения" || aiInput.AnswerRules == "" ||
		aiInput.KimDescription != "Проверяет квадратные уравнения" {
		t.Fatalf("вход AI = %+v", aiInput)
	}
	if contentAdmin.contextInput.ExamYearID != input.ExamYearID ||
		contentAdmin.contextInput.KimNumberID != input.KimNumberID ||
		contentAdmin.contextInput.StatementMD != input.StatementMD {
		t.Fatalf("вход content = %+v", contentAdmin.contextInput)
	}

	if len(repo.entries) != 1 {
		t.Fatalf("записей аудита = %d", len(repo.entries))
	}
	entry := repo.entries[0]
	if entry.ActorID != actor.ID || entry.Action != "generate_task_solution" || entry.Entity != "task" {
		t.Fatalf("аудит = %+v", entry)
	}
	for _, want := range []string{
		`"success":true`, `"model":"test-model"`, `"template_id":"` + templateID.String() + `"`,
		`"template_version":4`, `"answer_kind":"extended"`, `"difficulty":"medium"`,
	} {
		if !strings.Contains(string(entry.After), want) {
			t.Fatalf("в аудите нет %s: %s", want, entry.After)
		}
	}
}

func TestGenerateTaskSolutionRetriesInvalidFormulasOnce(t *testing.T) {
	contentAdmin := &taskSolutionTestContent{}
	generator := &taskSolutionAIFake{results: []*ai.GenerateTaskSolutionResult{
		{Answer: "2", Content: "Плохая формула $x^{2$", Model: "test-model", TemplateID: uuid.Must(uuid.NewV7()), TemplateVersion: 1},
		{Answer: "3", Content: "Исправлено: $x^2$.", Model: "test-model-2", TemplateID: uuid.Must(uuid.NewV7()), TemplateVersion: 2},
	}}
	service, repo := newTaskSolutionService(contentAdmin, generator)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	result, err := service.GenerateTaskSolution(context.Background(), actor, taskSolutionFormFixture())
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(generator.inputs) != 2 {
		t.Fatalf("вызовов AI = %d, ожидалось 2", len(generator.inputs))
	}
	if generator.inputs[1].Correction == "" || !strings.Contains(generator.inputs[1].Correction, "скобк") {
		t.Fatalf("коррекция автоповтора = %q", generator.inputs[1].Correction)
	}
	if result.Answer != "3" || result.Content != "Исправлено: $x^2$." || result.Model != "test-model-2" || result.TemplateVersion != 2 {
		t.Fatalf("результат = %+v", result)
	}
	if len(repo.entries) != 1 || !strings.Contains(string(repo.entries[0].After), `"retries":1`) ||
		!strings.Contains(string(repo.entries[0].After), `"success":true`) {
		t.Fatalf("аудит = %+v", repo.entries)
	}
}

func TestGenerateTaskSolutionReturnsValidationErrorAfterRetry(t *testing.T) {
	contentAdmin := &taskSolutionTestContent{}
	generator := &taskSolutionAIFake{results: []*ai.GenerateTaskSolutionResult{
		{Content: "Плохая формула $x^{2$", Model: "test-model"},
		{Content: "Снова плохая формула $y^{3$", Model: "test-model"},
	}}
	service, repo := newTaskSolutionService(contentAdmin, generator)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	_, err := service.GenerateTaskSolution(context.Background(), actor, taskSolutionFormFixture())
	var validation *content.ValidationError
	if !errors.As(err, &validation) || validation.Field != "reference_solution_md" {
		t.Fatalf("ошибка = %v, ожидалось ValidationError reference_solution_md", err)
	}
	if len(generator.inputs) != 2 {
		t.Fatalf("вызовов AI = %d, ожидалось 2", len(generator.inputs))
	}
	if len(repo.entries) != 1 || !strings.Contains(string(repo.entries[0].After), `"success":false`) ||
		!strings.Contains(string(repo.entries[0].After), `"retries":1`) {
		t.Fatalf("аудит = %+v", repo.entries)
	}
}

func TestGenerateTaskSolutionDoesNotRetrySystemError(t *testing.T) {
	contentAdmin := &taskSolutionTestContent{}
	generator := &taskSolutionAIFake{errs: []error{ai.ErrTimeout}}
	service, repo := newTaskSolutionService(contentAdmin, generator)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	_, err := service.GenerateTaskSolution(context.Background(), actor, taskSolutionFormFixture())
	if !errors.Is(err, ai.ErrTimeout) {
		t.Fatalf("ошибка = %v, ожидалась ErrTimeout", err)
	}
	if len(generator.inputs) != 1 {
		t.Fatalf("вызовов AI = %d, системная ошибка не должна повторяться", len(generator.inputs))
	}
	if len(repo.entries) != 1 || !strings.Contains(string(repo.entries[0].After), `"success":false`) ||
		strings.Contains(string(repo.entries[0].After), `"retries":1`) {
		t.Fatalf("аудит = %+v", repo.entries)
	}
}

func TestGenerateTaskSolutionContentErrorAudited(t *testing.T) {
	contentAdmin := &taskSolutionTestContent{contextErr: &content.ValidationError{Field: "answer_spec", Message: "некорректные правила"}}
	generator := &taskSolutionAIFake{}
	service, repo := newTaskSolutionService(contentAdmin, generator)
	_, err := service.GenerateTaskSolution(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, taskSolutionFormFixture())
	if err == nil {
		t.Fatal("ожидалась ошибка валидации")
	}
	if len(generator.inputs) != 0 {
		t.Fatal("AI не должен вызываться при ошибке данных")
	}
	if len(repo.entries) != 1 || !strings.Contains(string(repo.entries[0].After), `"success":false`) {
		t.Fatalf("аудит = %+v", repo.entries)
	}
}

func TestTaskSolutionHandlerSuccessAndNoTaskChanges(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist, Status: auth.StatusActive}
	contentAdmin := &taskSolutionTestContent{}
	generator := &taskSolutionAIFake{results: []*ai.GenerateTaskSolutionResult{{Answer: "2", Content: "Готовое решение", Model: "test-model"}}}
	service, _ := newTaskSolutionService(contentAdmin, generator)
	router := newAdminRouter(methodist, contentAdmin, service)

	examYearID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	body := `{"exam_year_id":"` + examYearID.String() + `","kim_number_id":"` + kimID.String() +
		`","topic_id":"` + topicID.String() + `","difficulty":"medium","statement_md":"Условие",` +
		`"answer_spec":{"kind":"extended"},"answer_display":"2","options":[]}`
	rec := perform(t, router, http.MethodPost, "/api/admin/tasks/solution", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var response taskSolutionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("разобрать ответ: %v", err)
	}
	if response.Answer != "2" || response.Content != "Готовое решение" || response.Model != "test-model" {
		t.Fatalf("ответ = %+v", response)
	}
	if contentAdmin.createCalls != 0 || contentAdmin.updateCalls != 0 {
		t.Fatalf("задание изменено: create=%d update=%d", contentAdmin.createCalls, contentAdmin.updateCalls)
	}
	if contentAdmin.contextInput.ExamYearID != examYearID || contentAdmin.contextInput.KimNumberID != kimID ||
		contentAdmin.contextInput.TopicID == nil || *contentAdmin.contextInput.TopicID != topicID ||
		contentAdmin.contextInput.StatementMD != "Условие" {
		t.Fatalf("данные формы не переданы: %+v", contentAdmin.contextInput)
	}
}

func TestTaskSolutionHandlerValidationErrors(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist, Status: auth.StatusActive}
	valid := `{"exam_year_id":"` + uuid.Must(uuid.NewV7()).String() + `","kim_number_id":"` +
		uuid.Must(uuid.NewV7()).String() + `","topic_id":"` + uuid.Must(uuid.NewV7()).String() +
		`","difficulty":"medium","statement_md":"Условие","answer_spec":{"kind":"extended"}}`

	tests := []struct {
		name  string
		body  string
		field string
	}{
		{name: "некорректный год", body: `{"exam_year_id":"bad","kim_number_id":"` + uuid.Must(uuid.NewV7()).String() + `","topic_id":"` + uuid.Must(uuid.NewV7()).String() + `","statement_md":"Условие","answer_spec":{"kind":"extended"}}`, field: "exam_year_id"},
		{name: "нет КИМ", body: `{"exam_year_id":"` + uuid.Must(uuid.NewV7()).String() + `","topic_id":"` + uuid.Must(uuid.NewV7()).String() + `","statement_md":"Условие","answer_spec":{"kind":"extended"}}`, field: "kim_number_id"},
		{name: "нет темы", body: `{"exam_year_id":"` + uuid.Must(uuid.NewV7()).String() + `","kim_number_id":"` + uuid.Must(uuid.NewV7()).String() + `","statement_md":"Условие","answer_spec":{"kind":"extended"}}`, field: "topic_id"},
		{name: "нет условия", body: `{"exam_year_id":"` + uuid.Must(uuid.NewV7()).String() + `","kim_number_id":"` + uuid.Must(uuid.NewV7()).String() + `","topic_id":"` + uuid.Must(uuid.NewV7()).String() + `","statement_md":"  ","answer_spec":{"kind":"extended"}}`, field: "statement_md"},
		{name: "ошибка правил от content", body: valid, field: "answer_spec"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			contentAdmin := &taskSolutionTestContent{}
			if tt.name == "ошибка правил от content" {
				contentAdmin.contextErr = &content.ValidationError{Field: "answer_spec", Message: "некорректные правила"}
			}
			generator := &taskSolutionAIFake{}
			service, _ := newTaskSolutionService(contentAdmin, generator)
			router := newAdminRouter(methodist, contentAdmin, service)
			rec := perform(t, router, http.MethodPost, "/api/admin/tasks/solution", tt.body)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), tt.field) {
				t.Fatalf("в ответе нет поля %q: %s", tt.field, rec.Body.String())
			}
			if contentAdmin.createCalls != 0 || contentAdmin.updateCalls != 0 {
				t.Fatal("при ошибке задание не должно изменяться")
			}
		})
	}
}

func TestTaskSolutionHandlerAccess(t *testing.T) {
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleStudent, Status: auth.StatusActive}
	contentAdmin := &taskSolutionTestContent{}
	generator := &taskSolutionAIFake{}
	service, _ := newTaskSolutionService(contentAdmin, generator)
	router := newAdminRouter(student, contentAdmin, service)
	body := `{"exam_year_id":"` + uuid.Must(uuid.NewV7()).String() + `","kim_number_id":"` +
		uuid.Must(uuid.NewV7()).String() + `","topic_id":"` + uuid.Must(uuid.NewV7()).String() +
		`","difficulty":"medium","statement_md":"Условие","answer_spec":{"kind":"extended"}}`
	rec := perform(t, router, http.MethodPost, "/api/admin/tasks/solution", body)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	if len(generator.inputs) != 0 || contentAdmin.contextCalls != 0 ||
		contentAdmin.createCalls != 0 || contentAdmin.updateCalls != 0 {
		t.Fatal("при отказе доступа не должно быть вызовов и изменений")
	}
}

func TestGenerateTaskSolutionIllustrationSuccessAndAudit(t *testing.T) {
	contentAdmin := &taskSolutionTestContent{}
	service, repo := newTaskSolutionService(contentAdmin, nil)
	drawingID := uuid.Must(uuid.NewV7())
	drawingURL := "/drawings/" + drawingID.String() + ".svg"
	generator := &illustrationGeneratorFake{result: &IllustrationResult{DrawingID: drawingID, URL: drawingURL}}
	service.SetIllustrationGenerator(generator)
	service.SetDrawingLibrary(newIllustrationLibraryFake())
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	result, err := service.GenerateTaskSolutionIllustration(context.Background(), actor, TaskSolutionIllustrationInput{
		Kind: "geometry", Caption: "Высота [CH]", Brief: "Треугольник ABC и высота CH.",
	}, nil)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if result.DrawingID != drawingID || result.URL != drawingURL || result.Kind != "geometry" || result.Caption != "Высота [CH]" {
		t.Fatalf("результат = %+v", result)
	}
	if generator.calls != 1 || generator.input != (IllustrationInput{
		Kind: "geometry", Caption: "Высота [CH]", Brief: "Треугольник ABC и высота CH.", Source: IllustrationSourceTask,
	}) {
		t.Fatalf("запрос генерации = %+v", generator.input)
	}
	if generator.userID != actor.ID {
		t.Fatal("неверный автор запроса")
	}
	if len(repo.entries) != 1 {
		t.Fatalf("записей аудита = %d", len(repo.entries))
	}
	entry := repo.entries[0]
	if entry.ActorID != actor.ID || entry.Action != "generate_task_solution_illustration" || entry.Entity != "task" {
		t.Fatalf("аудит = %+v", entry)
	}
	for _, want := range []string{`"success":true`, `"kind":"geometry"`, `"drawing_id":"` + drawingID.String() + `"`} {
		if !strings.Contains(string(entry.After), want) {
			t.Fatalf("в аудите нет %s: %s", want, entry.After)
		}
	}
}

func TestGenerateTaskSolutionIllustrationReplacementAndErrors(t *testing.T) {
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	t.Run("замена удаляет предыдущий рисунок", func(t *testing.T) {
		service, repo := newTaskSolutionService(&taskSolutionTestContent{}, nil)
		generator := &illustrationGeneratorFake{}
		library := newIllustrationLibraryFake()
		service.SetIllustrationGenerator(generator)
		service.SetDrawingLibrary(library)
		previousID := uuid.Must(uuid.NewV7())

		if _, err := service.GenerateTaskSolutionIllustration(context.Background(), actor, TaskSolutionIllustrationInput{
			Kind: "chart", Caption: "Диаграмма", Brief: "Столбцы",
		}, &previousID); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(library.deleteCalls) != 1 || library.deleteCalls[0] != previousID {
			t.Fatalf("удаления = %+v", library.deleteCalls)
		}
		if len(repo.entries) != 1 || !strings.Contains(string(repo.entries[0].After), `"replaced_drawing_id":"`+previousID.String()+`"`) {
			t.Fatalf("аудит = %+v", repo.entries)
		}
	})

	t.Run("ошибка удаления не отменяет генерацию", func(t *testing.T) {
		service, _ := newTaskSolutionService(&taskSolutionTestContent{}, nil)
		library := newIllustrationLibraryFake()
		library.deleteErr = errors.New("рисунок используется")
		service.SetIllustrationGenerator(&illustrationGeneratorFake{})
		service.SetDrawingLibrary(library)
		previousID := uuid.Must(uuid.NewV7())
		if _, err := service.GenerateTaskSolutionIllustration(context.Background(), actor, TaskSolutionIllustrationInput{
			Kind: "chart", Caption: "Диаграмма", Brief: "Столбцы",
		}, &previousID); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(library.deleteCalls) != 1 {
			t.Fatalf("удаления = %+v", library.deleteCalls)
		}
	})

	t.Run("ошибка генерации", func(t *testing.T) {
		service, repo := newTaskSolutionService(&taskSolutionTestContent{}, nil)
		service.SetIllustrationGenerator(&illustrationGeneratorFake{err: ErrIllustrationFailed})
		service.SetDrawingLibrary(newIllustrationLibraryFake())
		_, err := service.GenerateTaskSolutionIllustration(context.Background(), actor, TaskSolutionIllustrationInput{
			Kind: "geometry", Caption: "Чертёж", Brief: "Описание",
		}, nil)
		if !errors.Is(err, ErrIllustrationFailed) {
			t.Fatalf("ошибка = %v", err)
		}
		if len(repo.entries) != 1 || !strings.Contains(string(repo.entries[0].After), `"success":false`) {
			t.Fatalf("аудит = %+v", repo.entries)
		}
	})

	t.Run("неполные поля маркера", func(t *testing.T) {
		service, _ := newTaskSolutionService(&taskSolutionTestContent{}, nil)
		service.SetIllustrationGenerator(&illustrationGeneratorFake{})
		_, err := service.GenerateTaskSolutionIllustration(context.Background(), actor, TaskSolutionIllustrationInput{
			Kind: "geometry", Caption: "Чертёж", Brief: " ",
		}, nil)
		var validation *content.ValidationError
		if !errors.As(err, &validation) || validation.Field != "illustration" {
			t.Fatalf("ошибка = %v", err)
		}
	})
}

func TestTaskSolutionIllustrationHandler(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleStudent, Status: auth.StatusActive}

	drawingID := uuid.Must(uuid.NewV7())
	drawingURL := "/drawings/" + drawingID.String() + ".svg"
	generator := &illustrationGeneratorFake{result: &IllustrationResult{DrawingID: drawingID, URL: drawingURL}}
	library := newIllustrationLibraryFake()
	contentAdmin := &taskSolutionTestContent{}
	service, repo := newTaskSolutionService(contentAdmin, nil)
	service.SetIllustrationGenerator(generator)
	service.SetDrawingLibrary(library)
	router := newAdminRouter(methodist, contentAdmin, service)

	rec := perform(t, router, http.MethodPost, "/api/admin/tasks/solution/illustrations",
		`{"kind":"geometry","caption":"Чертёж","brief":"Треугольник ABC"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var response theoryIllustrationGenerateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("разобрать ответ: %v", err)
	}
	if response.DrawingID != drawingID || response.URL != drawingURL || response.Caption != "Чертёж" {
		t.Fatalf("ответ = %+v", response)
	}
	if generator.input.Source != IllustrationSourceTask {
		t.Fatalf("источник рисунка = %q", generator.input.Source)
	}
	if len(repo.entries) != 1 || !strings.Contains(string(repo.entries[0].After), `"kind":"geometry"`) {
		t.Fatalf("аудит = %+v", repo.entries)
	}

	t.Run("некорректный replace_drawing_id", func(t *testing.T) {
		rec := perform(t, router, http.MethodPost, "/api/admin/tasks/solution/illustrations",
			`{"kind":"geometry","caption":"Чертёж","brief":"Описание","replace_drawing_id":"bad"}`)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "replace_drawing_id") {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("ошибка генерации", func(t *testing.T) {
		generator.err = ErrIllustrationFailed
		defer func() { generator.err = nil }()
		rec := perform(t, router, http.MethodPost, "/api/admin/tasks/solution/illustrations",
			`{"kind":"geometry","caption":"Чертёж","brief":"Описание"}`)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "illustration_failed") {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("отказ ролям", func(t *testing.T) {
		callsBefore := generator.calls
		studentRouter := newAdminRouter(student, contentAdmin, service)
		rec := perform(t, studentRouter, http.MethodPost, "/api/admin/tasks/solution/illustrations",
			`{"kind":"geometry","caption":"Чертёж","brief":"Описание"}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if generator.calls != callsBefore {
			t.Fatal("генератор не должен вызываться при отказе")
		}
	})
}

func TestConfirmTaskSolutionIllustrationMarker(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist, Status: auth.StatusActive}
	newDrawingID := uuid.Must(uuid.NewV7())
	newURL := "/drawings/" + newDrawingID.String() + ".svg"
	markdown := "Шаг 1.\n\n```illustration\nkind: geometry\ncaption: Высота [CH]\nbrief: Треугольник ABC\n```\n\nШаг 2."

	library := newIllustrationLibraryFake()
	library.drawings[newDrawingID] = &IllustrationResult{
		DrawingID: newDrawingID, URL: newURL, Caption: "Высота [CH]", Source: IllustrationSourceTask,
	}
	contentAdmin := &taskSolutionTestContent{}
	service, _ := newTaskSolutionService(contentAdmin, nil)
	service.SetDrawingLibrary(library)
	router := newAdminRouter(methodist, contentAdmin, service)

	body := `{"content_md":` + mustJSONString(t, markdown) + `,"index":0,"drawing_id":"` + newDrawingID.String() + `"}`
	rec := perform(t, router, http.MethodPost, "/api/admin/tasks/solution/illustrations/confirm", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var response taskSolutionIllustrationConfirmResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("разобрать ответ: %v", err)
	}
	wantImage := "![Высота \\[CH\\]](" + newURL + ")\n\n*Высота \\[CH\\]*"
	if strings.Contains(response.ContentMD, "```illustration") || !strings.Contains(response.ContentMD, wantImage) {
		t.Fatalf("текст после подтверждения = %q", response.ContentMD)
	}
	if len(library.deleteCalls) != 0 {
		t.Fatalf("маркер не должен удалять рисунок: %+v", library.deleteCalls)
	}
	if contentAdmin.createCalls != 0 || contentAdmin.updateCalls != 0 {
		t.Fatal("подтверждение не должно сохранять задание")
	}
}

func TestConfirmTaskSolutionIllustrationImage(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist, Status: auth.StatusActive}
	oldID := uuid.Must(uuid.NewV7())
	newID := uuid.Must(uuid.NewV7())
	newURL := "/drawings/" + newID.String() + ".svg"
	markdown := "Шаг 1.\n\n![Старый рисунок](/drawings/" + oldID.String() + ".svg)\n\n*Старый рисунок*\n\nШаг 2."

	library := newIllustrationLibraryFake()
	library.drawings[newID] = &IllustrationResult{
		DrawingID: newID, URL: newURL, Caption: "Новая подпись", Source: IllustrationSourceTask,
	}
	contentAdmin := &taskSolutionTestContent{}
	service, _ := newTaskSolutionService(contentAdmin, nil)
	service.SetDrawingLibrary(library)
	router := newAdminRouter(methodist, contentAdmin, service)

	body := `{"content_md":` + mustJSONString(t, markdown) + `,"source_drawing_id":"` + oldID.String() +
		`","drawing_id":"` + newID.String() + `"}`
	rec := perform(t, router, http.MethodPost, "/api/admin/tasks/solution/illustrations/confirm", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var response taskSolutionIllustrationConfirmResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &response)
	if strings.Contains(response.ContentMD, oldID.String()) ||
		!strings.Contains(response.ContentMD, "![Новая подпись]("+newURL+")") {
		t.Fatalf("текст после замены = %q", response.ContentMD)
	}
	if len(library.deleteCalls) != 1 || library.deleteCalls[0] != oldID {
		t.Fatalf("удаления = %+v", library.deleteCalls)
	}
}

func TestConfirmTaskSolutionIllustrationErrorsAndAccess(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleStudent, Status: auth.StatusActive}
	drawingID := uuid.Must(uuid.NewV7())
	library := newIllustrationLibraryFake()
	library.drawings[drawingID] = &IllustrationResult{
		DrawingID: drawingID, URL: "/drawings/" + drawingID.String() + ".svg", Caption: "Подпись",
	}
	contentAdmin := &taskSolutionTestContent{}
	service, _ := newTaskSolutionService(contentAdmin, nil)
	service.SetDrawingLibrary(library)
	router := newAdminRouter(methodist, contentAdmin, service)

	tests := []struct {
		name   string
		body   string
		status int
		field  string
	}{
		{
			name:   "неверный индекс",
			body:   `{"content_md":"Текст без маркеров","index":2,"drawing_id":"` + drawingID.String() + `"}`,
			status: http.StatusUnprocessableEntity,
			field:  "index",
		},
		{
			name:   "отсутствующий рисунок в тексте",
			body:   `{"content_md":"Текст без рисунка","source_drawing_id":"` + uuid.Must(uuid.NewV7()).String() + `","drawing_id":"` + drawingID.String() + `"}`,
			status: http.StatusUnprocessableEntity,
			field:  "drawing_id",
		},
		{
			name:   "неизвестный рисунок",
			body:   `{"content_md":"Текст","index":0,"drawing_id":"` + uuid.Must(uuid.NewV7()).String() + `"}`,
			status: http.StatusNotFound,
			field:  "not_found",
		},
		{
			name:   "не указан ни индекс, ни рисунок",
			body:   `{"content_md":"Текст","drawing_id":"` + drawingID.String() + `"}`,
			status: http.StatusUnprocessableEntity,
			field:  "index",
		},
		{
			name:   "некорректный drawing_id",
			body:   `{"content_md":"Текст","index":0,"drawing_id":"bad"}`,
			status: http.StatusUnprocessableEntity,
			field:  "drawing_id",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := perform(t, router, http.MethodPost, "/api/admin/tasks/solution/illustrations/confirm", tt.body)
			if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.field) {
				t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
			}
		})
	}

	t.Run("отказ ролям", func(t *testing.T) {
		studentRouter := newAdminRouter(student, contentAdmin, service)
		rec := perform(t, studentRouter, http.MethodPost, "/api/admin/tasks/solution/illustrations/confirm",
			`{"content_md":"Текст","index":0,"drawing_id":"`+drawingID.String()+`"}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})
}

func mustJSONString(t *testing.T, value string) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("сериализовать строку: %v", err)
	}
	return string(data)
}
