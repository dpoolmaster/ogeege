package admin

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/auth"
	"oge-ege/internal/content"
	"oge-ege/internal/learning"
	"oge-ege/internal/review"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/httpserver"
	"oge-ege/internal/shared/storage"
)

func (f *fakeContent) ListExams(_ context.Context, _ content.ExamFilter) ([]content.Exam, error) {
	return []content.Exam{{ID: uuid.Must(uuid.NewV7()), Code: "oge_math", Title: "ОГЭ", Subject: "math", Status: content.StatusPublished}}, nil
}

func newAdminRouter(user *auth.User, contentAdmin ContentAdmin, service *Service) *gin.Engine {
	return newAdminRouterWithStore(user, contentAdmin, service, nil)
}

func newAdminRouterWithStore(user *auth.User, contentAdmin ContentAdmin, service *Service, store storage.Store) *gin.Engine {
	gin.SetMode(gin.TestMode)

	handler := NewHandler(contentAdmin, service, store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if user != nil {
			auth.WithUser(c, user)
		}
		c.Next()
	})

	group := router.Group("/api/admin")
	handler.Register(group)
	handler.RegisterAdminOnly(group)

	return router
}

func perform(t *testing.T, router *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	return recorder
}

func TestAdminHandlerContentAccess(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}

	t.Run("создание трека методистом", func(t *testing.T) {
		repo := &fakeAuditRepo{}
		contentAdmin := &fakeContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/exams", `{"code":"oge_math","title":"ОГЭ","subject":"math"}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if len(repo.entries) != 1 {
			t.Fatalf("записей аудита = %d", len(repo.entries))
		}
	})

	t.Run("генерация полного пробника методистом", func(t *testing.T) {
		repo := &fakeAuditRepo{}
		contentAdmin := &fakeContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		router := newAdminRouter(methodist, contentAdmin, service)
		yearID := uuid.Must(uuid.NewV7())

		rec := perform(t, router, http.MethodPost, "/api/admin/variants/generate-full",
			`{"exam_year_id":"`+yearID.String()+`","title":"Полный пробник"}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body variantResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.ExamYearID != yearID || body.Kind != string(content.VariantMock) {
			t.Fatalf("вариант = %+v", body)
		}
		if len(repo.entries) != 1 || repo.entries[0].Action != "generate_full" {
			t.Fatalf("аудит = %+v", repo.entries)
		}
	})

	t.Run("генерация полного пробника учеником", func(t *testing.T) {
		contentAdmin := &fakeContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(student, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/variants/generate-full",
			`{"exam_year_id":"`+uuid.Must(uuid.NewV7()).String()+`","title":"Полный пробник"}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d", rec.Code)
		}
	})

	t.Run("генерация полного пробника без заданий", func(t *testing.T) {
		contentAdmin := &fakeContent{fullMockErr: content.ErrInsufficient}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/variants/generate-full",
			`{"exam_year_id":"`+uuid.Must(uuid.NewV7()).String()+`","title":"Полный пробник"}`)
		if rec.Code == http.StatusCreated {
			t.Fatalf("ожидался отказ, тело = %s", rec.Body.String())
		}
	})

	t.Run("создание трека учеником", func(t *testing.T) {
		contentAdmin := &fakeContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(student, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/exams", `{"code":"x","title":"x","subject":"math"}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d", rec.Code)
		}
	})

	t.Run("некорректный JSON", func(t *testing.T) {
		contentAdmin := &fakeContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/exams", `{`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d", rec.Code)
		}
	})

	t.Run("список треков", func(t *testing.T) {
		contentAdmin := &fakeContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodGet, "/api/admin/exams", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d", rec.Code)
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body["items"] == nil {
			t.Fatalf("нет items: %s", rec.Body.String())
		}
	})

	t.Run("редактирование черновика теории", func(t *testing.T) {
		theoryID := uuid.Must(uuid.NewV7())
		contentAdmin := &fakeContent{theory: &content.Theory{
			ID: theoryID, TopicID: uuid.Must(uuid.NewV7()), ContentMD: "Старый текст", Version: 1, Status: content.StatusDraft,
		}}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPatch, "/api/admin/theory/"+theoryID.String(), `{"content_md":"Новый текст"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body theoryResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.ContentMD != "Новый текст" {
			t.Fatalf("текст = %q", body.ContentMD)
		}
	})

	t.Run("импорт с некорректным идентификатором", func(t *testing.T) {
		contentAdmin := &fakeContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/tasks/import", `{"items":[{"exam_year_id":"bad"}]}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d", rec.Code)
		}
	})

	t.Run("загрузка без файла", func(t *testing.T) {
		contentAdmin := &fakeContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		taskID := uuid.Must(uuid.NewV7())
		request := httptest.NewRequest(http.MethodPost, "/api/admin/tasks/"+taskID.String()+"/attachments", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, request)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d", rec.Code)
		}
	})
}

