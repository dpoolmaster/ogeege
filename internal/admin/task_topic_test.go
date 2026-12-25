package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/auth"
	"oge-ege/internal/content"
)

type taskTopicContent struct {
	ContentAdmin
	data       *content.TaskTopicData
	dataErr    error
	setTask    *content.Task
	setErr     error
	setCalls   int
	setTaskID  uuid.UUID
	setTopicID uuid.UUID
}

func (f *taskTopicContent) GetTaskTopicData(_ context.Context, taskID uuid.UUID) (*content.TaskTopicData, error) {
	if f.dataErr != nil {
		return nil, f.dataErr
	}
	if f.data == nil || f.data.Task.ID != taskID {
		return nil, content.ErrNotFound
	}
	return f.data, nil
}

func (f *taskTopicContent) SetTaskTopic(_ context.Context, taskID, topicID uuid.UUID) (*content.Task, error) {
	f.setCalls++
	f.setTaskID = taskID
	f.setTopicID = topicID
	if f.setErr != nil {
		return nil, f.setErr
	}
	if f.setTask != nil {
		return f.setTask, nil
	}
	return &content.Task{ID: taskID, TopicID: &topicID, TopicIsSubtopic: true, HasKimSubtopics: true}, nil
}

type taskTopicAI struct {
	result *ai.DetermineTaskTopicResult
	err    error
	calls  int
	input  ai.DetermineTaskTopicInput
}

func (f *taskTopicAI) DetermineTaskTopic(_ context.Context, in ai.DetermineTaskTopicInput) (*ai.DetermineTaskTopicResult, error) {
	f.calls++
	f.input = in
	if f.err != nil {
		return nil, f.err
	}
	return f.result, nil
}

func newTaskTopicService(contentAdmin ContentAdmin, determiner TaskTopicDeterminer) (*Service, *fakeAuditRepo) {
	repo := &fakeAuditRepo{}
	service := newAdminService(contentAdmin, newFakeUsers(), repo)
	if determiner != nil {
		service.SetTaskTopicDeterminer(determiner)
	}
	return service, repo
}

func taskTopicDataFixture(taskID, examID, yearID, kimID uuid.UUID, candidates ...content.TaskTopicCandidate) *content.TaskTopicData {
	return &content.TaskTopicData{
		Task: content.Task{
			ID: taskID, ExamYearID: yearID, KimNumberID: kimID,
			StatementMD: "Найдите значение выражения", AnswerDisplay: "4",
			ReferenceSolutionMD: "2+2=4", Difficulty: content.DifficultyMedium, Source: "fipi",
			Options: []content.TaskOption{{Position: 1, ContentMD: "вариант 1"}},
		},
		Exam:       content.Exam{ID: examID, Code: "oge_math", Title: "ОГЭ математика", Subject: "math"},
		ExamYear:   content.ExamYear{ID: yearID, ExamID: examID, Year: 2026},
		KimNumber:  content.KimNumber{ID: kimID, ExamYearID: yearID, Number: 3, Part: 1, AnswerType: content.AnswerTypeShort},
		Candidates: candidates,
	}
}

