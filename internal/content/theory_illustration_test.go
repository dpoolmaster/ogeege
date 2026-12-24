package content

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

func TestParseIllustrations(t *testing.T) {
	marker := "```illustration\nkind: geometry\ncaption: Высота треугольника\nbrief: Прямоугольный треугольник ABC с высотой CH.\n```"

	t.Run("корректный маркер и байтовые границы", func(t *testing.T) {
		content := "Начало 🚀\n\n" + marker + "\n\nКонец"
		markers := ParseIllustrations(content)
		if len(markers) != 1 {
			t.Fatalf("маркеров = %d, ожидалось 1", len(markers))
		}
		got := markers[0]
		if got.Kind != "geometry" || got.Caption != "Высота треугольника" || got.Brief != "Прямоугольный треугольник ABC с высотой CH." {
			t.Fatalf("поля маркера = %+v", got)
		}
		if content[got.Start:got.End] != marker {
			t.Fatalf("границы = [%d:%d] = %q, ожидалось %q", got.Start, got.End, content[got.Start:got.End], marker)
		}
	})

	t.Run("несколько маркеров", func(t *testing.T) {
		second := "```illustration\nkind: graph\ncaption: Парабола\nbrief: График y = x^2.\n```"
		content := marker + "\nТекст\n" + second
		markers := ParseIllustrations(content)
		if len(markers) != 2 {
			t.Fatalf("маркеров = %d, ожидалось 2", len(markers))
		}
		if content[markers[1].Start:markers[1].End] != second {
			t.Fatalf("второй маркер разобран неверно: %q", content[markers[1].Start:markers[1].End])
		}
	})

	t.Run("неполный маркер остаётся маркером", func(t *testing.T) {
		content := "Текст\n```illustration\nkind: chart\ncaption:\n```\nКонец"
		markers := ParseIllustrations(content)
		if len(markers) != 1 {
			t.Fatalf("маркеров = %d, ожидалось 1", len(markers))
		}
		if markers[0].Complete() {
			t.Fatalf("неполный маркер признан полным: %+v", markers[0])
		}
		if markers[0].Kind != "chart" || markers[0].Caption != "" || markers[0].Brief != "" {
			t.Fatalf("поля неполного маркера = %+v", markers[0])
		}
	})

	t.Run("незакрытый маркер", func(t *testing.T) {
		content := "Текст\n```illustration\nkind: scheme\ncaption: Схема\nbrief: Дерево\n"
		markers := ParseIllustrations(content)
		if len(markers) != 1 {
			t.Fatalf("маркеров = %d, ожидалось 1", len(markers))
		}
		if markers[0].End != len(content) {
			t.Fatalf("конец маркера = %d, ожидалось %d", markers[0].End, len(content))
		}
	})

	t.Run("обычный блок кода не считается маркером", func(t *testing.T) {
		content := "```go\nfmt.Println()\n```\n```\n"
		if HasIllustrations(content) {
			t.Fatal("обычный блок кода распознан как иллюстрация")
		}
		if markers := ParseIllustrations(content); len(markers) != 0 {
			t.Fatalf("маркеров = %d, ожидалось 0", len(markers))
		}
	})
}

func TestNormalizeIllustrations(t *testing.T) {
	if MaxTheoryIllustrations != 10 {
		t.Fatalf("максимум иллюстраций = %d, ожидалось 10", MaxTheoryIllustrations)
	}

	block := func(kind, suffix string) string {
		return "```illustration\nkind: " + kind + "\ncaption: Подпись " + suffix + "\nbrief: Описание " + suffix + "\n```"
	}
	kinds := []string{"geometry", "chart", "graph", "scheme"}
	blocks := make([]string, 0, 12)
	parts := []string{"Вступление"}
	for i := 1; i <= 12; i++ {
		marker := block(kinds[(i-1)%len(kinds)], strconv.Itoa(i))
		blocks = append(blocks, marker)
		parts = append(parts, marker)
		if i < 12 {
			parts = append(parts, "Между")
		}
	}
	parts = append(parts, "Заключение")
	content := strings.Join(parts, "\n\n")

	got := NormalizeIllustrations(content)
	markers := ParseIllustrations(got)
	if len(markers) != 10 {
		t.Fatalf("после нормализации маркеров = %d, ожидалось 10", len(markers))
	}
	for i, marker := range markers {
		want := kinds[i%len(kinds)]
		if marker.Kind != want {
			t.Fatalf("маркер %d = %q, ожидалось %q", i, marker.Kind, want)
		}
	}
	for i, marker := range blocks[:10] {
		if !strings.Contains(got, marker) {
			t.Fatalf("маркер %d удалён", i+1)
		}
	}
	for i, marker := range blocks[10:] {
		if strings.Contains(got, marker) {
			t.Fatalf("лишний маркер %d не удалён", i+11)
		}
	}
	if !strings.Contains(got, "Вступление") || !strings.Contains(got, "Заключение") {
		t.Fatal("текст вокруг маркеров потерян")
	}

	exactlyTen := strings.Join(blocks[:10], "\n\n")
	if unchanged := NormalizeIllustrations(exactlyTen); unchanged != exactlyTen {
		t.Fatalf("нормализация изменила текст с десятью маркерами: %q", unchanged)
	}
	if unchanged := NormalizeIllustrations(blocks[0]); unchanged != blocks[0] {
		t.Fatalf("нормализация изменила текст с одним маркером: %q", unchanged)
	}
}