func TestAdminHandlerUsersAccess(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	adminUser := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "admin@example.ru", Role: auth.RoleAdmin, Status: auth.StatusActive}

	t.Run("методист не видит пользователей", func(t *testing.T) {
		contentAdmin := &fakeContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodGet, "/api/admin/users", "")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d", rec.Code)
		}
	})

	t.Run("администратор видит пользователей без секретов", func(t *testing.T) {
		users := newFakeUsers()
		userID := uuid.Must(uuid.NewV7())
		users.users[userID] = &auth.User{
			ID: userID, Email: "user@example.ru", PasswordHash: "secret-hash",
			Role: auth.RoleStudent, Status: auth.StatusActive,
		}
		contentAdmin := &fakeContent{}
		service := newAdminService(contentAdmin, users, &fakeAuditRepo{})
		router := newAdminRouter(adminUser, contentAdmin, service)

		rec := perform(t, router, http.MethodGet, "/api/admin/users", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "secret-hash") || strings.Contains(rec.Body.String(), "password_hash") {
			t.Fatalf("ответ содержит секрет: %s", rec.Body.String())
		}
	})

	t.Run("некорректная роль", func(t *testing.T) {
		users := newFakeUsers()
		userID := uuid.Must(uuid.NewV7())
		users.users[userID] = &auth.User{ID: userID, Email: "user@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
		contentAdmin := &fakeContent{}
		service := newAdminService(contentAdmin, users, &fakeAuditRepo{})
		router := newAdminRouter(adminUser, contentAdmin, service)

		rec := perform(t, router, http.MethodPatch, "/api/admin/users/"+userID.String(), `{"role":"unknown"}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d", rec.Code)
		}
	})
}

type fakePrompts struct{ PromptAdmin }

func (f *fakePrompts) ListTemplates(context.Context, ai.TemplateFilter) ([]ai.Template, error) {
	return []ai.Template{}, nil
}

type fakeReviews struct{ ReviewAdmin }

func (f *fakeReviews) List(context.Context, review.ListFilter) ([]review.QueueItem, error) {
	return []review.QueueItem{}, nil
}

type fakeLearningAdmin struct{ LearningAdmin }

func TestAdminPromptsAndReviewsAccess(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}

	t.Run("методист видит промпты и очередь", func(t *testing.T) {
		service := newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{})
		service.ConfigureIntegrations(&fakePrompts{}, &fakeReviews{}, &fakeLearningAdmin{})
		router := newAdminRouter(methodist, &fakeContent{}, service)

		if rec := perform(t, router, http.MethodGet, "/api/admin/prompts", ""); rec.Code != http.StatusOK {
			t.Fatalf("промпты: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if rec := perform(t, router, http.MethodGet, "/api/admin/reviews", ""); rec.Code != http.StatusOK {
			t.Fatalf("очередь: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("ученик не получает доступ", func(t *testing.T) {
		service := newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{})
		service.ConfigureIntegrations(&fakePrompts{}, &fakeReviews{}, &fakeLearningAdmin{})
		router := newAdminRouter(student, &fakeContent{}, service)

		if rec := perform(t, router, http.MethodGet, "/api/admin/prompts", ""); rec.Code != http.StatusForbidden {
			t.Fatalf("промпты: статус = %d", rec.Code)
		}
		if rec := perform(t, router, http.MethodGet, "/api/admin/reviews", ""); rec.Code != http.StatusForbidden {
			t.Fatalf("очередь: статус = %d", rec.Code)
		}
	})
}

func TestAdminListTasksPaginationModes(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	contentAdmin := &fakeContent{
		tasks: []content.Task{{
			ID: uuid.Must(uuid.NewV7()), ExamYearID: uuid.Must(uuid.NewV7()), KimNumberID: uuid.Must(uuid.NewV7()),
			Difficulty: content.DifficultyEasy, Status: content.StatusDraft, Version: 1,
		}},
		taskTotal: 42,
	}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	router := newAdminRouter(methodist, contentAdmin, service)

	t.Run("курсорный режим", func(t *testing.T) {
		rec := perform(t, router, http.MethodGet, "/api/admin/tasks?limit=50", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "next_cursor") {
			t.Fatalf("нет курсора: %s", rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), `"total"`) {
			t.Fatalf("курсорный режим вернул total: %s", rec.Body.String())
		}
		if contentAdmin.lastFilter.Page != 0 || contentAdmin.lastFilter.PageSize != 0 {
			t.Fatalf("курсорный режим передал страницу: %+v", contentAdmin.lastFilter)
		}
	})

	t.Run("постраничный режим", func(t *testing.T) {
		rec := perform(t, router, http.MethodGet, "/api/admin/tasks?page=2&page_size=30", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body taskPageResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.Total != 42 || body.Page != 2 || body.PageSize != 20 {
			t.Fatalf("ответ = %+v", body)
		}
		if len(body.Items) != 1 {
			t.Fatalf("записей = %d", len(body.Items))
		}
		if contentAdmin.lastFilter.Page != 2 || contentAdmin.lastFilter.PageSize != 20 {
			t.Fatalf("фильтр = %+v", contentAdmin.lastFilter)
		}
	})

	t.Run("фильтр по ID задания", func(t *testing.T) {
		taskID := uuid.Must(uuid.NewV7())
		rec := perform(t, router, http.MethodGet, "/api/admin/tasks?id="+taskID.String()+"&page=1&page_size=20", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if contentAdmin.lastFilter.TaskID == nil || *contentAdmin.lastFilter.TaskID != taskID {
			t.Fatalf("фильтр = %+v", contentAdmin.lastFilter)
		}
	})
}

func TestAdminCreateTaskKeepsReferenceSolution(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	contentAdmin := &fakeContent{}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	router := newAdminRouter(methodist, contentAdmin, service)
	yearID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())

	body := `{"exam_year_id":"` + yearID.String() + `","kim_number_id":"` + kimID.String() + `","difficulty":"medium","statement_md":"Задание","answer_spec":{"kind":"extended"},"reference_solution_md":"## Эталон\n\n$2 + 2 = 4$","source":"seed"}`
	rec := perform(t, router, http.MethodPost, "/api/admin/tasks", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	if contentAdmin.createdTask == nil || contentAdmin.createdTask.ReferenceSolutionMD == "" {
		t.Fatal("эталон не передан в сервис")
	}
	if !strings.Contains(rec.Body.String(), "reference_solution_md") {
		t.Fatalf("эталон не возвращён: %s", rec.Body.String())
	}
}

type capturingLearning struct {
	LearningAdmin
	points   float64
	criteria []learning.CriterionAward
}

func (c *capturingLearning) ApplyDecision(_ context.Context, _ uuid.UUID, points float64, _ string, criteria []learning.CriterionAward) error {
	c.points = points
	c.criteria = criteria
	return nil
}

func (c *capturingLearning) ApplyDecisionTx(ctx context.Context, _ db.Querier, answerID uuid.UUID, points float64, comment string, criteria []learning.CriterionAward) error {
	return c.ApplyDecision(ctx, answerID, points, comment, criteria)
}

type decidingReviews struct {
	ReviewAdmin
	item *review.QueueItem
}

func (d *decidingReviews) Get(context.Context, uuid.UUID) (*review.QueueItem, error) {
	return d.item, nil
}

func (d *decidingReviews) GetTx(context.Context, db.Querier, uuid.UUID) (*review.QueueItem, error) {
	return d.item, nil
}

func (d *decidingReviews) Decide(_ context.Context, in review.DecideInput) (*review.Decision, error) {
	return &review.Decision{ID: uuid.Must(uuid.NewV7()), QueueID: in.QueueID, AwardedPoints: in.AwardedPoints, Comment: in.Comment}, nil
}

func (d *decidingReviews) DecideTx(ctx context.Context, _ db.Querier, in review.DecideInput) (*review.Decision, error) {
	return d.Decide(ctx, in)
}

func TestAdminDecideReviewPassesCriteria(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	queueID := uuid.Must(uuid.NewV7())
	learningAdmin := &capturingLearning{}
	reviews := &decidingReviews{item: &review.QueueItem{ID: queueID, RefID: uuid.Must(uuid.NewV7()), MaxPoints: 2}}
	service := newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{})
	service.ConfigureIntegrations(&fakePrompts{}, reviews, learningAdmin)
	router := newAdminRouter(methodist, &fakeContent{}, service)

	body := `{"awarded_points":2,"comment":"зачёт","criteria":[{"code":"C1","points":1},{"code":"C2","points":1}]}`
	rec := perform(t, router, http.MethodPost, "/api/admin/reviews/"+queueID.String()+"/decide", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	if learningAdmin.points != 2 || len(learningAdmin.criteria) != 2 {
		t.Fatalf("применено: points=%v criteria=%+v", learningAdmin.points, learningAdmin.criteria)
	}
}

func TestAdminHandlerReassignTasks(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	contentAdmin := &fakeContent{}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	router := newAdminRouter(methodist, contentAdmin, service)

	target := uuid.Must(uuid.NewV7())
	body := `{"target_topic_id":"` + target.String() + `","query":"дроби"}`
	rec := perform(t, router, http.MethodPost, "/api/admin/tasks/reassign", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("код = %d, тело %s", rec.Code, rec.Body.String())
	}

	var response reassignTasksResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("разобрать ответ: %v", err)
	}
	if response.Updated != 2 || response.Skipped != 1 {
		t.Fatalf("ответ = %+v", response)
	}
	if contentAdmin.reassigned == nil || contentAdmin.reassigned.TargetTopicID != target {
		t.Fatalf("запрос не передан в контент: %+v", contentAdmin.reassigned)
	}
}

func TestAdminMetricsHandlerRoles(t *testing.T) {
	from := "2026-12-01"
	to := "2026-12-09"

	tests := []struct {
		name       string
		user       *auth.User
		wantStatus int
	}{
		{name: "администратор", user: &auth.User{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleAdmin, Status: auth.StatusActive}, wantStatus: http.StatusOK},
		{name: "методист", user: &auth.User{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist, Status: auth.StatusActive}, wantStatus: http.StatusOK},
		{name: "аноним", user: nil, wantStatus: http.StatusUnauthorized},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			service := newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{})
			service.SetMetricsProviders(
				fakeUserCounter{count: 4},
				fakeSessionCounter{count: 6},
				fakePendingCounter{count: 2},
				fakeAIUsage{cost: 1.25},
			)
			handler := NewHandler(&fakeContent{}, service, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
			router := gin.New()
			router.Use(func(c *gin.Context) {
				if test.user != nil {
					auth.WithUser(c, test.user)
				}
				c.Next()
			})
			group := router.Group("/api/admin", auth.RequireRole(auth.RoleMethodist, auth.RoleAdmin))
			handler.Register(group)

			rec := perform(t, router, http.MethodGet, "/api/admin/metrics?from="+from+"&to="+to, "")
			if rec.Code != test.wantStatus {
				t.Fatalf("статус = %d, тело %s", rec.Code, rec.Body.String())
			}
			if test.wantStatus == http.StatusOK {
				var body struct {
					Metrics struct {
						Users         int     `json:"users"`
						Sessions      int     `json:"sessions"`
						PendingReview int     `json:"pending_review"`
						AICost        float64 `json:"ai_cost"`
					} `json:"metrics"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatalf("ответ не JSON: %v", err)
				}
				if body.Metrics.Users != 4 || body.Metrics.Sessions != 6 || body.Metrics.PendingReview != 2 || body.Metrics.AICost != 1.25 {
					t.Fatalf("метрики = %+v", body.Metrics)
				}
			}
		})
	}
}

