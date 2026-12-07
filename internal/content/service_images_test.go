package content

import (
	"context"
	"testing"

	"oge-ege/internal/shared/db"
)

type imageReferencesRepo struct {
	Repository
	references []ImageReference
	err        error
	key        string
}

func (r *imageReferencesRepo) ListImageReferences(_ context.Context, _ db.Querier, key string) ([]ImageReference, error) {
	r.key = key
	return r.references, r.err
}

type fakeImageUsage struct {
	count int
	err   error
	key   string
}

func (f *fakeImageUsage) ImageUsage(_ context.Context, key string) (int, error) {
	f.key = key
	return f.count, f.err
}

func TestImageReferences(t *testing.T) {
	const key = "tasks/01930000-0000-7000-8000-000000000001/01930000-0000-7000-8000-000000000002.png"

	t.Run("ссылок нет", func(t *testing.T) {
		repo := &imageReferencesRepo{}
		usage := &fakeImageUsage{}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetImageUsageChecker(usage)

		references, err := service.ImageReferences(context.Background(), key)
		if err != nil {
			t.Fatalf("проверка ссылок: %v", err)
		}
		if len(references) != 0 {
			t.Fatalf("ссылки = %+v, ожидалось пусто", references)
		}
		if repo.key != key || usage.key != key {
			t.Fatalf("ключ передан как %q / %q, ожидался %q", repo.key, usage.key, key)
		}
	})

	t.Run("ссылки есть", func(t *testing.T) {
		repo := &imageReferencesRepo{references: []ImageReference{
			{Kind: RelatedTasks, Field: "statement_md", Count: 1},
			{Kind: RelatedImportItems, Field: "images", Count: 2},
		}}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetImageUsageChecker(&fakeImageUsage{count: 3})

		references, err := service.ImageReferences(context.Background(), key)
		if err != nil {
			t.Fatalf("проверка ссылок: %v", err)
		}
		want := map[string]int{
			RelatedTasks:        1,
			RelatedImportItems:  2,
			RelatedSessionItems: 3,
		}
		if len(references) != len(want) {
			t.Fatalf("ссылки = %+v, ожидалось %d мест", references, len(want))
		}
		for _, reference := range references {
			if want[reference.Kind] != reference.Count {
				t.Fatalf("ссылка %+v не совпадает с ожиданием %v", reference, want)
			}
		}
	})
}
