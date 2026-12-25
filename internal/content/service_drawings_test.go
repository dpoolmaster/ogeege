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
	usages     map[string][]DrawingUsage
	usageErr   error
	urls       []string
	usageCalls int
}

func (r *drawingReferencesRepo) ListDrawingReferences(_ context.Context, _ db.Querier, url string) ([]ImageReference, error) {
	r.url = url
	return r.references, r.err
}

func (r *drawingReferencesRepo) ListDrawingUsages(_ context.Context, _ db.Querier, urls []string) (map[string][]DrawingUsage, error) {
	r.usageCalls++
	r.urls = urls
	return r.usages, r.usageErr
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

func TestDrawingUsages(t *testing.T) {
	first := "/drawings/" + uuid.Must(uuid.NewV7()).String() + ".svg"
	second := "/drawings/" + uuid.Must(uuid.NewV7()).String() + ".svg"
	topicID := uuid.Must(uuid.NewV7())
	taskID := uuid.Must(uuid.NewV7())

	t.Run("пустой запрос", func(t *testing.T) {
		repo := &drawingReferencesRepo{}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

		result, err := service.DrawingUsages(context.Background(), nil)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(result) != 0 {
			t.Fatalf("результат = %+v, ожидалось пусто", result)
		}
		if repo.usageCalls != 0 {
			t.Fatalf("репозиторий вызван %d раз", repo.usageCalls)
		}
	})

	t.Run("несколько адресов и отсутствие ссылок", func(t *testing.T) {
		repo := &drawingReferencesRepo{usages: map[string][]DrawingUsage{
			first: {{
				Kind: RelatedTheory, ID: topicID, Title: "Тема", Version: 2,
				Status: StatusPublished, Fields: []string{DrawingFieldTheoryContent},
			}},
		}}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

		result, err := service.DrawingUsages(context.Background(), []string{" " + first + " ", second, first})
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if repo.usageCalls != 1 {
			t.Fatalf("репозиторий вызван %d раз, ожидался один", repo.usageCalls)
		}
		if len(repo.urls) != 2 || repo.urls[0] != first || repo.urls[1] != second {
			t.Fatalf("адреса в репозиторий = %v", repo.urls)
		}
		if len(result[first]) != 1 || result[first][0].ID != topicID {
			t.Fatalf("использование первого адреса = %+v", result[first])
		}
		items, ok := result[second]
		if !ok || len(items) != 0 {
			t.Fatalf("использование второго адреса = %+v (наличие %v)", items, ok)
		}
	})

	t.Run("некорректный адрес", func(t *testing.T) {
		repo := &drawingReferencesRepo{}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

		_, err := service.DrawingUsages(context.Background(), []string{first, "/drawings/abc.svg"})
		var validationErr *ValidationError
		if !errors.As(err, &validationErr) || validationErr.Field != "drawing_url" {
			t.Fatalf("ошибка = %v, ожидалась ValidationError", err)
		}
		if repo.usageCalls != 0 {
			t.Fatalf("репозиторий вызван при некорректном адресе")
		}
	})

	t.Run("ошибка репозитория", func(t *testing.T) {
		repo := &drawingReferencesRepo{usageErr: errors.New("база недоступна")}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

		if _, err := service.DrawingUsages(context.Background(), []string{first}); err == nil {
			t.Fatal("ожидалась ошибка")
		}
	})

	t.Run("несколько материалов в ответе", func(t *testing.T) {
		repo := &drawingReferencesRepo{usages: map[string][]DrawingUsage{
			first: {
				{Kind: RelatedTheory, ID: topicID, Title: "Тема", Version: 1, Status: StatusDraft, Fields: []string{DrawingFieldTheoryContent}},
				{Kind: RelatedTasks, ID: taskID, Title: "Условие", Version: 2, Status: StatusPublished, Fields: []string{DrawingFieldStatement, DrawingFieldReferenceSolution}},
			},
		}}
		service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

		result, err := service.DrawingUsages(context.Background(), []string{first})
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(result[first]) != 2 || result[first][1].ID != taskID {
			t.Fatalf("использование = %+v", result[first])
		}
	})
}
