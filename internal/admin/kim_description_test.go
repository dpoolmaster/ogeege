package admin

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/content"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/httpserver"
)

type kimDescriptionTestRepo struct {
	content.Repository

	number             *content.KimNumber
	year               *content.ExamYear
	tasks              []content.Task
	descriptionUpdates int
	fullUpdates        int
	created            *content.KimNumber
}

func (r *kimDescriptionTestRepo) GetKimNumber(_ context.Context, _ db.Querier, id uuid.UUID) (*content.KimNumber, error) {
	if r.number == nil || r.number.ID != id {
		return nil, content.ErrNotFound
	}
	copied := *r.number
	return &copied, nil
}

func (r *kimDescriptionTestRepo) GetExamYear(_ context.Context, _ db.Querier, id uuid.UUID) (*content.ExamYear, error) {
	if r.year == nil || r.year.ID != id {
		return nil, content.ErrNotFound
	}
	copied := *r.year
	return &copied, nil
}

func (r *kimDescriptionTestRepo) CreateKimNumber(_ context.Context, _ db.Querier, number *content.KimNumber) error {
	copied := *number
	r.created = &copied
	r.number = &copied
	return nil
}

func (r *kimDescriptionTestRepo) UpdateKimNumber(_ context.Context, _ db.Querier, number *content.KimNumber) error {
	if r.number == nil || r.number.ID != number.ID {
		return content.ErrNotFound
	}
	r.fullUpdates++
	copied := *number
	r.number = &copied
	return nil
}

func (r *kimDescriptionTestRepo) UpdateKimNumberDescription(
	_ context.Context, _ db.Querier, id uuid.UUID, description string, now time.Time,
) error {
	if r.number == nil || r.number.ID != id {
		return content.ErrNotFound
	}
	r.descriptionUpdates++
	r.number.Description = description
	r.number.UpdatedAt = now
	return nil
}

func (r *kimDescriptionTestRepo) LockKimNumber(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *kimDescriptionTestRepo) ListTasks(_ context.Context, _ db.Querier, _ content.TaskFilter) ([]content.Task, error) {
	return append([]content.Task(nil), r.tasks...), nil
}

func (r *kimDescriptionTestRepo) ListKimNumbers(_ context.Context, _ db.Querier, _ content.KimNumberFilter) ([]content.KimNumber, error) {
	if r.number == nil {
		return nil, nil
	}
	return []content.KimNumber{*r.number}, nil
}

func (r *kimDescriptionTestRepo) ListKimTopicCodes(_ context.Context, _ db.Querier, _ *uuid.UUID) ([]content.KimTopicCode, error) {
	return nil, nil
}

func (r *kimDescriptionTestRepo) ListKimFopCodes(_ context.Context, _ db.Querier, _ *uuid.UUID) ([]content.KimFopCode, error) {
	return nil, nil
}

func newKimDescriptionTestRouter(
	t *testing.T, user *auth.User, repo *kimDescriptionTestRepo, withCSRF bool,
) (*gin.Engine, *fakeAuditRepo) {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	contentService := content.NewService(repo, nil, fakeTx{}, fixedClock{}, nil, logger)
	audit := &fakeAuditRepo{}
	adminService := NewService(contentService, nil, audit, nil, fakeTx{}, fixedClock{}, logger)
	handler := NewHandler(contentService, adminService, nil, logger)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if user != nil {
			auth.WithUser(c, user)
		}
		c.Next()
	})
	if withCSRF {
		csrf := httpserver.NewCSRF("test-secret", false, func(*gin.Context) string { return "session-1" })
		router.Use(csrf.Middleware())
	}
	handler.Register(router.Group("/api/admin"))
	handler.RegisterAdminOnly(router.Group("/api/admin"))

	return router, audit
}

func newKimDescriptionTestRepo() (*kimDescriptionTestRepo, uuid.UUID, uuid.UUID) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	return &kimDescriptionTestRepo{
		year: &content.ExamYear{ID: yearID, ExamID: examID, Year: 2026},
		number: &content.KimNumber{
			ID: kimID, ExamYearID: yearID, Number: 5, Part: 1,
			AnswerType: content.AnswerTypeShort, MaxPrimaryScore: 1,
			Title: "Заголовок", Description: "Старое описание",
		},
	}, yearID, kimID
}

