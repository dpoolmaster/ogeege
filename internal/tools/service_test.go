package tools

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

type fakeClock struct {
	now time.Time
}

func (c fakeClock) Now() time.Time { return c.now }

type fakeGenerator struct {
	result  *ai.GenerateTextResult
	err     error
	prompts []string
}

func (g *fakeGenerator) GenerateText(_ context.Context, prompt string, _ uuid.UUID) (*ai.GenerateTextResult, error) {
	g.prompts = append(g.prompts, prompt)
	if g.err != nil {
		return nil, g.err
	}

	return g.result, nil
}

type fakeRenderer struct {
	svg     []byte
	err     error
	sources []string
}

func (r *fakeRenderer) Render(_ context.Context, source string) ([]byte, error) {
	r.sources = append(r.sources, source)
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
func (r *fakeRepository) ListDrawingsPage(_ context.Context, _ db.Querier, limit, offset int) ([]Drawing, error) {
	if r.listErr != nil {
		return nil, r.listErr
	}

	all := make([]Drawing, 0, len(r.drawings))
	for _, drawing := range r.drawings {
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
func (r *fakeRepository) CountDrawings(_ context.Context, _ db.Querier) (int, error) {
	if r.countErr != nil {
		return 0, r.countErr
	}

	return len(r.drawings), nil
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
		if path != promptPath {
			t.Fatalf("неожиданный путь промпта %q", path)
		}

		return []byte("Условие: {{task_text}}"), nil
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

		page, err := service.ListDrawings(context.Background(), 1, 10)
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

		page, err := service.ListDrawings(context.Background(), 5, 20)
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

		page, err := service.ListDrawings(context.Background(), 0, 777)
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

		if _, err := service.ListDrawings(context.Background(), 1, 20); err == nil {
			t.Fatal("ожидалась ошибка")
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

var _ clock.Clock = fakeClock{}
