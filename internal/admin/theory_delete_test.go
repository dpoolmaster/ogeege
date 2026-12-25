package admin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/content"
	"oge-ege/internal/shared/httpserver"
)

type theoryDeleteContent struct {
	ContentAdmin
	theory  *content.Theory
	err     error
	deleted []uuid.UUID
}

func (f *theoryDeleteContent) GetTheory(_ context.Context, id uuid.UUID) (*content.Theory, error) {
	if f.theory == nil || f.theory.ID != id {
		return nil, content.ErrNotFound
	}
	copyTheory := *f.theory

	return &copyTheory, nil
}

func (f *theoryDeleteContent) DeleteTheoryVersion(_ context.Context, id uuid.UUID) error {
	if f.err != nil {
		return f.err
	}
	if f.theory == nil || f.theory.ID != id {
		return content.ErrNotFound
	}
	if f.theory.Status == content.StatusPublished {
		return fmt.Errorf("удалить опубликованную версию теории: %w", content.ErrConflict)
	}
	f.deleted = append(f.deleted, id)
	f.theory = nil

	return nil
}

func TestDeleteTheoryVersionRecordsAudit(t *testing.T) {
	theoryID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name   string
		status content.Status
	}{
		{name: "черновик", status: content.StatusDraft},
		{name: "архивная", status: content.StatusArchived},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			contentAdmin := &theoryDeleteContent{theory: &content.Theory{
				ID: theoryID, TopicID: topicID, ContentMD: "Текст версии", Version: 2, Status: tt.status,
			}}
			repo := &fakeAuditRepo{}
			service := newAdminService(contentAdmin, newFakeUsers(), repo)
			actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist, IP: "127.0.0.1"}

			if err := service.DeleteTheoryVersion(context.Background(), actor, theoryID); err != nil {
				t.Fatalf("удалить теорию: %v", err)
			}
			if len(contentAdmin.deleted) != 1 || contentAdmin.deleted[0] != theoryID {
				t.Fatalf("удалённые версии = %v", contentAdmin.deleted)
			}
			if len(repo.entries) != 1 {
				t.Fatalf("записей аудита = %d", len(repo.entries))
			}
			entry := repo.entries[0]
			if entry.Action != "delete" || entry.Entity != "theory" || entry.EntityID == nil || *entry.EntityID != theoryID {
				t.Fatalf("запись аудита = %+v", entry)
			}
			if entry.ActorID != actor.ID || entry.ActorRole != string(auth.RoleMethodist) || entry.IP != actor.IP {
				t.Fatalf("актор аудита = %+v", entry)
			}
			for _, want := range []string{`"ID":"` + theoryID.String() + `"`, `"Version":2`, `"Status":"` + string(tt.status) + `"`, `"ContentMD":"Текст версии"`} {
				if !strings.Contains(string(entry.Before), want) {
					t.Fatalf("в снимке удалённой версии нет %s: %s", want, entry.Before)
				}
			}
			if len(entry.After) != 0 {
				t.Fatalf("после удаления должен быть пустой снимок: %s", entry.After)
			}
		})
	}
}

func TestDeleteTheoryVersionFailures(t *testing.T) {
	theoryID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		role    auth.Role
		theory  *content.Theory
		err     error
		wantErr error
	}{
		{
			name:    "опубликованная версия",
			role:    auth.RoleMethodist,
			theory:  &content.Theory{ID: theoryID, Status: content.StatusPublished, Version: 1},
			wantErr: content.ErrConflict,
		},
		{
			name:    "версия не найдена",
			role:    auth.RoleMethodist,
			wantErr: content.ErrNotFound,
		},
		{
			name:    "ученик",
			role:    auth.RoleStudent,
			theory:  &content.Theory{ID: theoryID, Status: content.StatusDraft},
			wantErr: ErrForbidden,
		},
		{
			name:    "родитель",
			role:    auth.RoleParent,
			theory:  &content.Theory{ID: theoryID, Status: content.StatusDraft},
			wantErr: ErrForbidden,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			contentAdmin := &theoryDeleteContent{theory: tt.theory, err: tt.err}
			repo := &fakeAuditRepo{}
			service := newAdminService(contentAdmin, newFakeUsers(), repo)
			actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: tt.role}

			err := service.DeleteTheoryVersion(context.Background(), actor, theoryID)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ошибка = %v, ожидалось %v", err, tt.wantErr)
			}
			if len(contentAdmin.deleted) != 0 {
				t.Fatalf("версия удалена при ошибке: %v", contentAdmin.deleted)
			}
			if len(repo.entries) != 0 {
				t.Fatalf("аудит записан при ошибке: %+v", repo.entries)
			}
		})
	}
}

