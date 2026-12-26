package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/auth"
	"oge-ege/internal/content"
)

func illustrationMarker(kind, caption, brief string) string {
	return "```illustration\nkind: " + kind + "\ncaption: " + caption + "\nbrief: " + brief + "\n```"
}

func theoryWithIllustrations(markers ...string) string {
	return "Вступление\n\n" + strings.Join(markers, "\n\nТекст между\n\n") + "\n\nЗаключение"
}

type illustrationContent struct {
	ContentAdmin
	theory        *content.Theory
	updatedInput  *content.TheoryInput
	updateCalls   int
	updateErr     error
	createCalls   []content.TheoryInput
	createdTheory *content.Theory
}

func (c *illustrationContent) GetTheory(_ context.Context, id uuid.UUID) (*content.Theory, error) {
	if c.theory == nil || c.theory.ID != id {
		return nil, content.ErrNotFound
	}
	copyTheory := *c.theory

	return &copyTheory, nil
}

func (c *illustrationContent) UpdateTheory(_ context.Context, id uuid.UUID, in content.TheoryInput) (*content.Theory, error) {
	c.updateCalls++
	inputCopy := in
	c.updatedInput = &inputCopy
	if c.updateErr != nil {
		return nil, c.updateErr
	}
	if c.theory == nil || c.theory.ID != id {
		return nil, content.ErrNotFound
	}
	c.theory.ContentMD = in.ContentMD
	c.theory.UpdatedBy = in.UpdatedBy
	copyTheory := *c.theory

	return &copyTheory, nil
}

func (c *illustrationContent) CreateTheoryVersion(_ context.Context, in content.TheoryInput) (*content.Theory, error) {
	c.createCalls = append(c.createCalls, in)
	theory := &content.Theory{
		ID: uuid.Must(uuid.NewV7()), TopicID: in.TopicID, ContentMD: in.ContentMD,
		Version: 1, Status: content.StatusDraft, UpdatedBy: in.UpdatedBy,
	}
	c.createdTheory = theory
	copyTheory := *theory

	return &copyTheory, nil
}

type illustrationGeneratorFake struct {
	calls  int
	input  IllustrationInput
	userID uuid.UUID
	result *IllustrationResult
	err    error
}

func (g *illustrationGeneratorFake) GenerateIllustration(_ context.Context, in IllustrationInput, userID uuid.UUID) (*IllustrationResult, error) {
	g.calls++
	g.input = in
	g.userID = userID
	if g.err != nil {
		return nil, g.err
	}
	if g.result != nil {
		return g.result, nil
	}

	id := uuid.Must(uuid.NewV7())

	return &IllustrationResult{
		DrawingID: id,
		URL:       "/drawings/" + id.String() + ".svg",
	}, nil
}

type illustrationLibraryFake struct {
	drawings    map[uuid.UUID]*IllustrationResult
	svgContents map[uuid.UUID][]byte
	getErr      error
	openErr     error
	deleteCalls []uuid.UUID
	deleteErr   error
}

func newIllustrationLibraryFake() *illustrationLibraryFake {
	return &illustrationLibraryFake{
		drawings:    make(map[uuid.UUID]*IllustrationResult),
		svgContents: make(map[uuid.UUID][]byte),
	}
}

func (l *illustrationLibraryFake) OpenDrawing(_ context.Context, id uuid.UUID) (io.ReadCloser, error) {
	if l.openErr != nil {
		return nil, l.openErr
	}
	data, ok := l.svgContents[id]
	if !ok {
		return nil, ErrDrawingNotFound
	}

	return io.NopCloser(bytes.NewReader(data)), nil
}

func (l *illustrationLibraryFake) GetDrawing(_ context.Context, id uuid.UUID) (*IllustrationResult, error) {
	if l.getErr != nil {
		return nil, l.getErr
	}
	if drawing, ok := l.drawings[id]; ok {
		return drawing, nil
	}

	return nil, ErrDrawingNotFound
}

func (l *illustrationLibraryFake) DeleteDrawing(_ context.Context, id uuid.UUID) error {
	l.deleteCalls = append(l.deleteCalls, id)
	return l.deleteErr
}

