package admin

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/content"
)

type kesContent struct {
	ContentAdmin
	snapshot        *content.KesSnapshotView
	snapshotErr     error
	preview         *content.KesImportPreview
	previewErr      error
	applyResult     *content.KesImportResult
	applyErr        error
	topicPreview    *content.KesTopicGenerationPreview
	topicPreviewErr error
	topicApply      *content.KesTopicGenerationResult
	topicApplyErr   error
	element         *content.KesElement
	bindErr         error
	boundTopic      *uuid.UUID
}

func (f *kesContent) GetKesSnapshot(context.Context, uuid.UUID) (*content.KesSnapshotView, error) {
	return f.snapshot, f.snapshotErr
}

func (f *kesContent) PreviewKesImport(context.Context, uuid.UUID) (*content.KesImportPreview, error) {
	return f.preview, f.previewErr
}

func (f *kesContent) ApplyKesImport(context.Context, uuid.UUID, []byte) (*content.KesImportResult, error) {
	return f.applyResult, f.applyErr
}

func (f *kesContent) PreviewKesTopicGeneration(context.Context, uuid.UUID) (*content.KesTopicGenerationPreview, error) {
	return f.topicPreview, f.topicPreviewErr
}

func (f *kesContent) ApplyKesTopicGeneration(context.Context, uuid.UUID) (*content.KesTopicGenerationResult, error) {
	return f.topicApply, f.topicApplyErr
}

func (f *kesContent) BindKesElementTopic(_ context.Context, _ uuid.UUID, topicID *uuid.UUID) (*content.KesElement, error) {
	f.boundTopic = topicID
	return f.element, f.bindErr
}

