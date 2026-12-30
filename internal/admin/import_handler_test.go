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

	"oge-ege/internal/auth"
	"oge-ege/internal/content"
	"oge-ege/internal/shared/httpserver"
)

type fakeImportContent struct {
	ContentAdmin
	job      *content.ImportJob
	item     *content.ImportQueueItem
	matches  []content.ExternalTaskMatch
	external *content.ExternalTask
	decision content.ExternalMatchStatus
	mapping  *content.ImportItemMappingInput
	created  content.ImportJobInput
	preset   *content.ImportPreset
	clone    *content.ExamYearCloneReport
	filter   content.ImportItemFilter
}

func (f *fakeImportContent) CreateImportJob(_ context.Context, in content.ImportJobInput) (*content.ImportJob, error) {
	f.created = in
	f.job = &content.ImportJob{
		ID: uuid.Must(uuid.NewV7()), Kind: in.Kind, ExamYearID: in.ExamYearID,
		Status: content.ImportJobPending, Settings: in.Settings, CreatedBy: in.CreatedBy,
	}
	return f.job, nil
}

func (f *fakeImportContent) GetImportJob(context.Context, uuid.UUID) (*content.ImportJob, error) {
	return f.job, nil
}

func (f *fakeImportContent) CloneExamYear(_ context.Context, sourceYearID, targetYearID uuid.UUID, _ *uuid.UUID) (*content.ExamYearCloneReport, error) {
	if f.clone == nil {
		f.clone = &content.ExamYearCloneReport{SourceYearID: sourceYearID, TargetYearID: targetYearID}
	}

	return f.clone, nil
}

func (f *fakeImportContent) GetImportPreset(context.Context, uuid.UUID) (*content.ImportPreset, error) {
	if f.preset == nil {
		return nil, content.ErrNotFound
	}

	return f.preset, nil
}

func (f *fakeImportContent) ListImportJobs(context.Context, content.ImportJobFilter) ([]content.ImportJob, error) {
	if f.job == nil {
		return nil, nil
	}
	return []content.ImportJob{*f.job}, nil
}

func (f *fakeImportContent) StartImportJob(_ context.Context, _ uuid.UUID) (*content.ImportJob, error) {
	f.job.Status = content.ImportJobRunning
	return f.job, nil
}

func (f *fakeImportContent) PauseImportJob(_ context.Context, _ uuid.UUID) (*content.ImportJob, error) {
	f.job.Status = content.ImportJobPaused
	return f.job, nil
}

func (f *fakeImportContent) ResumeImportJob(_ context.Context, _ uuid.UUID) (*content.ImportJob, error) {
	f.job.Status = content.ImportJobRunning
	return f.job, nil
}

func (f *fakeImportContent) CancelImportJob(_ context.Context, _ uuid.UUID) (*content.ImportJob, error) {
	f.job.Status = content.ImportJobCancelled
	return f.job, nil
}

func (f *fakeImportContent) DeleteImportJob(_ context.Context, id uuid.UUID) error {
	if f.job != nil && f.job.Processed > 0 {
		return &content.DeleteConflictError{Message: "Нельзя удалить работу импорта: есть обработанные элементы"}
	}
	if f.job == nil || f.job.ID != id {
		return content.ErrNotFound
	}
	f.job = nil

	return nil
}

func (f *fakeImportContent) ListImportItems(_ context.Context, filter content.ImportItemFilter) ([]content.ImportQueueItem, error) {
	f.filter = filter
	if f.item == nil {
		return nil, nil
	}
	return []content.ImportQueueItem{*f.item}, nil
}

func (f *fakeImportContent) GetImportItem(context.Context, uuid.UUID) (*content.ImportQueueItem, error) {
	return f.item, nil
}

func (f *fakeImportContent) RetryImportItem(context.Context, uuid.UUID) (*content.ImportQueueItem, error) {
	f.item.Status = content.ImportItemPending
	f.item.Error = ""
	f.item.ReviewReason = ""

	return f.item, nil
}

