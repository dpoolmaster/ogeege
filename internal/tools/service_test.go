package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/storage"
)

type fakeClock struct {
	now time.Time
}

func (c fakeClock) Now() time.Time { return c.now }

type fakeReply struct {
	result *ai.GenerateTextResult
	err    error
}

type fakeGenerator struct {
	result     *ai.GenerateTextResult
	err        error
	replies    []fakeReply
	prompts    []string
	operations []string
}

func (g *fakeGenerator) GenerateText(_ context.Context, operation, prompt string, _ uuid.UUID) (*ai.GenerateTextResult, error) {
	g.operations = append(g.operations, operation)
	g.prompts = append(g.prompts, prompt)
	if len(g.replies) > 0 {
		reply := g.replies[0]
		g.replies = g.replies[1:]
		if reply.err != nil {
			return nil, reply.err
		}
		return reply.result, nil
	}
	if g.err != nil {
		return nil, g.err
	}

	return g.result, nil
}

type fakeRenderReply struct {
	svg []byte
	err error
}

type fakeRenderer struct {
	svg     []byte
	err     error
	replies []fakeRenderReply
	sources []string
}

func (r *fakeRenderer) Render(_ context.Context, source string) ([]byte, error) {
	r.sources = append(r.sources, source)
	if len(r.replies) > 0 {
		reply := r.replies[0]
		r.replies = r.replies[1:]
		if reply.err != nil {
			return nil, reply.err
		}
		return reply.svg, nil
	}
	if r.err != nil {
		return nil, r.err
	}

	return r.svg, nil
}

type fakeStore struct {
	objects map[string][]byte
	putErr  error
	getErr  error
	delErr  error
	deleted []string
}

func newFakeStore() *fakeStore {
	return &fakeStore{objects: make(map[string][]byte)}
}

func (s *fakeStore) Put(_ context.Context, key, _ string, r io.Reader, _ int64) error {
	if s.putErr != nil {
		return s.putErr
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	s.objects[key] = data

	return nil
}

func (s *fakeStore) Get(_ context.Context, key string) (io.ReadCloser, string, error) {
	if s.getErr != nil {
		return nil, "", s.getErr
	}
	data, ok := s.objects[key]
	if !ok {
		return nil, "", errors.New("объект не найден")
	}

	return io.NopCloser(bytes.NewReader(data)), SVGContentType, nil
}

func (s *fakeStore) Delete(_ context.Context, key string) error {
	s.deleted = append(s.deleted, key)
	if s.delErr != nil {
		return s.delErr
	}
	delete(s.objects, key)

	return nil
}

type fakeRepository struct {
	drawings  map[uuid.UUID]*Drawing
	createErr error
	deleteErr error
	listErr   error
	countErr  error
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{drawings: make(map[uuid.UUID]*Drawing)}
}

func (r *fakeRepository) CreateDrawing(_ context.Context, _ db.Querier, drawing *Drawing) error {
	if r.createErr != nil {
		return r.createErr
	}
	r.drawings[drawing.ID] = drawing

	return nil
}

func (r *fakeRepository) GetDrawing(_ context.Context, _ db.Querier, id uuid.UUID) (*Drawing, error) {
	drawing, ok := r.drawings[id]
	if !ok {
		return nil, ErrNotFound
	}

	return drawing, nil
}

func (r *fakeRepository) GetDrawingByKey(_ context.Context, _ db.Querier, storageKey string) (*Drawing, error) {
	for _, drawing := range r.drawings {
		if drawing.StorageKey == storageKey {
			return drawing, nil
		}
	}

	return nil, ErrNotFound
}

func (r *fakeRepository) DeleteDrawing(_ context.Context, _ db.Querier, id uuid.UUID) error {
	if r.deleteErr != nil {
		return r.deleteErr
	}
	delete(r.drawings, id)

	return nil
}

// ListDrawingsPage отдаёт страницу рисунков в порядке убывания времени
// создания; срез сортируется по id, чтобы порядок не зависел от карты.
func (r *fakeRepository) ListDrawingsPage(_ context.Context, _ db.Querier, source string, limit, offset int) ([]Drawing, error) {
	if r.listErr != nil {
		return nil, r.listErr
	}

	all := make([]Drawing, 0, len(r.drawings))
	for _, drawing := range r.drawings {
		if source != "" && drawing.Source != source {
			continue
		}
		all = append(all, *drawing)
	}
	sort.Slice(all, func(i, j int) bool {
		if !all[i].CreatedAt.Equal(all[j].CreatedAt) {
			return all[i].CreatedAt.After(all[j].CreatedAt)
		}
		return all[i].ID.String() > all[j].ID.String()
	})

	if offset >= len(all) {
		return nil, nil
	}
	end := offset + limit
	if limit <= 0 || end > len(all) {
		end = len(all)
	}

	return all[offset:end], nil
}

// CountDrawings возвращает число рисунков в фейковом хранилище.
func (r *fakeRepository) CountDrawings(_ context.Context, _ db.Querier, source string) (int, error) {
	if r.countErr != nil {
		return 0, r.countErr
	}
	if source == "" {
		return len(r.drawings), nil
	}
	total := 0
	for _, drawing := range r.drawings {
		if drawing.Source == source {
			total++
		}
	}

	return total, nil
}

func (r *fakeRepository) ClearDrawingAuthor(_ context.Context, _ db.Querier, userID uuid.UUID) error {
	for _, drawing := range r.drawings {
		if drawing.CreatedBy != nil && *drawing.CreatedBy == userID {
			drawing.CreatedBy = nil
		}
	}

	return nil
}

const validSVG = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><path d="M0 0L1 1"/></svg>`

// manualDrawingSVG повторяет структуру, которую собирает диалог рисования:
// белый фон и штрих пера с атрибутами обводки.
const manualDrawingSVG = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1000 700" width="1000" height="700"><rect width="1000" height="700" fill="#ffffff"/><path d="M10 10 Q15 15 20 20" fill="none" stroke="#111111" stroke-width="4" stroke-linecap="round" stroke-linejoin="round"/></svg>`

func newTestService(t *testing.T, generator TextGenerator, renderer Renderer, store ObjectStore, repo DrawingRepository, loader PromptLoader) *Service {
	t.Helper()

	return NewService(Options{
		Repository: repo,
		DB:         nil,
		Store:      store,
		AI:         generator,
		Renderer:   renderer,
		Clock:      fakeClock{now: time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)},
		Prompts:    loader,
	})
}

func defaultLoader(t *testing.T) PromptLoader {
	t.Helper()

	return func(path string) ([]byte, error) {
		switch path {
		case "prompts/geometric_picture.md",
			"prompts/illustration-chart.md",
			"prompts/illustration-graph.md",
			"prompts/illustration-scheme.md":
			return []byte("Описание: {{task_text}}"), nil
		default:
			t.Fatalf("неожиданный путь промпта %q", path)
			return nil, errors.New("неизвестный промпт")
		}
	}
}