func TestDetermineTaskTopicSuccessAndAudit(t *testing.T) {
	taskID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	candidate := content.TaskTopicCandidate{
		ID: topicID, Code: "1.2.3", Title: "Дроби", NodeType: content.NodeSubtopic,
		ParentContext: "1 Числа / 1.2 Обыкновенные дроби",
	}
	contentAdmin := &taskTopicContent{
		data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), candidate),
	}
	determiner := &taskTopicAI{result: &ai.DetermineTaskTopicResult{TopicCode: "1.2.3", Model: "test-model"}}
	service, auditRepo := newTaskTopicService(contentAdmin, determiner)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist, IP: "127.0.0.1"}

	suggestion, err := service.DetermineTaskTopic(context.Background(), actor, taskID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if suggestion.TaskID != taskID || suggestion.TopicID != topicID || suggestion.Code != "1.2.3" ||
		suggestion.Title != "Дроби" || suggestion.Model != "test-model" {
		t.Fatalf("предложение = %+v", suggestion)
	}
	if determiner.calls != 1 {
		t.Fatalf("вызовов AI = %d", determiner.calls)
	}
	input := determiner.input
	if input.UserID != actor.ID || input.Subject != "math" || input.AnswerKind != "short" ||
		input.TrackTitle != "ОГЭ математика" || input.ExamYear != 2026 || input.KimNumber != 3 ||
		input.StatementMD != "Найдите значение выражения" || len(input.Options) != 1 ||
		input.AnswerDisplay != "4" || input.ReferenceSolutionMD != "2+2=4" ||
		input.Difficulty != "medium" || input.Source != "fipi" ||
		len(input.Candidates) != 1 || input.Candidates[0].Code != "1.2.3" ||
		input.Candidates[0].ParentContext != candidate.ParentContext {
		t.Fatalf("вход AI = %+v", input)
	}
	if len(auditRepo.entries) != 1 {
		t.Fatalf("записей аудита = %d", len(auditRepo.entries))
	}
	entry := auditRepo.entries[0]
	if entry.ActorID != actor.ID || entry.Action != "determine_task_topic" || entry.Entity != "task" ||
		entry.EntityID == nil || *entry.EntityID != taskID {
		t.Fatalf("аудит = %+v", entry)
	}
	if !strings.Contains(string(entry.After), `"success":true`) || !strings.Contains(string(entry.After), `"code":"1.2.3"`) {
		t.Fatalf("результат аудита = %s", entry.After)
	}
}

func TestDetermineTaskTopicErrors(t *testing.T) {
	taskID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())

	t.Run("неизвестный код", func(t *testing.T) {
		contentAdmin := &taskTopicContent{
			data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()),
				content.TaskTopicCandidate{ID: topicID, Code: "1.2.3", Title: "Дроби", NodeType: content.NodeSubtopic}),
		}
		service, auditRepo := newTaskTopicService(contentAdmin, &taskTopicAI{
			result: &ai.DetermineTaskTopicResult{TopicCode: "9.9.9", Model: "test-model"},
		})
		_, err := service.DetermineTaskTopic(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, taskID)
		if !errors.Is(err, ErrInvalidTopicSuggestion) {
			t.Fatalf("ошибка = %v, ожидалась ErrInvalidTopicSuggestion", err)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"success":false`) {
			t.Fatalf("аудит ошибки = %+v", auditRepo.entries)
		}
	})

	t.Run("недопустимый тип темы", func(t *testing.T) {
		contentAdmin := &taskTopicContent{
			data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()),
				content.TaskTopicCandidate{ID: topicID, Code: "1.2.3", Title: "Дроби", NodeType: content.NodeTopic}),
		}
		service, _ := newTaskTopicService(contentAdmin, &taskTopicAI{
			result: &ai.DetermineTaskTopicResult{TopicCode: "1.2.3", Model: "test-model"},
		})
		_, err := service.DetermineTaskTopic(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, taskID)
		if !errors.Is(err, ErrInvalidTopicSuggestion) {
			t.Fatalf("ошибка = %v, ожидалась ErrInvalidTopicSuggestion", err)
		}
	})

	t.Run("ошибка AI", func(t *testing.T) {
		contentAdmin := &taskTopicContent{
			data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()),
				content.TaskTopicCandidate{ID: topicID, Code: "1.2.3", Title: "Дроби", NodeType: content.NodeSubtopic}),
		}
		service, auditRepo := newTaskTopicService(contentAdmin, &taskTopicAI{err: ai.ErrDisabled})
		_, err := service.DetermineTaskTopic(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, taskID)
		if !errors.Is(err, ai.ErrDisabled) {
			t.Fatalf("ошибка = %v, ожидалась ai.ErrDisabled", err)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"success":false`) {
			t.Fatalf("аудит ошибки = %+v", auditRepo.entries)
		}
	})

	t.Run("пустой каталог", func(t *testing.T) {
		contentAdmin := &taskTopicContent{
			data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())),
		}
		determiner := &taskTopicAI{result: &ai.DetermineTaskTopicResult{TopicCode: "1.2.3"}}
		service, _ := newTaskTopicService(contentAdmin, determiner)
		_, err := service.DetermineTaskTopic(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, taskID)
		if !errors.Is(err, ErrNoTopicCandidates) {
			t.Fatalf("ошибка = %v, ожидалась ErrNoTopicCandidates", err)
		}
		if determiner.calls != 0 {
			t.Fatalf("AI вызван при пустом каталоге: %d", determiner.calls)
		}
	})
}

