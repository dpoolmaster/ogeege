package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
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

type fakeFopContent struct {
	ContentAdmin
	documents    []content.FopDocument
	chapters     []content.FopChapter
	tree         *content.FopChapterTree
	preview      *content.FopImportPreview
	previewErr   error
	applyResult  *content.FopImportResult
	applyErr     error
	node         *content.FopNode
	nodeErr      error
	row          *content.FopTableRow
	rowErr       error
	capturedFile string
	capturedData []byte
	capturedHash []byte
	confirm      bool
	nodePatch    map[string]json.RawMessage
	rowPatch     map[string]json.RawMessage
	listCalled   bool
}

func (f *fakeFopContent) ListFopDocuments(context.Context) ([]content.FopDocument, error) {
	f.listCalled = true
	return f.documents, nil
}

func (f *fakeFopContent) ListFopChapters(context.Context, uuid.UUID) ([]content.FopChapter, error) {
	f.listCalled = true
	return f.chapters, nil
}

func (f *fakeFopContent) GetFopChapterTree(context.Context, uuid.UUID, string) (*content.FopChapterTree, error) {
	f.listCalled = true
	return f.tree, nil
}

func (f *fakeFopContent) PreviewFopImport(_ context.Context, filename string, data []byte) (*content.FopImportPreview, error) {
	f.capturedFile = filename
	f.capturedData = append([]byte(nil), data...)
	return f.preview, f.previewErr
}

func (f *fakeFopContent) ApplyFopImport(_ context.Context, filename string, data, expectedHash []byte, confirmOverwrite bool) (*content.FopImportResult, error) {
	f.capturedFile = filename
	f.capturedData = append([]byte(nil), data...)
	f.capturedHash = append([]byte(nil), expectedHash...)
	f.confirm = confirmOverwrite
	return f.applyResult, f.applyErr
}

func (f *fakeFopContent) UpdateFopNode(_ context.Context, _ uuid.UUID, patch content.FopNodePatch) (*content.FopNode, error) {
	f.nodePatch = patch.Fields
	if _, forbidden := patch.Fields["parent_id"]; forbidden {
		return nil, &content.ValidationError{Field: "parent_id", Message: "поле нельзя изменять или оно неизвестно"}
	}
	return f.node, f.nodeErr
}

func (f *fakeFopContent) UpdateFopTableRow(_ context.Context, _ uuid.UUID, patch content.FopTableRowPatch) (*content.FopTableRow, error) {
	f.rowPatch = patch.Fields
	if _, forbidden := patch.Fields["parent_row_id"]; forbidden {
		return nil, &content.ValidationError{Field: "parent_row_id", Message: "поле нельзя изменять или оно неизвестно"}
	}
	return f.row, f.rowErr
}

func fopTestChapterMeta() content.FopDocumentMeta {
	return content.FopDocumentMeta{
		OrderNumber: "370", OrderDate: time.Date(2023, 5, 18, 0, 0, 0, 0, time.UTC),
		RevisionDate: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC),
		SourceFile:   "fop.pdf", SourceTitle: "Приказ", TotalPages: 5683,
		ChapterCode: "19", ChapterTitle: "Глава 19",
	}
}

func testFopTree() *content.FopChapterTree {
	documentID := uuid.Must(uuid.NewV7())
	chapterID := uuid.Must(uuid.NewV7())
	sectionID := uuid.Must(uuid.NewV7())
	tableID := uuid.Must(uuid.NewV7())
	rowID := uuid.Must(uuid.NewV7())
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	return &content.FopChapterTree{
		Document: &content.FopDocument{
			ID: documentID, OrderNumber: "370", OrderDate: time.Date(2023, 5, 18, 0, 0, 0, 0, time.UTC),
			RevisionDate: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC), SourceFile: "fop.pdf",
			SourceTitle: "Приказ", TotalPages: 5683, CreatedAt: now, UpdatedAt: now,
		},
		Chapter: &content.FopChapter{
			NodeID: chapterID, DocumentID: documentID, Code: "19", Title: "Глава 19",
			Heading: "19. Глава", SourceID: "19", PageStart: 20, PageEnd: 187, UpdatedAt: now,
		},
		Nodes: []content.FopNode{
			{ID: chapterID, DocumentID: documentID, NodeType: content.FopNodeChapter, SourceID: "19", Code: "19", OrderIndex: 1, Heading: "19. Глава", Title: "Глава 19", PageStart: 20, PageEnd: 187, CreatedAt: now, UpdatedAt: now},
			{ID: sectionID, DocumentID: documentID, ParentID: &chapterID, NodeType: content.FopNodeSection, SourceID: "19.1", Code: "19.1", OrderIndex: 1, Heading: "19.1. Раздел", Title: "Раздел", PageStart: 20, PageEnd: 20, CreatedAt: now, UpdatedAt: now},
			{ID: tableID, DocumentID: documentID, ParentID: &sectionID, NodeType: content.FopNodeTable, SourceID: "19.1.table.1", OrderIndex: 2, Caption: "Таблица 1", Title: "Требования", Columns: []content.FopColumn{{Key: "code", Label: "Код"}, {Key: "content", Label: "Содержание"}}, PageStart: 21, PageEnd: 22, CreatedAt: now, UpdatedAt: now},
		},
		Rows: []content.FopTableRow{
			{ID: rowID, TableNodeID: tableID, SourceID: "r1", RowType: content.FopRowItem, Code: "1", Text: "Строка", OrderIndex: 1, CreatedAt: now, UpdatedAt: now},
		},
	}
}