func TestGenerate(t *testing.T) {
	t.Run("успешная генерация", func(t *testing.T) {
		generator := &fakeGenerator{result: &ai.GenerateTextResult{Content: "```mp\nbeginfig(1); endfig;\nend;\n```"}}
		renderer := &fakeRenderer{svg: []byte(validSVG)}
		store := newFakeStore()
		repo := newFakeRepository()
		service := newTestService(t, generator, renderer, store, repo, defaultLoader(t))
		author := uuid.Must(uuid.NewV7())

		result, err := service.Generate(context.Background(), "  Дан треугольник ABC  ", author)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}

		if len(generator.prompts) != 1 || !strings.Contains(generator.prompts[0], "Дан треугольник ABC") {
			t.Fatalf("промпт = %v", generator.prompts)
		}
		if len(generator.operations) != 1 || generator.operations[0] != ai.TemplateGenerateIllustration {
			t.Fatalf("операция = %v", generator.operations)
		}
		if strings.Contains(generator.prompts[0], promptPlaceholder) {
			t.Fatalf("плейсхолдер не заменён: %q", generator.prompts[0])
		}
		if len(renderer.sources) != 1 || strings.Contains(renderer.sources[0], "```") {
			t.Fatalf("исходный код = %v", renderer.sources)
		}
		if !strings.HasPrefix(result.URL, "/drawings/") || !strings.HasSuffix(result.URL, ".svg") {
			t.Fatalf("URL = %q", result.URL)
		}
		if result.Markdown != "![Рисунок к задаче]("+result.URL+")" {
			t.Fatalf("Markdown = %q", result.Markdown)
		}

		stored := repo.drawings[result.ID]
		if stored == nil {
			t.Fatal("рисунок не записан в базу")
		}
		if stored.StorageKey != DrawingKey(result.ID) {
			t.Fatalf("ключ = %q", stored.StorageKey)
		}
		if stored.TaskText != "Дан треугольник ABC" {
			t.Fatalf("сведения о рисунке = %+v", stored)
		}
		if stored.Kind != KindGeometry || stored.Caption != DefaultCaption || stored.Source != SourceTask {
			t.Fatalf("значения ручного сценария = %+v", stored)
		}
		if result.Kind != KindGeometry || result.Caption != DefaultCaption || result.Source != SourceTask {
			t.Fatalf("DTO результата = %+v", result)
		}
		if stored.SVGSize != int64(len(store.objects[stored.StorageKey])) {
			t.Fatalf("размер SVG = %d, объекта = %d", stored.SVGSize, len(store.objects[stored.StorageKey]))
		}
		if !strings.Contains(stored.SourceMP, "beginfig(1)") {
			t.Fatalf("исходный код не сохранён: %q", stored.SourceMP)
		}
		if stored.CreatedBy == nil || *stored.CreatedBy != author {
			t.Fatalf("автор = %v", stored.CreatedBy)
		}
		if _, ok := store.objects[stored.StorageKey]; !ok {
			t.Fatal("объект не сохранён в хранилище")
		}
		if !strings.Contains(string(store.objects[stored.StorageKey]), "viewBox") {
			t.Fatal("в хранилище сохранён не SVG")
		}
	})

	t.Run("нормализует LaTeX в MetaPost", func(t *testing.T) {
		generator := &fakeGenerator{result: &ai.GenerateTextResult{Content: `beginfig(1);
  % комментарий 50% не меняется
  label.top(btex $30%$ etex, z.A);
  label.bot(btex 50% etex, z.B);
endfig;
end;`}}
		renderer := &fakeRenderer{svg: []byte(validSVG)}
		store := newFakeStore()
		repo := newFakeRepository()
		service := newTestService(t, generator, renderer, store, repo, defaultLoader(t))
		author := uuid.Must(uuid.NewV7())

		result, err := service.Generate(context.Background(), "условие", author)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}

		want := `beginfig(1);
  % комментарий 50% не меняется
  label.top(btex $30\%$ etex, z.A);
  label.bot(btex 50\% etex, z.B);
endfig;
end;`
		if len(renderer.sources) != 1 || renderer.sources[0] != want {
			t.Fatalf("исходник для mpost = %q, ожидался %q", renderer.sources, want)
		}
		stored := repo.drawings[result.ID]
		if stored == nil || stored.SourceMP != want {
			t.Fatalf("сохранённый SourceMP = %+v, ожидался %q", stored, want)
		}
	})

	t.Run("пустое условие", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))

		_, err := service.Generate(context.Background(), "   ", uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("ожидалась ошибка ErrInvalid, получено %v", err)
		}
		if !strings.Contains(err.Error(), "условие") {
			t.Fatalf("ошибка не описывает поле: %v", err)
		}
	})

	t.Run("условие слишком длинное", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))

		_, err := service.Generate(context.Background(), strings.Repeat("а", maxTaskText+1), uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("ожидалась ошибка ErrInvalid, получено %v", err)
		}
	})

	t.Run("AI отключён", func(t *testing.T) {
		generator := &fakeGenerator{err: ai.ErrDisabled}
		service := newTestService(t, generator, &fakeRenderer{svg: []byte(validSVG)}, newFakeStore(), newFakeRepository(), defaultLoader(t))

		_, err := service.Generate(context.Background(), "условие", uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrAIUnavailable) {
			t.Fatalf("ожидалась ошибка ErrAIUnavailable, получено %v", err)
		}
	})

	t.Run("генератор не подключён", func(t *testing.T) {
		service := newTestService(t, nil, &fakeRenderer{svg: []byte(validSVG)}, newFakeStore(), newFakeRepository(), defaultLoader(t))

		_, err := service.Generate(context.Background(), "условие", uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrAIUnavailable) {
			t.Fatalf("ожидалась ошибка ErrAIUnavailable, получено %v", err)
		}
	})

	t.Run("таймаут модели", func(t *testing.T) {
		generator := &fakeGenerator{err: ai.ErrTimeout}
		service := newTestService(t, generator, &fakeRenderer{svg: []byte(validSVG)}, newFakeStore(), newFakeRepository(), defaultLoader(t))

		_, err := service.Generate(context.Background(), "условие", uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrAITimeout) {
			t.Fatalf("ожидалась ошибка ErrAITimeout, получено %v", err)
		}
	})

	t.Run("исчерпан бюджет", func(t *testing.T) {
		generator := &fakeGenerator{err: ai.ErrBudgetExhausted}
		service := newTestService(t, generator, &fakeRenderer{svg: []byte(validSVG)}, newFakeStore(), newFakeRepository(), defaultLoader(t))

		_, err := service.Generate(context.Background(), "условие", uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrAIBudget) {
			t.Fatalf("ожидалась ошибка ErrAIBudget, получено %v", err)
		}
	})

	t.Run("пустой ответ модели", func(t *testing.T) {
		generator := &fakeGenerator{result: &ai.GenerateTextResult{Content: "  "}}
		service := newTestService(t, generator, &fakeRenderer{svg: []byte(validSVG)}, newFakeStore(), newFakeRepository(), defaultLoader(t))

		_, err := service.Generate(context.Background(), "условие", uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("ожидалась ошибка ErrInvalid, получено %v", err)
		}
	})

	t.Run("ошибка рендера", func(t *testing.T) {
		generator := &fakeGenerator{result: &ai.GenerateTextResult{Content: "beginfig(1); endfig;"}}
		renderer := &fakeRenderer{err: ErrRender}
		service := newTestService(t, generator, renderer, newFakeStore(), newFakeRepository(), defaultLoader(t))

		_, err := service.Generate(context.Background(), "условие", uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrRender) {
			t.Fatalf("ожидалась ошибка ErrRender, получено %v", err)
		}
	})

	t.Run("ошибка хранилища", func(t *testing.T) {
		generator := &fakeGenerator{result: &ai.GenerateTextResult{Content: "beginfig(1); endfig;"}}
		store := newFakeStore()
		store.putErr = errors.New("S3 недоступен: секретный ключ abc")
		service := newTestService(t, generator, &fakeRenderer{svg: []byte(validSVG)}, store, newFakeRepository(), defaultLoader(t))

		_, err := service.Generate(context.Background(), "условие", uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrStorage) {
			t.Fatalf("ожидалась ошибка ErrStorage, получено %v", err)
		}
	})

	t.Run("компенсирующее удаление при ошибке записи", func(t *testing.T) {
		generator := &fakeGenerator{result: &ai.GenerateTextResult{Content: "beginfig(1); endfig;"}}
		store := newFakeStore()
		repo := newFakeRepository()
		repo.createErr = errors.New("база недоступна")
		service := newTestService(t, generator, &fakeRenderer{svg: []byte(validSVG)}, store, repo, defaultLoader(t))

		_, err := service.Generate(context.Background(), "условие", uuid.Must(uuid.NewV7()))
		if err == nil {
			t.Fatal("ожидалась ошибка")
		}
		if len(store.deleted) != 1 {
			t.Fatalf("компенсирующее удаление не выполнено: %v", store.deleted)
		}
		if len(store.objects) != 0 {
			t.Fatalf("объект остался в хранилище: %v", store.objects)
		}
	})

	t.Run("небезопасный SVG отклоняется", func(t *testing.T) {
		generator := &fakeGenerator{result: &ai.GenerateTextResult{Content: "beginfig(1); endfig;"}}
		renderer := &fakeRenderer{svg: []byte("не xml вовсе")}
		store := newFakeStore()
		service := newTestService(t, generator, renderer, store, newFakeRepository(), defaultLoader(t))

		_, err := service.Generate(context.Background(), "условие", uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("ожидалась ошибка ErrInvalid, получено %v", err)
		}
		if len(store.objects) != 0 {
			t.Fatal("небезопасный файл сохранён")
		}
	})
}

