package admin

import (
	"context"
	"encoding/json"
	"errors"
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

	return &IllustrationResult{
		DrawingID: uuid.Must(uuid.NewV7()),
		URL:       "/drawings/" + uuid.Must(uuid.NewV7()).String() + ".svg",
	}, nil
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
	service := newAdminService(contentAdmin, newFakeUsers(), repo)
	service.SetIllustrationGenerator(generator)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	result, err := service.GenerateTheoryIllustration(context.Background(), actor, theoryID, 0)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if generator.calls != 1 {
		t.Fatalf("вызовов генератора = %d, ожидалось 1", generator.calls)
	}
	if generator.input != (IllustrationInput{
		Kind: "geometry", Caption: "Высота [CH]", Brief: "Треугольник ABC и высота CH.",
	}) {
		t.Fatalf("запрос генерации = %+v", generator.input)
	}
	if generator.userID != actor.ID {
		t.Fatalf("userID = %s, ожидался %s", generator.userID, actor.ID)
	}

	wantImage := `![Высота \[CH\]](` + drawingURL + `)`
	wantContent := strings.Replace(markdown, illustrationMarker("geometry", "Высота [CH]", "Треугольник ABC и высота CH."), wantImage, 1)
	if result.ContentMD != wantContent || contentAdmin.updatedInput == nil || contentAdmin.updatedInput.ContentMD != wantContent {
		t.Fatalf("текст черновика = %q, ожидалось %q", result.ContentMD, wantContent)
	}
	if contentAdmin.updatedInput.UpdatedBy == nil || *contentAdmin.updatedInput.UpdatedBy != actor.ID {
		t.Fatal("актор не передан при сохранении черновика")
	}
	if result.Remaining != 1 || len(result.Illustrations) != 1 || result.Illustrations[0].Kind != "graph" {
		t.Fatalf("оставшиеся маркеры = %+v", result.Illustrations)
	}

	if len(repo.entries) != 1 {
		t.Fatalf("записей аудита = %d, ожидалось 1", len(repo.entries))
	}
	entry := repo.entries[0]
	if entry.Action != "generate_theory_illustration" || entry.Entity != "theory" || entry.EntityID == nil || *entry.EntityID != theoryID {
		t.Fatalf("раньше аудит = %+v", entry)
	}
	for _, want := range []string{
		`"topic_id":"` + topicID.String() + `"`, `"version":2`, `"kind":"geometry"`, `"drawing_id":"` + drawingID.String() + `"`,
	} {
		if !strings.Contains(string(entry.After), want) {
			t.Fatalf("в аудите нет %s: %s", want, entry.After)
		}
	}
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

		return service, contentAdmin, repo, generator
	}

	t.Run("ошибка рисунка не меняет черновик", func(t *testing.T) {
		service, contentAdmin, repo, generator := newService(t)
		generator.err = errors.New("MetaPost не построил рисунок")

		_, err := service.GenerateTheoryIllustration(context.Background(), methodist, theoryID, 0)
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
			_, err := service.GenerateTheoryIllustration(context.Background(), methodist, theoryID, index)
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

		_, err := service.GenerateTheoryIllustration(context.Background(), methodist, theoryID, 0)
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

		_, err := service.GenerateTheoryIllustration(context.Background(), methodist, theoryID, 0)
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

			_, err := service.GenerateTheoryIllustration(context.Background(), actor, theoryID, 0)
			if !errors.Is(err, ErrForbidden) {
				t.Fatalf("роль %s: ошибка = %v, ожидалась ErrForbidden", role, err)
			}
			if generator.calls != 0 || contentAdmin.updateCalls != 0 || len(repo.entries) != 0 {
				t.Fatalf("роль %s: выполнены лишние действия", role)
			}
		}
	})

	t.Run("ошибка сохранения черновика", func(t *testing.T) {
		service, contentAdmin, repo, _ := newService(t)
		contentAdmin.updateErr = errors.New("база недоступна")

		if _, err := service.GenerateTheoryIllustration(context.Background(), methodist, theoryID, 0); err == nil {
			t.Fatal("ожидалась ошибка сохранения")
		}
		if len(repo.entries) != 0 {
			t.Fatal("аудит записан при ошибке сохранения")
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

	newRouter := func(t *testing.T, user *auth.User, generator *illustrationGeneratorFake) (*illustrationContent, *gin.Engine) {
		t.Helper()
		contentAdmin := &illustrationContent{theory: &content.Theory{
			ID: theoryID, TopicID: uuid.Must(uuid.NewV7()), ContentMD: markdown, Version: 1, Status: content.StatusDraft,
		}}
		service := newAdminService(contentAdmin, newFakeUsers(), &fakeAuditRepo{})
		service.SetIllustrationGenerator(generator)

		return contentAdmin, newAdminRouter(user, contentAdmin, service)
	}

	t.Run("успех", func(t *testing.T) {
		drawingID := uuid.Must(uuid.NewV7())
		generator := &illustrationGeneratorFake{result: &IllustrationResult{
			DrawingID: drawingID, URL: "/drawings/" + drawingID.String() + ".svg",
		}}
		contentAdmin, router := newRouter(t, methodist, generator)

		rec := perform(t, router, http.MethodPost, "/api/admin/theory/"+theoryID.String()+"/illustrations", `{"index":0}`)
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
		if !strings.Contains(response.ContentMD, "![Чертёж](/drawings/"+drawingID.String()+".svg)") {
			t.Fatalf("ответ не содержит обновлённый текст: %q", response.ContentMD)
		}
		if strings.Contains(response.ContentMD, "```illustration") && strings.Count(response.ContentMD, "```illustration") != 1 {
			t.Fatalf("в обновлённом тексте неверное число маркеров: %q", response.ContentMD)
		}
		if response.Remaining != 1 || len(response.Illustrations) != 1 || response.Illustrations[0].Kind != "chart" {
			t.Fatalf("оставшиеся маркеры = %+v", response)
		}
		if response.Status != string(content.StatusDraft) || contentAdmin.updatedInput == nil {
			t.Fatal("черновик не обновлён")
		}
	})

	t.Run("ошибки валидации", func(t *testing.T) {
		generator := &illustrationGeneratorFake{}
		_, router := newRouter(t, methodist, generator)

		for _, body := range []string{`{}`, `{"index":5}`, `{"index":-1}`, `{"index":"abc"}`} {
			rec := perform(t, router, http.MethodPost, "/api/admin/theory/"+theoryID.String()+"/illustrations", body)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("тело %s: статус = %d, ответ = %s", body, rec.Code, rec.Body.String())
			}
		}
	})

	t.Run("запрет ролей", func(t *testing.T) {
		generator := &illustrationGeneratorFake{}
		_, router := newRouter(t, student, generator)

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
		contentAdmin, router := newRouter(t, methodist, generator)
		contentAdmin.theory.Status = content.StatusPublished

		rec := perform(t, router, http.MethodPost, "/api/admin/theory/"+theoryID.String()+"/illustrations", `{"index":0}`)
		if rec.Code != http.StatusConflict {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("ошибка генерации", func(t *testing.T) {
		generator := &illustrationGeneratorFake{err: ErrIllustrationFailed}
		_, router := newRouter(t, methodist, generator)

		rec := perform(t, router, http.MethodPost, "/api/admin/theory/"+theoryID.String()+"/illustrations", `{"index":0}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "illustration_failed") {
			t.Fatalf("тело = %s", rec.Body.String())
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
	sixMarkers := theoryWithIllustrations(
		illustrationMarker("geometry", "Один", "Описание 1"),
		illustrationMarker("chart", "Два", "Описание 2"),
		illustrationMarker("graph", "Три", "Описание 3"),
		illustrationMarker("scheme", "Четыре", "Описание 4"),
		illustrationMarker("geometry", "Пять", "Описание 5"),
		illustrationMarker("chart", "Шесть", "Описание 6"),
	)

	t.Run("одиночная генерация и сохранение черновика", func(t *testing.T) {
		topicID := uuid.Must(uuid.NewV7())
		contentAdmin := &theoryContent{
			topic:  &content.Topic{ID: topicID, NodeType: content.NodeSubtopic},
			prompt: &content.TheoryPrompt{PromptFile: "prompts/theory-generator.md", Text: "промпт"},
		}
		saveContent := &illustrationContent{}
		service := newAdminService(saveContent, newFakeUsers(), &fakeAuditRepo{})
		service.SetTextGenerator(&theoryGenerator{result: &ai.GenerateTextResult{Content: sixMarkers, Model: "test"}})
		generator := &illustrationGeneratorFake{}
		service.SetIllustrationGenerator(generator)
		service.content = &combinedTheoryContent{generate: contentAdmin, save: saveContent}

		generated, err := service.GenerateTheory(context.Background(), methodist, topicID)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if got := len(content.ParseIllustrations(generated.Content)); got != 5 {
			t.Fatalf("маркеров в ответе модели = %d, ожидалось 5", got)
		}

		created, err := service.CreateTheoryVersion(context.Background(), methodist, content.TheoryInput{
			TopicID: topicID, ContentMD: sixMarkers,
		})
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if got := len(content.ParseIllustrations(created.ContentMD)); got != 5 {
			t.Fatalf("маркеров в черновике = %d, ожидалось 5", got)
		}
		if strings.Contains(created.ContentMD, "Шесть") {
			t.Fatal("лишний маркер сохранён в черновике")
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
			return &ai.GenerateTextResult{Content: sixMarkers, Model: "test-model"}, nil
		}})
		generator := &illustrationGeneratorFake{}
		service.SetIllustrationGenerator(generator)

		if _, err := service.StartSubtopicsTheoryGeneration(context.Background(), methodist, topicID); err != nil {
			t.Fatalf("запуск пакета: %v", err)
		}
		waitForBatchFinished(t, service, methodist, topicID)

		theories := contentAdmin.theoriesFor(subtopicID)
		if len(theories) == 0 {
			t.Fatal("черновик не сохранён")
		}
		if got := len(content.ParseIllustrations(theories[0].ContentMD)); got != 5 {
			t.Fatalf("маркеров в пакетном черновике = %d, ожидалось 5", got)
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