func TestReadDrawingSVG(t *testing.T) {
	library := newIllustrationLibraryFake()
	drawingID := uuid.Must(uuid.NewV7())
	library.svgContents[drawingID] = []byte("<svg/>")

	data, err := readDrawingSVG(context.Background(), library, drawingID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if string(data) != "<svg/>" {
		t.Fatalf("содержимое = %q", data)
	}

	t.Run("превышен предел размера", func(t *testing.T) {
		largeID := uuid.Must(uuid.NewV7())
		library.svgContents[largeID] = bytes.Repeat([]byte("x"), int(MaxDrawingSVGBytes)+1)
		_, err := readDrawingSVG(context.Background(), library, largeID)
		if !errors.Is(err, ErrDrawingTooLarge) {
			t.Fatalf("ошибка = %v, ожидалась ErrDrawingTooLarge", err)
		}
	})

	t.Run("пустой файл", func(t *testing.T) {
		emptyID := uuid.Must(uuid.NewV7())
		library.svgContents[emptyID] = nil
		library.svgContents[emptyID] = []byte{}
		_, err := readDrawingSVG(context.Background(), library, emptyID)
		if !errors.Is(err, ErrDrawingUnavailable) {
			t.Fatalf("ошибка = %v, ожидалась ErrDrawingUnavailable", err)
		}
	})

	t.Run("ошибка библиотеки", func(t *testing.T) {
		library.openErr = ErrDrawingNotFound
		defer func() { library.openErr = nil }()
		_, err := readDrawingSVG(context.Background(), library, uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrDrawingNotFound) {
			t.Fatalf("ошибка = %v, ожидалась ErrDrawingNotFound", err)
		}
	})
}

func TestGenerateTheoryIllustrationSuccess(t *testing.T) {
	theoryID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	markdown := theoryWithIllustrations(
		illustrationMarker("geometry", "Высота [CH]", "Треугольник ABC и высота CH."),
		illustrationMarker("graph", "Парабола", "График y = x^2."),
	)
	contentAdmin := &illustrationContent{theory: &content.Theory{
		ID: theoryID, TopicID: topicID, ContentMD: markdown, Version: 2, Status: content.StatusDraft,
	}}
	repo := &fakeAuditRepo{}
	drawingID := uuid.Must(uuid.NewV7())
	drawingURL := "/drawings/" + drawingID.String() + ".svg"
	generator := &illustrationGeneratorFake{result: &IllustrationResult{DrawingID: drawingID, URL: drawingURL}}
	library := newIllustrationLibraryFake()
	service := newAdminService(contentAdmin, newFakeUsers(), repo)
	service.SetIllustrationGenerator(generator)
	service.SetDrawingLibrary(library)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	result, err := service.GenerateTheoryIllustration(context.Background(), actor, theoryID, 0, nil)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if generator.calls != 1 {
		t.Fatalf("вызовов генератора = %d, ожидалось 1", generator.calls)
	}
	if generator.input != (IllustrationInput{
		Kind: "geometry", Caption: "Высота [CH]", Brief: "Треугольник ABC и высота CH.", Source: IllustrationSourceTheory,
	}) {
		t.Fatalf("запрос генерации = %+v", generator.input)
	}
	if generator.userID != actor.ID {
		t.Fatalf("userID = %s, ожидался %s", generator.userID, actor.ID)
	}
	if result.DrawingID != drawingID || result.URL != drawingURL || result.Kind != "geometry" || result.Caption != "Высота [CH]" {
		t.Fatalf("результат = %+v", result)
	}
	if contentAdmin.updateCalls != 0 || contentAdmin.theory.ContentMD != markdown {
		t.Fatal("текст черновика изменён при генерации превью")
	}
	if len(library.deleteCalls) != 0 {
		t.Fatalf("удаления без замены: %+v", library.deleteCalls)
	}

	if len(repo.entries) != 1 {
		t.Fatalf("записей аудита = %d, ожидалось 1", len(repo.entries))
	}
	entry := repo.entries[0]
	if entry.Action != "generate_theory_illustration" || entry.Entity != "theory" || entry.EntityID == nil || *entry.EntityID != theoryID {
		t.Fatalf("аудит = %+v", entry)
	}
	for _, want := range []string{
		`"topic_id":"` + topicID.String() + `"`, `"version":2`, `"kind":"geometry"`, `"drawing_id":"` + drawingID.String() + `"`,
	} {
		if !strings.Contains(string(entry.After), want) {
			t.Fatalf("в аудите нет %s: %s", want, entry.After)
		}
	}
	if strings.Contains(string(entry.After), "replaced_drawing_id") {
		t.Fatalf("в аудите лишний replaced_drawing_id: %s", entry.After)
	}
}

func TestGenerateTheoryIllustrationReplacement(t *testing.T) {
	theoryID := uuid.Must(uuid.NewV7())
	markdown := theoryWithIllustrations(illustrationMarker("geometry", "Чертёж", "Отрезок AB."))
	methodist := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	newService := func(t *testing.T) (*Service, *illustrationContent, *fakeAuditRepo, *illustrationLibraryFake) {
		t.Helper()
		contentAdmin := &illustrationContent{theory: &content.Theory{
			ID: theoryID, TopicID: uuid.Must(uuid.NewV7()), ContentMD: markdown, Version: 1, Status: content.StatusDraft,
		}}
		repo := &fakeAuditRepo{}
		library := newIllustrationLibraryFake()
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		service.SetIllustrationGenerator(&illustrationGeneratorFake{})
		service.SetDrawingLibrary(library)

		return service, contentAdmin, repo, library
	}

	t.Run("предыдущий рисунок удаляется после успешной генерации", func(t *testing.T) {
		service, contentAdmin, repo, library := newService(t)
		previousID := uuid.Must(uuid.NewV7())

		result, err := service.GenerateTheoryIllustration(context.Background(), methodist, theoryID, 0, &previousID)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(library.deleteCalls) != 1 || library.deleteCalls[0] != previousID {
			t.Fatalf("удаления = %+v, ожидалось удаление %s", library.deleteCalls, previousID)
		}
		if contentAdmin.updateCalls != 0 {
			t.Fatal("текст черновика изменён")
		}
		if len(repo.entries) != 1 {
			t.Fatalf("записей аудита = %d", len(repo.entries))
		}
		if !strings.Contains(string(repo.entries[0].After), `"replaced_drawing_id":"`+previousID.String()+`"`) {
			t.Fatalf("в аудите нет replaced_drawing_id: %s", repo.entries[0].After)
		}
		if result.DrawingID == previousID {
			t.Fatal("новый рисунок совпал с предыдущим")
		}
	})

	t.Run("ошибка удаления предыдущего не отменяет генерацию", func(t *testing.T) {
		service, _, _, library := newService(t)
		previousID := uuid.Must(uuid.NewV7())
		library.deleteErr = errors.New("рисунок используется")

		if _, err := service.GenerateTheoryIllustration(context.Background(), methodist, theoryID, 0, &previousID); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(library.deleteCalls) != 1 {
			t.Fatalf("удаления = %+v", library.deleteCalls)
		}
	})

	t.Run("совпадающий идентификатор не удаляется", func(t *testing.T) {
		service, _, _, library := newService(t)
		sameID := uuid.Must(uuid.NewV7())
		library.drawings[sameID] = &IllustrationResult{DrawingID: sameID, URL: "/drawings/" + sameID.String() + ".svg"}
		service.SetIllustrationGenerator(&illustrationGeneratorFake{result: library.drawings[sameID]})

		if _, err := service.GenerateTheoryIllustration(context.Background(), methodist, theoryID, 0, &sameID); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(library.deleteCalls) != 0 {
			t.Fatalf("удаления = %+v", library.deleteCalls)
		}
	})
}

func TestGenerateTheoryIllustrationErrors(t *testing.T) {
	theoryID := uuid.Must(uuid.NewV7())
	markdown := theoryWithIllustrations(
		illustrationMarker("geometry", "Чертёж", "Отрезок AB."),
		illustrationMarker("scheme", "Схема", "Дерево событий."),
	)
	methodist := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	newService := func(t *testing.T) (*Service, *illustrationContent, *fakeAuditRepo, *illustrationGeneratorFake) {
		t.Helper()
		contentAdmin := &illustrationContent{theory: &content.Theory{
			ID: theoryID, TopicID: uuid.Must(uuid.NewV7()), ContentMD: markdown, Version: 1, Status: content.StatusDraft,
		}}
		repo := &fakeAuditRepo{}
		generator := &illustrationGeneratorFake{}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		service.SetIllustrationGenerator(generator)
		service.SetDrawingLibrary(newIllustrationLibraryFake())

		return service, contentAdmin, repo, generator
	}

	t.Run("ошибка рисунка не меняет черновик", func(t *testing.T) {
		service, contentAdmin, repo, generator := newService(t)
		generator.err = errors.New("MetaPost не построил рисунок")

		_, err := service.GenerateTheoryIllustration(context.Background(), methodist, theoryID, 0, nil)
		if err == nil || !strings.Contains(err.Error(), "MetaPost") {
			t.Fatalf("ошибка = %v", err)
		}
		if contentAdmin.updateCalls != 0 {
			t.Fatal("черновик изменён при ошибке рисунка")
		}
		if len(repo.entries) != 0 {
			t.Fatal("аудит записан при ошибке рисунка")
		}
		if contentAdmin.theory.ContentMD != markdown {
			t.Fatal("текст черновика изменился")
		}
	})

	t.Run("неверный индекс", func(t *testing.T) {
		for _, index := range []int{-1, 2, 99} {
			service, contentAdmin, repo, generator := newService(t)
			_, err := service.GenerateTheoryIllustration(context.Background(), methodist, theoryID, index, nil)
			var validationErr *content.ValidationError
			if !errors.As(err, &validationErr) || validationErr.Field != "index" {
				t.Fatalf("индекс %d: ошибка = %v, ожидалась ValidationError index", index, err)
			}
			if generator.calls != 0 || contentAdmin.updateCalls != 0 || len(repo.entries) != 0 {
				t.Fatalf("индекс %d: выполнены лишние действия", index)
			}
		}
	})

	t.Run("неполный маркер", func(t *testing.T) {
		service, contentAdmin, _, generator := newService(t)
		contentAdmin.theory.ContentMD = theoryWithIllustrations("```illustration\nkind: geometry\ncaption: Чертёж\n```")

		_, err := service.GenerateTheoryIllustration(context.Background(), methodist, theoryID, 0, nil)
		var validationErr *content.ValidationError
		if !errors.As(err, &validationErr) || validationErr.Field != "illustration" {
			t.Fatalf("ошибка = %v, ожидалась ValidationError illustration", err)
		}
		if generator.calls != 0 {
			t.Fatal("генератор вызван для неполного маркера")
		}
	})

	t.Run("опубликованная версия", func(t *testing.T) {
		service, contentAdmin, repo, generator := newService(t)
		contentAdmin.theory.Status = content.StatusPublished

		_, err := service.GenerateTheoryIllustration(context.Background(), methodist, theoryID, 0, nil)
		if !errors.Is(err, content.ErrConflict) {
			t.Fatalf("ошибка = %v, ожидалась ErrConflict", err)
		}
		if generator.calls != 0 || contentAdmin.updateCalls != 0 || len(repo.entries) != 0 {
			t.Fatal("опубликованная версия изменена")
		}
	})

	t.Run("нет прав", func(t *testing.T) {
		for _, role := range []auth.Role{auth.RoleStudent, auth.RoleParent} {
			service, contentAdmin, repo, generator := newService(t)
			actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: role}

			_, err := service.GenerateTheoryIllustration(context.Background(), actor, theoryID, 0, nil)
			if !errors.Is(err, ErrForbidden) {
				t.Fatalf("роль %s: ошибка = %v, ожидалась ErrForbidden", role, err)
			}
			if generator.calls != 0 || contentAdmin.updateCalls != 0 || len(repo.entries) != 0 {
				t.Fatalf("роль %s: выполнены лишние действия", role)
			}
		}
	})
}