func TestGenerateDrawingRetry(t *testing.T) {
	t.Run("повтор после нарушения правила подписей", func(t *testing.T) {
		generator := &fakeGenerator{replies: []fakeReply{
			{result: &ai.GenerateTextResult{Content: `beginfig(1); label.bot("числитель — 3 доли", z.A); endfig; end;`}},
			{result: &ai.GenerateTextResult{Content: `beginfig(1); label.bot(btex числитель — 3 доли etex, z.A); endfig; end;`}},
		}}
		renderer := &fakeRenderer{svg: []byte(validSVG)}
		store := newFakeStore()
		repo := newFakeRepository()
		service := newTestService(t, generator, renderer, store, repo, defaultLoader(t))

		result, err := service.Generate(context.Background(), "прямоугольник с долями", uuid.Must(uuid.NewV7()))
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(generator.prompts) != 2 {
			t.Fatalf("обращений к модели = %d, ожидалось 2", len(generator.prompts))
		}
		if !strings.Contains(generator.prompts[1], "btex ... etex") {
			t.Fatalf("в повторном промпте нет описания ошибки: %q", generator.prompts[1])
		}
		if !strings.Contains(generator.prompts[1], "Исправь ошибку") {
			t.Fatalf("в повторном промпте нет требования исправить ответ: %q", generator.prompts[1])
		}
		if len(renderer.sources) != 1 || !strings.Contains(renderer.sources[0], "btex числитель") {
			t.Fatalf("исходники для mpost = %v", renderer.sources)
		}
		if len(store.objects) != 1 || len(repo.drawings) != 1 {
			t.Fatalf("сохранено объектов %d, записей %d", len(store.objects), len(repo.drawings))
		}
		stored := repo.drawings[result.ID]
		if stored == nil || stored.SourceMP != renderer.sources[0] {
			t.Fatalf("сохранён не результат второй попытки: %+v", stored)
		}
	})

	t.Run("повтор после ошибки MetaPost", func(t *testing.T) {
		generator := &fakeGenerator{replies: []fakeReply{
			{result: &ai.GenerateTextResult{Content: "beginfig(1); broken; endfig; end;"}},
			{result: &ai.GenerateTextResult{Content: "beginfig(2); fixed; endfig; end;"}},
		}}
		renderer := &fakeRenderer{replies: []fakeRenderReply{
			{err: fmt.Errorf("%w: MetaPost завершился с ошибкой: ! Undefined control sequence", ErrRender)},
			{svg: []byte(validSVG)},
		}}
		store := newFakeStore()
		repo := newFakeRepository()
		service := newTestService(t, generator, renderer, store, repo, defaultLoader(t))

		result, err := service.Generate(context.Background(), "условие", uuid.Must(uuid.NewV7()))
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(generator.prompts) != 2 {
			t.Fatalf("обращений к модели = %d, ожидалось 2", len(generator.prompts))
		}
		if !strings.Contains(generator.prompts[1], "Undefined control sequence") {
			t.Fatalf("в повторном промпте нет ошибки MetaPost: %q", generator.prompts[1])
		}
		if len(renderer.sources) != 2 {
			t.Fatalf("запусков mpost = %d, ожидалось 2", len(renderer.sources))
		}
		if len(store.objects) != 1 || len(repo.drawings) != 1 {
			t.Fatalf("сохранено объектов %d, записей %d", len(store.objects), len(repo.drawings))
		}
		stored := repo.drawings[result.ID]
		if stored == nil || !strings.Contains(stored.SourceMP, "fixed") {
			t.Fatalf("сохранён не результат второй попытки: %+v", stored)
		}
	})

	t.Run("повтор после неразбираемого SVG", func(t *testing.T) {
		generator := &fakeGenerator{replies: []fakeReply{
			{result: &ai.GenerateTextResult{Content: "beginfig(1); endfig; end;"}},
			{result: &ai.GenerateTextResult{Content: "beginfig(1); endfig; end;"}},
		}}
		renderer := &fakeRenderer{replies: []fakeRenderReply{
			{svg: []byte("не xml вовсе")},
			{svg: []byte(validSVG)},
		}}
		store := newFakeStore()
		service := newTestService(t, generator, renderer, store, newFakeRepository(), defaultLoader(t))

		if _, err := service.Generate(context.Background(), "условие", uuid.Must(uuid.NewV7())); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(generator.prompts) != 2 || len(renderer.sources) != 2 {
			t.Fatalf("обращений к модели %d, запусков mpost %d", len(generator.prompts), len(renderer.sources))
		}
		if len(store.objects) != 1 {
			t.Fatalf("сохранено объектов = %d", len(store.objects))
		}
	})

	t.Run("кириллица в кавычках не доходит до рендера", func(t *testing.T) {
		invalid := `beginfig(1); label.bot("числитель — 3 доли", z.A); endfig; end;`
		generator := &fakeGenerator{replies: []fakeReply{
			{result: &ai.GenerateTextResult{Content: invalid}},
			{result: &ai.GenerateTextResult{Content: invalid}},
		}}
		renderer := &fakeRenderer{svg: []byte(validSVG)}
		store := newFakeStore()
		repo := newFakeRepository()
		service := newTestService(t, generator, renderer, store, repo, defaultLoader(t))

		_, err := service.Generate(context.Background(), "условие", uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("ожидалась ошибка ErrInvalid, получено %v", err)
		}
		if len(renderer.sources) != 0 {
			t.Fatalf("код не должен доходить до mpost: %v", renderer.sources)
		}
		if strings.Contains(err.Error(), "invalid UTF-8") || strings.Contains(err.Error(), "разобрать SVG") {
			t.Fatalf("ошибка не должна выглядеть как ошибка XML/UTF-8: %v", err)
		}
		if !strings.Contains(err.Error(), "btex ... etex") {
			t.Fatalf("ошибка не подсказывает btex ... etex: %v", err)
		}
		if len(generator.prompts) != 2 {
			t.Fatalf("обращений к модели = %d, ожидалось 2", len(generator.prompts))
		}
		if len(store.objects) != 0 || len(repo.drawings) != 0 {
			t.Fatalf("неудачная генерация сохранила данные: объектов %d, записей %d", len(store.objects), len(repo.drawings))
		}
	})

	t.Run("повтор тоже неудачен", func(t *testing.T) {
		generator := &fakeGenerator{replies: []fakeReply{
			{result: &ai.GenerateTextResult{Content: "beginfig(1); endfig; end;"}},
			{result: &ai.GenerateTextResult{Content: "beginfig(1); endfig; end;"}},
		}}
		renderer := &fakeRenderer{replies: []fakeRenderReply{
			{svg: []byte("не xml вовсе")},
			{svg: []byte("<html></html>")},
		}}
		store := newFakeStore()
		repo := newFakeRepository()
		service := newTestService(t, generator, renderer, store, repo, defaultLoader(t))

		_, err := service.Generate(context.Background(), "условие", uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("ожидалась ошибка ErrInvalid, получено %v", err)
		}
		if len(generator.prompts) != 2 {
			t.Fatalf("обращений к модели = %d, ожидалось 2", len(generator.prompts))
		}
		if len(store.objects) != 0 || len(repo.drawings) != 0 {
			t.Fatalf("неудачная генерация сохранила данные: объектов %d, записей %d", len(store.objects), len(repo.drawings))
		}
	})
}

