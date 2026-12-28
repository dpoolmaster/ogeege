package content

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/storage"
)

type attachmentRepo struct {
	Repository
	task    *Task
	created []*TaskAttachment
}

func (r *attachmentRepo) GetTask(_ context.Context, _ db.Querier, id uuid.UUID) (*Task, error) {
	if r.task == nil || r.task.ID != id {
		return nil, ErrNotFound
	}
	return r.task, nil
}

func (r *attachmentRepo) CreateTaskAttachment(_ context.Context, _ db.Querier, attachment *TaskAttachment) error {
	copied := *attachment
	r.created = append(r.created, &copied)
	return nil
}

func TestAddTaskAttachmentValidation(t *testing.T) {
	task := &Task{ID: uuid.Must(uuid.NewV7()), StatementMD: "Условие", Difficulty: DifficultyEasy}
	key, err := storage.ImageKey(task.ID, "image/png")
	if err != nil {
		t.Fatalf("ключ изображения: %v", err)
	}

	tests := []struct {
		name    string
		input   TaskAttachmentInput
		wantErr string
	}{
		{
			name:    "единица: успешное локальное вложение",
			input:   TaskAttachmentInput{Kind: "image", StorageKey: key, Alt: "  Рисунок к условию  "},
			wantErr: "",
		},
		{
			name:    "внешний URL отклоняется",
			input:   TaskAttachmentInput{Kind: "image", StorageKey: key, URL: "https://oge.fipi.ru/docs/image.png", Alt: "Рисунок"},
			wantErr: "внешние адреса",
		},
		{
			name:    "пустой alt отклоняется",
			input:   TaskAttachmentInput{Kind: "image", StorageKey: key, Alt: "   "},
			wantErr: "описание изображения",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &attachmentRepo{task: task}
			service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())
			attachment, err := service.AddTaskAttachment(context.Background(), task.ID, tt.input)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("ошибка = %v, ожидалось %q", err, tt.wantErr)
				}
				if len(repo.created) != 0 {
					t.Fatalf("вложение создано при ошибке: %+v", repo.created)
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if attachment.URL != "/media/"+key || attachment.Alt != "Рисунок к условию" {
				t.Fatalf("вложение = %+v", attachment)
			}
			if len(repo.created) != 1 {
				t.Fatalf("создано вложений = %d", len(repo.created))
			}
		})
	}
}

type testImageStore struct {
	objects map[string][]byte
	types   map[string]string
}

func newTestImageStore() *testImageStore {
	return &testImageStore{objects: map[string][]byte{}, types: map[string]string{}}
}

func (s *testImageStore) Put(_ context.Context, key, contentType string, r io.Reader, _ int64) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	s.objects[key] = data
	s.types[key] = contentType
	return nil
}

func (s *testImageStore) Get(_ context.Context, key string) (io.ReadCloser, string, error) {
	return io.NopCloser(strings.NewReader(string(s.objects[key]))), s.types[key], nil
}

func (s *testImageStore) Delete(_ context.Context, key string) error {
	delete(s.objects, key)
	delete(s.types, key)
	return nil
}

func TestRewriteMarkdownImagesDownloadsExternal(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), []byte("image")...)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	}))
	defer server.Close()

	store := newTestImageStore()
	markdown, err := RewriteMarkdownImages(context.Background(), store, server.Client(),
		"![Схема]("+server.URL+"/img.png) и текст", "statement_md")
	if err != nil {
		t.Fatalf("переписать изображения: %v", err)
	}
	if strings.Contains(markdown, server.URL) || !strings.Contains(markdown, "![Схема](/media/tasks/") {
		t.Fatalf("markdown = %q", markdown)
	}
	if len(store.objects) != 1 {
		t.Fatalf("сохранено объектов = %d", len(store.objects))
	}
}

func TestRewriteMarkdownImagesRequiresAlt(t *testing.T) {
	store := newTestImageStore()
	_, err := RewriteMarkdownImages(context.Background(), store, nil, "![](https://example.com/a.png)", "statement_md")
	if err == nil || !strings.Contains(err.Error(), "alt") {
		t.Fatalf("ошибка = %v, ожидалось требование alt", err)
	}
	if len(store.objects) != 0 {
		t.Fatal("изображение без alt не должно сохраняться")
	}
}

func TestImportTaskExternalImageAndMissingAlt(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), []byte("image")...)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	}))
	defer server.Close()

	exam := &Exam{ID: uuid.Must(uuid.NewV7()), Code: "oge_math", Status: StatusPublished}
	year := &ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027, Status: StatusPublished}
	kim := &KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Number: 1, Part: 1, AnswerType: AnswerTypeShort, MaxPrimaryScore: 1}
	topic := &Topic{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: "numbers", Title: "Числа"}
	base := newImportTestRepo()
	base.years[year.ID] = year
	repo := &importMismatchRepo{importTestRepo: base, exam: exam, kim: kim, topic: topic}
	service := NewService(repo, nil, fakeTx{}, importFixedClock{now: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	store := newTestImageStore()
	service.SetImageStore(store)

	report, err := service.ImportTasks(context.Background(), []ImportItem{{
		ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: &topic.ID,
		Difficulty:  DifficultyEasy,
		StatementMD: "Задание с рисунком ![График](" + server.URL + "/graph.png)",
		AnswerSpec:  json.RawMessage(`{"kind":"number","accepted":["2"]}`), Source: "fipi",
	}})
	if err != nil {
		t.Fatalf("импорт с внешним изображением: %v", err)
	}
	if len(report.Created) != 1 || len(base.tasks) != 1 {
		t.Fatalf("отчёт = %+v, задания = %+v", report, base.tasks)
	}
	if strings.Contains(base.tasks[0].StatementMD, server.URL) || !strings.Contains(base.tasks[0].StatementMD, "![График](/media/tasks/") {
		t.Fatalf("условие импортированного задания = %q", base.tasks[0].StatementMD)
	}
	if len(store.objects) != 1 {
		t.Fatalf("сохранено изображений = %d", len(store.objects))
	}

	report, err = service.ImportTasks(context.Background(), []ImportItem{{
		ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: &topic.ID,
		Difficulty:  DifficultyEasy,
		StatementMD: "Задание с рисунком ![](" + server.URL + "/no-alt.png)",
		AnswerSpec:  json.RawMessage(`{"kind":"number","accepted":["3"]}`), Source: "fipi",
	}})
	if err != nil {
		t.Fatalf("импорт без alt: %v", err)
	}
	if len(report.Rejected) != 1 || !strings.Contains(report.Rejected[0].Reason, "alt") {
		t.Fatalf("отчёт без alt = %+v", report)
	}
	if len(base.tasks) != 1 {
		t.Fatalf("задание без alt создано: %+v", base.tasks)
	}
}