func (f *fakeImportContent) CreateTaskDraftFromImportItem(_ context.Context, id uuid.UUID, _ *uuid.UUID) (*content.ImportQueueItem, error) {
	if f.item == nil || f.item.ID != id {
		return nil, content.ErrNotFound
	}
	if f.item.KimNumberID == nil || f.item.TopicID == nil || f.item.AnswerType == "" {
		return nil, &content.ValidationError{Field: "mapping", Message: "элемент не сопоставлен с номером КИМ и темой"}
	}
	taskID := uuid.Must(uuid.NewV7())
	f.item.TaskID = &taskID
	f.item.Status = content.ImportItemImported
	return f.item, nil
}

func (f *fakeImportContent) UpdateImportItemMapping(_ context.Context, id uuid.UUID, in content.ImportItemMappingInput) (*content.ImportQueueItem, error) {
	if f.item == nil || f.item.ID != id {
		return nil, content.ErrNotFound
	}
	f.mapping = &in
	f.item.AnswerType = in.AnswerType
	f.item.KimNumberID = &in.KimNumberID
	f.item.TopicID = in.TopicID

	return f.item, nil
}

func (f *fakeImportContent) ImportItemCounts(context.Context, uuid.UUID) (map[content.ImportItemStatus]int, error) {
	return map[content.ImportItemStatus]int{content.ImportItemVerified: 2}, nil
}

func (f *fakeImportContent) ImportReviewReport(context.Context, uuid.UUID) ([]content.ImportReasonCount, error) {
	return []content.ImportReasonCount{{Reason: "нет темы", Count: 1}}, nil
}

func (f *fakeImportContent) ListExternalMatches(context.Context, uuid.UUID) ([]content.ExternalTaskMatch, error) {
	return f.matches, nil
}

func (f *fakeImportContent) GetExternalTask(context.Context, uuid.UUID) (*content.ExternalTask, error) {
	return f.external, nil
}

func (f *fakeImportContent) DecideExternalMatch(_ context.Context, _ uuid.UUID, decision content.ExternalMatchStatus, decidedBy *uuid.UUID) (*content.ExternalTaskMatch, error) {
	f.decision = decision
	match := f.matches[0]
	match.Status = decision
	match.DecidedBy = decidedBy
	return &match, nil
}

func newImportContent() *fakeImportContent {
	externalID := uuid.Must(uuid.NewV7())
	return &fakeImportContent{
		job: &content.ImportJob{
			ID: uuid.Must(uuid.NewV7()), Kind: content.ImportKindFipiScan,
			ExamYearID: uuid.Must(uuid.NewV7()), Status: content.ImportJobPending,
		},
		item: &content.ImportQueueItem{
			ID: uuid.Must(uuid.NewV7()), Status: content.ImportItemMapped,
			Source: "fipi", ExternalID: "ext-1", StatementMD: "2+2",
		},
		matches: []content.ExternalTaskMatch{{
			ID: uuid.Must(uuid.NewV7()), ExternalTaskID: externalID, ImportItemID: uuid.Must(uuid.NewV7()),
			Score: 0.9, Method: content.ExternalMatchTextShingle, Status: content.ExternalMatchProposed,
		}},
		external: &content.ExternalTask{ID: externalID, Source: "sdamgia", ExternalID: "42", AnswerText: "4"},
	}
}