func TestGenerateDrawingDoesNotRetrySystemErrors(t *testing.T) {
	t.Run("ошибки AI не повторяются", func(t *testing.T) {
		tests := []struct {
			name    string
			err     error
			wantErr error
		}{
			{name: "модель отключена", err: ai.ErrDisabled, wantErr: ErrAIUnavailable},
			{name: "AI не настроен", err: ai.ErrNotConfigured, wantErr: ErrAIUnavailable},
			{name: "таймаут", err: ai.ErrTimeout, wantErr: ErrAITimeout},
			{name: "бюджет", err: ai.ErrBudgetExhausted, wantErr: ErrAIBudget},
			{name: "недоступна", err: errors.New("network error"), wantErr: ErrAIUnavailable},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				generator := &fakeGenerator{err: tt.err}
				renderer := &fakeRenderer{svg: []byte(validSVG)}
				service := newTestService(t, generator, renderer, newFakeStore(), newFakeRepository(), defaultLoader(t))

				_, err := service.Generate(context.Background(), "условие", uuid.Must(uuid.NewV7()))
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("ожидалась ошибка %v, получено %v", tt.wantErr, err)
				}
				if len(generator.prompts) != 1 {
					t.Fatalf("обращений к модели = %d, повтор не должен выполняться", len(generator.prompts))
				}
				if len(renderer.sources) != 0 {
					t.Fatalf("рендер не должен запускаться: %v", renderer.sources)
				}
			})
		}
	})

	t.Run("ошибка хранилища не повторяется", func(t *testing.T) {
		generator := &fakeGenerator{result: &ai.GenerateTextResult{Content: "beginfig(1); endfig; end;"}}
		renderer := &fakeRenderer{svg: []byte(validSVG)}
		store := newFakeStore()
		store.putErr = errors.New("S3 недоступен")
		service := newTestService(t, generator, renderer, store, newFakeRepository(), defaultLoader(t))

		_, err := service.Generate(context.Background(), "условие", uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrStorage) {
			t.Fatalf("ожидалась ошибка ErrStorage, получено %v", err)
		}
		if len(generator.prompts) != 1 || len(renderer.sources) != 1 {
			t.Fatalf("обращений к модели %d, запусков mpost %d", len(generator.prompts), len(renderer.sources))
		}
	})

	t.Run("прерванная сборка MetaPost не повторяется", func(t *testing.T) {
		generator := &fakeGenerator{result: &ai.GenerateTextResult{Content: "beginfig(1); endfig; end;"}}
		renderer := &fakeRenderer{err: fmt.Errorf("%w: %w: MetaPost не завершился", ErrRender, ErrRenderAborted)}
		service := newTestService(t, generator, renderer, newFakeStore(), newFakeRepository(), defaultLoader(t))

		_, err := service.Generate(context.Background(), "условие", uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrRender) || !errors.Is(err, ErrRenderAborted) {
			t.Fatalf("ожидалась прерванная сборка, получено %v", err)
		}
		if len(generator.prompts) != 1 {
			t.Fatalf("обращений к модели = %d, повтор не должен выполняться", len(generator.prompts))
		}
	})

	t.Run("ошибки входных данных не повторяются", func(t *testing.T) {
		generator := &fakeGenerator{result: &ai.GenerateTextResult{Content: "beginfig(1); endfig; end;"}}
		renderer := &fakeRenderer{svg: []byte(validSVG)}
		service := newTestService(t, generator, renderer, newFakeStore(), newFakeRepository(), defaultLoader(t))

		_, err := service.GenerateDrawing(context.Background(), GenerateInput{
			Kind: "photo", Brief: "описание", Caption: "подпись", Source: SourceTask,
		}, uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("ожидалась ошибка ErrInvalid, получено %v", err)
		}
		if len(generator.prompts) != 0 || len(renderer.sources) != 0 {
			t.Fatalf("обращений к модели %d, запусков mpost %d", len(generator.prompts), len(renderer.sources))
		}
	})
}

func TestGenerateDrawingByKind(t *testing.T) {
	tests := []struct {
		kind       string
		promptPath string
	}{
		{kind: KindGeometry, promptPath: "prompts/geometric_picture.md"},
		{kind: KindChart, promptPath: "prompts/illustration-chart.md"},
		{kind: KindGraph, promptPath: "prompts/illustration-graph.md"},
		{kind: KindScheme, promptPath: "prompts/illustration-scheme.md"},
	}

	for _, tt := range tests {
		t.Run(tt.kind, func(t *testing.T) {
			var gotPath string
			loader := func(path string) ([]byte, error) {
				gotPath = path
				return []byte("Описание иллюстрации: {{task_text}}"), nil
			}
			generator := &fakeGenerator{result: &ai.GenerateTextResult{Content: "beginfig(1); endfig;"}}
			renderer := &fakeRenderer{svg: []byte(validSVG)}
			repo := newFakeRepository()
			service := newTestService(t, generator, renderer, newFakeStore(), repo, loader)
			author := uuid.Must(uuid.NewV7())

			result, err := service.GenerateDrawing(context.Background(), GenerateInput{
				Kind:    tt.kind,
				Brief:   "  Прямоугольный треугольник ABC  ",
				Caption: "  Высота [CH]\\AB\nк гипотенузе  ",
				Source:  SourceTheory,
			}, author)
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if gotPath != tt.promptPath {
				t.Fatalf("промпт вида = %q, ожидался %q", gotPath, tt.promptPath)
			}
			if len(generator.prompts) != 1 || !strings.Contains(generator.prompts[0], "Прямоугольный треугольник ABC") {
				t.Fatalf("подставленный промпт = %v", generator.prompts)
			}
			if strings.Contains(generator.prompts[0], promptPlaceholder) {
				t.Fatalf("плейсхолдер не заменён: %q", generator.prompts[0])
			}
			wantMarkdown := `![Высота \[CH\]\\AB к гипотенузе](/drawings/` + result.ID.String() + `.svg)`
			if result.Markdown != wantMarkdown {
				t.Fatalf("Markdown = %q, ожидалось %q", result.Markdown, wantMarkdown)
			}
			if result.Kind != tt.kind || result.Caption != `Высота [CH]\AB к гипотенузе` || result.Source != SourceTheory {
				t.Fatalf("результат = %+v", result)
			}
			stored := repo.drawings[result.ID]
			if stored == nil || stored.Kind != tt.kind || stored.Source != SourceTheory || stored.Caption != result.Caption {
				t.Fatalf("сохранённый рисунок = %+v", stored)
			}
		})
	}
}

func TestGenerateDrawingValidation(t *testing.T) {
	tests := []struct {
		name  string
		input GenerateInput
	}{
		{
			name:  "неизвестный вид",
			input: GenerateInput{Kind: "photo", Brief: "описание", Caption: "подпись", Source: SourceTask},
		},
		{
			name:  "пустой вид",
			input: GenerateInput{Kind: "", Brief: "описание", Caption: "подпись", Source: SourceTask},
		},
		{
			name:  "пустое описание",
			input: GenerateInput{Kind: KindGeometry, Brief: "  ", Caption: "подпись", Source: SourceTask},
		},
		{
			name:  "пустая подпись",
			input: GenerateInput{Kind: KindGeometry, Brief: "описание", Caption: "  ", Source: SourceTask},
		},
		{
			name:  "неизвестный источник",
			input: GenerateInput{Kind: KindGeometry, Brief: "описание", Caption: "подпись", Source: "lesson"},
		},
		{
			name:  "ручной источник",
			input: GenerateInput{Kind: KindGeometry, Brief: "описание", Caption: "подпись", Source: SourceManual},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			generator := &fakeGenerator{result: &ai.GenerateTextResult{Content: "beginfig(1); endfig;"}}
			store := newFakeStore()
			repo := newFakeRepository()
			service := newTestService(t, generator, &fakeRenderer{svg: []byte(validSVG)}, store, repo, defaultLoader(t))

			_, err := service.GenerateDrawing(context.Background(), tt.input, uuid.Must(uuid.NewV7()))
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("ошибка = %v, ожидалась ErrInvalid", err)
			}
			if len(generator.prompts) != 0 || len(store.objects) != 0 || len(repo.drawings) != 0 {
				t.Fatal("генерация выполнена при ошибке валидации")
			}
		})
	}
}