func TestConfirmTheoryIllustration(t *testing.T) {
	theoryID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	markdown := theoryWithIllustrations(
		illustrationMarker("geometry", "Высота [CH]", "Треугольник ABC и высота CH."),
		illustrationMarker("graph", "Парабола", "График y = x^2."),
	)
	methodist := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
	drawingID := uuid.Must(uuid.NewV7())
	drawingURL := "/drawings/" + drawingID.String() + ".svg"

	newFixture := func(t *testing.T) (*Service, *illustrationContent, *fakeAuditRepo, *illustrationLibraryFake) {
		t.Helper()
		contentAdmin := &illustrationContent{theory: &content.Theory{
			ID: theoryID, TopicID: topicID, ContentMD: markdown, Version: 3, Status: content.StatusDraft,
		}}
		repo := &fakeAuditRepo{}
		library := newIllustrationLibraryFake()
		library.drawings[drawingID] = &IllustrationResult{DrawingID: drawingID, URL: drawingURL}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		service.SetDrawingLibrary(library)

		return service, contentAdmin, repo, library
	}

	t.Run("успех", func(t *testing.T) {
		service, contentAdmin, repo, _ := newFixture(t)

		result, err := service.ConfirmTheoryIllustration(context.Background(), methodist, theoryID, 0, drawingID)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		wantImage := "![Высота \\[CH\\]](" + drawingURL + ")\n\n*Высота \\[CH\\]*"
		wantContent := strings.Replace(markdown, illustrationMarker("geometry", "Высота [CH]", "Треугольник ABC и высота CH."), wantImage, 1)
		if result.ContentMD != wantContent || contentAdmin.updatedInput == nil || contentAdmin.updatedInput.ContentMD != wantContent {
			t.Fatalf("текст черновика = %q, ожидалось %q", result.ContentMD, wantContent)
		}
		if contentAdmin.updatedInput.UpdatedBy == nil || *contentAdmin.updatedInput.UpdatedBy != methodist.ID {
			t.Fatal("актор не передан при сохранении черновика")
		}
		if result.Remaining != 1 || len(result.Illustrations) != 1 || result.Illustrations[0].Kind != "graph" {
			t.Fatalf("оставшиеся маркеры = %+v", result.Illustrations)
		}
		if len(repo.entries) != 0 {
			t.Fatalf("подтверждение не должно писать аудит: %+v", repo.entries)
		}
	})

	t.Run("рисунок не найден", func(t *testing.T) {
		service, contentAdmin, _, _ := newFixture(t)

		_, err := service.ConfirmTheoryIllustration(context.Background(), methodist, theoryID, 0, uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrDrawingNotFound) {
			t.Fatalf("ошибка = %v, ожидалась ErrDrawingNotFound", err)
		}
		if contentAdmin.updateCalls != 0 {
			t.Fatal("черновик изменён при отсутствующем рисунке")
		}
	})

	t.Run("неверная роль", func(t *testing.T) {
		for _, role := range []auth.Role{auth.RoleStudent, auth.RoleParent} {
			service, contentAdmin, _, _ := newFixture(t)
			actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: role}

			_, err := service.ConfirmTheoryIllustration(context.Background(), actor, theoryID, 0, drawingID)
			if !errors.Is(err, ErrForbidden) {
				t.Fatalf("роль %s: ошибка = %v, ожидалась ErrForbidden", role, err)
			}
			if contentAdmin.updateCalls != 0 {
				t.Fatalf("роль %s: черновик изменён", role)
			}
		}
	})

	t.Run("не черновик", func(t *testing.T) {
		service, contentAdmin, _, _ := newFixture(t)
		contentAdmin.theory.Status = content.StatusPublished

		_, err := service.ConfirmTheoryIllustration(context.Background(), methodist, theoryID, 0, drawingID)
		if !errors.Is(err, content.ErrConflict) {
			t.Fatalf("ошибка = %v, ожидалась ErrConflict", err)
		}
		if contentAdmin.updateCalls != 0 {
			t.Fatal("опубликованная версия изменена")
		}
	})

	t.Run("маркер отсутствует", func(t *testing.T) {
		service, contentAdmin, _, _ := newFixture(t)

		for _, index := range []int{-1, 2, 99} {
			_, err := service.ConfirmTheoryIllustration(context.Background(), methodist, theoryID, index, drawingID)
			var validationErr *content.ValidationError
			if !errors.As(err, &validationErr) || validationErr.Field != "index" {
				t.Fatalf("индекс %d: ошибка = %v, ожидалась ValidationError index", index, err)
			}
		}
		if contentAdmin.updateCalls != 0 {
			t.Fatal("черновик изменён без маркера")
		}
	})

	t.Run("ошибка сохранения черновика", func(t *testing.T) {
		service, contentAdmin, _, _ := newFixture(t)
		contentAdmin.updateErr = errors.New("база недоступна")

		if _, err := service.ConfirmTheoryIllustration(context.Background(), methodist, theoryID, 0, drawingID); err == nil {
			t.Fatal("ожидалась ошибка сохранения")
		}
	})
}