func TestAdminUpdateImportItemMapping(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	contentAdmin := newImportContent()
	contentAdmin.item.Status = content.ImportItemNeedsReview
	repo := &fakeAuditRepo{}
	service := newAdminService(contentAdmin, newFakeUsers(), repo)
	router := newAdminRouter(methodist, contentAdmin, service)
	kimID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())

	body := `{"answer_type":"extended","kim_number_id":"` + kimID.String() + `","topic_id":"` + topicID.String() + `"}`
	rec := perform(t, router, http.MethodPut, "/api/admin/import/items/"+contentAdmin.item.ID.String()+"/mapping", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var item importItemResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &item); err != nil {
		t.Fatalf("ответ не JSON: %v", err)
	}
	if item.AnswerType != "extended" || item.KimNumberID == nil || *item.KimNumberID != kimID || item.TopicID == nil || *item.TopicID != topicID {
		t.Fatalf("элемент = %+v", item)
	}
	if contentAdmin.mapping == nil || contentAdmin.mapping.KimNumberID != kimID {
		t.Fatalf("переданное сопоставление = %+v", contentAdmin.mapping)
	}
	if len(repo.entries) != 1 || repo.entries[0].Action != "update_mapping" || repo.entries[0].Entity != "import_item" {
		t.Fatalf("аудит = %+v", repo.entries)
	}

	rec = perform(t, router, http.MethodPut, "/api/admin/import/items/"+contentAdmin.item.ID.String()+"/mapping", `{"answer_type":"short","kim_number_id":"bad","topic_id":"bad"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
}

func TestAdminImportJobCreation(t *testing.T) {
	adminUser := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "admin@example.ru", Role: auth.RoleAdmin, Status: auth.StatusActive}
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	examYearID := uuid.Must(uuid.NewV7())

	t.Run("администратор создаёт работу", func(t *testing.T) {
		contentAdmin := newImportContent()
		repo := &fakeAuditRepo{}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		router := newAdminRouter(adminUser, contentAdmin, service)

		body := `{"kind":"fipi_scan","exam_year_id":"` + examYearID.String() + `","settings":{"page_size":10,"delay_ms":500,"source_bank":" OGE ","page_from":2,"page_to":7}}`
		rec := perform(t, router, http.MethodPost, "/api/admin/import/jobs", body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if contentAdmin.created.CreatedBy == nil || *contentAdmin.created.CreatedBy != adminUser.ID {
			t.Fatal("автор работы не проставлен")
		}
		if contentAdmin.created.Settings.SourceBank != content.ImportBankOGE {
			t.Fatalf("банк = %q, ожидался oge", contentAdmin.created.Settings.SourceBank)
		}
		if contentAdmin.created.Settings.PageFrom != 2 || contentAdmin.created.Settings.PageTo != 7 {
			t.Fatalf("диапазон страниц = %d..%d, ожидалось 2..7", contentAdmin.created.Settings.PageFrom, contentAdmin.created.Settings.PageTo)
		}
		if len(repo.entries) != 1 || repo.entries[0].Action != "create" || repo.entries[0].Entity != "import_job" {
			t.Fatalf("аудит = %+v", repo.entries)
		}
	})

	t.Run("методист не может создать работу", func(t *testing.T) {
		contentAdmin := newImportContent()
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		body := `{"kind":"fipi_scan","exam_year_id":"` + examYearID.String() + `"}`
		rec := perform(t, router, http.MethodPost, "/api/admin/import/jobs", body)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d", rec.Code)
		}
	})

	t.Run("некорректный учебный год", func(t *testing.T) {
		contentAdmin := newImportContent()
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(adminUser, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/import/jobs", `{"kind":"fipi_scan","exam_year_id":"bad"}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d", rec.Code)
		}
	})
}

