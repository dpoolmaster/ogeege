package admin

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/content"
)

type fakeImageReferences struct {
	ContentAdmin
	references []content.ImageReference
	err        error
	key        string
}

func (f *fakeImageReferences) ImageReferences(_ context.Context, key string) ([]content.ImageReference, error) {
	f.key = key
	return f.references, f.err
}

const testImageKey = "tasks/01930000-0000-7000-8000-000000000001/01930000-0000-7000-8000-000000000002.png"

func TestDeleteTaskImage(t *testing.T) {
	methodist := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	t.Run("свободное изображение удаляется", func(t *testing.T) {
		store := newFakeImageStore()
		store.objects[testImageKey] = []byte("image")
		contentAdmin := &fakeImageReferences{}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetImageStore(store)

		if err := service.DeleteTaskImage(context.Background(), methodist, testImageKey); err != nil {
			t.Fatalf("удаление: %v", err)
		}
		if _, ok := store.objects[testImageKey]; ok {
			t.Fatal("объект не удалён")
		}
		if contentAdmin.key != testImageKey {
			t.Fatalf("проверен ключ %q, ожидался %q", contentAdmin.key, testImageKey)
		}
	})

	t.Run("используемое изображение не удаляется", func(t *testing.T) {
		store := newFakeImageStore()
		store.objects[testImageKey] = []byte("image")
		contentAdmin := &fakeImageReferences{references: []content.ImageReference{
			{Kind: content.RelatedTasks, Field: "statement_md", Count: 1},
		}}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetImageStore(store)

		err := service.DeleteTaskImage(context.Background(), methodist, testImageKey)
		var conflict *content.DeleteConflictError
		if !errors.As(err, &conflict) {
			t.Fatalf("ожидался конфликт, получено %v", err)
		}
		if _, ok := store.objects[testImageKey]; !ok {
			t.Fatal("объект удалён, хотя на него есть ссылки")
		}
	})

	t.Run("некорректный ключ отклоняется", func(t *testing.T) {
		store := newFakeImageStore()
		service := newAdminService(&fakeImageReferences{}, newFakeUsers(), &fakeAuditRepo{})
		service.SetImageStore(store)

		err := service.DeleteTaskImage(context.Background(), methodist, "tasks/not-a-key.png")
		var validation *content.ValidationError
		if !errors.As(err, &validation) {
			t.Fatalf("ожидалась ошибка валидации, получено %v", err)
		}
	})

	t.Run("ученику удаление запрещено", func(t *testing.T) {
		service := newAdminService(&fakeImageReferences{}, newFakeUsers(), &fakeAuditRepo{})

		err := service.DeleteTaskImage(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleStudent}, testImageKey)
		if !errors.Is(err, ErrForbidden) {
			t.Fatalf("ожидался запрет, получено %v", err)
		}
	})
}
