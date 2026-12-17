package content

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type drawingReferencesRepo struct {
	Repository
	references []ImageReference
	err        error
	url        string
}

func (r *drawingReferencesRepo) ListDrawingReferences(_ context.Context, _ db.Querier, url string) ([]ImageReference, error) {
	r.url = url
	return r.references, r.err
}

type fakeDrawingUsage struct {
	count int
	err   error
	url   string
}

func (f *fakeDrawingUsage) DrawingUsage(_ context.Context, url string) (int, error) {
	f.url = url
	return f.count, f.err
}

func TestDrawingReferences(t *testing.T) {
	url := "/drawings/" + uuid.Must(uuid.NewV7()).String() + ".svg"

	t.Run("ссылок нет", func(t *testing.T) {
		repo := &drawingReferencesRepo{}
		usage := &fakeDrawingUsage{}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetDrawingUsageChecker(usage)

		references, err := service.DrawingReferences(context.Background(), url)
		if err != nil {
			t.Fatalf("проверка ссылок: %v", err)
		}
		if len(references) != 0 {
			t.Fatalf("ссылки = %+v, ожидалось пусто", references)
		}
		if repo.url != url || usage.url != url {
			t.Fatalf("адрес передан как %q / %q, ожидался %q", repo.url, usage.url, url)
		}
	})

	t.Run("ссылки в контенте и снимках сессий", func(t *testing.T) {
		repo := &drawingReferencesRepo{references: []ImageReference{
			{Kind: RelatedTheory, Field: "content_md", Count: 2},
			{Kind: RelatedTasks, Field: "statement_md", Count: 1},
		}}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetDrawingUsageChecker(&fakeDrawingUsage{count: 3})

		references, err := service.DrawingReferences(context.Background(), url)
		if err != nil {
			t.Fatalf("проверка ссылок: %v", err)
		}
		want := map[string]int{
			RelatedTheory:       2,
			RelatedTasks:        1,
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

	t.Run("некорректный адрес", func(t *testing.T) {
		service := NewService(&drawingReferencesRepo{}, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		for _, raw := range []string{"", "abc.svg", "/other/" + uuid.Must(uuid.NewV7()).String() + ".svg", "/drawings/abc.svg", "/drawings/" + uuid.Must(uuid.NewV7()).String() + ".png"} {
			_, err := service.DrawingReferences(context.Background(), raw)
			var validationErr *ValidationError
			if !errors.As(err, &validationErr) || validationErr.Field != "drawing_url" {
				t.Fatalf("для %q ошибка = %v, ожидалась ValidationError", raw, err)
			}
		}
	})

	t.Run("ошибка проверки снимков", func(t *testing.T) {
		service := NewService(&drawingReferencesRepo{}, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
		service.SetDrawingUsageChecker(&fakeDrawingUsage{err: errors.New("нет связи")})
		if _, err := service.DrawingReferences(context.Background(), url); err == nil {
			t.Fatal("ожидалась ошибка")
		}
	})
}