func TestTaskTopicRoleMatrix(t *testing.T) {
	taskID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	for _, role := range []auth.Role{auth.RoleStudent, auth.RoleParent} {
		t.Run(string(role), func(t *testing.T) {
			contentAdmin := &taskTopicContent{
				data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()),
					content.TaskTopicCandidate{ID: topicID, Code: "1.2.3", Title: "Дроби", NodeType: content.NodeSubtopic}),
			}
			determiner := &taskTopicAI{result: &ai.DetermineTaskTopicResult{TopicCode: "1.2.3"}}
			service, auditRepo := newTaskTopicService(contentAdmin, determiner)
			actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: role}

			if _, err := service.DetermineTaskTopic(context.Background(), actor, taskID); !errors.Is(err, ErrForbidden) {
				t.Fatalf("определение: ошибка = %v, ожидалась ErrForbidden", err)
			}
			if _, err := service.AcceptTaskTopic(context.Background(), actor, taskID, topicID); !errors.Is(err, ErrForbidden) {
				t.Fatalf("принятие: ошибка = %v, ожидалась ErrForbidden", err)
			}
			if determiner.calls != 0 || contentAdmin.setCalls != 0 || len(auditRepo.entries) != 0 {
				t.Fatalf("запрещённая операция оставила следы: ai=%d set=%d audit=%d", determiner.calls, contentAdmin.setCalls, len(auditRepo.entries))
			}
		})
	}
}

func TestAcceptTaskTopicSuccessAndFailure(t *testing.T) {
	taskID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	updated := &content.Task{
		ID: taskID, TopicID: &topicID, TopicIsSubtopic: true, HasKimSubtopics: true,
		Status: content.StatusPublished, Version: 3,
	}

	t.Run("успех", func(t *testing.T) {
		contentAdmin := &taskTopicContent{setTask: updated}
		service, auditRepo := newTaskTopicService(contentAdmin, nil)
		actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

		task, err := service.AcceptTaskTopic(context.Background(), actor, taskID, topicID)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if task.ID != taskID || task.Version != 3 || task.TopicID == nil || *task.TopicID != topicID {
			t.Fatalf("задание = %+v", task)
		}
		if contentAdmin.setCalls != 1 || contentAdmin.setTaskID != taskID || contentAdmin.setTopicID != topicID {
			t.Fatalf("вызов content = %+v", contentAdmin)
		}
		if len(auditRepo.entries) != 1 {
			t.Fatalf("записей аудита = %d", len(auditRepo.entries))
		}
		entry := auditRepo.entries[0]
		if entry.ActorID != actor.ID || entry.Action != "accept_task_topic" || entry.Entity != "task" ||
			entry.EntityID == nil || *entry.EntityID != taskID ||
			!strings.Contains(string(entry.After), `"success":true`) ||
			!strings.Contains(string(entry.After), `"version":3`) {
			t.Fatalf("аудит = %+v (%s)", entry, entry.After)
		}
	})

	t.Run("черновик", func(t *testing.T) {
		draft := &content.Task{
			ID: taskID, TopicID: &topicID, TopicIsSubtopic: true, HasKimSubtopics: true,
			Status: content.StatusDraft, Version: 1,
		}
		contentAdmin := &taskTopicContent{setTask: draft}
		service, auditRepo := newTaskTopicService(contentAdmin, nil)
		actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

		task, err := service.AcceptTaskTopic(context.Background(), actor, taskID, topicID)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if task.Version != 1 || task.Status != content.StatusDraft {
			t.Fatalf("задание = %+v", task)
		}
		if len(auditRepo.entries) != 1 || auditRepo.entries[0].ActorID != actor.ID ||
			!strings.Contains(string(auditRepo.entries[0].After), `"version":1`) {
			t.Fatalf("аудит = %+v", auditRepo.entries)
		}
	})

	t.Run("тема стала недопустимой", func(t *testing.T) {
		validationErr := &content.ValidationError{Field: "topic_id", Message: "тема не связана с номером КИМ"}
		contentAdmin := &taskTopicContent{setErr: validationErr}
		service, auditRepo := newTaskTopicService(contentAdmin, nil)
		actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleAdmin}

		_, err := service.AcceptTaskTopic(context.Background(), actor, taskID, topicID)
		var gotValidation *content.ValidationError
		if !errors.As(err, &gotValidation) || gotValidation.Field != "topic_id" {
			t.Fatalf("ошибка = %v, ожидалась ошибка валидации topic_id", err)
		}
		if len(auditRepo.entries) != 1 || !strings.Contains(string(auditRepo.entries[0].After), `"success":false`) {
			t.Fatalf("аудит ошибки = %+v", auditRepo.entries)
		}
	})
}

