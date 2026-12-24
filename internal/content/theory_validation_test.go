package content

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type theoryStatusRepo struct {
	validationRepo
	status Status
}

func (r *theoryStatusRepo) SetTheoryStatus(_ context.Context, _ db.Querier, _ uuid.UUID, status Status, _ time.Time) error {
	r.status = status
	return nil
}

func TestTheoryValidationRejectsInvalidMarkup(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	tests := []struct {
		name   string
		source string
	}{
		{name: "формула в квадратных скобках", source: `Найдите [x^2 + 1]`},
		{name: "дробь в квадратных скобках", source: `[\frac{1}{2}]`},
		{name: "круглые делимитеры", source: `Формула \(x^2\)`},
		{name: "квадратные делимитеры", source: `Формула \[x^2\]`},
		{name: "сырое окружение", source: "\\begin{matrix}1\\end{matrix}"},
	}

	for _, tt := range tests {
		t.Run("создание: "+tt.name, func(t *testing.T) {
			repo := &validationRepo{topic: &Topic{ID: topicID}}
			service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

			_, err := service.CreateTheoryVersion(context.Background(), TheoryInput{
				TopicID: topicID, ContentMD: tt.source,
			})
			assertTheoryValidationError(t, err)
			if repo.createdTheory != nil {
				t.Fatalf("черновик создан при ошибке валидации: %+v", repo.createdTheory)
			}
		})

		t.Run("изменение: "+tt.name, func(t *testing.T) {
			theory := &Theory{
				ID: uuid.Must(uuid.NewV7()), TopicID: topicID, ContentMD: "Старый черновик",
				Version: 1, Status: StatusDraft,
			}
			repo := &validationRepo{theory: theory}
			service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

			_, err := service.UpdateTheory(context.Background(), theory.ID, TheoryInput{ContentMD: tt.source})
			assertTheoryValidationError(t, err)
			if repo.updated != nil {
				t.Fatalf("черновик изменён при ошибке валидации: %+v", repo.updated)
			}
			if theory.ContentMD != "Старый черновик" {
				t.Fatalf("текст черновика изменён: %q", theory.ContentMD)
			}
		})

		t.Run("публикация: "+tt.name, func(t *testing.T) {
			theory := &Theory{
				ID: uuid.Must(uuid.NewV7()), TopicID: topicID, ContentMD: tt.source,
				Version: 1, Status: StatusDraft,
			}
			repo := &theoryStatusRepo{validationRepo: validationRepo{theory: theory}}
			service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

			_, err := service.PublishTheory(context.Background(), theory.ID)
			assertTheoryValidationError(t, err)
			if repo.status != "" {
				t.Fatalf("статус изменён при ошибке валидации: %q", repo.status)
			}
		})
	}
}

func TestTheoryValidationAllowsMarkdownAndFootnotes(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	theoryText := `Смотрите [учебник](https://example.ru/theory), сноску [1] и [см. рисунок].
Отрезок $[0; 1]$ и изображение ![График](/drawings/a.svg).
В коде ` + "`[x^2]`" + ` и блоке:
` + "```\n[x^2] и \\(x\\)\n```" + `
Проверка 50% остаётся как есть: формула $50%$.`

	repo := &validationRepo{topic: &Topic{ID: topicID}}
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	created, err := service.CreateTheoryVersion(context.Background(), TheoryInput{
		TopicID: topicID, ContentMD: theoryText,
	})
	if err != nil {
		t.Fatalf("создание: %v", err)
	}
	if created.ContentMD != theoryText {
		t.Fatalf("ручной ввод изменён: %q", created.ContentMD)
	}

	theory := &Theory{
		ID: uuid.Must(uuid.NewV7()), TopicID: topicID, ContentMD: "Старый черновик",
		Version: 1, Status: StatusDraft,
	}
	repo = &validationRepo{theory: theory}
	service = NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	updated, err := service.UpdateTheory(context.Background(), theory.ID, TheoryInput{ContentMD: theoryText})
	if err != nil {
		t.Fatalf("изменение: %v", err)
	}
	if updated.ContentMD != theoryText {
		t.Fatalf("ручной ввод изменён при изменении: %q", updated.ContentMD)
	}
}

func TestSavedTheoryIsNotRevalidatedOrRewritten(t *testing.T) {
	theory := &Theory{
		ID: uuid.Must(uuid.NewV7()), TopicID: uuid.Must(uuid.NewV7()),
		ContentMD: `Старая версия с формулой [x^2]`, Version: 1, Status: StatusDraft,
	}
	repo := &validationRepo{theory: theory}
	service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

	got, err := service.GetTheory(context.Background(), theory.ID)
	if err != nil {
		t.Fatalf("получение версии: %v", err)
	}
	if got.ContentMD != theory.ContentMD {
		t.Fatalf("сохранённая версия изменена: %q", got.ContentMD)
	}
}

func assertTheoryValidationError(t *testing.T, err error) {
	t.Helper()
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("ожидалась ошибка валидации, получено %v", err)
	}
	if validationErr.Field != "statement_md" {
		t.Fatalf("поле ошибки = %q, ожидалось statement_md", validationErr.Field)
	}
}