func TestGenerateTheoryIllustrationForImage(t *testing.T) {
	theoryID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	oldID := uuid.Must(uuid.NewV7())
	oldURL := content.DrawingImageURL(oldID)
	markdown := "Текст\n\n![Чертёж](" + oldURL + ")\n\n*Чертёж*"
	methodist := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	newService := func(t *testing.T) (*Service, *illustrationContent, *illustrationGeneratorFake, *fakeAuditRepo) {
		t.Helper()
		contentAdmin := &illustrationContent{theory: &content.Theory{
			ID: theoryID, TopicID: topicID, ContentMD: markdown, Version: 2, Status: content.StatusDraft,
		}}
		generator := &illustrationGeneratorFake{}
		repo := &fakeAuditRepo{}
		service := newAdminService(contentAdmin, newFakeUsers(), repo)
		service.SetIllustrationGenerator(generator)
		service.SetDrawingLibrary(newIllustrationLibraryFake())

		return service, contentAdmin, generator, repo
	}

	t.Run("перегенерация уже вставленного рисунка", func(t *testing.T) {
		service, contentAdmin, generator, repo := newService(t)
		payload := IllustrationInput{Kind: "chart", Caption: "Новая диаграмма", Brief: "Столбцы по классам", Source: IllustrationSourceTheory}

		result, err := service.GenerateTheoryIllustrationForImage(context.Background(), methodist, theoryID, oldID, payload, nil)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if generator.calls != 1 || generator.input != payload {
			t.Fatalf("запрос генерации = %+v, вызовов %d", generator.input, generator.calls)
		}
		if result.Kind != payload.Kind || result.Caption != payload.Caption || result.URL == "" {
			t.Fatalf("результат = %+v", result)
		}
		if contentAdmin.updateCalls != 0 || contentAdmin.theory.ContentMD != markdown {
			t.Fatal("текст черновика изменён при генерации превью")
		}
		if len(repo.entries) != 1 || repo.entries[0].Action != "generate_theory_illustration" {
			t.Fatalf("аудит = %+v", repo.entries)
		}
	})

	t.Run("рисунок отсутствует в тексте", func(t *testing.T) {
		service, _, generator, _ := newService(t)

		_, err := service.GenerateTheoryIllustrationForImage(
			context.Background(), methodist, theoryID, uuid.Must(uuid.NewV7()),
			IllustrationInput{Kind: "geometry", Caption: "Чертёж", Brief: "Описание"}, nil,
		)
		var validationErr *content.ValidationError
		if !errors.As(err, &validationErr) || validationErr.Field != "drawing_id" {
			t.Fatalf("ошибка = %v, ожидалась ValidationError drawing_id", err)
		}
		if generator.calls != 0 {
			t.Fatal("генератор вызван для отсутствующего рисунка")
		}
	})

	t.Run("неполные поля", func(t *testing.T) {
		service, _, generator, _ := newService(t)

		_, err := service.GenerateTheoryIllustrationForImage(
			context.Background(), methodist, theoryID, oldID,
			IllustrationInput{Kind: "geometry", Caption: "Чертёж", Brief: "  "}, nil,
		)
		var validationErr *content.ValidationError
		if !errors.As(err, &validationErr) || validationErr.Field != "illustration" {
			t.Fatalf("ошибка = %v, ожидалась ValidationError illustration", err)
		}
		if generator.calls != 0 {
			t.Fatal("генератор вызван с пустым описанием")
		}
	})

	t.Run("опубликованная версия", func(t *testing.T) {
		service, contentAdmin, generator, _ := newService(t)
		contentAdmin.theory.Status = content.StatusPublished

		_, err := service.GenerateTheoryIllustrationForImage(
			context.Background(), methodist, theoryID, oldID,
			IllustrationInput{Kind: "geometry", Caption: "Чертёж", Brief: "Описание"}, nil,
		)
		if !errors.Is(err, content.ErrConflict) {
			t.Fatalf("ошибка = %v, ожидалась ErrConflict", err)
		}
		if generator.calls != 0 {
			t.Fatal("опубликованная версия изменена")
		}
	})
}