func TestAdminImportJobViewAndControl(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	adminUser := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "admin@example.ru", Role: auth.RoleAdmin, Status: auth.StatusActive}
	contentAdmin := newImportContent()
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})

	t.Run("методист видит список работ", func(t *testing.T) {
		router := newAdminRouter(methodist, contentAdmin, service)
		rec := perform(t, router, http.MethodGet, "/api/admin/import/jobs", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Items []importJobResponse `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if len(body.Items) != 1 {
			t.Fatalf("работ = %d", len(body.Items))
		}
	})

	t.Run("методист не может запустить работу", func(t *testing.T) {
		router := newAdminRouter(methodist, contentAdmin, service)
		rec := perform(t, router, http.MethodPost, "/api/admin/import/jobs/"+contentAdmin.job.ID.String()+"/start", "")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d", rec.Code)
		}
	})

	t.Run("администратор ставит на паузу", func(t *testing.T) {
		contentAdmin.job.Status = content.ImportJobRunning
		repo := &fakeAuditRepo{}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		router := newAdminRouter(adminUser, contentAdmin, service)
		rec := perform(t, router, http.MethodPost, "/api/admin/import/jobs/"+contentAdmin.job.ID.String()+"/pause", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if len(repo.entries) != 1 || repo.entries[0].Action != "pause" {
			t.Fatalf("аудит = %+v", repo.entries)
		}
	})
}

func TestAdminDeleteImportJob(t *testing.T) {
	adminUser := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "admin@example.ru", Role: auth.RoleAdmin, Status: auth.StatusActive}
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}

	t.Run("администратор удаляет работу без прогресса", func(t *testing.T) {
		contentAdmin := newImportContent()
		repo := &fakeAuditRepo{}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		router := newAdminRouter(adminUser, contentAdmin, service)

		rec := perform(t, router, http.MethodDelete, "/api/admin/import/jobs/"+contentAdmin.job.ID.String(), "")
		if rec.Code != http.StatusNoContent {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if contentAdmin.job != nil {
			t.Fatal("работа не удалена")
		}
		if len(repo.entries) != 1 || repo.entries[0].Action != "delete" || repo.entries[0].Entity != "import_job" {
			t.Fatalf("аудит = %+v", repo.entries)
		}
	})

	t.Run("методист не может удалить работу", func(t *testing.T) {
		contentAdmin := newImportContent()
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodDelete, "/api/admin/import/jobs/"+contentAdmin.job.ID.String(), "")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d", rec.Code)
		}
	})

	t.Run("работу с обработанными элементами удалить нельзя", func(t *testing.T) {
		contentAdmin := newImportContent()
		contentAdmin.job.Processed = 1
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(adminUser, contentAdmin, service)

		rec := perform(t, router, http.MethodDelete, "/api/admin/import/jobs/"+contentAdmin.job.ID.String(), "")
		if rec.Code != http.StatusConflict {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})
}

func TestAdminImportItemCardAndMatchDecision(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	contentAdmin := newImportContent()
	repo := &fakeAuditRepo{}
	service := newAdminService(contentAdmin, newFakeUsers(), repo)
	router := newAdminRouter(methodist, contentAdmin, service)

	rec := perform(t, router, http.MethodGet, "/api/admin/import/items/"+contentAdmin.item.ID.String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var card importItemCardResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &card); err != nil {
		t.Fatalf("ответ не JSON: %v", err)
	}
	if len(card.Matches) != 1 || card.Matches[0].External == nil || card.Matches[0].External.AnswerText != "4" {
		t.Fatalf("карточка = %+v", card)
	}

	rec = perform(t, router, http.MethodPost, "/api/admin/import/matches/"+contentAdmin.matches[0].ID.String()+"/decide", `{"status":"accepted"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	if contentAdmin.decision != content.ExternalMatchAccepted {
		t.Fatalf("решение = %s", contentAdmin.decision)
	}
	if len(repo.entries) != 1 || repo.entries[0].Action != "decide" {
		t.Fatalf("аудит = %+v", repo.entries)
	}

	rec = perform(t, router, http.MethodPost, "/api/admin/import/matches/"+contentAdmin.matches[0].ID.String()+"/decide", `{"status":"bad"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("статус = %d", rec.Code)
	}
}

func TestAdminCreateImportItemDraft(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}

	t.Run("методист создаёт черновик", func(t *testing.T) {
		contentAdmin := newImportContent()
		contentAdmin.item.Status = content.ImportItemNeedsReview
		contentAdmin.item.AnswerType = string(content.AnswerTypeShort)
		contentAdmin.item.KimNumberID = uuidPtr(uuid.Must(uuid.NewV7()))
		contentAdmin.item.TopicID = uuidPtr(uuid.Must(uuid.NewV7()))
		repo := &fakeAuditRepo{}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/import/items/"+contentAdmin.item.ID.String()+"/draft", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var item importItemResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &item); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if item.TaskID == nil || item.Status != string(content.ImportItemImported) {
			t.Fatalf("ответ = %+v, ожидался task_id и imported", item)
		}
		if len(repo.entries) != 1 || repo.entries[0].Action != "create_draft" ||
			repo.entries[0].Entity != "import_item" || repo.entries[0].ActorID != methodist.ID {
			t.Fatalf("аудит = %+v", repo.entries)
		}
		if !strings.Contains(string(repo.entries[0].After), item.TaskID.String()) {
			t.Fatalf("в аудите нет task_id: %s", repo.entries[0].After)
		}
	})

	t.Run("без сопоставления ошибка", func(t *testing.T) {
		contentAdmin := newImportContent()
		contentAdmin.item.Status = content.ImportItemNeedsReview
		repo := &fakeAuditRepo{}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/import/items/"+contentAdmin.item.ID.String()+"/draft", "")
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if contentAdmin.item.TaskID != nil || len(repo.entries) != 0 {
			t.Fatalf("элемент или аудит изменены при ошибке: %+v", contentAdmin.item)
		}
	})

	t.Run("ученику запрещено", func(t *testing.T) {
		contentAdmin := newImportContent()
		contentAdmin.item.Status = content.ImportItemNeedsReview
		contentAdmin.item.AnswerType = string(content.AnswerTypeShort)
		contentAdmin.item.KimNumberID = uuidPtr(uuid.Must(uuid.NewV7()))
		contentAdmin.item.TopicID = uuidPtr(uuid.Must(uuid.NewV7()))
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(student, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/import/items/"+contentAdmin.item.ID.String()+"/draft", "")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if contentAdmin.item.TaskID != nil {
			t.Fatal("черновик создан при отказе доступа")
		}
	})

	t.Run("требуется CSRF", func(t *testing.T) {
		contentAdmin := newImportContent()
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		gin.SetMode(gin.TestMode)
		handler := NewHandler(contentAdmin, service, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
		csrf := httpserver.NewCSRF("secret", false, nil)
		router := gin.New()
		router.Use(func(c *gin.Context) {
			auth.WithUser(c, methodist)
			c.Next()
		})
		router.Use(csrf.Middleware())
		handler.Register(router.Group("/api/admin"))

		request := httptest.NewRequest(http.MethodPost, "/api/admin/import/items/"+contentAdmin.item.ID.String()+"/draft", nil)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, ожидался 403 без CSRF-токена", recorder.Code)
		}
	})
}

func uuidPtr(id uuid.UUID) *uuid.UUID {
	return &id
}

func TestAdminRetryImportItem(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	contentAdmin := newImportContent()
	contentAdmin.item.Status = content.ImportItemNeedsReview
	contentAdmin.item.ReviewReason = "нет темы"
	repo := &fakeAuditRepo{}
	service := newAdminService(contentAdmin, newFakeUsers(), repo)
	router := newAdminRouter(methodist, contentAdmin, service)

	rec := perform(t, router, http.MethodPost, "/api/admin/import/items/"+contentAdmin.item.ID.String()+"/retry", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var item importItemResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &item); err != nil {
		t.Fatalf("ответ не JSON: %v", err)
	}
	if item.Status != string(content.ImportItemPending) {
		t.Fatalf("статус элемента = %q", item.Status)
	}
	if item.ReviewReason != "" || item.Error != "" {
		t.Fatalf("причина не очищена: %q / %q", item.ReviewReason, item.Error)
	}
	if len(repo.entries) != 1 || repo.entries[0].Action != "retry" {
		t.Fatalf("аудит = %+v", repo.entries)
	}
}

func TestAdminImportItemsCursor(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	contentAdmin := newImportContent()
	contentAdmin.item.UpdatedAt = time.Date(2026, time.December, 30, 12, 0, 0, 123456000, time.UTC)
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	router := newAdminRouter(methodist, contentAdmin, service)
	basePath := "/api/admin/import/jobs/" + contentAdmin.job.ID.String() + "/items"

	rec := perform(t, router, http.MethodGet, basePath+"?limit=1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		NextCursor any `json:"next_cursor"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("ответ не JSON: %v", err)
	}
	cursor, ok := body.NextCursor.(string)
	if !ok || cursor == "" {
		t.Fatalf("курсор = %#v", body.NextCursor)
	}
	if contentAdmin.filter.Cursor != nil {
		t.Fatalf("курсор первой страницы = %+v", contentAdmin.filter.Cursor)
	}

	rec = perform(t, router, http.MethodGet, basePath+"?limit=1&cursor="+cursor, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	if contentAdmin.filter.Cursor == nil || contentAdmin.filter.Cursor.ID != contentAdmin.item.ID ||
		!contentAdmin.filter.Cursor.UpdatedAt.Equal(contentAdmin.item.UpdatedAt) {
		t.Fatalf("переданный курсор = %+v", contentAdmin.filter.Cursor)
	}

	rec = perform(t, router, http.MethodGet, basePath+"?cursor=bad", "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
}

func TestAdminImportCSRFRequired(t *testing.T) {
	adminUser := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "admin@example.ru", Role: auth.RoleAdmin, Status: auth.StatusActive}
	contentAdmin := newImportContent()
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})

	gin.SetMode(gin.TestMode)
	handler := NewHandler(contentAdmin, service, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	csrf := httpserver.NewCSRF("secret", false, nil)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		auth.WithUser(c, adminUser)
		c.Next()
	})
	router.Use(csrf.Middleware())
	handler.Register(router.Group("/api/admin"))

	request := httptest.NewRequest(http.MethodPost, "/api/admin/import/jobs", strings.NewReader(`{}`))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("статус = %d, ожидался 403 без CSRF-токена", recorder.Code)
	}
}