func TestAdminMetricsHandlerInvalidRange(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service := newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{})
	service.SetMetricsProviders(fakeUserCounter{}, fakeSessionCounter{}, fakePendingCounter{}, nil)
	handler := NewHandler(&fakeContent{}, service, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	router := gin.New()
	router.Use(func(c *gin.Context) {
		auth.WithUser(c, &auth.User{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleAdmin, Status: auth.StatusActive})
		c.Next()
	})
	group := router.Group("/api/admin")
	handler.Register(group)

	rec := perform(t, router, http.MethodGet, "/api/admin/metrics?from=not-a-date", "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("статус = %d", rec.Code)
	}
}

func TestAdminUsersSearchRateLimited(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service := newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{})
	handler := NewHandler(&fakeContent{}, service, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	limiter := httpserver.NewRateLimiter(1, time.Minute)

	router := gin.New()
	router.Use(func(c *gin.Context) {
		auth.WithUser(c, &auth.User{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleAdmin, Status: auth.StatusActive})
		c.Next()
	})
	group := router.Group("/api/admin", auth.RequireRole(auth.RoleMethodist, auth.RoleAdmin))
	handler.RegisterAdminOnly(group, limiter.Middleware(httpserver.ClientIPKey))

	first := perform(t, router, http.MethodGet, "/api/admin/users?query=test", "")
	if first.Code != http.StatusOK {
		t.Fatalf("первый запрос: статус = %d, тело %s", first.Code, first.Body.String())
	}
	second := perform(t, router, http.MethodGet, "/api/admin/users?query=test", "")
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("второй запрос: статус = %d", second.Code)
	}
}
