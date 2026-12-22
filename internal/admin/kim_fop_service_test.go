package admin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/content"
)

type kimFopAdminContent struct {
	ContentAdmin
	view          *content.KimFopLinksView
	viewErr       error
	preview       *content.KimFopLinksPreview
	previewErr    error
	applyResult   *content.KimFopLinksApplyResult
	applyErr      error
	getCalled     bool
	previewCalled bool
	applyCalled   bool
	capturedFile  string
	capturedData  []byte
	capturedHash  []byte
	capturedDocID uuid.UUID
}

func (f *kimFopAdminContent) GetKimFopLinks(context.Context, uuid.UUID) (*content.KimFopLinksView, error) {
	f.getCalled = true
	return f.view, f.viewErr
}

func (f *kimFopAdminContent) PreviewKimFopLinksImport(_ context.Context, _ uuid.UUID, filename string, data []byte) (*content.KimFopLinksPreview, error) {
	f.previewCalled = true
	f.capturedFile = filename
	f.capturedData = append([]byte(nil), data...)
	return f.preview, f.previewErr
}

func (f *kimFopAdminContent) ApplyKimFopLinksImport(_ context.Context, _ uuid.UUID, filename string, data, expectedHash []byte, expectedDocumentID uuid.UUID) (*content.KimFopLinksApplyResult, error) {
	f.applyCalled = true
	f.capturedFile = filename
	f.capturedData = append([]byte(nil), data...)
	f.capturedHash = append([]byte(nil), expectedHash...)
	f.capturedDocID = expectedDocumentID
	return f.applyResult, f.applyErr
}

func TestKimFopLinksServiceRoles(t *testing.T) {
	examYearID := uuid.Must(uuid.NewV7())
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
			fake := &kimFopAdminContent{view: &content.KimFopLinksView{}}
			repo := &fakeAuditRepo{}
			service := newAdminService(fake, newFakeUsers(), repo)
			actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: tt.role}
			_, err := service.GetKimFopLinks(context.Background(), actor, examYearID)
			if tt.wantErr {
				if !errors.Is(err, ErrForbidden) {
					t.Fatalf("ожидалась ошибка доступа, получено %v", err)
				}
				if fake.getCalled || len(repo.entries) != 0 {
					t.Fatal("запрещённая роль получила доступ к связям")
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if !fake.getCalled {
				t.Fatal("метод просмотра не вызван")
			}
		})
	}
}

