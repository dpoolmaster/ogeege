package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/content"
)

type countingUsers struct {
	UserAdmin
	users map[uuid.UUID]*auth.User
	calls map[uuid.UUID]int
}

func (u *countingUsers) GetUser(_ context.Context, id uuid.UUID) (*auth.User, error) {
	u.calls[id]++
	user, ok := u.users[id]
	if !ok {
		return nil, errors.New("пользователь не найден")
	}
	return user, nil
}

func newCountingUsers() *countingUsers {
	return &countingUsers{users: make(map[uuid.UUID]*auth.User), calls: make(map[uuid.UUID]int)}
}

func TestListTaskChangesRoleMatrix(t *testing.T) {
	tests := []struct {
		name    string
		role    auth.Role
		wantErr bool
	}{
		{name: "методист", role: auth.RoleMethodist},
		{name: "администратор", role: auth.RoleAdmin},
		{name: "ученик", role: auth.RoleStudent, wantErr: true},
		{name: "родитель", role: auth.RoleParent, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			contentAdmin := &fakeContent{}
			service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
			_, err := service.ListTaskChanges(
				context.Background(),
				Actor{ID: uuid.Must(uuid.NewV7()), Role: tt.role},
				uuid.Must(uuid.NewV7()),
				nil,
				10,
			)
			if tt.wantErr && !errors.Is(err, ErrForbidden) {
				t.Fatalf("ожидалась ошибка доступа, получено %v", err)
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
		})
	}
}