func TestDrawingImageReplacement(t *testing.T) {
	oldID := uuid.Must(uuid.NewV7())
	newID := uuid.Must(uuid.NewV7())
	oldURL := DrawingImageURL(oldID)
	newURL := DrawingImageURL(newID)
	oldImage := `![Высота \[CH\]](` + oldURL + `)`
	content := "До\n\n" + oldImage + "\n\n*Высота \\[CH\\]*\n\nПосле"

	if !HasDrawingImage(content, oldURL) {
		t.Fatal("изображение не найдено")
	}
	if HasDrawingImage(content, newURL) {
		t.Fatal("найден лишний рисунок")
	}

	got, ok := ReplaceDrawingImage(content, oldURL, "![Новая]("+newURL+")")
	if !ok {
		t.Fatal("изображение не заменено")
	}
	want := "До\n\n![Новая](" + newURL + ")\n\n*Высота \\[CH\\]*\n\nПосле"
	if got != want {
		t.Fatalf("текст = %q, ожидалось %q", got, want)
	}
	if again, ok := ReplaceDrawingImage(got, oldURL, "другое"); ok || again != got {
		t.Fatal("повторная замена изменила текст")
	}
}

func TestEscapeIllustrationCaption(t *testing.T) {
	got := EscapeIllustrationCaption("  Высота [CH]\\AB\nв треугольнике  ")
	want := `Высота \[CH\]\\AB в треугольнике`
	if got != want {
		t.Fatalf("подпись = %q, ожидалось %q", got, want)
	}
	long := strings.Repeat("а", 300)
	if runes := []rune(EscapeIllustrationCaption(long)); len(runes) != 200 {
		t.Fatalf("длина длинной подписи = %d, ожидалось 200", len(runes))
	}
}

type publishTheoryRepo struct {
	Repository
	theory     *Theory
	statusSet  bool
	newStatus  Status
	updated    *Theory
	created    *Theory
	latest     int
	topicFound bool
}

func (r *publishTheoryRepo) GetTopic(_ context.Context, _ db.Querier, _ uuid.UUID) (*Topic, error) {
	if !r.topicFound {
		return nil, ErrNotFound
	}
	return &Topic{ID: uuid.Must(uuid.NewV7())}, nil
}

func (r *publishTheoryRepo) CreateTheory(_ context.Context, _ db.Querier, theory *Theory) error {
	r.created = theory
	return nil
}

func (r *publishTheoryRepo) GetLatestTheoryVersion(_ context.Context, _ db.Querier, _ uuid.UUID) (int, error) {
	return r.latest, nil
}

func (r *publishTheoryRepo) GetTheory(_ context.Context, _ db.Querier, id uuid.UUID) (*Theory, error) {
	if r.theory == nil || r.theory.ID != id {
		return nil, ErrNotFound
	}
	return r.theory, nil
}

func (r *publishTheoryRepo) UpdateTheory(_ context.Context, _ db.Querier, theory *Theory) error {
	r.updated = theory
	return nil
}

func (r *publishTheoryRepo) SetTheoryStatus(_ context.Context, _ db.Querier, _ uuid.UUID, status Status, _ time.Time) error {
	r.statusSet = true
	r.newStatus = status
	return nil
}

func TestTheoryWithMarkersCanBeDraftButNotPublished(t *testing.T) {
	markdown := "Текст\n```illustration\nkind: geometry\ncaption: Чертеж\nbrief: Отрезок AB\n```\nПродолжение"
	topicID := uuid.Must(uuid.NewV7())

	t.Run("черновик создаётся с маркерами", func(t *testing.T) {
		repo := &publishTheoryRepo{topicFound: true}
		service := newTheoryService(t, repo)
		created, err := service.CreateTheoryVersion(context.Background(), TheoryInput{TopicID: topicID, ContentMD: markdown})
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if created.ContentMD != markdown || repo.created == nil || repo.created.ContentMD != markdown {
			t.Fatal("маркеры потеряны при создании черновика")
		}
	})

	t.Run("черновик обновляется с маркерами", func(t *testing.T) {
		theory := &Theory{ID: uuid.Must(uuid.NewV7()), TopicID: topicID, ContentMD: "Старый", Version: 1, Status: StatusDraft}
		repo := &publishTheoryRepo{theory: theory}
		service := newTheoryService(t, repo)
		updated, err := service.UpdateTheory(context.Background(), theory.ID, TheoryInput{ContentMD: markdown})
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if updated.ContentMD != markdown {
			t.Fatal("маркеры потеряны при обновлении черновика")
		}
	})

	t.Run("публикация с маркерами отклоняется", func(t *testing.T) {
		theory := &Theory{ID: uuid.Must(uuid.NewV7()), TopicID: topicID, ContentMD: markdown, Version: 1, Status: StatusDraft}
		repo := &publishTheoryRepo{theory: theory}
		service := newTheoryService(t, repo)
		_, err := service.PublishTheory(context.Background(), theory.ID)
		var validationErr *ValidationError
		if !errors.As(err, &validationErr) {
			t.Fatalf("ошибка = %v, ожидалась ValidationError", err)
		}
		if validationErr.Field != "content_md" {
			t.Fatalf("поле = %q, ожидалось content_md", validationErr.Field)
		}
		if !strings.Contains(validationErr.Message, "1") {
			t.Fatalf("в ошибке нет числа нерешённых иллюстраций: %q", validationErr.Message)
		}
		if repo.statusSet {
			t.Fatal("статус изменён при отклонённой публикации")
		}
	})

	t.Run("публикация без маркеров разрешена", func(t *testing.T) {
		theory := &Theory{ID: uuid.Must(uuid.NewV7()), TopicID: topicID, ContentMD: "Текст с ![Чертёж](/drawings/x.svg)", Version: 1, Status: StatusDraft}
		repo := &publishTheoryRepo{theory: theory}
		service := newTheoryService(t, repo)
		_, err := service.PublishTheory(context.Background(), theory.ID)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if !repo.statusSet || repo.newStatus != StatusPublished {
			t.Fatal("статус не изменён на published")
		}
	})
}