func TestKimFopLinksServiceAudit(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	examYearID := uuid.Must(uuid.NewV7())
	documentID := uuid.Must(uuid.NewV7())
	document := &content.FopDocument{ID: documentID, OrderNumber: "370"}
	data := []byte(`[{"task_number":1,"content_code":"1.1"}]`)
	hash := []byte{1, 2, 3}
	actor := Actor{ID: methodist.ID, Role: methodist.Role, IP: "10.0.0.1"}

	t.Run("предпросмотр успешен и записан в аудит", func(t *testing.T) {
		fake := &kimFopAdminContent{preview: &content.KimFopLinksPreview{
			ExamYearID: examYearID, SourceHash: hash, FopDocument: document,
			LinkCount: 2, Added: []content.KimFopLinkPair{{TaskNumber: 1, ContentCode: "1.1"}},
			Removed: []content.KimFopLinkPair{{TaskNumber: 2, ContentCode: "2.1"}},
		}}
		repo := &fakeAuditRepo{}
		service := newAdminService(fake, newFakeUsers(), repo)

		preview, err := service.PreviewKimFopLinksImport(context.Background(), actor, examYearID, "oge-2027.json", data)
		if err != nil {
			t.Fatalf("предпросмотр: %v", err)
		}
		if preview != fake.preview || fake.capturedFile != "oge-2027.json" || string(fake.capturedData) != string(data) {
			t.Fatalf("переданы параметры: %q, %s", fake.capturedFile, fake.capturedData)
		}
		if len(repo.entries) != 1 {
			t.Fatalf("записей аудита = %d", len(repo.entries))
		}
		entry := repo.entries[0]
		if entry.Action != "preview" || entry.Entity != "kim_fop_links" || entry.ActorID != methodist.ID || entry.EntityID == nil || *entry.EntityID != examYearID {
			t.Fatalf("запись аудита = %+v", entry)
		}
		var after kimFopLinksAuditResult
		if err := json.Unmarshal(entry.After, &after); err != nil {
			t.Fatalf("разобрать аудит: %v", err)
		}
		if !after.Success || after.ExamYearID != examYearID || after.FopDocumentID == nil || *after.FopDocumentID != documentID ||
			after.LinkCount != 2 || after.Added != 1 || after.Removed != 1 {
			t.Fatalf("результат аудита = %+v", after)
		}
	})

	t.Run("ошибка предпросмотра записана в аудит", func(t *testing.T) {
		fake := &kimFopAdminContent{previewErr: content.ErrNotFound}
		repo := &fakeAuditRepo{}
		service := newAdminService(fake, newFakeUsers(), repo)

		_, err := service.PreviewKimFopLinksImport(context.Background(), actor, examYearID, "oge-2027.json", data)
		if !errors.Is(err, content.ErrNotFound) {
			t.Fatalf("ожидалась ошибка, получено %v", err)
		}
		if len(repo.entries) != 1 || repo.entries[0].Action != "preview" || repo.entries[0].Entity != "kim_fop_links" {
			t.Fatalf("аудит = %+v", repo.entries)
		}
		if !strings.Contains(string(repo.entries[0].After), `"success":false`) {
			t.Fatalf("аудит ошибки = %s", repo.entries[0].After)
		}
	})

	t.Run("применение успешно и записано в аудит", func(t *testing.T) {
		fake := &kimFopAdminContent{applyResult: &content.KimFopLinksApplyResult{
			ExamYearID: examYearID, FopDocument: document, LinkCount: 3, Unchanged: true,
		}}
		repo := &fakeAuditRepo{}
		service := newAdminService(fake, newFakeUsers(), repo)

		result, err := service.ApplyKimFopLinksImport(context.Background(), actor, examYearID, "oge-2027.json", data, hash, documentID)
		if err != nil {
			t.Fatalf("применить: %v", err)
		}
		if result != fake.applyResult || string(fake.capturedHash) != string(hash) || fake.capturedDocID != documentID {
			t.Fatalf("переданы параметры: хеш %x, документ %s", fake.capturedHash, fake.capturedDocID)
		}
		if len(repo.entries) != 1 || repo.entries[0].Action != "apply" || repo.entries[0].Entity != "kim_fop_links" {
			t.Fatalf("аудит = %+v", repo.entries)
		}
		var after kimFopLinksAuditResult
		if err := json.Unmarshal(repo.entries[0].After, &after); err != nil {
			t.Fatalf("разобрать аудит: %v", err)
		}
		if !after.Success || after.LinkCount != 3 || !after.Unchanged || after.FopDocumentID == nil || *after.FopDocumentID != documentID {
			t.Fatalf("результат аудита = %+v", after)
		}
	})

	t.Run("ошибка применения записана в аудит", func(t *testing.T) {
		fake := &kimFopAdminContent{applyErr: content.ErrConflict}
		repo := &fakeAuditRepo{}
		service := newAdminService(fake, newFakeUsers(), repo)

		_, err := service.ApplyKimFopLinksImport(context.Background(), actor, examYearID, "oge-2027.json", data, hash, documentID)
		if !errors.Is(err, content.ErrConflict) {
			t.Fatalf("ожидался конфликт, получено %v", err)
		}
		if len(repo.entries) != 1 || repo.entries[0].Action != "apply" || repo.entries[0].ActorID != methodist.ID {
			t.Fatalf("аудит = %+v", repo.entries)
		}
		if !strings.Contains(string(repo.entries[0].After), `"success":false`) {
			t.Fatalf("аудит ошибки = %s", repo.entries[0].After)
		}
	})

}
