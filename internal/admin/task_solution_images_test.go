package admin

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/auth"
	"oge-ege/internal/content"
	"oge-ege/internal/shared/storage"
)

type fakeSolutionStore struct {
	objects  map[string][]byte
	getErr   error
	getCalls int
}

func newFakeSolutionStore() *fakeSolutionStore {
	return &fakeSolutionStore{objects: make(map[string][]byte)}
}

func (s *fakeSolutionStore) Put(context.Context, string, string, io.Reader, int64) error {
	return nil
}

func (s *fakeSolutionStore) Get(_ context.Context, key string) (io.ReadCloser, string, error) {
	s.getCalls++
	if s.getErr != nil {
		return nil, "", s.getErr
	}
	data, ok := s.objects[key]
	if !ok {
		return nil, "", errors.New("not found")
	}

	return io.NopCloser(bytes.NewReader(data)), "image/png", nil
}

func (s *fakeSolutionStore) Delete(context.Context, string) error {
	return nil
}

type fakeSolutionRasterizer struct {
	png   []byte
	err   error
	calls int
	svgs  [][]byte
}

func (r *fakeSolutionRasterizer) Rasterize(_ context.Context, svg []byte) ([]byte, error) {
	r.calls++
	r.svgs = append(r.svgs, append([]byte(nil), svg...))
	if r.err != nil {
		return nil, r.err
	}

	return r.png, nil
}

func taskSolutionImageFixture() TaskSolutionFormInput {
	input := taskSolutionFormFixture()
	input.StatementMD = "Условие с [рисунок 1]"
	return input
}

func taskSolutionMediaImage(number int, storageKey string) content.TaskSolutionImage {
	return content.TaskSolutionImage{
		Number:     number,
		Kind:       content.TaskSolutionImageMedia,
		URL:        "/media/" + storageKey,
		StorageKey: storageKey,
		Caption:    "рисунок",
		Placement:  "условие",
		Field:      "statement_md",
	}
}

func taskSolutionDrawingImage(number int, drawingID uuid.UUID, placement string) content.TaskSolutionImage {
	return content.TaskSolutionImage{
		Number:    number,
		Kind:      content.TaskSolutionImageDrawing,
		URL:       "/drawings/" + drawingID.String() + ".svg",
		DrawingID: drawingID,
		Caption:   "чертёж",
		Placement: placement,
		Field:     "options",
	}
}

func makeSolutionPNG(extra int) []byte {
	data := make([]byte, 8+extra)
	copy(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})

	return data
}

func TestGenerateTaskSolutionWithPNGAndSVG(t *testing.T) {
	mediaKey := "tasks/" + uuid.Must(uuid.NewV7()).String() + "/" + uuid.Must(uuid.NewV7()).String() + ".png"
	drawingID := uuid.Must(uuid.NewV7())
	mediaBytes := makeSolutionPNG(100)
	rasterPNG := makeSolutionPNG(200)

	contentAdmin := &taskSolutionTestContent{contextData: &content.TaskSolutionContext{
		ExamSubject: "math", AnswerType: "extended", AnswerKind: "extended",
		TrackTitle: "ОГЭ математика", SubjectTitle: "Математика", ExamYear: "2025/2026",
		Grade: "9", TopicPath: "Алгебра", KimNumber: 19, KimTitle: "Задание 19",
		KimPart: 2, KimAnswerType: "развёрнутый ответ", Difficulty: "среднее",
		StatementMD: "Условие с [рисунок 1]", Options: []string{"Вариант с [рисунок 2]"},
		Images: []content.TaskSolutionImage{
			taskSolutionMediaImage(1, mediaKey),
			taskSolutionDrawingImage(2, drawingID, "вариант ответа 1"),
		},
		AnswerDisplay: "2", AnswerRules: "Правила",
	}}
	generator := &taskSolutionAIFake{results: []*ai.GenerateTaskSolutionResult{{Content: "Готовое решение", Model: "vision-model"}}}
	service, repo := newTaskSolutionService(contentAdmin, generator)
	store := newFakeSolutionStore()
	store.objects[mediaKey] = mediaBytes
	service.SetImageStore(store)
	library := newIllustrationLibraryFake()
	library.svgContents[drawingID] = []byte("<svg/>")
	service.SetDrawingLibrary(library)
	rasterizer := &fakeSolutionRasterizer{png: rasterPNG}
	service.SetSVGRasterizer(rasterizer)

	_, err := service.GenerateTaskSolution(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, taskSolutionImageFixture())
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(generator.inputs) != 1 || len(generator.inputs[0].Images) != 2 {
		t.Fatalf("входы AI = %+v", generator.inputs)
	}
	images := generator.inputs[0].Images
	if images[0].Placement != "условие" || images[0].Source != "/media/"+mediaKey ||
		images[0].MediaType != "image/png" || !bytes.Equal(images[0].Data, mediaBytes) {
		t.Fatalf("рисунок 1 = %+v", images[0])
	}
	if images[1].Placement != "вариант ответа 1" || images[1].Source != "/drawings/"+drawingID.String()+".svg" ||
		images[1].MediaType != "image/png" || !bytes.Equal(images[1].Data, rasterPNG) {
		t.Fatalf("рисунок 2 = %+v", images[1])
	}
	if rasterizer.calls != 1 || string(rasterizer.svgs[0]) != "<svg/>" {
		t.Fatalf("растеризация = %d, %q", rasterizer.calls, rasterizer.svgs)
	}
	if len(repo.entries) != 1 {
		t.Fatalf("записей аудита = %d", len(repo.entries))
	}
	audit := string(repo.entries[0].After)
	for _, want := range []string{`"success":true`, `"images":2`} {
		if !strings.Contains(audit, want) {
			t.Fatalf("в аудите нет %s: %s", want, audit)
		}
	}
}