func TestTaskTopicHandlers(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	admin := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "a@example.ru", Role: auth.RoleAdmin, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "s@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
	taskID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	candidate := content.TaskTopicCandidate{
		ID: topicID, Code: "1.2.3", Title: "Дроби", NodeType: content.NodeSubtopic,
		ParentContext: "1 Числа / 1.2 Обыкновенные дроби",
	}

	newRouter := func(user *auth.User, contentAdmin ContentAdmin, determiner TaskTopicDeterminer) (*Service, *fakeAuditRepo, *gin.Engine) {
		service, repo := newTaskTopicService(contentAdmin, determiner)
		return service, repo, newAdminRouter(user, contentAdmin, service)
	}

	t.Run("определение темы методистом и администратором", func(t *testing.T) {
		for _, user := range []*auth.User{methodist, admin} {
			contentAdmin := &taskTopicContent{
				data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), candidate),
			}
			_, auditRepo, router := newRouter(user, contentAdmin, &taskTopicAI{
				result: &ai.DetermineTaskTopicResult{TopicCode: "1.2.3", Model: "test-model"},
			})
			rec := perform(t, router, http.MethodPost, "/api/admin/tasks/"+taskID.String()+"/determine-topic", "")
			if rec.Code != http.StatusOK {
				t.Fatalf("%s: статус = %d, тело = %s", user.Role, rec.Code, rec.Body.String())
			}
			var body determineTaskTopicResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("ответ не JSON: %v", err)
			}
			if body.TopicID != topicID || body.Code != "1.2.3" || body.Title != "Дроби" || body.Model != "test-model" {
				t.Fatalf("ответ = %+v", body)
			}
			if len(auditRepo.entries) != 1 {
				t.Fatalf("записей аудита = %d", len(auditRepo.entries))
			}
		}
	})

	t.Run("роли без доступа отклоняются", func(t *testing.T) {
		contentAdmin := &taskTopicContent{
			data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), candidate),
		}
		_, _, router := newRouter(student, contentAdmin, &taskTopicAI{result: &ai.DetermineTaskTopicResult{TopicCode: "1.2.3"}})

		if rec := perform(t, router, http.MethodPost, "/api/admin/tasks/"+taskID.String()+"/determine-topic", ""); rec.Code != http.StatusForbidden {
			t.Fatalf("определение: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		body := `{"topic_id":"` + topicID.String() + `"}`
		if rec := perform(t, router, http.MethodPut, "/api/admin/tasks/"+taskID.String()+"/topic", body); rec.Code != http.StatusForbidden {
			t.Fatalf("принятие: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("валидация topic_id", func(t *testing.T) {
		contentAdmin := &taskTopicContent{}
		_, _, router := newRouter(methodist, contentAdmin, nil)

		for _, body := range []string{`{}`, `{"topic_id":"   "}`, `{"topic_id":"not-a-uuid"}`} {
			rec := perform(t, router, http.MethodPut, "/api/admin/tasks/"+taskID.String()+"/topic", body)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("тело %s: статус = %d, ответ = %s", body, rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), "topic_id") {
				t.Fatalf("нет ошибки поля topic_id: %s", rec.Body.String())
			}
		}
		if contentAdmin.setCalls != 0 {
			t.Fatalf("при ошибке валидации content вызван %d раз", contentAdmin.setCalls)
		}
	})

	t.Run("принятие темы возвращает обновлённое задание", func(t *testing.T) {
		updated := &content.Task{
			ID: taskID, TopicID: &topicID, TopicIsSubtopic: true, HasKimSubtopics: true,
			Status: content.StatusPublished, Version: 3,
		}
		contentAdmin := &taskTopicContent{setTask: updated}
		_, auditRepo, router := newRouter(methodist, contentAdmin, nil)

		rec := perform(t, router, http.MethodPut, "/api/admin/tasks/"+taskID.String()+"/topic",
			`{"topic_id":"`+topicID.String()+`"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body taskResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.ID != taskID || body.TopicID == nil || *body.TopicID != topicID ||
			!body.TopicIsSubtopic || !body.HasKimSubtopics || body.Version != 3 {
			t.Fatalf("ответ = %+v", body)
		}
		if len(auditRepo.entries) != 1 {
			t.Fatalf("записей аудита = %d", len(auditRepo.entries))
		}
	})

	t.Run("ошибки определения и принятия", func(t *testing.T) {
		tests := []struct {
			name       string
			content    *taskTopicContent
			determiner TaskTopicDeterminer
			method     string
			path       string
			body       string
			wantStatus int
		}{
			{
				name: "пустой каталог", content: &taskTopicContent{data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()))},
				determiner: &taskTopicAI{result: &ai.DetermineTaskTopicResult{TopicCode: "1.2.3"}},
				method:     http.MethodPost, path: "/api/admin/tasks/" + taskID.String() + "/determine-topic", wantStatus: http.StatusUnprocessableEntity,
			},
			{
				name:       "неизвестный код",
				content:    &taskTopicContent{data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), candidate)},
				determiner: &taskTopicAI{result: &ai.DetermineTaskTopicResult{TopicCode: "9.9.9"}},
				method:     http.MethodPost, path: "/api/admin/tasks/" + taskID.String() + "/determine-topic", wantStatus: http.StatusUnprocessableEntity,
			},
			{
				name:       "AI отключён",
				content:    &taskTopicContent{data: taskTopicDataFixture(taskID, uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), candidate)},
				determiner: &taskTopicAI{err: ai.ErrDisabled},
				method:     http.MethodPost, path: "/api/admin/tasks/" + taskID.String() + "/determine-topic", wantStatus: http.StatusServiceUnavailable,
			},
			{
				name: "задание не найдено", content: &taskTopicContent{dataErr: content.ErrNotFound},
				determiner: &taskTopicAI{result: &ai.DetermineTaskTopicResult{TopicCode: "1.2.3"}},
				method:     http.MethodPost, path: "/api/admin/tasks/" + taskID.String() + "/determine-topic", wantStatus: http.StatusNotFound,
			},
			{
				name:    "принятие недопустимой темы",
				content: &taskTopicContent{setErr: &content.ValidationError{Field: "topic_id", Message: "тема не связана с номером КИМ"}},
				method:  http.MethodPut, path: "/api/admin/tasks/" + taskID.String() + "/topic",
				body: `{"topic_id":"` + topicID.String() + `"}`, wantStatus: http.StatusUnprocessableEntity,
			},
			{
				name: "задание удалено до принятия", content: &taskTopicContent{setErr: content.ErrNotFound},
				method: http.MethodPut, path: "/api/admin/tasks/" + taskID.String() + "/topic",
				body: `{"topic_id":"` + topicID.String() + `"}`, wantStatus: http.StatusNotFound,
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				_, _, router := newRouter(methodist, tt.content, tt.determiner)
				rec := perform(t, router, tt.method, tt.path, tt.body)
				if rec.Code != tt.wantStatus {
					t.Fatalf("статус = %d, ожидался %d, тело = %s", rec.Code, tt.wantStatus, rec.Body.String())
				}
			})
		}
	})

	t.Run("список заданий отдаёт признаки темы", func(t *testing.T) {
		contentAdmin := &fakeContent{tasks: []content.Task{{
			ID: taskID, TopicIsSubtopic: true, HasKimSubtopics: true, Status: content.StatusDraft,
		}}, taskTotal: 1}
		_, _, router := newRouter(methodist, contentAdmin, nil)

		rec := perform(t, router, http.MethodGet, "/api/admin/tasks?page=1&page_size=20", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body taskPageResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if len(body.Items) != 1 || !body.Items[0].TopicIsSubtopic || !body.Items[0].HasKimSubtopics {
			t.Fatalf("ответ = %+v", body.Items)
		}
	})
}
