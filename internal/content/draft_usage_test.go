package content

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestDraftTaskUsage(t *testing.T) {
	taskID := uuid.Must(uuid.NewV7())

	t.Run("использованное задание нельзя вернуть в черновик", func(t *testing.T) {
		repo := &taskStatusRepo{task: &Task{ID: taskID, Status: StatusPublished}}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetUsageChecker(&fakeUsage{task: Usage{SessionItems: 1}}, nil)

		_, err := service.DraftTask(context.Background(), taskID)
		var conflict *DeleteConflictError
		if !errors.As(err, &conflict) {
			t.Fatalf("ожидался конфликт, получено %v", err)
		}
		if repo.updated {
			t.Fatal("статус изменён, хотя задание используется")
		}
	})

	t.Run("членство в варианте не блокирует снятие", func(t *testing.T) {
		repo := &taskStatusRepo{
			task: &Task{ID: taskID, Status: StatusPublished},
		}
		repo.blockers = []RelatedObject{{Kind: RelatedVariants, Filter: "task_id", ID: taskID, Count: 1}}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

		task, err := service.DraftTask(context.Background(), taskID)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if task.Status != StatusDraft || !repo.updated {
			t.Fatal("задание не переведено в черновик")
		}
	})
}

func TestDraftVariantUsage(t *testing.T) {
	variantID := uuid.Must(uuid.NewV7())

	t.Run("использованный вариант нельзя вернуть в черновик", func(t *testing.T) {
		repo := &variantStatusRepo{variant: &Variant{ID: variantID, Status: StatusPublished}}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetUsageChecker(&fakeUsage{variant: Usage{Sessions: 1}}, nil)

		_, err := service.DraftVariant(context.Background(), variantID)
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("ожидался конфликт, получено %v", err)
		}
		if repo.updated {
			t.Fatal("статус изменён, хотя вариант используется")
		}
	})

	t.Run("неиспользованный вариант переводится в черновик", func(t *testing.T) {
		repo := &variantStatusRepo{variant: &Variant{ID: variantID, Status: StatusPublished}}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetUsageChecker(&fakeUsage{}, nil)

		variant, err := service.DraftVariant(context.Background(), variantID)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if variant.Status != StatusDraft || !repo.updated {
			t.Fatal("вариант не переведён в черновик")
		}
	})
}