func TestAdminImportPreset(t *testing.T) {
	adminUser := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "admin@example.ru", Role: auth.RoleAdmin, Status: auth.StatusActive}
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	examYearID := uuid.Must(uuid.NewV7())

	t.Run("администратор получает сохранённые настройки", func(t *testing.T) {
		contentAdmin := newImportContent()
		contentAdmin.preset = &content.ImportPreset{
			ExamID: uuid.Must(uuid.NewV7()), SourceBank: content.ImportBankOGE,
			ProjectGUID: "DE0E276E497AB3784C3FC4CC20248DC0",
		}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(adminUser, contentAdmin, service)

		rec := perform(t, router, http.MethodGet, "/api/admin/import/presets?exam_year_id="+examYearID.String(), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var response importPresetResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatalf("разобрать ответ: %v", err)
		}
		if response.ProjectGUID != "DE0E276E497AB3784C3FC4CC20248DC0" || response.SourceBank != "oge" {
			t.Fatalf("ответ = %+v", response)
		}
	})

	t.Run("без сохранённых настроек возвращается пустое значение", func(t *testing.T) {
		contentAdmin := newImportContent()
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(adminUser, contentAdmin, service)

		rec := perform(t, router, http.MethodGet, "/api/admin/import/presets?exam_year_id="+examYearID.String(), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var response importPresetResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatalf("разобрать ответ: %v", err)
		}
		if response.ProjectGUID != "" || response.SourceBank != "" {
			t.Fatalf("ответ = %+v, ожидалось пустое значение", response)
		}
	})

	t.Run("методист не получает доступ", func(t *testing.T) {
		contentAdmin := newImportContent()
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodGet, "/api/admin/import/presets?exam_year_id="+examYearID.String(), "")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, ожидался 403", rec.Code)
		}
	})
}