func TestListTaskChangesResolvesEmailsWithDeduplicationAndFallback(t *testing.T) {
	authorID := uuid.Must(uuid.NewV7())
	anonymizedID := uuid.Must(uuid.NewV7())
	deletedID := uuid.Must(uuid.NewV7())
	createdAt := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	users := newCountingUsers()
	users.users[authorID] = &auth.User{ID: authorID, Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	users.users[anonymizedID] = &auth.User{ID: anonymizedID, Email: "deleted+1@anonymized.invalid", Role: auth.RoleMethodist, Status: auth.StatusAnonymized}

	contentAdmin := &fakeContent{taskChanges: []content.TaskChange{
		{ID: uuid.Must(uuid.NewV7()), CreatedAt: createdAt, Action: content.TaskChangeUpdate, ActorID: authorID, ActorRole: "methodist", Changes: []content.TaskChangeField{{Field: "difficulty", Label: "Сложность", Before: "Лёгкое", After: "Среднее"}}},
		{ID: uuid.Must(uuid.NewV7()), CreatedAt: createdAt.Add(-time.Minute), Action: content.TaskChangePublish, ActorID: authorID, ActorRole: "methodist"},
		{ID: uuid.Must(uuid.NewV7()), CreatedAt: createdAt.Add(-2 * time.Minute), Action: content.TaskChangeArchive, ActorID: anonymizedID, ActorRole: "admin"},
		{ID: uuid.Must(uuid.NewV7()), CreatedAt: createdAt.Add(-3 * time.Minute), Action: content.TaskChangeDraft, ActorID: deletedID, ActorRole: "methodist"},
	}}
	service := newAdminService(contentAdmin, users, &fakeAuditRepo{})

	changes, err := service.ListTaskChanges(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, uuid.Must(uuid.NewV7()), nil, 10)
	if err != nil {
		t.Fatalf("история: %v", err)
	}
	if len(changes) != 4 {
		t.Fatalf("записей = %d", len(changes))
	}
	if changes[0].ActorEmail != "methodist@example.ru" || changes[1].ActorEmail != "methodist@example.ru" {
		t.Fatalf("email автора не подставлен: %+v", changes)
	}
	if users.calls[authorID] != 1 {
		t.Fatalf("GetUser для автора вызван %d раз", users.calls[authorID])
	}
	if changes[2].ActorEmail != "" || changes[2].ActorRole != "admin" {
		t.Fatalf("обезличенный автор = %+v", changes[2])
	}
	if changes[3].ActorEmail != "" || changes[3].ActorRole != "methodist" {
		t.Fatalf("удалённый автор = %+v", changes[3])
	}
}

func TestAdminHandlerGetTaskChangesAccessAndPagination(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
	taskID := uuid.Must(uuid.NewV7())
	authorID := uuid.Must(uuid.NewV7())
	baseTime := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	makeChanges := func(count int) []content.TaskChange {
		items := make([]content.TaskChange, 0, count)
		for i := 0; i < count; i++ {
			items = append(items, content.TaskChange{
				ID: uuid.Must(uuid.NewV7()), TaskID: taskID, CreatedAt: baseTime.Add(-time.Duration(i) * time.Minute),
				Action: content.TaskChangeUpdate, ActorID: authorID, ActorRole: "methodist",
				Changes: []content.TaskChangeField{{Field: "statement_md", Label: "Условие", Before: "Было", After: "Стало"}},
			})
		}
		return items
	}

	t.Run("методист получает первую страницу и курсор", func(t *testing.T) {
		contentAdmin := &fakeContent{taskChanges: makeChanges(10)}
		users := newFakeUsers()
		users.users[authorID] = &auth.User{ID: authorID, Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
		service := newAdminService(contentAdmin, users, &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodGet, "/api/admin/tasks/"+taskID.String()+"/changes", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Items      []taskChangeResponse `json:"items"`
			NextCursor *string              `json:"next_cursor"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if len(body.Items) != 10 || body.NextCursor == nil || *body.NextCursor == "" {
			t.Fatalf("первая страница = %+v", body)
		}
		if contentAdmin.lastChangesTaskID != taskID || contentAdmin.lastChangesLimit != 10 || contentAdmin.lastChangesCursor != nil {
			t.Fatalf("параметры чтения: task=%s limit=%d cursor=%v", contentAdmin.lastChangesTaskID, contentAdmin.lastChangesLimit, contentAdmin.lastChangesCursor)
		}
		item := body.Items[0]
		if item.ActorEmail != "methodist@example.ru" || item.ActorRole != "methodist" || item.Action != "update" {
			t.Fatalf("DTO записи = %+v", item)
		}
		if len(item.Changes) != 1 || item.Changes[0].Field != "statement_md" || item.Changes[0].Label != "Условие" ||
			item.Changes[0].Before != "Было" || item.Changes[0].After != "Стало" {
			t.Fatalf("DTO изменений = %+v", item.Changes)
		}
	})

	t.Run("следующая страница использует курсор последней записи", func(t *testing.T) {
		changes := makeChanges(3)
		contentAdmin := &fakeContent{taskChanges: changes}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		first := perform(t, router, http.MethodGet, "/api/admin/tasks/"+taskID.String()+"/changes?limit=3", "")
		if first.Code != http.StatusOK {
			t.Fatalf("статус = %d", first.Code)
		}
		var page struct {
			NextCursor *string `json:"next_cursor"`
		}
		if err := json.Unmarshal(first.Body.Bytes(), &page); err != nil || page.NextCursor == nil {
			t.Fatalf("ответ без курсора: %s, %v", first.Body.String(), err)
		}

		contentAdmin.taskChanges = makeChanges(2)
		second := perform(t, router, http.MethodGet, "/api/admin/tasks/"+taskID.String()+"/changes?limit=3&cursor="+*page.NextCursor, "")
		if second.Code != http.StatusOK {
			t.Fatalf("вторая страница: статус = %d, тело = %s", second.Code, second.Body.String())
		}
		if contentAdmin.lastChangesCursor == nil || contentAdmin.lastChangesCursor.ID != changes[2].ID ||
			!contentAdmin.lastChangesCursor.CreatedAt.Equal(changes[2].CreatedAt) {
			t.Fatalf("курсор = %+v, ожидалась запись %+v", contentAdmin.lastChangesCursor, changes[2])
		}
		if !strings.Contains(second.Body.String(), `"next_cursor":null`) {
			t.Fatalf("неполная страница должна вернуть null-курсор: %s", second.Body.String())
		}
	})

	t.Run("битый курсор отклоняется", func(t *testing.T) {
		contentAdmin := &fakeContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodGet, "/api/admin/tasks/"+taskID.String()+"/changes?cursor=!!!", "")
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("ученик и аноним получают отказ", func(t *testing.T) {
		contentAdmin := &fakeContent{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})

		studentRouter := newAdminRouter(student, contentAdmin, service)
		if rec := perform(t, studentRouter, http.MethodGet, "/api/admin/tasks/"+taskID.String()+"/changes", ""); rec.Code != http.StatusForbidden {
			t.Fatalf("ученик: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		anonymousRouter := newAdminRouter(nil, contentAdmin, service)
		if rec := perform(t, anonymousRouter, http.MethodGet, "/api/admin/tasks/"+taskID.String()+"/changes", ""); rec.Code != http.StatusUnauthorized {
			t.Fatalf("аноним: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})
}