func TestConfirmTheoryIllustrationImage(t *testing.T) {
	theoryID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	oldID := uuid.Must(uuid.NewV7())
	newID := uuid.Must(uuid.NewV7())
	oldURL := content.DrawingImageURL(oldID)
	newURL := content.DrawingImageURL(newID)
	markdown := "Текст\n\n![Чертёж](" + oldURL + ")\n\n*Чертёж*\n\nПродолжение"
	methodist := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	newFixture := func(t *testing.T) (*Service, *illustrationContent, *illustrationLibraryFake) {
		t.Helper()
		contentAdmin := &illustrationContent{theory: &content.Theory{
			ID: theoryID, TopicID: topicID, ContentMD: markdown, Version: 2, Status: content.StatusDraft,
		}}
		library := newIllustrationLibraryFake()
		library.drawings[newID] = &IllustrationResult{
			DrawingID: newID, URL: newURL, Kind: "geometry", Caption: "Чертёж", Brief: "Описание",
		}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetDrawingLibrary(library)

		return service, contentAdmin, library
	}

	t.Run("успех", func(t *testing.T) {
		service, contentAdmin, library := newFixture(t)

		result, err := service.ConfirmTheoryIllustrationImage(context.Background(), methodist, theoryID, oldID, newID)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		want := "Текст\n\n![Чертёж](" + newURL + ")\n\n*Чертёж*\n\nПродолжение"
		if result.ContentMD != want || contentAdmin.updatedInput == nil || contentAdmin.updatedInput.ContentMD != want {
			t.Fatalf("текст черновика = %q, ожидалось %q", result.ContentMD, want)
		}
		if len(library.deleteCalls) != 1 || library.deleteCalls[0] != oldID {
			t.Fatalf("удаления = %+v, ожидалось удаление %s", library.deleteCalls, oldID)
		}
		if result.Remaining != 0 {
			t.Fatalf("оставшихся маркеров = %d", result.Remaining)
		}
	})

	t.Run("рисунок отсутствует в тексте", func(t *testing.T) {
		service, contentAdmin, library := newFixture(t)

		_, err := service.ConfirmTheoryIllustrationImage(
			context.Background(), methodist, theoryID, uuid.Must(uuid.NewV7()), newID,
		)
		var validationErr *content.ValidationError
		if !errors.As(err, &validationErr) || validationErr.Field != "drawing_id" {
			t.Fatalf("ошибка = %v, ожидалась ValidationError drawing_id", err)
		}
		if contentAdmin.updateCalls != 0 || len(library.deleteCalls) != 0 {
			t.Fatal("выполнены лишние действия")
		}
	})

	t.Run("новый рисунок не найден", func(t *testing.T) {
		service, contentAdmin, _ := newFixture(t)

		_, err := service.ConfirmTheoryIllustrationImage(
			context.Background(), methodist, theoryID, oldID, uuid.Must(uuid.NewV7()),
		)
		if !errors.Is(err, ErrDrawingNotFound) {
			t.Fatalf("ошибка = %v, ожидалась ErrDrawingNotFound", err)
		}
		if contentAdmin.updateCalls != 0 {
			t.Fatal("текст изменён при отсутствующем рисунке")
		}
	})

	t.Run("опубликованная версия", func(t *testing.T) {
		service, contentAdmin, _ := newFixture(t)
		contentAdmin.theory.Status = content.StatusPublished

		_, err := service.ConfirmTheoryIllustrationImage(context.Background(), methodist, theoryID, oldID, newID)
		if !errors.Is(err, content.ErrConflict) {
			t.Fatalf("ошибка = %v, ожидалась ErrConflict", err)
		}
		if contentAdmin.updateCalls != 0 {
			t.Fatal("опубликованная версия изменена")
		}
	})
}