func TestAdminCloneExamYear(t *testing.T) {
	adminUser := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "admin@example.ru", Role: auth.RoleAdmin, Status: auth.StatusActive}
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	sourceID := uuid.Must(uuid.NewV7())
	targetID := uuid.Must(uuid.NewV7())

	t.Run("администратор переносит год", func(t *testing.T) {
		contentAdmin := newImportContent()
		contentAdmin.clone = &content.ExamYearCloneReport{
			SourceYearID: sourceID, TargetYearID: targetID, TasksCopied: 10, TasksSkipped: 2,
			MissingNumbers: []int{7},
		}
		repo := &fakeAuditRepo{}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		router := newAdminRouter(adminUser, contentAdmin, service)

		body := `{"source_exam_year_id":"` + sourceID.String() + `","target_exam_year_id":"` + targetID.String() + `"}`
		rec := perform(t, router, http.MethodPost, "/api/admin/import/clone-year", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var response cloneExamYearResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatalf("разобрать ответ: %v", err)
		}
		if response.TasksCopied != 10 || len(response.MissingNumbers) != 1 {
			t.Fatalf("ответ = %+v", response)
		}
		if len(repo.entries) != 1 || repo.entries[0].Action != "clone" || repo.entries[0].Entity != "exam_year" {
			t.Fatalf("аудит = %+v", repo.entries)
		}
	})

	t.Run("методист не может перенести год", func(t *testing.T) {
		contentAdmin := newImportContent()
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		body := `{"source_exam_year_id":"` + sourceID.String() + `","target_exam_year_id":"` + targetID.String() + `"}`
		rec := perform(t, router, http.MethodPost, "/api/admin/import/clone-year", body)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, ожидался 403", rec.Code)
		}
	})
}