func multipartFopRequest(t *testing.T, path string, fields map[string]string, filename string, data []byte) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	if filename != "" {
		part, err := writer.CreateFormFile("file", filename)
		if err != nil {
			t.Fatalf("создать multipart-поле file: %v", err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatalf("записать файл: %v", err)
		}
	}
	for name, value := range fields {
		if err := writer.WriteField(name, value); err != nil {
			t.Fatalf("записать поле %s: %v", name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("закрыть multipart: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, path, &buf)
	request.Header.Set("Content-Type", writer.FormDataContentType())

	return request
}

func TestFopHandlerReadsAndAccess(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	adminUser := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "admin@example.ru", Role: auth.RoleAdmin, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
	parent := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "parent@example.ru", Role: auth.RoleParent, Status: auth.StatusActive}
	tree := testFopTree()

	t.Run("список редакций, глав и дерево", func(t *testing.T) {
		contentAdmin := &fakeFopContent{
			documents: []content.FopDocument{*tree.Document},
			chapters:  []content.FopChapter{*tree.Chapter},
			tree:      tree,
		}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodGet, "/api/admin/fop/documents", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("документы: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var documents struct {
			Items []fopDocumentResponse `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &documents); err != nil || len(documents.Items) != 1 || documents.Items[0].OrderDate != "2023-05-18" {
			t.Fatalf("документы = %+v, ошибка %v", documents, err)
		}

		rec = perform(t, router, http.MethodGet, "/api/admin/fop/documents/"+tree.Document.ID.String()+"/chapters", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("главы: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var chapters struct {
			Items []fopChapterResponse `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &chapters); err != nil || len(chapters.Items) != 1 || chapters.Items[0].Code != "19" {
			t.Fatalf("главы = %+v, ошибка %v", chapters, err)
		}

		rec = perform(t, router, http.MethodGet, "/api/admin/fop/documents/"+tree.Document.ID.String()+"/chapters/19/tree", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("дерево: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var treeBody fopChapterTreeResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &treeBody); err != nil {
			t.Fatalf("дерево не JSON: %v", err)
		}
		if treeBody.Chapter.Code != "19" || len(treeBody.Nodes) != 3 || len(treeBody.Rows) != 1 || len(treeBody.Nodes[2].Columns) != 2 {
			t.Fatalf("дерево = %+v", treeBody)
		}
	})

	t.Run("администратор имеет доступ", func(t *testing.T) {
		contentAdmin := &fakeFopContent{documents: []content.FopDocument{*tree.Document}}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(adminUser, contentAdmin, service)

		rec := perform(t, router, http.MethodGet, "/api/admin/fop/documents", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("ученик и родитель не видят данные", func(t *testing.T) {
		for _, user := range []*auth.User{student, parent} {
			contentAdmin := &fakeFopContent{documents: []content.FopDocument{*tree.Document}, tree: tree}
			service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
			router := newAdminRouter(user, contentAdmin, service)

			for _, path := range []string{
				"/api/admin/fop/documents",
				"/api/admin/fop/documents/" + tree.Document.ID.String() + "/chapters",
				"/api/admin/fop/documents/" + tree.Document.ID.String() + "/chapters/19/tree",
			} {
				rec := perform(t, router, http.MethodGet, path, "")
				if rec.Code != http.StatusForbidden {
					t.Fatalf("%s: статус = %d, тело = %s", path, rec.Code, rec.Body.String())
				}
			}
			if contentAdmin.listCalled {
				t.Fatalf("роль %s получила данные ФОП", user.Role)
			}
		}
	})
}

func TestFopHandlerEditingAndAudit(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
	nodeID := uuid.Must(uuid.NewV7())
	rowID := uuid.Must(uuid.NewV7())
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

	t.Run("редактирование узла", func(t *testing.T) {
		repo := &fakeAuditRepo{}
		contentAdmin := &fakeFopContent{node: &content.FopNode{
			ID: nodeID, NodeType: content.FopNodeSection, SourceID: "19.1", Code: "19.1",
			Heading: "Новый заголовок", Title: "Раздел", PageStart: 20, PageEnd: 21, CreatedAt: now, UpdatedAt: now,
		}}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPatch, "/api/admin/fop/nodes/"+nodeID.String(), `{"heading":"Новый заголовок"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if string(contentAdmin.nodePatch["heading"]) != `"Новый заголовок"` {
			t.Fatalf("переданы поля = %+v", contentAdmin.nodePatch)
		}
		if len(repo.entries) != 1 || repo.entries[0].Action != "update" || repo.entries[0].Entity != "fop_node" || repo.entries[0].ActorID != methodist.ID {
			t.Fatalf("аудит = %+v", repo.entries)
		}
		if repo.entries[0].EntityID == nil || *repo.entries[0].EntityID != nodeID {
			t.Fatalf("объект аудита = %v", repo.entries[0].EntityID)
		}
	})

	t.Run("редактирование строки таблицы", func(t *testing.T) {
		repo := &fakeAuditRepo{}
		contentAdmin := &fakeFopContent{row: &content.FopTableRow{
			ID: rowID, TableNodeID: uuid.Must(uuid.NewV7()), SourceID: "r1", RowType: content.FopRowItem,
			Code: "1", Text: "Новый текст", OrderIndex: 2, CreatedAt: now, UpdatedAt: now,
		}}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPatch, "/api/admin/fop/rows/"+rowID.String(), `{"text":"Новый текст"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if len(repo.entries) != 1 || repo.entries[0].Action != "update" || repo.entries[0].Entity != "fop_row" || repo.entries[0].ActorID != methodist.ID {
			t.Fatalf("аудит = %+v", repo.entries)
		}
	})

	t.Run("ошибка валидации рядом с полем", func(t *testing.T) {
		contentAdmin := &fakeFopContent{nodeErr: &content.ValidationError{Field: "caption", Message: "поле недоступно для узла типа \"paragraph\""}}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPatch, "/api/admin/fop/nodes/"+nodeID.String(), `{"caption":"Нельзя"}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "caption") {
			t.Fatalf("в ответе нет поля ошибки: %s", rec.Body.String())
		}
	})

	t.Run("некорректный JSON", func(t *testing.T) {
		contentAdmin := &fakeFopContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPatch, "/api/admin/fop/nodes/"+nodeID.String(), `{`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("создание, удаление и перемещение недоступны", func(t *testing.T) {
		contentAdmin := &fakeFopContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/fop/nodes", `{"node_type":"section"}`)
		if rec.Code == http.StatusOK || rec.Code == http.StatusCreated {
			t.Fatalf("создание узла разрешено: статус %d", rec.Code)
		}
		rec = perform(t, router, http.MethodDelete, "/api/admin/fop/nodes/"+nodeID.String(), "")
		if rec.Code == http.StatusOK || rec.Code == http.StatusNoContent {
			t.Fatalf("удаление узла разрешено: статус %d", rec.Code)
		}
		rec = perform(t, router, http.MethodPatch, "/api/admin/fop/nodes/"+nodeID.String(),
			`{"parent_id":"`+uuid.Must(uuid.NewV7()).String()+`"}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("перемещение узла: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		rec = perform(t, router, http.MethodPatch, "/api/admin/fop/rows/"+rowID.String(),
			`{"parent_row_id":"`+uuid.Must(uuid.NewV7()).String()+`"}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("перемещение строки: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("ученику запрещены изменения", func(t *testing.T) {
		repo := &fakeAuditRepo{}
		contentAdmin := &fakeFopContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		router := newAdminRouter(student, contentAdmin, service)

		rec := perform(t, router, http.MethodPatch, "/api/admin/fop/nodes/"+nodeID.String(), `{"heading":"Нельзя"}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		rec = perform(t, router, http.MethodPatch, "/api/admin/fop/rows/"+rowID.String(), `{"text":"Нельзя"}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if contentAdmin.nodePatch != nil || contentAdmin.rowPatch != nil {
			t.Fatal("данные изменены учеником")
		}
		if len(repo.entries) != 0 {
			t.Fatalf("аудит = %+v", repo.entries)
		}
	})
}

func TestFopHandlerImportAndAudit(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
	documentID := uuid.Must(uuid.NewV7())
	chapterID := uuid.Must(uuid.NewV7())
	hash := []byte{1, 2, 3}
	fileData := []byte(`{"meta":{"schema":"fop_chapter_tree"}}`)

	t.Run("предпросмотр импорта", func(t *testing.T) {
		repo := &fakeAuditRepo{}
		contentAdmin := &fakeFopContent{preview: &content.FopImportPreview{
			SourceHash: hash, Meta: fopTestChapterMeta(), NodeCount: 5, RowCount: 3,
			DocumentID: &documentID, DocumentExists: true,
			Diff: content.FopDiff{AddedNodes: []content.FopDiffItem{{SourceID: "19.1", Kind: "section", Code: "19.1", Title: "Раздел"}}},
		}}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, multipartFopRequest(t, "/api/admin/fop/import/preview", nil, "chapter_19.json", fileData))
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body fopImportPreviewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.SourceHash != "010203" || body.ChapterCode != "19" || body.NodeCount != 5 || len(body.Diff.AddedNodes) != 1 {
			t.Fatalf("предпросмотр = %+v", body)
		}
		if contentAdmin.capturedFile != "chapter_19.json" || string(contentAdmin.capturedData) != string(fileData) {
			t.Fatalf("передан файл %q (%d байт)", contentAdmin.capturedFile, len(contentAdmin.capturedData))
		}
		if len(repo.entries) != 1 || repo.entries[0].Action != "import" || repo.entries[0].Entity != "fop_chapter" || repo.entries[0].ActorID != methodist.ID {
			t.Fatalf("аудит = %+v", repo.entries)
		}
	})

	t.Run("применение импорта с подтверждением", func(t *testing.T) {
		repo := &fakeAuditRepo{}
		contentAdmin := &fakeFopContent{applyResult: &content.FopImportResult{
			DocumentID: documentID, ChapterNodeID: chapterID, ChapterCode: "19", SourceHash: hash,
			Replaced: true, Nodes: 5, Rows: 3,
		}}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, multipartFopRequest(t, "/api/admin/fop/import/apply",
			map[string]string{"source_hash": "010203", "confirm_overwrite": "true"}, "chapter_19.json", fileData))
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body fopImportResultResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if !body.Replaced || body.SourceHash != "010203" || body.Nodes != 5 {
			t.Fatalf("результат = %+v", body)
		}
		if string(contentAdmin.capturedHash) != string(hash) || !contentAdmin.confirm {
			t.Fatalf("хеш = %x, подтверждение = %v", contentAdmin.capturedHash, contentAdmin.confirm)
		}
		if len(repo.entries) != 1 || repo.entries[0].Action != "apply" || repo.entries[0].Entity != "fop_chapter" || repo.entries[0].ActorID != methodist.ID {
			t.Fatalf("аудит = %+v", repo.entries)
		}
		if repo.entries[0].EntityID == nil || *repo.entries[0].EntityID != documentID {
			t.Fatalf("объект аудита = %v", repo.entries[0].EntityID)
		}
	})

	t.Run("без файла", func(t *testing.T) {
		contentAdmin := &fakeFopContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, multipartFopRequest(t, "/api/admin/fop/import/preview", nil, "", nil))
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("некорректный хеш", func(t *testing.T) {
		contentAdmin := &fakeFopContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, multipartFopRequest(t, "/api/admin/fop/import/apply",
			map[string]string{"source_hash": "zz"}, "chapter_19.json", fileData))
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("ученику импорт запрещён", func(t *testing.T) {
		repo := &fakeAuditRepo{}
		contentAdmin := &fakeFopContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		router := newAdminRouter(student, contentAdmin, service)

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, multipartFopRequest(t, "/api/admin/fop/import/preview", nil, "chapter_19.json", fileData))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, multipartFopRequest(t, "/api/admin/fop/import/apply",
			map[string]string{"source_hash": "010203", "confirm_overwrite": "true"}, "chapter_19.json", fileData))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if contentAdmin.capturedFile != "" || repo.entries != nil {
			t.Fatal("ученик смог вызвать импорт")
		}
	})
}

func TestFopHandlerRequiresCSRF(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	csrf := httpserver.NewCSRF("test-secret", false, nil)
	contentAdmin := &fakeFopContent{preview: &content.FopImportPreview{SourceHash: []byte{1}, Meta: fopTestChapterMeta()}}
	service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
	handler := NewHandler(contentAdmin, service, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		auth.WithUser(c, methodist)
		c.Next()
	})
	router.Use(csrf.Middleware())
	handler.Register(router.Group("/api/admin"))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, multipartFopRequest(t, "/api/admin/fop/import/preview", nil, "chapter_19.json", []byte(`{}`)))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("без CSRF статус = %d, тело = %s", rec.Code, rec.Body.String())
	}

	// Получаем токен через безопасный GET-запрос и повторяем с ним.
	rec = perform(t, router, http.MethodGet, "/api/admin/fop/documents", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	var token string
	for _, cookie := range cookies {
		if cookie.Name == "csrf_token" {
			token = cookie.Value
		}
	}
	if token == "" {
		t.Fatal("CSRF-cookie не выдана")
	}
	request := multipartFopRequest(t, "/api/admin/fop/import/preview", nil, "chapter_19.json", []byte(`{}`))
	request.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})
	request.Header.Set("X-CSRF-Token", token)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, request)
	if rec.Code != http.StatusOK {
		t.Fatalf("с CSRF статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
}