func TestCreateManualDrawing(t *testing.T) {
	t.Run("успешное сохранение", func(t *testing.T) {
		store := newFakeStore()
		repo := newFakeRepository()
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))
		author := uuid.Must(uuid.NewV7())

		result, err := service.CreateManualDrawing(context.Background(), ManualDrawingInput{SVG: []byte(manualDrawingSVG), Caption: "  Высота [CH]\nк гипотенузе  "}, author)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}

		if result.Source != SourceManual || result.Kind != KindGeometry || result.Caption != "Высота [CH] к гипотенузе" {
			t.Fatalf("результат = %+v", result)
		}
		wantMarkdown := `![Высота \[CH\] к гипотенузе](/drawings/` + result.ID.String() + `.svg)`
		if result.Markdown != wantMarkdown {
			t.Fatalf("Markdown = %q, ожидалось %q", result.Markdown, wantMarkdown)
		}
		if result.URL != "/drawings/"+result.ID.String()+".svg" {
			t.Fatalf("URL = %q", result.URL)
		}

		stored := repo.drawings[result.ID]
		if stored == nil {
			t.Fatal("рисунок не записан в базу")
		}
		if stored.StorageKey != DrawingKey(result.ID) || !ValidDrawingKey(stored.StorageKey) {
			t.Fatalf("ключ = %q", stored.StorageKey)
		}
		if stored.Source != SourceManual || stored.Kind != KindGeometry || stored.Caption != result.Caption {
			t.Fatalf("поля рисунка = %+v", stored)
		}
		if stored.TaskText != "" || stored.SourceMP != "" {
			t.Fatalf("описание и код MetaPost должны быть пустыми: %+v", stored)
		}
		if stored.CreatedBy == nil || *stored.CreatedBy != author {
			t.Fatalf("автор = %v", stored.CreatedBy)
		}
		if stored.CreatedAt != service.clock.Now() {
			t.Fatalf("время = %v", stored.CreatedAt)
		}
		object := store.objects[stored.StorageKey]
		if stored.SVGSize != int64(len(object)) {
			t.Fatalf("размер SVG = %d, объекта = %d", stored.SVGSize, len(object))
		}
		if !strings.Contains(string(object), "<path") || !strings.Contains(string(object), "viewBox") {
			t.Fatalf("в хранилище сохранён не SVG: %s", object)
		}
	})

	t.Run("пустая подпись остаётся пустой", func(t *testing.T) {
		store := newFakeStore()
		repo := newFakeRepository()
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))

		result, err := service.CreateManualDrawing(context.Background(), ManualDrawingInput{SVG: []byte(manualDrawingSVG), Caption: "   "}, uuid.Must(uuid.NewV7()))
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}

		if result.Caption != "" {
			t.Fatalf("подпись = %q", result.Caption)
		}
		stored := repo.drawings[result.ID]
		if stored == nil || stored.Caption != "" {
			t.Fatalf("сохранённый рисунок = %+v", stored)
		}
	})

	t.Run("некорректный SVG", func(t *testing.T) {
		tests := []struct {
			name string
			svg  []byte
		}{
			{name: "пустой", svg: nil},
			{name: "слишком большой", svg: make([]byte, storage.MaxImageBytes+1)},
			{name: "неразбираемый XML", svg: []byte(`<svg><path d="M0 0"</svg>`)},
			{name: "без графических элементов", svg: []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				store := newFakeStore()
				repo := newFakeRepository()
				service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))

				_, err := service.CreateManualDrawing(context.Background(), ManualDrawingInput{SVG: tt.svg, Caption: "подпись"}, uuid.Must(uuid.NewV7()))
				if !errors.Is(err, ErrInvalid) {
					t.Fatalf("ошибка = %v, ожидалась ErrInvalid", err)
				}
				if len(store.objects) != 0 || len(repo.drawings) != 0 {
					t.Fatal("рисунок сохранён при ошибке валидации")
				}
			})
		}
	})

	t.Run("сцена и вид сохраняются", func(t *testing.T) {
		store := newFakeStore()
		repo := newFakeRepository()
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))

		result, err := service.CreateManualDrawing(context.Background(), ManualDrawingInput{
			SVG:     []byte(manualDrawingSVG),
			Caption: "Диаграмма",
			Scene:   []byte(validSceneJSON),
			Kind:    KindChart,
		}, uuid.Must(uuid.NewV7()))
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if result.Kind != KindChart || result.Source != SourceManual {
			t.Fatalf("результат = %+v", result)
		}
		stored := repo.drawings[result.ID]
		if stored == nil || stored.Kind != KindChart || stored.Scene == nil {
			t.Fatalf("сохранённый рисунок = %+v", stored)
		}
		if stored.Scene.Version != SceneVersion || len(stored.Scene.Items) != 2 || stored.Scene.Canvas.Width != 320 {
			t.Fatalf("сцена = %+v", stored.Scene)
		}
	})

	t.Run("старый клиент без сцены и вида", func(t *testing.T) {
		store := newFakeStore()
		repo := newFakeRepository()
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))

		result, err := service.CreateManualDrawing(context.Background(), ManualDrawingInput{
			SVG:     []byte(manualDrawingSVG),
			Caption: "Старый",
		}, uuid.Must(uuid.NewV7()))
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if result.Kind != KindGeometry {
			t.Fatalf("вид = %q", result.Kind)
		}
		stored := repo.drawings[result.ID]
		if stored == nil || stored.Scene != nil || stored.Kind != KindGeometry {
			t.Fatalf("сохранённый рисунок = %+v", stored)
		}
	})

	t.Run("некорректная сцена не сохраняет рисунок", func(t *testing.T) {
		tests := []struct {
			name  string
			scene string
			want  string
		}{
			{name: "неизвестная версия", scene: `{"version":2,"canvas":{"width":320,"height":200},"items":[]}`, want: "версия"},
			{name: "нет холста", scene: `{"version":1,"items":[]}`, want: "холст"},
			{name: "неизвестный тип", scene: `{"version":1,"canvas":{"width":320,"height":200},"items":[{"id":"018f0000-0000-7000-8000-000000000001","type":"image"}]}`, want: "тип"},
			{name: "не JSON", scene: `{`, want: "некорректная"},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				store := newFakeStore()
				repo := newFakeRepository()
				service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))

				_, err := service.CreateManualDrawing(context.Background(), ManualDrawingInput{
					SVG:     []byte(manualDrawingSVG),
					Caption: "подпись",
					Scene:   []byte(tt.scene),
				}, uuid.Must(uuid.NewV7()))
				if !errors.Is(err, ErrInvalid) {
					t.Fatalf("ошибка = %v, ожидалась ErrInvalid", err)
				}
				var fieldErr *FieldError
				if !errors.As(err, &fieldErr) || fieldErr.Field != "scene" {
					t.Fatalf("ожидалась ошибка поля scene, получено %v", err)
				}
				if !strings.Contains(fieldErr.Message, tt.want) {
					t.Fatalf("сообщение %q не содержит %q", fieldErr.Message, tt.want)
				}
				if len(store.objects) != 0 || len(repo.drawings) != 0 {
					t.Fatal("рисунок сохранён при некорректной сцене")
				}
			})
		}
	})

	t.Run("недопустимый вид", func(t *testing.T) {
		store := newFakeStore()
		repo := newFakeRepository()
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))

		_, err := service.CreateManualDrawing(context.Background(), ManualDrawingInput{
			SVG:  []byte(manualDrawingSVG),
			Kind: "poster",
		}, uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("ошибка = %v, ожидалась ErrInvalid", err)
		}
		var fieldErr *FieldError
		if !errors.As(err, &fieldErr) || fieldErr.Field != "kind" {
			t.Fatalf("ожидалась ошибка поля kind, получено %v", err)
		}
		if len(store.objects) != 0 || len(repo.drawings) != 0 {
			t.Fatal("рисунок сохранён при недопустимом виде")
		}
	})

	t.Run("ошибка хранилища", func(t *testing.T) {
		store := newFakeStore()
		store.putErr = errors.New("S3 недоступен")
		repo := newFakeRepository()
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))

		_, err := service.CreateManualDrawing(context.Background(), ManualDrawingInput{SVG: []byte(manualDrawingSVG), Caption: "подпись"}, uuid.Must(uuid.NewV7()))
		if !errors.Is(err, ErrStorage) {
			t.Fatalf("ошибка = %v, ожидалась ErrStorage", err)
		}
		if len(repo.drawings) != 0 {
			t.Fatal("запись создана при ошибке хранилища")
		}
	})

	t.Run("компенсирующее удаление при ошибке записи", func(t *testing.T) {
		store := newFakeStore()
		repo := newFakeRepository()
		repo.createErr = errors.New("база недоступна")
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))

		_, err := service.CreateManualDrawing(context.Background(), ManualDrawingInput{SVG: []byte(manualDrawingSVG), Caption: "подпись"}, uuid.Must(uuid.NewV7()))
		if err == nil {
			t.Fatal("ожидалась ошибка")
		}
		if len(store.deleted) != 1 {
			t.Fatalf("компенсирующее удаление не выполнено: %v", store.deleted)
		}
		if len(store.objects) != 0 {
			t.Fatalf("объект остался в хранилище: %v", store.objects)
		}
	})
}

