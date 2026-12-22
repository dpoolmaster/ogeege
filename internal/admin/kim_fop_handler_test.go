package admin

import (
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

func TestKimFopLinksHandlerViewAndAccess(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	adminUser := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "admin@example.ru", Role: auth.RoleAdmin, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
	examYearID := uuid.Must(uuid.NewV7())
	documentID := uuid.Must(uuid.NewV7())
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

	t.Run("просмотр текущих связей методистом", func(t *testing.T) {
		fake := &kimFopAdminContent{view: &content.KimFopLinksView{
			ExamYear: &content.ExamYear{ID: examYearID, Year: 2027},
			Links: []content.KimContentElement{
				{ID: uuid.Must(uuid.NewV7()), ExamYearID: examYearID, KimNumber: 1, FopDocumentID: documentID, ContentCode: "146.4.2.1"},
			},
			FopDocument: &content.FopDocument{ID: documentID, OrderNumber: "370", OrderDate: now, RevisionDate: now},
		}}
		service := newAdminService(fake, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, fake, service)

		rec := perform(t, router, http.MethodGet, "/api/admin/kim-fop-links?exam_year_id="+examYearID.String(), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body kimFopLinksViewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.ExamYearID != examYearID || body.Year != 2027 || len(body.Links) != 1 || body.Links[0].KimNumber != 1 ||
			body.FopDocument == nil || body.FopDocument.ID != documentID || body.FopDocument.OrderNumber != "370" {
			t.Fatalf("связи = %+v", body)
		}
	})

	t.Run("пустой снимок связей", func(t *testing.T) {
		fake := &kimFopAdminContent{view: &content.KimFopLinksView{ExamYear: &content.ExamYear{ID: examYearID, Year: 2027}}}
		service := newAdminService(fake, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, fake, service)

		rec := perform(t, router, http.MethodGet, "/api/admin/kim-fop-links?exam_year_id="+examYearID.String(), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body kimFopLinksViewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.FopDocument != nil || body.Links == nil || len(body.Links) != 0 {
			t.Fatalf("пустой снимок = %+v", body)
		}
	})

	t.Run("без учебного года", func(t *testing.T) {
		fake := &kimFopAdminContent{}
		service := newAdminService(fake, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, fake, service)

		rec := perform(t, router, http.MethodGet, "/api/admin/kim-fop-links", "")
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if fake.getCalled {
			t.Fatal("сервис вызван без учебного года")
		}
	})

	t.Run("администратор имеет доступ", func(t *testing.T) {
		fake := &kimFopAdminContent{view: &content.KimFopLinksView{ExamYear: &content.ExamYear{ID: examYearID, Year: 2027}}}
		service := newAdminService(fake, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(adminUser, fake, service)

		rec := perform(t, router, http.MethodGet, "/api/admin/kim-fop-links?exam_year_id="+examYearID.String(), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("ученик не видит данные и не может импортировать", func(t *testing.T) {
		fake := &kimFopAdminContent{view: &content.KimFopLinksView{}, preview: &content.KimFopLinksPreview{}}
		repo := &fakeAuditRepo{}
		service := newAdminService(fake, newFakeUsers(), repo)
		router := newAdminRouter(student, fake, service)

		rec := perform(t, router, http.MethodGet, "/api/admin/kim-fop-links?exam_year_id="+examYearID.String(), "")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("GET статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, multipartFopRequest(t, "/api/admin/kim-fop-links/preview",
			map[string]string{"exam_year_id": examYearID.String()}, "oge-2027.json", []byte(`[]`)))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("preview статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, multipartFopRequest(t, "/api/admin/kim-fop-links/apply",
			map[string]string{"exam_year_id": examYearID.String(), "source_hash": "010203", "fop_document_id": documentID.String()},
			"oge-2027.json", []byte(`[]`)))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("apply статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if fake.getCalled || fake.previewCalled || fake.applyCalled || len(repo.entries) != 0 {
			t.Fatal("запрещённая роль вызвала сервис или записала аудит")
		}
	})
}

func TestKimFopLinksHandlerPreviewAndApply(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	examYearID := uuid.Must(uuid.NewV7())
	documentID := uuid.Must(uuid.NewV7())
	hash := []byte{1, 2, 3}
	fileData := []byte(`[{"task_number":1,"content_code":"146.4.2.1"}]`)
	document := &content.FopDocument{
		ID: documentID, OrderNumber: "370", OrderDate: time.Date(2023, 5, 18, 0, 0, 0, 0, time.UTC),
		RevisionDate: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC),
	}

	t.Run("предпросмотр", func(t *testing.T) {
		fake := &kimFopAdminContent{preview: &content.KimFopLinksPreview{
			ExamYearID: examYearID, SourceHash: hash, FopDocument: document, LinkCount: 2,
			Pairs:   []content.KimFopLinkPair{{Index: 0, TaskNumber: 1, ContentCode: "146.4.2.1"}, {Index: 1, TaskNumber: 2, ContentCode: "146.5.2.1"}},
			Added:   []content.KimFopLinkPair{{TaskNumber: 2, ContentCode: "146.5.2.1"}},
			Removed: []content.KimFopLinkPair{{TaskNumber: 3, ContentCode: "146.6.2"}},
		}}
		repo := &fakeAuditRepo{}
		service := newAdminService(fake, newFakeUsers(), repo)
		router := newAdminRouter(methodist, fake, service)

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, multipartFopRequest(t, "/api/admin/kim-fop-links/preview",
			map[string]string{"exam_year_id": examYearID.String()}, "oge-2027-codes.json", fileData))
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body kimFopPreviewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.SourceHash != "010203" || body.FopDocument == nil || body.FopDocument.ID != documentID ||
			body.LinkCount != 2 || len(body.Pairs) != 2 || len(body.Added) != 1 || len(body.Removed) != 1 || !body.CanApply {
			t.Fatalf("предпросмотр = %+v", body)
		}
		if fake.capturedFile != "oge-2027-codes.json" || string(fake.capturedData) != string(fileData) {
			t.Fatalf("передан файл %q (%d байт)", fake.capturedFile, len(fake.capturedData))
		}
		if len(repo.entries) != 1 || repo.entries[0].Action != "preview" || repo.entries[0].Entity != "kim_fop_links" || repo.entries[0].ActorID != methodist.ID {
			t.Fatalf("аудит = %+v", repo.entries)
		}
	})

	t.Run("предпросмотр с ошибками валидации", func(t *testing.T) {
		index := 1
		fake := &kimFopAdminContent{preview: &content.KimFopLinksPreview{
			ExamYearID: examYearID, SourceHash: hash, LinkCount: 1,
			Pairs: []content.KimFopLinkPair{{Index: 0, TaskNumber: 1, ContentCode: "146.4.2.1"}},
			Errors: []content.KimFopImportError{
				{Index: &index, Field: "content_code", Message: "код \"bad\" не найден"},
			},
		}}
		service := newAdminService(fake, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, fake, service)

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, multipartFopRequest(t, "/api/admin/kim-fop-links/preview",
			map[string]string{"exam_year_id": examYearID.String()}, "oge-2027-codes.json", fileData))
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body kimFopPreviewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.CanApply || body.FopDocument != nil || len(body.Errors) != 1 || body.Errors[0].Index == nil || *body.Errors[0].Index != 1 || body.Errors[0].Field != "content_code" {
			t.Fatalf("предпросмотр с ошибками = %+v", body)
		}
	})

	t.Run("применение", func(t *testing.T) {
		fake := &kimFopAdminContent{applyResult: &content.KimFopLinksApplyResult{
			ExamYearID: examYearID, SourceHash: hash, FopDocument: document, LinkCount: 2,
			Added:   []content.KimFopLinkPair{{TaskNumber: 2, ContentCode: "146.5.2.1"}},
			Removed: []content.KimFopLinkPair{{TaskNumber: 3, ContentCode: "146.6.2"}},
		}}
		repo := &fakeAuditRepo{}
		service := newAdminService(fake, newFakeUsers(), repo)
		router := newAdminRouter(methodist, fake, service)

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, multipartFopRequest(t, "/api/admin/kim-fop-links/apply",
			map[string]string{"exam_year_id": examYearID.String(), "source_hash": "010203", "fop_document_id": documentID.String()},
			"oge-2027-codes.json", fileData))
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body kimFopApplyResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.SourceHash != "010203" || body.Added != 1 || body.Removed != 1 || body.LinkCount != 2 || body.FopDocument == nil {
			t.Fatalf("результат применения = %+v", body)
		}
		if string(fake.capturedHash) != string(hash) || fake.capturedDocID != documentID || string(fake.capturedData) != string(fileData) {
			t.Fatalf("переданы параметры: хеш %x, документ %s", fake.capturedHash, fake.capturedDocID)
		}
		if len(repo.entries) != 1 || repo.entries[0].Action != "apply" || repo.entries[0].ActorID != methodist.ID {
			t.Fatalf("аудит = %+v", repo.entries)
		}
	})

	t.Run("ошибки применения и валидации запроса", func(t *testing.T) {
		fake := &kimFopAdminContent{applyErr: &content.ValidationError{Field: "task_number", Message: "номер КИМ отсутствует"}}
		service := newAdminService(fake, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, fake, service)

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, multipartFopRequest(t, "/api/admin/kim-fop-links/apply",
			map[string]string{"exam_year_id": examYearID.String(), "source_hash": "010203", "fop_document_id": documentID.String()},
			"oge-2027-codes.json", fileData))
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "task_number") {
			t.Fatalf("ошибка валидации: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}

		fake.applyErr = content.ErrConflict
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, multipartFopRequest(t, "/api/admin/kim-fop-links/apply",
			map[string]string{"exam_year_id": examYearID.String(), "source_hash": "010203", "fop_document_id": documentID.String()},
			"oge-2027-codes.json", fileData))
		if rec.Code != http.StatusConflict {
			t.Fatalf("конфликт: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}

		for _, testCase := range []struct {
			name     string
			fields   map[string]string
			filename string
		}{
			{name: "без файла", fields: map[string]string{"exam_year_id": examYearID.String()}, filename: ""},
			{name: "некорректный хеш", fields: map[string]string{"exam_year_id": examYearID.String(), "source_hash": "zz", "fop_document_id": documentID.String()}, filename: "oge-2027-codes.json"},
			{name: "без редакции ФОП", fields: map[string]string{"exam_year_id": examYearID.String(), "source_hash": "010203"}, filename: "oge-2027-codes.json"},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, multipartFopRequest(t, "/api/admin/kim-fop-links/apply", testCase.fields, testCase.filename, fileData))
				if rec.Code != http.StatusUnprocessableEntity {
					t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
				}
			})
		}
	})
}