func TestKimNumbersHandlerDescriptionDTO(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}

	t.Run("список и получение возвращают описание", func(t *testing.T) {
		repo, _, kimID := newKimDescriptionTestRepo()
		router, _ := newKimDescriptionTestRouter(t, methodist, repo, false)

		listRec := perform(t, router, http.MethodGet, "/api/admin/kim-numbers", "")
		if listRec.Code != http.StatusOK {
			t.Fatalf("статус списка = %d, тело = %s", listRec.Code, listRec.Body.String())
		}
		var listBody struct {
			Items []kimNumberResponse `json:"items"`
		}
		if err := json.Unmarshal(listRec.Body.Bytes(), &listBody); err != nil {
			t.Fatalf("разобрать список: %v", err)
		}
		if len(listBody.Items) != 1 || listBody.Items[0].Description != "Старое описание" {
			t.Fatalf("список = %+v", listBody.Items)
		}

		getRec := perform(t, router, http.MethodGet, "/api/admin/kim-numbers/"+kimID.String(), "")
		if getRec.Code != http.StatusOK {
			t.Fatalf("статус получения = %d, тело = %s", getRec.Code, getRec.Body.String())
		}
		var got kimNumberResponse
		if err := json.Unmarshal(getRec.Body.Bytes(), &got); err != nil {
			t.Fatalf("разобрать номер: %v", err)
		}
		if got.Description != "Старое описание" || got.Title != "Заголовок" {
			t.Fatalf("номер = %+v", got)
		}
	})

	t.Run("создание сохраняет описание", func(t *testing.T) {
		repo, yearID, _ := newKimDescriptionTestRepo()
		router, _ := newKimDescriptionTestRouter(t, methodist, repo, false)

		rec := perform(t, router, http.MethodPost, "/api/admin/kim-numbers",
			`{"exam_year_id":"`+yearID.String()+`","number":7,"part":1,"answer_type":"short","max_primary_score":1,"title":"Заголовок","description":"  Из формы  "}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body kimNumberResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("разобрать ответ: %v", err)
		}
		if body.Description != "Из формы" || repo.created == nil || repo.created.Description != "Из формы" {
			t.Fatalf("ответ = %+v, сохранено = %+v", body, repo.created)
		}
	})

	t.Run("полное обновление сохраняет описание", func(t *testing.T) {
		repo, yearID, kimID := newKimDescriptionTestRepo()
		router, audit := newKimDescriptionTestRouter(t, methodist, repo, false)

		rec := perform(t, router, http.MethodPatch, "/api/admin/kim-numbers/"+kimID.String(),
			`{"exam_year_id":"`+yearID.String()+`","number":5,"part":1,"answer_type":"short","max_primary_score":2,"title":"Новый заголовок","description":"  Новое описание  "}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body kimNumberResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("разобрать ответ: %v", err)
		}
		if body.Description != "Новое описание" || body.Title != "Новый заголовок" ||
			repo.number.Description != "Новое описание" || repo.fullUpdates != 1 {
			t.Fatalf("ответ = %+v, номер = %+v", body, repo.number)
		}
		if len(audit.entries) != 1 || audit.entries[0].Action != "update" || audit.entries[0].Entity != "kim_number" {
			t.Fatalf("аудит = %+v", audit.entries)
		}
	})

	t.Run("полное обновление сохраняет проверку смены типа ответа", func(t *testing.T) {
		repo, yearID, kimID := newKimDescriptionTestRepo()
		topicID := uuid.Must(uuid.NewV7())
		repo.tasks = []content.Task{{
			ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, KimNumberID: kimID, TopicID: &topicID,
			AnswerSpec: json.RawMessage(`{"kind":"number"}`), Status: content.StatusDraft,
		}}
		router, _ := newKimDescriptionTestRouter(t, methodist, repo, false)

		rec := perform(t, router, http.MethodPatch, "/api/admin/kim-numbers/"+kimID.String(),
			`{"exam_year_id":"`+yearID.String()+`","number":5,"part":1,"answer_type":"extended","max_primary_score":2,"title":"Заголовок","description":"Новое описание"}`)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "answer_type") {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if repo.fullUpdates != 0 || repo.number.Description != "Старое описание" {
			t.Fatalf("номер изменён при конфликте: %+v", repo.number)
		}
	})
}