func TestGenerateErrorMessagesAreSafe(t *testing.T) {
	generator := &fakeGenerator{result: &ai.GenerateTextResult{Content: "beginfig(1); endfig;"}}
	store := newFakeStore()
	store.putErr = errors.New("endpoint http://minio:9000 secret=minio123")
	service := newTestService(t, generator, &fakeRenderer{svg: []byte(validSVG)}, store, newFakeRepository(), defaultLoader(t))

	_, err := service.Generate(context.Background(), "условие", uuid.Must(uuid.NewV7()))
	if err == nil {
		t.Fatal("ожидалась ошибка")
	}

	message := err.Error()
	for _, leak := range []string{"minio123", "minio:9000", "/tmp/"} {
		if strings.Contains(message, leak) {
			t.Fatalf("сообщение раскрывает %q: %s", leak, message)
		}
	}
}

type fakeReferenceChecker struct {
	references []Reference
	err        error
	url        string
}

func (f *fakeReferenceChecker) DrawingReferences(_ context.Context, url string) ([]Reference, error) {
	f.url = url
	return f.references, f.err
}

type fakeUsageLister struct {
	calls  int
	urls   [][]string
	usages map[string][]DrawingUsage
	err    error
}

func (f *fakeUsageLister) DrawingUsages(_ context.Context, urls []string) (map[string][]DrawingUsage, error) {
	f.calls++
	f.urls = append(f.urls, append([]string(nil), urls...))
	return f.usages, f.err
}

type fakeSessionUsage struct {
	counts map[string]int
	err    error
	urls   []string
}

func (f *fakeSessionUsage) DrawingUsage(_ context.Context, url string) (int, error) {
	f.urls = append(f.urls, url)
	if f.err != nil {
		return 0, f.err
	}

	return f.counts[url], nil
}

func TestDeleteWithReferences(t *testing.T) {
	t.Run("есть ссылки — конфликт, объект и запись не тронуты", func(t *testing.T) {
		store := newFakeStore()
		repo := newFakeRepository()
		id := uuid.Must(uuid.NewV7())
		key := DrawingKey(id)
		store.objects[key] = []byte(validSVG)
		repo.drawings[id] = &Drawing{ID: id, StorageKey: key}
		checker := &fakeReferenceChecker{references: []Reference{
			{Kind: "theory", Field: "content_md", Count: 2},
			{Kind: "tasks", Field: "statement_md", Count: 1},
		}}
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))
		service.references = checker

		err := service.Delete(context.Background(), id.String())
		var conflict *ReferenceConflictError
		if !errors.As(err, &conflict) {
			t.Fatalf("ошибка = %v, ожидался ReferenceConflictError", err)
		}
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("ошибка не распознаётся как ErrConflict: %v", err)
		}
		if checker.url != DrawingURL(id) {
			t.Fatalf("проверен адрес %q, ожидался %q", checker.url, DrawingURL(id))
		}
		if len(conflict.References) != 2 {
			t.Fatalf("ссылки = %+v", conflict.References)
		}
		if _, ok := store.objects[key]; !ok {
			t.Fatal("объект удалён из хранилища при конфликте")
		}
		if _, ok := repo.drawings[id]; !ok {
			t.Fatal("запись удалена при конфликте")
		}
	})

	t.Run("нет ссылок — удаление", func(t *testing.T) {
		store := newFakeStore()
		repo := newFakeRepository()
		id := uuid.Must(uuid.NewV7())
		key := DrawingKey(id)
		store.objects[key] = []byte(validSVG)
		repo.drawings[id] = &Drawing{ID: id, StorageKey: key}
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))
		service.references = &fakeReferenceChecker{}

		if err := service.Delete(context.Background(), id.String()); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if _, ok := store.objects[key]; ok {
			t.Fatal("объект остался в хранилище")
		}
		if _, ok := repo.drawings[id]; ok {
			t.Fatal("запись осталась в базе")
		}
	})

	t.Run("ошибка проверки ссылок", func(t *testing.T) {
		store := newFakeStore()
		repo := newFakeRepository()
		id := uuid.Must(uuid.NewV7())
		key := DrawingKey(id)
		store.objects[key] = []byte(validSVG)
		repo.drawings[id] = &Drawing{ID: id, StorageKey: key}
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))
		service.references = &fakeReferenceChecker{err: errors.New("база недоступна")}

		if err := service.Delete(context.Background(), id.String()); err == nil {
			t.Fatal("ожидалась ошибка")
		}
		if _, ok := store.objects[key]; !ok {
			t.Fatal("объект удалён при ошибке проверки ссылок")
		}
	})
}

func TestDelete(t *testing.T) {
	t.Run("рисунок удалён", func(t *testing.T) {
		store := newFakeStore()
		repo := newFakeRepository()
		id := uuid.Must(uuid.NewV7())
		key := DrawingKey(id)
		store.objects[key] = []byte(validSVG)
		repo.drawings[id] = &Drawing{ID: id, StorageKey: key}

		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))

		if err := service.Delete(context.Background(), id.String()); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if _, ok := store.objects[key]; ok {
			t.Fatal("объект остался в хранилище")
		}
		if _, ok := repo.drawings[id]; ok {
			t.Fatal("запись осталась в базе")
		}
	})

	t.Run("объекта нет — без ошибки", func(t *testing.T) {
		store := newFakeStore()
		repo := newFakeRepository()
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))

		if err := service.Delete(context.Background(), uuid.Must(uuid.NewV7()).String()); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
	})

	t.Run("повторное удаление идемпотентно", func(t *testing.T) {
		store := newFakeStore()
		repo := newFakeRepository()
		id := uuid.Must(uuid.NewV7())
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, repo, defaultLoader(t))

		for i := 0; i < 2; i++ {
			if err := service.Delete(context.Background(), id.String()); err != nil {
				t.Fatalf("проход %d: неожиданная ошибка: %v", i, err)
			}
		}
	})

	t.Run("ошибка хранилища", func(t *testing.T) {
		store := newFakeStore()
		store.delErr = errors.New("S3 недоступен")
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, store, newFakeRepository(), defaultLoader(t))

		err := service.Delete(context.Background(), uuid.Must(uuid.NewV7()).String())
		if !errors.Is(err, ErrStorage) {
			t.Fatalf("ожидалась ошибка ErrStorage, получено %v", err)
		}
	})

	t.Run("ошибка базы", func(t *testing.T) {
		repo := newFakeRepository()
		repo.deleteErr = errors.New("база недоступна")
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))

		if err := service.Delete(context.Background(), uuid.Must(uuid.NewV7()).String()); err == nil {
			t.Fatal("ожидалась ошибка")
		}
	})

	t.Run("некорректный ключ", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))

		for _, raw := range []string{"", "abc", "../../etc/passwd", "drawings/x.svg"} {
			if err := service.Delete(context.Background(), raw); !errors.Is(err, ErrInvalid) {
				t.Fatalf("для %q ожидалась ошибка ErrInvalid, получено %v", raw, err)
			}
		}
	})
}

