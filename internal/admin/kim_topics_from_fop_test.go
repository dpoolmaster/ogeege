package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/content"
)

type kimTopicsFromFopContent struct {
	ContentAdmin
	result    content.KimFopTopicsResult
	links     []content.KimTopic
	attachErr error
	listErr   error
	called    bool
	calledKim uuid.UUID
}

func (f *kimTopicsFromFopContent) AttachKimTopicsFromFop(_ context.Context, kimNumberID uuid.UUID) (content.KimFopTopicsResult, error) {
	f.called = true
	f.calledKim = kimNumberID
	return f.result, f.attachErr
}

func (f *kimTopicsFromFopContent) ListKimTopics(_ context.Context, _ uuid.UUID) ([]content.KimTopic, error) {
	return f.links, f.listErr
}

func TestAttachKimTopicsFromFopService(t *testing.T) {
	kimID := uuid.Must(uuid.NewV7())
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	t.Run("успешное действие пишет аудит", func(t *testing.T) {
		contentAdmin := &kimTopicsFromFopContent{
			result: content.KimFopTopicsResult{Added: 2, Existing: 1},
			links:  []content.KimTopic{{KimNumberID: kimID, TopicID: uuid.Must(uuid.NewV7()), Weight: 1}},
		}
		audit := &fakeAuditRepo{}
		service := newAdminService(contentAdmin, newFakeUsers(), audit)

		result, links, err := service.AttachKimTopicsFromFop(context.Background(), actor, kimID)
		if err != nil {
			t.Fatalf("привязать темы по ФОП: %v", err)
		}
		if result.Added != 2 || result.Existing != 1 {
			t.Fatalf("результат = %+v", result)
		}
		if len(links) != 1 || links[0].KimNumberID != kimID {
			t.Fatalf("связи = %+v", links)
		}
		if !contentAdmin.called || contentAdmin.calledKim != kimID {
			t.Fatalf("операция content не вызвана: %+v", contentAdmin)
		}
		if len(audit.entries) != 1 {
			t.Fatalf("записей аудита = %d, ожидалась 1", len(audit.entries))
		}
		entry := audit.entries[0]
		if entry.Action != "attach_kim_topics" || entry.Entity != "kim_number" ||
			entry.EntityID == nil || *entry.EntityID != kimID || entry.ActorID != actor.ID {
			t.Fatalf("аудит = %+v", entry)
		}
		if !strings.Contains(string(entry.After), `"added":2`) || !strings.Contains(string(entry.After), `"existing":1`) {
			t.Fatalf("результат в аудите = %s", entry.After)
		}
	})

	t.Run("ошибка операции пробрасывается без аудита", func(t *testing.T) {
		repoErr := errors.New("ошибка операции")
		contentAdmin := &kimTopicsFromFopContent{attachErr: repoErr}
		audit := &fakeAuditRepo{}
		service := newAdminService(contentAdmin, newFakeUsers(), audit)

		_, _, err := service.AttachKimTopicsFromFop(context.Background(), actor, kimID)
		if !errors.Is(err, repoErr) {
			t.Fatalf("ошибка = %v, ожидалась %v", err, repoErr)
		}
		if !contentAdmin.called {
			t.Fatal("операция content не вызвана")
		}
		if len(audit.entries) != 0 {
			t.Fatalf("записей аудита = %d, ожидалось 0", len(audit.entries))
		}
	})
}

func TestAttachKimTopicsFromFopHandler(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
	kimID := uuid.Must(uuid.NewV7())
	topicA := uuid.Must(uuid.NewV7())
	topicB := uuid.Must(uuid.NewV7())

	t.Run("успешный ответ", func(t *testing.T) {
		contentAdmin := &kimTopicsFromFopContent{
			result: content.KimFopTopicsResult{Added: 2, Existing: 1},
			links: []content.KimTopic{
				{KimNumberID: kimID, TopicID: topicA, Weight: 1},
				{KimNumberID: kimID, TopicID: topicB, Weight: 0.5},
			},
		}
		audit := &fakeAuditRepo{}
		service := newAdminService(contentAdmin, newFakeUsers(), audit)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/kim-numbers/"+kimID.String()+"/topics/from-fop", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var body kimTopicsFromFopResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("ответ не JSON: %v", err)
		}
		if body.Added != 2 || body.Existing != 1 || len(body.Items) != 2 ||
			body.Items[0].TopicID != topicA || body.Items[0].Weight != 1 ||
			body.Items[1].TopicID != topicB || body.Items[1].Weight != 0.5 {
			t.Fatalf("ответ = %+v", body)
		}
		if !contentAdmin.called || contentAdmin.calledKim != kimID {
			t.Fatalf("операция content не вызвана: %+v", contentAdmin)
		}
		if len(audit.entries) != 1 || audit.entries[0].Action != "attach_kim_topics" {
			t.Fatalf("аудит = %+v", audit.entries)
		}
	})

	t.Run("номер КИМ не найден", func(t *testing.T) {
		contentAdmin := &kimTopicsFromFopContent{attachErr: content.ErrNotFound}
		audit := &fakeAuditRepo{}
		service := newAdminService(contentAdmin, newFakeUsers(), audit)
		router := newAdminRouter(methodist, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/kim-numbers/"+kimID.String()+"/topics/from-fop", "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if len(audit.entries) != 0 {
			t.Fatalf("аудит при ошибке = %+v", audit.entries)
		}
	})

	t.Run("отказ роли без служебных прав", func(t *testing.T) {
		contentAdmin := &kimTopicsFromFopContent{result: content.KimFopTopicsResult{Added: 1}}
		audit := &fakeAuditRepo{}
		service := newAdminService(contentAdmin, newFakeUsers(), audit)
		router := newAdminRouter(student, contentAdmin, service)

		rec := perform(t, router, http.MethodPost, "/api/admin/kim-numbers/"+kimID.String()+"/topics/from-fop", "")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if contentAdmin.called {
			t.Fatal("операция content вызвана без служебной роли")
		}
		if len(audit.entries) != 0 {
			t.Fatalf("аудит при отказе = %+v", audit.entries)
		}
	})
}