func TestKimFopLinksHandlerRequiresCSRF(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	csrf := httpserver.NewCSRF("test-secret", false, nil)
	fake := &kimFopAdminContent{
		view:    &content.KimFopLinksView{},
		preview: &content.KimFopLinksPreview{SourceHash: []byte{1}},
	}
	service := newAdminService(fake, newFakeUsers(), &fakeAuditRepo{})
	handler := NewHandler(fake, service, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		auth.WithUser(c, methodist)
		c.Next()
	})
	router.Use(csrf.Middleware())
	handler.Register(router.Group("/api/admin"))

	examYearID := uuid.Must(uuid.NewV7())
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, multipartFopRequest(t, "/api/admin/kim-fop-links/preview",
		map[string]string{"exam_year_id": examYearID.String()}, "oge-2027-codes.json", []byte(`[]`)))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("без CSRF статус = %d, тело = %s", rec.Code, rec.Body.String())
	}

	rec = perform(t, router, http.MethodGet, "/api/admin/kim-fop-links?exam_year_id="+examYearID.String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var token string
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "csrf_token" {
			token = cookie.Value
		}
	}
	if token == "" {
		t.Fatal("CSRF-cookie не выдана")
	}
	request := multipartFopRequest(t, "/api/admin/kim-fop-links/preview",
		map[string]string{"exam_year_id": examYearID.String()}, "oge-2027-codes.json", []byte(`[]`))
	request.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})
	request.Header.Set("X-CSRF-Token", token)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, request)
	if rec.Code != http.StatusOK {
		t.Fatalf("с CSRF статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
}