func TestPatchKimNumberDescription(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}

	t.Run("успешное изменение только описания", func(t *testing.T) {
		repo, _, kimID := newKimDescriptionTestRepo()
		router, audit := newKimDescriptionTestRouter(t, methodist, repo, false)

		rec := perform(t, router, http.MethodPatch, "/api/admin/kim-numbers/"+kimID.String()+"/description",
			`{"description":"  Новое описание  "}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body kimNumberResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("разобрать ответ: %v", err)
		}
		if body.Description != "Новое описание" || body.Title != "Заголовок" || body.Number != 5 ||
			body.Part != 1 || body.AnswerType != "short" || body.MaxPrimaryScore != 1 {
			t.Fatalf("ответ = %+v", body)
		}
		if repo.descriptionUpdates != 1 || repo.fullUpdates != 0 || repo.number.Description != "Новое описание" {
			t.Fatalf("обновления: описания %d, полных %d, номер %+v",
				repo.descriptionUpdates, repo.fullUpdates, repo.number)
		}
		if len(audit.entries) != 1 {
			t.Fatalf("записей аудита = %d", len(audit.entries))
		}
		entry := audit.entries[0]
		if entry.ActorID != methodist.ID || entry.Action != "update" || entry.Entity != "kim_number" ||
			entry.EntityID == nil || *entry.EntityID != kimID {
			t.Fatalf("аудит = %+v", entry)
		}
		if !strings.Contains(string(entry.Before), "Старое описание") ||
			!strings.Contains(string(entry.After), "Новое описание") {
			t.Fatalf("аудит до/после = %s / %s", entry.Before, entry.After)
		}
	})

	t.Run("очистка описания", func(t *testing.T) {
		repo, _, kimID := newKimDescriptionTestRepo()
		router, audit := newKimDescriptionTestRouter(t, methodist, repo, false)

		rec := perform(t, router, http.MethodPatch, "/api/admin/kim-numbers/"+kimID.String()+"/description",
			`{"description":"   "}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body kimNumberResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("разобрать ответ: %v", err)
		}
		if body.Description != "" || repo.number.Description != "" {
			t.Fatalf("описание не очищено: %+v / %+v", body, repo.number)
		}
		if len(audit.entries) != 1 || !strings.Contains(string(audit.entries[0].Before), "Старое описание") ||
			!strings.Contains(string(audit.entries[0].After), `"Description":""`) {
			t.Fatalf("аудит очистки = %+v", audit.entries)
		}
	})

	t.Run("слишком длинное описание", func(t *testing.T) {
		repo, _, kimID := newKimDescriptionTestRepo()
		router, audit := newKimDescriptionTestRouter(t, methodist, repo, false)

		rec := perform(t, router, http.MethodPatch, "/api/admin/kim-numbers/"+kimID.String()+"/description",
			`{"description":"`+strings.Repeat("я", 4001)+`"}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Error struct {
				Code   string            `json:"code"`
				Fields map[string]string `json:"fields"`
			} `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("разобрать ошибку: %v", err)
		}
		if body.Error.Code != "validation_failed" || body.Error.Fields["description"] == "" {
			t.Fatalf("ошибка = %+v", body.Error)
		}
		if repo.descriptionUpdates != 0 || repo.number.Description != "Старое описание" || len(audit.entries) != 0 {
			t.Fatalf("номер или аудит изменены: %+v, аудит %+v", repo.number, audit.entries)
		}
	})

	t.Run("несуществующий номер", func(t *testing.T) {
		repo, _, _ := newKimDescriptionTestRepo()
		router, audit := newKimDescriptionTestRouter(t, methodist, repo, false)

		rec := perform(t, router, http.MethodPatch,
			"/api/admin/kim-numbers/"+uuid.Must(uuid.NewV7()).String()+"/description",
			`{"description":"Новое"}`)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if repo.descriptionUpdates != 0 || len(audit.entries) != 0 {
			t.Fatalf("номер изменён или записан аудит: %+v", audit.entries)
		}
	})

	t.Run("отказ без прав", func(t *testing.T) {
		student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
		repo, _, kimID := newKimDescriptionTestRepo()
		router, audit := newKimDescriptionTestRouter(t, student, repo, false)

		rec := perform(t, router, http.MethodPatch, "/api/admin/kim-numbers/"+kimID.String()+"/description",
			`{"description":"Новое"}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if repo.descriptionUpdates != 0 || repo.number.Description != "Старое описание" || len(audit.entries) != 0 {
			t.Fatalf("номер изменён или записан аудит: %+v, %+v", repo.number, audit.entries)
		}
	})

	t.Run("отказ без CSRF", func(t *testing.T) {
		repo, _, kimID := newKimDescriptionTestRepo()
		router, audit := newKimDescriptionTestRouter(t, methodist, repo, true)

		rec := perform(t, router, http.MethodPatch, "/api/admin/kim-numbers/"+kimID.String()+"/description",
			`{"description":"Новое"}`)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "CSRF") {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if repo.descriptionUpdates != 0 || repo.number.Description != "Старое описание" || len(audit.entries) != 0 {
			t.Fatalf("номер изменён или записан аудит: %+v, %+v", repo.number, audit.entries)
		}
	})
}