func TestGenerateTaskSolutionWithoutImagesSkipsStore(t *testing.T) {
	contentAdmin := &taskSolutionTestContent{}
	generator := &taskSolutionAIFake{}
	service, repo := newTaskSolutionService(contentAdmin, generator)
	store := newFakeSolutionStore()
	service.SetImageStore(store)

	if _, err := service.GenerateTaskSolution(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, taskSolutionFormFixture()); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(generator.inputs) != 1 || len(generator.inputs[0].Images) != 0 {
		t.Fatalf("вход AI = %+v", generator.inputs)
	}
	if store.getCalls != 0 {
		t.Fatalf("хранилище читалось %d раз", store.getCalls)
	}
	if strings.Contains(string(repo.entries[0].After), `"images"`) {
		t.Fatalf("в аудите без изображений есть поле images: %s", repo.entries[0].After)
	}
}

func TestGenerateTaskSolutionImageErrors(t *testing.T) {
	validKey := "tasks/" + uuid.Must(uuid.NewV7()).String() + "/" + uuid.Must(uuid.NewV7()).String() + ".png"
	drawingID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name      string
		setup     func(service *Service, contentAdmin *taskSolutionTestContent, generator *taskSolutionAIFake)
		wantField string
		wantText  string
	}{
		{
			name: "ошибка хранилища",
			setup: func(service *Service, contentAdmin *taskSolutionTestContent, _ *taskSolutionAIFake) {
				contentAdmin.contextData = &content.TaskSolutionContext{
					AnswerKind: "extended", StatementMD: "[рисунок 1]",
					Images: []content.TaskSolutionImage{taskSolutionMediaImage(1, validKey)},
				}
				store := newFakeSolutionStore()
				store.getErr = errors.New("storage unavailable")
				service.SetImageStore(store)
			},
			wantField: "statement_md",
			wantText:  "прочитать",
		},
		{
			name: "файл не найден в хранилище",
			setup: func(service *Service, contentAdmin *taskSolutionTestContent, _ *taskSolutionAIFake) {
				contentAdmin.contextData = &content.TaskSolutionContext{
					AnswerKind: "extended", StatementMD: "[рисунок 1]",
					Images: []content.TaskSolutionImage{taskSolutionMediaImage(1, validKey)},
				}
				service.SetImageStore(newFakeSolutionStore())
			},
			wantField: "statement_md",
			wantText:  "прочитать",
		},
		{
			name: "неподдерживаемый формат",
			setup: func(service *Service, contentAdmin *taskSolutionTestContent, _ *taskSolutionAIFake) {
				contentAdmin.contextData = &content.TaskSolutionContext{
					AnswerKind: "extended", StatementMD: "[рисунок 1]",
					Images: []content.TaskSolutionImage{taskSolutionMediaImage(1, validKey)},
				}
				store := newFakeSolutionStore()
				store.objects[validKey] = []byte("<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>")
				service.SetImageStore(store)
			},
			wantField: "statement_md",
			wantText:  "формат",
		},
		{
			name: "слишком большой файл",
			setup: func(service *Service, contentAdmin *taskSolutionTestContent, _ *taskSolutionAIFake) {
				contentAdmin.contextData = &content.TaskSolutionContext{
					AnswerKind: "extended", StatementMD: "[рисунок 1]",
					Images: []content.TaskSolutionImage{taskSolutionMediaImage(1, validKey)},
				}
				store := newFakeSolutionStore()
				store.objects[validKey] = makeSolutionPNG(int(storage.MaxImageBytes))
				service.SetImageStore(store)
			},
			wantField: "statement_md",
			wantText:  "5 МиБ",
		},
		{
			name: "рисунок не найден",
			setup: func(service *Service, contentAdmin *taskSolutionTestContent, _ *taskSolutionAIFake) {
				contentAdmin.contextData = &content.TaskSolutionContext{
					AnswerKind: "extended", Options: []string{"[рисунок 1]"},
					Images: []content.TaskSolutionImage{
						taskSolutionDrawingImage(1, drawingID, "вариант ответа 1"),
					},
				}
				service.SetDrawingLibrary(newIllustrationLibraryFake())
				service.SetSVGRasterizer(&fakeSolutionRasterizer{png: makeSolutionPNG(1)})
			},
			wantField: "options",
			wantText:  "не найден",
		},
		{
			name: "ошибка растеризации",
			setup: func(service *Service, contentAdmin *taskSolutionTestContent, _ *taskSolutionAIFake) {
				contentAdmin.contextData = &content.TaskSolutionContext{
					AnswerKind: "extended", Options: []string{"[рисунок 1]"},
					Images: []content.TaskSolutionImage{
						taskSolutionDrawingImage(1, drawingID, "вариант ответа 1"),
					},
				}
				library := newIllustrationLibraryFake()
				library.svgContents[drawingID] = []byte("<svg/>")
				service.SetDrawingLibrary(library)
				service.SetSVGRasterizer(&fakeSolutionRasterizer{err: errors.New("chromium crashed")})
			},
			wantField: "options",
			wantText:  "растеризовать",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			contentAdmin := &taskSolutionTestContent{}
			generator := &taskSolutionAIFake{}
			service, repo := newTaskSolutionService(contentAdmin, generator)
			tt.setup(service, contentAdmin, generator)

			_, err := service.GenerateTaskSolution(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, taskSolutionImageFixture())
			var validation *content.ValidationError
			if !errors.As(err, &validation) || validation.Field != tt.wantField {
				t.Fatalf("ошибка = %v, ожидалось ValidationError поля %s", err, tt.wantField)
			}
			if !strings.Contains(err.Error(), tt.wantText) {
				t.Fatalf("ошибка %q не содержит %q", err.Error(), tt.wantText)
			}
			if len(generator.inputs) != 0 {
				t.Fatalf("AI не должен вызываться: %+v", generator.inputs)
			}
			if len(repo.entries) != 1 || !strings.Contains(string(repo.entries[0].After), `"success":false`) {
				t.Fatalf("аудит = %+v", repo.entries)
			}
		})
	}
}