func TestKesHandlerOperations(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
	examYearID := uuid.Must(uuid.NewV7())
	elementID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	hash := []byte{1, 2, 3}

	t.Run("просмотр снимка методистом", func(t *testing.T) {
		contentAdmin := &kesContent{snapshot: &content.KesSnapshotView{
			Codifier: &content.KesCodifier{ID: uuid.Must(uuid.NewV7()), ExamYearID: examYearID, Source: "bank", SourceHash: hash},
			Elements: []content.KesElement{{ID: elementID, Code: "1.1", Title: "Тема"}},
		}}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodGet, "/api/admin/kes-codifier?exam_year_id="+examYearID.String(), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body kesSnapshotResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.Codifier == nil || body.Codifier.SourceHash != hex.EncodeToString(hash) {
			t.Fatalf("снимок = %+v", body)
		}
	})

	t.Run("пустой снимок", func(t *testing.T) {
		contentAdmin := &kesContent{snapshotErr: content.ErrNotFound}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodGet, "/api/admin/kes-codifier?exam_year_id="+examYearID.String(), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d", rec.Code)
		}
		var body kesSnapshotResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.Codifier != nil {
			t.Fatalf("ожидалось пустое состояние, получено %+v", body.Codifier)
		}
	})

	t.Run("без учебного года", func(t *testing.T) {
		contentAdmin := &kesContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodGet, "/api/admin/kes-codifier", "")
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d", rec.Code)
		}
	})

	t.Run("предпросмотр и применение методистом", func(t *testing.T) {
		repo := &fakeAuditRepo{}
		contentAdmin := &kesContent{
			preview:     &content.KesImportPreview{SourceHash: hash, Diff: content.KesDiff{Added: []content.KesDiffItem{{Code: "1"}}}},
			applyResult: &content.KesImportResult{SourceHash: hash, Added: 1},
		}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/kes-codifier/preview", `{"exam_year_id":"`+examYearID.String()+`"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("предпросмотр: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var preview kesPreviewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if preview.SourceHash != hex.EncodeToString(hash) || len(preview.Added) != 1 {
			t.Fatalf("предпросмотр = %+v", preview)
		}

		rec = perform(t, router, http.MethodPost, "/api/admin/kes-codifier/apply",
			`{"exam_year_id":"`+examYearID.String()+`","source_hash":"`+hex.EncodeToString(hash)+`"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("применение: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if len(repo.entries) != 2 || repo.entries[0].Action != "import" || repo.entries[1].Action != "apply" {
			t.Fatalf("аудит = %+v", repo.entries)
		}
	})

	t.Run("конфликт хеша", func(t *testing.T) {
		contentAdmin := &kesContent{applyErr: content.ErrConflict}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/kes-codifier/apply",
			`{"exam_year_id":"`+examYearID.String()+`","source_hash":"`+hex.EncodeToString(hash)+`"}`)
		if rec.Code != http.StatusConflict {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("привязка элемента к теме", func(t *testing.T) {
		repo := &fakeAuditRepo{}
		contentAdmin := &kesContent{element: &content.KesElement{ID: elementID, Code: "1.1", Title: "Тема"}}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPut, "/api/admin/kes-codifier/elements/"+elementID.String()+"/topic",
			`{"topic_id":"`+topicID.String()+`"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if contentAdmin.boundTopic == nil || *contentAdmin.boundTopic != topicID {
			t.Fatalf("передана тема %v", contentAdmin.boundTopic)
		}
		if len(repo.entries) != 1 || repo.entries[0].Action != "bind_topic" {
			t.Fatalf("аудит = %+v", repo.entries)
		}
	})

	t.Run("генерация тем: предпросмотр и применение", func(t *testing.T) {
		repo := &fakeAuditRepo{}
		contentAdmin := &kesContent{
			topicPreview: &content.KesTopicGenerationPreview{
				Create:       []content.KesTopicCreation{{Code: "1", Title: "Числа", OrderIndex: 0}},
				Skipped:      []string{"1.1"},
				BindingCount: 2,
			},
			topicApply: &content.KesTopicGenerationResult{Created: 1, Bound: 2, Skipped: 1},
		}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/kes-codifier/topics/preview", `{"exam_year_id":"`+examYearID.String()+`"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("предпросмотр: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var preview kesTopicGenerationPreviewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if len(preview.Create) != 1 || preview.Create[0].Code != "1" || preview.BindingCount != 2 || len(preview.Skipped) != 1 {
			t.Fatalf("предпросмотр = %+v", preview)
		}

		rec = perform(t, router, http.MethodPost, "/api/admin/kes-codifier/topics/apply", `{"exam_year_id":"`+examYearID.String()+`"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("применение: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var applied kesTopicGenerationApplyResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &applied); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if applied.Created != 1 || applied.Bound != 2 || applied.Skipped != 1 {
			t.Fatalf("результат = %+v", applied)
		}
		if len(repo.entries) != 2 || repo.entries[0].Action != "generate_topics" || repo.entries[1].Action != "generate_topics" {
			t.Fatalf("аудит = %+v", repo.entries)
		}
	})

	t.Run("генерация тем без снимка", func(t *testing.T) {
		contentAdmin := &kesContent{topicPreviewErr: content.ErrKesSnapshotMissing}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/kes-codifier/topics/preview", `{"exam_year_id":"`+examYearID.String()+`"}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("доступ ученику запрещён", func(t *testing.T) {
		contentAdmin := &kesContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(student, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/kes-codifier/preview", `{"exam_year_id":"`+examYearID.String()+`"}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d", rec.Code)
		}
		rec = perform(t, router, http.MethodPut, "/api/admin/kes-codifier/elements/"+elementID.String()+"/topic", `{"topic_id":null}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d", rec.Code)
		}
		rec = perform(t, router, http.MethodPost, "/api/admin/kes-codifier/topics/preview", `{"exam_year_id":"`+examYearID.String()+`"}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d", rec.Code)
		}
		rec = perform(t, router, http.MethodPost, "/api/admin/kes-codifier/topics/apply", `{"exam_year_id":"`+examYearID.String()+`"}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d", rec.Code)
		}
	})
}

func TestKesHandlerErrors(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	examYearID := uuid.Must(uuid.NewV7())

	t.Run("источник недоступен", func(t *testing.T) {
		contentAdmin := &kesContent{previewErr: content.ErrKesSource}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/kes-codifier/preview", `{"exam_year_id":"`+examYearID.String()+`"}`)
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("нет проекта банка", func(t *testing.T) {
		contentAdmin := &kesContent{previewErr: content.ErrKesConfig}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/kes-codifier/preview", `{"exam_year_id":"`+examYearID.String()+`"}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})
}
