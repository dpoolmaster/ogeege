package admin

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/content"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func TestKimFopLinksAPIWorkflowIntegration(t *testing.T) {
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL, 0, 2)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(pool.Close)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	clk := clock.New()
	tx := db.NewTxManager(pool)
	contentRepo := content.NewPgRepository()
	contentService := content.NewService(contentRepo, pool, tx, clk, nil, logger)
	adminService := NewService(contentService, nil, NewPgRepository(), pool, tx, clk, logger)
	handler := NewHandler(contentService, adminService, nil, logger)

	now := time.Now().UTC()
	prefix := "kim-fop-api-" + uuid.Must(uuid.NewV7()).String()
	codeA := prefix + ".1"
	codeB := prefix + ".2"
	exam := &content.Exam{
		ID: uuid.Must(uuid.NewV7()), Code: prefix, Title: "API сценарий", Subject: "math",
		Status: content.StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	year := &content.ExamYear{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027, DurationMinutes: 235,
		Status: content.StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	kim1 := &content.KimNumber{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Number: 1, Part: 1,
		AnswerType: content.AnswerTypeShort, MaxPrimaryScore: 1, CreatedAt: now, UpdatedAt: now,
	}
	kim2 := &content.KimNumber{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Number: 2, Part: 1,
		AnswerType: content.AnswerTypeShort, MaxPrimaryScore: 1, CreatedAt: now, UpdatedAt: now,
	}
	document := &content.FopDocument{
		ID: uuid.Must(uuid.NewV7()), OrderNumber: prefix,
		OrderDate:    time.Date(2023, 5, 18, 0, 0, 0, 0, time.UTC),
		RevisionDate: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC),
		SourceFile:   "fop.pdf", SourceTitle: "Приказ", TotalPages: 10, CreatedAt: now, UpdatedAt: now,
	}
	actorID := uuid.Must(uuid.NewV7())
	methodist := &auth.User{ID: actorID, Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.kim_content_elements WHERE exam_year_id = $1`, year.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.fop_documents WHERE id = $1`, document.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exam_years WHERE exam_id = $1`, exam.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exams WHERE id = $1`, exam.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM admin.audit_log WHERE actor_id = $1`, actorID)
	})

	if err := contentRepo.CreateExam(ctx, pool, exam); err != nil {
		t.Fatalf("создать трек: %v", err)
	}
	if err := contentRepo.CreateExamYear(ctx, pool, year); err != nil {
		t.Fatalf("создать учебный год: %v", err)
	}
	if err := contentRepo.CreateKimNumber(ctx, pool, kim1); err != nil {
		t.Fatalf("создать номер КИМ 1: %v", err)
	}
	if err := contentRepo.CreateKimNumber(ctx, pool, kim2); err != nil {
		t.Fatalf("создать номер КИМ 2: %v", err)
	}
	if err := contentRepo.CreateFopDocument(ctx, pool, document); err != nil {
		t.Fatalf("создать документ ФОП: %v", err)
	}
	nodes := []content.FopNode{
		{ID: uuid.Must(uuid.NewV7()), DocumentID: document.ID, NodeType: content.FopNodeSection, SourceID: "a", Code: codeA, OrderIndex: 1, PageStart: 1, PageEnd: 1, CreatedAt: now, UpdatedAt: now},
		{ID: uuid.Must(uuid.NewV7()), DocumentID: document.ID, NodeType: content.FopNodeSection, SourceID: "b", Code: codeB, OrderIndex: 2, PageStart: 1, PageEnd: 1, CreatedAt: now, UpdatedAt: now},
	}
	if err := contentRepo.CreateFopNodes(ctx, pool, nodes); err != nil {
		t.Fatalf("создать узлы ФОП: %v", err)
	}

	type fileItem struct {
		TaskNumber  int    `json:"task_number"`
		ContentCode string `json:"content_code"`
	}
	fileData, err := json.Marshal([]fileItem{
		{TaskNumber: 1, ContentCode: codeA},
		{TaskNumber: 2, ContentCode: codeB},
	})
	if err != nil {
		t.Fatalf("сериализовать файл: %v", err)
	}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		auth.WithUser(c, methodist)
		c.Next()
	})
	handler.Register(router.Group("/api/admin"))

	rec := perform(t, router, http.MethodGet, "/api/admin/kim-fop-links?exam_year_id="+year.ID.String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET пустой снимок: статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var emptyView kimFopLinksViewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &emptyView); err != nil || len(emptyView.Links) != 0 || emptyView.FopDocument != nil {
		t.Fatalf("пустой снимок = %+v, ошибка %v", emptyView, err)
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, multipartFopRequest(t, "/api/admin/kim-fop-links/preview",
		map[string]string{"exam_year_id": year.ID.String()}, "oge-2027-kim-content-codes.json", fileData))
	if rec.Code != http.StatusOK {
		t.Fatalf("предпросмотр: статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var preview kimFopPreviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatalf("предпросмотр не JSON: %v", err)
	}
	if !preview.CanApply || len(preview.Errors) != 0 || preview.FopDocument == nil || preview.FopDocument.ID != document.ID ||
		len(preview.Added) != 2 || len(preview.Removed) != 0 {
		t.Fatalf("предпросмотр = %+v", preview)
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, multipartFopRequest(t, "/api/admin/kim-fop-links/apply",
		map[string]string{
			"exam_year_id":    year.ID.String(),
			"source_hash":     preview.SourceHash,
			"fop_document_id": preview.FopDocument.ID.String(),
		}, "oge-2027-kim-content-codes.json", fileData))
	if rec.Code != http.StatusOK {
		t.Fatalf("применение: статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var applied kimFopApplyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &applied); err != nil {
		t.Fatalf("ответ применения не JSON: %v", err)
	}
	if applied.Added != 2 || applied.Removed != 0 || applied.LinkCount != 2 || applied.Unchanged {
		t.Fatalf("результат применения = %+v", applied)
	}

	rec = perform(t, router, http.MethodGet, "/api/admin/kim-fop-links?exam_year_id="+year.ID.String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET после применения: статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	var view kimFopLinksViewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("снимок не JSON: %v", err)
	}
	if len(view.Links) != 2 || view.FopDocument == nil || view.FopDocument.ID != document.ID {
		t.Fatalf("снимок после применения = %+v", view)
	}

	rows, err := pool.Query(ctx, `SELECT action, entity, entity_id FROM admin.audit_log WHERE actor_id = $1 ORDER BY created_at`, actorID)
	if err != nil {
		t.Fatalf("прочитать аудит: %v", err)
	}
	defer rows.Close()
	var actions []string
	for rows.Next() {
		var action, entity string
		var entityID uuid.UUID
		if err := rows.Scan(&action, &entity, &entityID); err != nil {
			t.Fatalf("прочитать запись аудита: %v", err)
		}
		if entity != "kim_fop_links" || entityID != year.ID {
			t.Fatalf("запись аудита = %s/%s/%s", action, entity, entityID)
		}
		actions = append(actions, action)
	}
	if len(actions) != 2 || actions[0] != "preview" || actions[1] != "apply" {
		t.Fatalf("действия аудита = %v", actions)
	}
}