func TestGenerateTaskSolutionTotalImageSizeLimit(t *testing.T) {
	contentAdmin := &taskSolutionTestContent{}
	store := newFakeSolutionStore()
	images := make([]content.TaskSolutionImage, 0, 3)
	for index := 0; index < 3; index++ {
		key := "tasks/" + uuid.Must(uuid.NewV7()).String() + "/" + uuid.Must(uuid.NewV7()).String() + ".png"
		store.objects[key] = makeSolutionPNG(4 << 20)
		images = append(images, taskSolutionMediaImage(index+1, key))
	}
	contentAdmin.contextData = &content.TaskSolutionContext{
		AnswerKind: "extended", StatementMD: "[рисунок 1] [рисунок 2] [рисунок 3]",
		Images: images,
	}
	generator := &taskSolutionAIFake{}
	service, _ := newTaskSolutionService(contentAdmin, generator)
	service.SetImageStore(store)

	_, err := service.GenerateTaskSolution(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, taskSolutionImageFixture())
	var validation *content.ValidationError
	if !errors.As(err, &validation) || validation.Field != "statement_md" {
		t.Fatalf("ошибка = %v, ожидалось ValidationError statement_md", err)
	}
	if !strings.Contains(err.Error(), "10 МиБ") {
		t.Fatalf("ошибка = %v", err)
	}
	if len(generator.inputs) != 0 {
		t.Fatal("AI не должен вызываться при превышении лимита")
	}
}

func TestGenerateTaskSolutionRejectsUnsupportedModel(t *testing.T) {
	contentAdmin := &taskSolutionTestContent{}
	generator := &taskSolutionAIFake{errs: []error{ai.ErrImagesUnsupported}}
	service, repo := newTaskSolutionService(contentAdmin, generator)

	_, err := service.GenerateTaskSolution(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, taskSolutionFormFixture())
	if !errors.Is(err, ai.ErrImagesUnsupported) {
		t.Fatalf("ошибка = %v, ожидалась ErrImagesUnsupported", err)
	}
	if len(generator.inputs) != 1 {
		t.Fatalf("вызовов AI = %d", len(generator.inputs))
	}
	if len(repo.entries) != 1 || !strings.Contains(string(repo.entries[0].After), `"success":false`) {
		t.Fatalf("аудит = %+v", repo.entries)
	}
}