func TestTheoryIllustrationHandler(t *testing.T) {
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "m@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "s@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}
	theoryID := uuid.Must(uuid.NewV7())
	markdown := theoryWithIllustrations(
		illustrationMarker("geometry", "Чертёж", "Отрезок AB."),
		illustrationMarker("chart", "Диаграмма", "Столбцы."),
	)
	drawingID := uuid.Must(uuid.NewV7())
	drawingURL := "/drawings/" + drawingID.String() + ".svg"

	newRouter := func(t *testing.T, user *auth.User, generator *illustrationGeneratorFake, library *illustrationLibraryFake) (*illustrationContent, *gin.Engine) {
		t.Helper()
		contentAdmin := &illustrationContent{theory: &content.Theory{
			ID: theoryID, TopicID: uuid.Must(uuid.NewV7()), ContentMD: markdown, Version: 1, Status: content.StatusDraft,
		}}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetIllustrationGenerator(generator)
		if library == nil {
			library = newIllustrationLibraryFake()
		}
		library.drawings[drawingID] = &IllustrationResult{DrawingID: drawingID, URL: drawingURL}
		service.SetDrawingLibrary(library)

		return contentAdmin, newAdminRouter(user, contentAdmin, service)
	}

	t.Run("генерация возвращает превью и не меняет текст", func(t *testing.T) {
		generator := &illustrationGeneratorFake{result: &IllustrationResult{DrawingID: drawingID, URL: drawingURL}}
		contentAdmin, router := newRouter(t, methodist, generator, nil)

		rec := perform(t, router, http.MethodPost, "/api/admin/theory/"+theoryID.String()+"/illustrations", `{"index":0}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var response struct {
			DrawingID string `json:"drawing_id"`
			URL       string `json:"url"`
			Kind      string `json:"kind"`
			Caption   string `json:"caption"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatalf("разобрать ответ: %v", err)
		}
		if response.DrawingID != drawingID.String() || response.URL != drawingURL || response.Kind != "geometry" || response.Caption != "Чертёж" {
			t.Fatalf("ответ = %+v", response)
		}
		if contentAdmin.updatedInput != nil || contentAdmin.theory.ContentMD != markdown {
			t.Fatal("черновик изменён при генерации превью")
		}
	})

	t.Run("перегенерация уже вставленного рисунка", func(t *testing.T) {
		generator := &illustrationGeneratorFake{}
		contentAdmin, router := newRouter(t, methodist, generator, nil)
		oldID := uuid.Must(uuid.NewV7())
		contentAdmin.theory.ContentMD = "Текст\n\n![Чертёж](" + content.DrawingImageURL(oldID) + ")"

		body := `{"source_drawing_id":"` + oldID.String() + `","kind":"chart","caption":"Диаграмма","brief":"Столбцы по классам"}`
		rec := perform(t, router, http.MethodPost, "/api/admin/theory/"+theoryID.String()+"/illustrations", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if generator.calls != 1 || generator.input != (IllustrationInput{
			Kind: "chart", Caption: "Диаграмма", Brief: "Столбцы по классам", Source: IllustrationSourceTheory,
		}) {
			t.Fatalf("запрос генерации = %+v, вызовов %d", generator.input, generator.calls)
		}
		if contentAdmin.updatedInput != nil {
			t.Fatal("черновик изменён до подтверждения")
		}
	})

	t.Run("повторная генерация с replace_drawing_id", func(t *testing.T) {
		generator := &illustrationGeneratorFake{}
		library := newIllustrationLibraryFake()
		contentAdmin, router := newRouter(t, methodist, generator, library)
		previousID := uuid.Must(uuid.NewV7())

		rec := perform(t, router, http.MethodPost, "/api/admin/theory/"+theoryID.String()+"/illustrations",
			`{"index":0,"replace_drawing_id":"`+previousID.String()+`"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if len(library.deleteCalls) != 1 || library.deleteCalls[0] != previousID {
			t.Fatalf("удаления = %+v", library.deleteCalls)
		}
		if contentAdmin.updatedInput != nil {
			t.Fatal("черновик изменён")
		}
	})

	t.Run("ошибки валидации генерации", func(t *testing.T) {
		generator := &illustrationGeneratorFake{}
		_, router := newRouter(t, methodist, generator, nil)

		for _, body := range []string{
			`{}`, `{"index":5}`, `{"index":-1}`, `{"index":"abc"}`,
			`{"index":0,"replace_drawing_id":"bad"}`,
		} {
			rec := perform(t, router, http.MethodPost, "/api/admin/theory/"+theoryID.String()+"/illustrations", body)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("тело %s: статус = %d, ответ = %s", body, rec.Code, rec.Body.String())
			}
		}
	})

	t.Run("запрет ролей генерации", func(t *testing.T) {
		generator := &illustrationGeneratorFake{}
		_, router := newRouter(t, student, generator, nil)

		rec := perform(t, router, http.MethodPost, "/api/admin/theory/"+theoryID.String()+"/illustrations", `{"index":0}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if generator.calls != 0 {
			t.Fatal("генератор вызван учеником")
		}
	})

	t.Run("опубликованная версия", func(t *testing.T) {
		generator := &illustrationGeneratorFake{}
		contentAdmin, router := newRouter(t, methodist, generator, nil)
		contentAdmin.theory.Status = content.StatusPublished

		rec := perform(t, router, http.MethodPost, "/api/admin/theory/"+theoryID.String()+"/illustrations", `{"index":0}`)
		if rec.Code != http.StatusConflict {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("ошибка генерации", func(t *testing.T) {
		generator := &illustrationGeneratorFake{err: ErrIllustrationFailed}
		_, router := newRouter(t, methodist, generator, nil)

		rec := perform(t, router, http.MethodPost, "/api/admin/theory/"+theoryID.String()+"/illustrations", `{"index":0}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "illustration_failed") {
			t.Fatalf("тело = %s", rec.Body.String())
		}
	})

	t.Run("подтверждение заменяет маркер и сохраняет черновик", func(t *testing.T) {
		contentAdmin, router := newRouter(t, methodist, &illustrationGeneratorFake{}, nil)

		rec := perform(t, router, http.MethodPost, "/api/admin/theory/"+theoryID.String()+"/illustrations/confirm",
			`{"index":0,"drawing_id":"`+drawingID.String()+`"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var response struct {
			ContentMD     string `json:"content_md"`
			Status        string `json:"status"`
			Remaining     int    `json:"remaining"`
			Illustrations []struct {
				Index int    `json:"index"`
				Kind  string `json:"kind"`
			} `json:"illustrations"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatalf("разобрать ответ: %v", err)
		}
		if !strings.Contains(response.ContentMD, "![Чертёж]("+drawingURL+")\n\n*Чертёж*") {
			t.Fatalf("ответ не содержит обновлённый текст: %q", response.ContentMD)
		}
		if strings.Count(response.ContentMD, "```illustration") != 1 {
			t.Fatalf("в обновлённом тексте неверное число маркеров: %q", response.ContentMD)
		}
		if response.Remaining != 1 || len(response.Illustrations) != 1 || response.Illustrations[0].Kind != "chart" {
			t.Fatalf("оставшиеся маркеры = %+v", response)
		}
		if response.Status != string(content.StatusDraft) || contentAdmin.updatedInput == nil {
			t.Fatal("черновик не обновлён")
		}
	})

	t.Run("подтверждение заменяет уже вставленный рисунок", func(t *testing.T) {
		library := newIllustrationLibraryFake()
		contentAdmin, router := newRouter(t, methodist, &illustrationGeneratorFake{}, library)
		library.drawings[drawingID].Caption = "Чертёж"
		oldID := uuid.Must(uuid.NewV7())
		contentAdmin.theory.ContentMD = "Текст\n\n![Чертёж](" + content.DrawingImageURL(oldID) + ")\n\n*Чертёж*"

		rec := perform(t, router, http.MethodPost, "/api/admin/theory/"+theoryID.String()+"/illustrations/confirm",
			`{"source_drawing_id":"`+oldID.String()+`","drawing_id":"`+drawingID.String()+`"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		var response struct {
			ContentMD string `json:"content_md"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatalf("разобрать ответ: %v", err)
		}
		if !strings.Contains(response.ContentMD, "![Чертёж]("+drawingURL+")") {
			t.Fatalf("ответ не содержит новый рисунок: %q", response.ContentMD)
		}
		if strings.Contains(response.ContentMD, oldID.String()) {
			t.Fatalf("в тексте остался старый рисунок: %q", response.ContentMD)
		}
	})

	t.Run("подтверждение: отсутствующий рисунок", func(t *testing.T) {
		_, router := newRouter(t, methodist, &illustrationGeneratorFake{}, nil)

		rec := perform(t, router, http.MethodPost, "/api/admin/theory/"+theoryID.String()+"/illustrations/confirm",
			`{"index":0,"drawing_id":"`+uuid.Must(uuid.NewV7()).String()+`"}`)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("подтверждение: неверная роль", func(t *testing.T) {
		_, router := newRouter(t, student, &illustrationGeneratorFake{}, nil)

		rec := perform(t, router, http.MethodPost, "/api/admin/theory/"+theoryID.String()+"/illustrations/confirm",
			`{"index":0,"drawing_id":"`+drawingID.String()+`"}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("подтверждение: не черновик", func(t *testing.T) {
		contentAdmin, router := newRouter(t, methodist, &illustrationGeneratorFake{}, nil)
		contentAdmin.theory.Status = content.StatusPublished

		rec := perform(t, router, http.MethodPost, "/api/admin/theory/"+theoryID.String()+"/illustrations/confirm",
			`{"index":0,"drawing_id":"`+drawingID.String()+`"}`)
		if rec.Code != http.StatusConflict {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("подтверждение: отсутствующий маркер и ошибки валидации", func(t *testing.T) {
		_, router := newRouter(t, methodist, &illustrationGeneratorFake{}, nil)

		for _, body := range []string{
			`{}`,
			`{"index":0}`,
			`{"index":0,"drawing_id":"bad"}`,
			`{"index":5,"drawing_id":"` + drawingID.String() + `"}`,
			`{"index":-1,"drawing_id":"` + drawingID.String() + `"}`,
			`{"source_drawing_id":"bad","drawing_id":"` + drawingID.String() + `"}`,
			`{"index":0,"source_drawing_id":"` + uuid.Must(uuid.NewV7()).String() + `","drawing_id":"` + drawingID.String() + `"}`,
		} {
			rec := perform(t, router, http.MethodPost, "/api/admin/theory/"+theoryID.String()+"/illustrations/confirm", body)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("тело %s: статус = %d, ответ = %s", body, rec.Code, rec.Body.String())
			}
		}
	})
}

func TestTheoryResponseIncludesIllustrations(t *testing.T) {
	theory := &content.Theory{
		ID: uuid.Must(uuid.NewV7()), TopicID: uuid.Must(uuid.NewV7()),
		ContentMD: theoryWithIllustrations(illustrationMarker("geometry", "Чертёж", "Отрезок AB.")),
		Version:   1, Status: content.StatusDraft,
	}
	response := toTheoryResponse(theory)
	if len(response.Illustrations) != 1 {
		t.Fatalf("иллюстраций = %d", len(response.Illustrations))
	}
	item := response.Illustrations[0]
	if item.Index != 0 || item.Kind != "geometry" || item.Caption != "Чертёж" || item.Brief != "Отрезок AB." {
		t.Fatalf("элемент = %+v", item)
	}
}

func TestTheoryGenerationNormalizesIllustrations(t *testing.T) {
	methodist := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
	marker := func(i int) string {
		return illustrationMarker("geometry", fmt.Sprintf("Иллюстрация %d", i), fmt.Sprintf("Описание %d", i))
	}
	markers := make([]string, 0, 12)
	for i := 1; i <= 12; i++ {
		markers = append(markers, marker(i))
	}
	twelveMarkers := theoryWithIllustrations(markers...)

	t.Run("одиночная генерация и сохранение черновика", func(t *testing.T) {
		topicID := uuid.Must(uuid.NewV7())
		contentAdmin := &theoryContent{
			topic:  &content.Topic{ID: topicID, NodeType: content.NodeSubtopic},
			prompt: &content.TheoryPrompt{PromptFile: "prompts/theory-generator.md", Text: "промпт"},
		}
		saveContent := &illustrationContent{}
		service := newAdminService(saveContent, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(&theoryGenerator{result: &ai.GenerateTextResult{Content: twelveMarkers, Model: "test"}})
		generator := &illustrationGeneratorFake{}
		service.SetIllustrationGenerator(generator)
		service.content = &combinedTheoryContent{generate: contentAdmin, save: saveContent}

		generated, err := service.GenerateTheory(context.Background(), methodist, topicID)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if got := len(content.ParseIllustrations(generated.Content)); got != 10 {
			t.Fatalf("маркеров в ответе модели = %d, ожидалось 10", got)
		}

		created, err := service.CreateTheoryVersion(context.Background(), methodist, content.TheoryInput{
			TopicID: topicID, ContentMD: twelveMarkers,
		})
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if got := len(content.ParseIllustrations(created.ContentMD)); got != 10 {
			t.Fatalf("маркеров в черновике = %d, ожидалось 10", got)
		}
		if strings.Contains(created.ContentMD, "Иллюстрация 11") || strings.Contains(created.ContentMD, "Иллюстрация 12") {
			t.Fatal("лишний маркер сохранён в черновике")
		}
		if !strings.Contains(created.ContentMD, "Иллюстрация 10") {
			t.Fatal("десятый маркер потерян в черновике")
		}
		if generator.calls != 0 {
			t.Fatal("при генерации теории инструмент рисунков вызван")
		}
	})

	t.Run("пакетная генерация", func(t *testing.T) {
		contentAdmin, _, topicID := batchFixture("prompts/theory-generator.md")
		subtopicID := contentAdmin.addSubtopic(topicID, "fractions.common", "Обыкновенные дроби", 1, false)
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(&batchGenerator{handler: func(int, string) (*ai.GenerateTextResult, error) {
			return &ai.GenerateTextResult{Content: twelveMarkers, Model: "test-model"}, nil
		}})
		generator := &illustrationGeneratorFake{}
		service.SetIllustrationGenerator(generator)

		if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), methodist, topicID, false); err != nil {
			t.Fatalf("запуск пакета: %v", err)
		}
		waitForBatchFinished(t, service, methodist, topicID)

		theories := contentAdmin.theoriesFor(subtopicID)
		if len(theories) == 0 {
			t.Fatal("черновик не сохранён")
		}
		if got := len(content.ParseIllustrations(theories[0].ContentMD)); got != 10 {
			t.Fatalf("маркеров в пакетном черновике = %d, ожидалось 10", got)
		}
		if strings.Contains(theories[0].ContentMD, "Иллюстрация 11") || strings.Contains(theories[0].ContentMD, "Иллюстрация 12") {
			t.Fatal("лишний маркер сохранён в пакетном черновике")
		}
		if generator.calls != 0 {
			t.Fatal("при пакетной генерации инструмент рисунков вызван")
		}
	})
}

type combinedTheoryContent struct {
	ContentAdmin
	generate ContentAdmin
	save     ContentAdmin
}

func (c *combinedTheoryContent) BuildTheoryPrompt(ctx context.Context, topicID uuid.UUID) (*content.TheoryPrompt, error) {
	return c.generate.BuildTheoryPrompt(ctx, topicID)
}

func (c *combinedTheoryContent) CreateTheoryVersion(ctx context.Context, in content.TheoryInput) (*content.Theory, error) {
	return c.save.CreateTheoryVersion(ctx, in)
}