func TestDeleteTheoryVersionHandler(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}

	t.Run("удаление черновика", func(t *testing.T) {
		theoryID := uuid.Must(uuid.NewV7())
		contentAdmin := &theoryDeleteContent{theory: &content.Theory{
			ID: theoryID, TopicID: uuid.Must(uuid.NewV7()), ContentMD: "Черновик", Version: 1, Status: content.StatusDraft,
		}}
		repo := &fakeAuditRepo{}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodDelete, "/api/admin/theory/"+theoryID.String(), "")
		if rec.Code != http.StatusNoContent {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if rec.Body.Len() != 0 {
			t.Fatalf("ожидалось пустое тело: %q", rec.Body.String())
		}
		if len(contentAdmin.deleted) != 1 || len(repo.entries) != 1 || repo.entries[0].Action != "delete" {
			t.Fatalf("удаление = %v, аудит = %+v", contentAdmin.deleted, repo.entries)
		}
	})

	t.Run("удаление архивной версии", func(t *testing.T) {
		theoryID := uuid.Must(uuid.NewV7())
		contentAdmin := &theoryDeleteContent{theory: &content.Theory{
			ID: theoryID, TopicID: uuid.Must(uuid.NewV7()), ContentMD: "Архив", Version: 1, Status: content.StatusArchived,
		}}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodDelete, "/api/admin/theory/"+theoryID.String(), "")
		if rec.Code != http.StatusNoContent {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if len(contentAdmin.deleted) != 1 {
			t.Fatalf("удалённые версии = %v", contentAdmin.deleted)
		}
	})

	t.Run("опубликованную версию удалить нельзя", func(t *testing.T) {
		theoryID := uuid.Must(uuid.NewV7())
		contentAdmin := &theoryDeleteContent{theory: &content.Theory{
			ID: theoryID, TopicID: uuid.Must(uuid.NewV7()), ContentMD: "Опубликовано", Version: 1, Status: content.StatusPublished,
		}}
		repo := &fakeAuditRepo{}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodDelete, "/api/admin/theory/"+theoryID.String(), "")
		if rec.Code != http.StatusConflict {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if len(contentAdmin.deleted) != 0 || len(repo.entries) != 0 {
			t.Fatalf("опубликованная версия удалена: %v, аудит = %+v", contentAdmin.deleted, repo.entries)
		}
	})

	t.Run("версия не найдена", func(t *testing.T) {
		theoryID := uuid.Must(uuid.NewV7())
		contentAdmin := &theoryDeleteContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodDelete, "/api/admin/theory/"+theoryID.String(), "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("недостаточно прав", func(t *testing.T) {
		theoryID := uuid.Must(uuid.NewV7())
		contentAdmin := &theoryDeleteContent{theory: &content.Theory{
			ID: theoryID, TopicID: uuid.Must(uuid.NewV7()), ContentMD: "Черновик", Version: 1, Status: content.StatusDraft,
		}}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(student, contentAdmin, service)

		rec := perform(t, router, http.MethodDelete, "/api/admin/theory/"+theoryID.String(), "")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if len(contentAdmin.deleted) != 0 {
			t.Fatalf("версия удалена учеником: %v", contentAdmin.deleted)
		}
	})

	t.Run("CSRF", func(t *testing.T) {
		theoryID := uuid.Must(uuid.NewV7())
		contentAdmin := &theoryDeleteContent{theory: &content.Theory{
			ID: theoryID, TopicID: uuid.Must(uuid.NewV7()), ContentMD: "Черновик", Version: 1, Status: content.StatusDraft,
		}}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		handler := NewHandler(contentAdmin, service, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
		csrf := httpserver.NewCSRF("secret", false, nil)

		gin.SetMode(gin.TestMode)
		router := gin.New()
		router.Use(func(c *gin.Context) {
			auth.WithUser(c, methodist)
			c.Next()
		})
		router.Use(csrf.Middleware())
		handler.Register(router.Group("/api/admin"))

		rec := perform(t, router, http.MethodDelete, "/api/admin/theory/"+theoryID.String(), "")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("без CSRF статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if len(contentAdmin.deleted) != 0 {
			t.Fatalf("версия удалена без CSRF: %v", contentAdmin.deleted)
		}

		rec = perform(t, router, http.MethodGet, "/api/admin/subjects", "")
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
		request := httptest.NewRequest(http.MethodDelete, "/api/admin/theory/"+theoryID.String(), strings.NewReader(""))
		request.AddCookie(&http.Cookie{Name: "csrf_token", Value: token})
		request.Header.Set("X-CSRF-Token", token)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, request)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("с CSRF статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if len(contentAdmin.deleted) != 1 {
			t.Fatalf("версия не удалена с CSRF: %v", contentAdmin.deleted)
		}
	})
}