func TestGetDrawing(t *testing.T) {
	t.Run("рисунок найден и содержит адрес", func(t *testing.T) {
		repo := newFakeRepository()
		id := uuid.Must(uuid.NewV7())
		repo.drawings[id] = &Drawing{
			ID: id, StorageKey: DrawingKey(id), TaskText: "График y = x^2",
			Kind: KindGraph, Caption: "График", Source: SourceTheory,
		}
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))

		result, err := service.GetDrawing(context.Background(), id)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if result.ID != id || result.URL != "/drawings/"+id.String()+".svg" {
			t.Fatalf("рисунок = %+v", result)
		}
		if result.Kind != KindGraph || result.Caption != "График" || result.Brief != "График y = x^2" || result.Source != SourceTheory {
			t.Fatalf("поля рисунка = %+v", result)
		}
	})

	t.Run("рисунок не найден", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))

		if _, err := service.GetDrawing(context.Background(), uuid.Must(uuid.NewV7())); !errors.Is(err, ErrNotFound) {
			t.Fatalf("ожидалась ошибка ErrNotFound, получено %v", err)
		}
	})

	t.Run("некорректный идентификатор", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))

		if _, err := service.GetDrawing(context.Background(), uuid.Nil); !errors.Is(err, ErrInvalid) {
			t.Fatalf("ожидалась ошибка ErrInvalid, получено %v", err)
		}
	})
}

func TestListDrawings(t *testing.T) {
	t.Run("страница рисунков", func(t *testing.T) {
		repo := newFakeRepository()
		base := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
		for i := 0; i < 3; i++ {
			id := uuid.Must(uuid.NewV7())
			repo.drawings[id] = &Drawing{
				ID:         id,
				StorageKey: DrawingKey(id),
				TaskText:   "условие",
				CreatedAt:  base.Add(time.Duration(i) * time.Minute),
			}
		}
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))

		page, err := service.ListDrawings(context.Background(), 1, 10, "")
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if page.Total != 3 || page.Page != 1 || page.PageSize != 10 {
			t.Fatalf("страница = %+v", page)
		}
		if len(page.Items) != 3 {
			t.Fatalf("рисунков = %d", len(page.Items))
		}
		if !page.Items[0].CreatedAt.After(page.Items[1].CreatedAt) {
			t.Fatalf("порядок не от новых к старым: %+v", page.Items)
		}
	})

	t.Run("страница за пределами данных", func(t *testing.T) {
		repo := newFakeRepository()
		id := uuid.Must(uuid.NewV7())
		repo.drawings[id] = &Drawing{ID: id, StorageKey: DrawingKey(id), CreatedAt: time.Now().UTC()}
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))

		page, err := service.ListDrawings(context.Background(), 5, 20, "")
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(page.Items) != 0 || page.Total != 1 || page.Page != 5 {
			t.Fatalf("страница = %+v", page)
		}
	})

	t.Run("нормализация номера и размера страницы", func(t *testing.T) {
		repo := newFakeRepository()
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))

		page, err := service.ListDrawings(context.Background(), 0, 777, "")
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if page.Page != 1 || page.PageSize != DefaultPageSize {
			t.Fatalf("страница = %+v", page)
		}
	})

	t.Run("ошибка репозитория", func(t *testing.T) {
		repo := newFakeRepository()
		repo.listErr = errors.New("база недоступна")
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))

		if _, err := service.ListDrawings(context.Background(), 1, 20, ""); err == nil {
			t.Fatal("ожидалась ошибка")
		}
	})

	t.Run("фильтр по источнику", func(t *testing.T) {
		repo := newFakeRepository()
		base := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
		for i, source := range []string{SourceTask, SourceTheory, SourceTheory} {
			id := uuid.Must(uuid.NewV7())
			repo.drawings[id] = &Drawing{
				ID: id, StorageKey: DrawingKey(id), Source: source,
				CreatedAt: base.Add(time.Duration(i) * time.Minute),
			}
		}
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))

		page, err := service.ListDrawings(context.Background(), 1, 20, SourceTheory)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if page.Total != 2 || len(page.Items) != 2 {
			t.Fatalf("страница = %+v", page)
		}
		for _, item := range page.Items {
			if item.Source != SourceTheory {
				t.Fatalf("в выдаче чужой источник: %+v", item)
			}
		}
	})

	t.Run("пустой результат для источника", func(t *testing.T) {
		repo := newFakeRepository()
		id := uuid.Must(uuid.NewV7())
		repo.drawings[id] = &Drawing{ID: id, StorageKey: DrawingKey(id), Source: SourceTask, CreatedAt: time.Now().UTC()}
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))

		page, err := service.ListDrawings(context.Background(), 1, 20, SourceTheory)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if page.Total != 0 || len(page.Items) != 0 {
			t.Fatalf("страница = %+v", page)
		}
	})

	t.Run("фильтр ручных рисунков", func(t *testing.T) {
		repo := newFakeRepository()
		base := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
		for i, source := range []string{SourceTask, SourceTheory, SourceManual, SourceManual} {
			id := uuid.Must(uuid.NewV7())
			repo.drawings[id] = &Drawing{
				ID: id, StorageKey: DrawingKey(id), Source: source,
				CreatedAt: base.Add(time.Duration(i) * time.Minute),
			}
		}
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))

		page, err := service.ListDrawings(context.Background(), 1, 20, SourceManual)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if page.Total != 2 || len(page.Items) != 2 {
			t.Fatalf("страница = %+v", page)
		}
		for _, item := range page.Items {
			if item.Source != SourceManual {
				t.Fatalf("в выдаче чужой источник: %+v", item)
			}
		}
	})

	t.Run("неизвестный источник", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))

		if _, err := service.ListDrawings(context.Background(), 1, 20, "lesson"); !errors.Is(err, ErrInvalid) {
			t.Fatalf("ошибка = %v, ожидалась ErrInvalid", err)
		}
	})
}

func TestNormalizePageSize(t *testing.T) {
	tests := []struct {
		size int
		want int
	}{
		{size: 10, want: 10},
		{size: 20, want: 20},
		{size: 50, want: 50},
		{size: 100, want: 100},
		{size: 0, want: DefaultPageSize},
		{size: -5, want: DefaultPageSize},
		{size: 15, want: DefaultPageSize},
		{size: 1000, want: DefaultPageSize},
	}

	for _, tt := range tests {
		if got := NormalizePageSize(tt.size); got != tt.want {
			t.Fatalf("NormalizePageSize(%d) = %d, ожидалось %d", tt.size, got, tt.want)
		}
	}
}

func TestValidSource(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   bool
	}{
		{name: "задание", source: SourceTask, want: true},
		{name: "теория", source: SourceTheory, want: true},
		{name: "вручную", source: SourceManual, want: true},
		{name: "неизвестный", source: "lesson", want: false},
		{name: "пустой", source: "", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidSource(tt.source); got != tt.want {
				t.Fatalf("ValidSource(%q) = %v, ожидалось %v", tt.source, got, tt.want)
			}
		})
	}
}

func TestValidDrawingKey(t *testing.T) {
	valid := uuid.Must(uuid.NewV7()).String()

	tests := []struct {
		name string
		key  string
		want bool
	}{
		{name: "корректный ключ", key: "drawings/" + valid + ".svg", want: true},
		{name: "без префикса", key: valid + ".svg", want: false},
		{name: "другое расширение", key: "drawings/" + valid + ".png", want: false},
		{name: "не UUID", key: "drawings/abc.svg", want: false},
		{name: "вложенный путь", key: "drawings/tasks/" + valid + ".svg", want: false},
		{name: "чужой префикс", key: "tasks/" + valid + "/" + valid + ".svg", want: false},
		{name: "пустой ключ", key: "", want: false},
		{name: "только префикс", key: "drawings/", want: false},
		{name: "обход каталога", key: "drawings/../" + valid + ".svg", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidDrawingKey(tt.key); got != tt.want {
				t.Fatalf("ValidDrawingKey(%q) = %v, ожидалось %v", tt.key, got, tt.want)
			}
		})
	}
}

func TestErasePII(t *testing.T) {
	repo := newFakeRepository()
	author := uuid.Must(uuid.NewV7())
	other := uuid.Must(uuid.NewV7())
	first := uuid.Must(uuid.NewV7())
	second := uuid.Must(uuid.NewV7())
	repo.drawings[first] = &Drawing{ID: first, CreatedBy: &author}
	repo.drawings[second] = &Drawing{ID: second, CreatedBy: &other}

	service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))

	if err := service.ErasePII(context.Background(), author); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	if repo.drawings[first].CreatedBy != nil {
		t.Fatal("автор обезличенной учётной записи не отвязан")
	}
	if repo.drawings[second].CreatedBy == nil || *repo.drawings[second].CreatedBy != other {
		t.Fatal("чужой автор изменён")
	}
}

func TestDrawingKeyFormat(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	if got := DrawingKey(id); got != "drawings/"+id.String()+".svg" {
		t.Fatalf("ключ = %q", got)
	}
	if got := DrawingURL(id); got != "/drawings/"+id.String()+".svg" {
		t.Fatalf("URL = %q", got)
	}
	if got := DrawingMarkdown(id); got != "![Рисунок к задаче](/drawings/"+id.String()+".svg)" {
		t.Fatalf("Markdown = %q", got)
	}
	if !ValidDrawingKey(DrawingKey(id)) {
		t.Fatal("сформированный ключ не проходит проверку")
	}
}

func TestListDrawingsUsage(t *testing.T) {
	newPage := func(t *testing.T, count int) (*fakeRepository, []uuid.UUID) {
		t.Helper()
		repo := newFakeRepository()
		base := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
		ids := make([]uuid.UUID, 0, count)
		for i := 0; i < count; i++ {
			id := uuid.Must(uuid.NewV7())
			repo.drawings[id] = &Drawing{ID: id, StorageKey: DrawingKey(id), CreatedAt: base.Add(time.Duration(i) * time.Minute)}
			ids = append(ids, id)
		}

		return repo, ids
	}

	t.Run("один батч-вызов на страницу", func(t *testing.T) {
		repo, ids := newPage(t, 3)
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))
		firstURL := DrawingURL(ids[0])
		lister := &fakeUsageLister{usages: map[string][]DrawingUsage{
			firstURL: {{
				Kind: "theory", ID: uuid.Must(uuid.NewV7()), Title: "Тема",
				Version: 2, Status: "published", Fields: []string{"content_md"},
			}},
		}}
		sessionUsage := &fakeSessionUsage{counts: map[string]int{firstURL: 4}}
		service.usages = lister
		service.sessionUsage = sessionUsage

		page, err := service.ListDrawings(context.Background(), 1, 20, "")
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if lister.calls != 1 {
			t.Fatalf("батч-метод вызван %d раз, ожидался один", lister.calls)
		}
		if len(lister.urls[0]) != len(ids) {
			t.Fatalf("в батч передано адресов %d, ожидалось %d", len(lister.urls[0]), len(ids))
		}
		if len(sessionUsage.urls) != len(ids) {
			t.Fatalf("счётчик снимков вызван %d раз, ожидалось %d", len(sessionUsage.urls), len(ids))
		}

		got := make(map[string]Drawing, len(page.Items))
		for _, item := range page.Items {
			got[DrawingURL(item.ID)] = item
		}
		if len(got[firstURL].Usage) != 1 || got[firstURL].SessionUsage != 4 {
			t.Fatalf("использование первого рисунка = %+v", got[firstURL])
		}
		otherURL := DrawingURL(ids[1])
		if got[otherURL].Usage == nil || len(got[otherURL].Usage) != 0 || got[otherURL].SessionUsage != 0 {
			t.Fatalf("использование без ссылок = %+v", got[otherURL])
		}
	})

	t.Run("интерфейсы не подключены", func(t *testing.T) {
		repo, _ := newPage(t, 2)
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))

		page, err := service.ListDrawings(context.Background(), 1, 20, "")
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		for _, item := range page.Items {
			if len(item.Usage) != 0 || item.Usage == nil || item.SessionUsage != 0 {
				t.Fatalf("использование без интерфейса = %+v", item)
			}
		}
	})

	t.Run("ошибка батч-метода", func(t *testing.T) {
		repo, _ := newPage(t, 1)
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))
		service.usages = &fakeUsageLister{err: errors.New("база недоступна")}

		if _, err := service.ListDrawings(context.Background(), 1, 20, ""); err == nil {
			t.Fatal("ожидалась ошибка")
		}
	})

	t.Run("ошибка счётчика снимков", func(t *testing.T) {
		repo, _ := newPage(t, 1)
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))
		service.sessionUsage = &fakeSessionUsage{err: errors.New("learning недоступен")}

		if _, err := service.ListDrawings(context.Background(), 1, 20, ""); err == nil {
			t.Fatal("ожидалась ошибка")
		}
	})

	t.Run("пустая страница не вызывает батч-метод", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), newFakeRepository(), defaultLoader(t))
		lister := &fakeUsageLister{}
		service.usages = lister

		if _, err := service.ListDrawings(context.Background(), 1, 20, ""); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if lister.calls != 0 {
			t.Fatalf("батч-метод вызван %d раз для пустой страницы", lister.calls)
		}
	})
}

func TestGetDrawingUsage(t *testing.T) {
	repo := newFakeRepository()
	id := uuid.Must(uuid.NewV7())
	repo.drawings[id] = &Drawing{ID: id, StorageKey: DrawingKey(id)}

	t.Run("использование подключено", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))
		taskID := uuid.Must(uuid.NewV7())
		lister := &fakeUsageLister{usages: map[string][]DrawingUsage{
			DrawingURL(id): {{
				Kind: "tasks", ID: taskID, Title: "Условие", Version: 3,
				Status: "archived", Fields: []string{"statement_md", "reference_solution_md"},
			}},
		}}
		sessionUsage := &fakeSessionUsage{counts: map[string]int{DrawingURL(id): 2}}
		service.usages = lister
		service.sessionUsage = sessionUsage

		result, err := service.GetDrawing(context.Background(), id)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if lister.calls != 1 || len(lister.urls[0]) != 1 || lister.urls[0][0] != DrawingURL(id) {
			t.Fatalf("батч-метод вызван с %v", lister.urls)
		}
		if len(result.Usage) != 1 || result.Usage[0].ID != taskID || len(result.Usage[0].Fields) != 2 {
			t.Fatalf("использование = %+v", result.Usage)
		}
		if result.SessionUsage != 2 {
			t.Fatalf("снимки сессий = %d", result.SessionUsage)
		}
	})

	t.Run("интерфейсы не подключены", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))

		result, err := service.GetDrawing(context.Background(), id)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if result.Usage == nil || len(result.Usage) != 0 || result.SessionUsage != 0 {
			t.Fatalf("использование без интерфейса = %+v", result)
		}
	})

	t.Run("ошибка батч-метода", func(t *testing.T) {
		service := newTestService(t, &fakeGenerator{}, &fakeRenderer{}, newFakeStore(), repo, defaultLoader(t))
		service.usages = &fakeUsageLister{err: errors.New("база недоступна")}

		if _, err := service.GetDrawing(context.Background(), id); err == nil {
			t.Fatal("ожидалась ошибка")
		}
	})
}

var _ clock.Clock = fakeClock{}
