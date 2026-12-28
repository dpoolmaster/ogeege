package fipi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
)

type fakePipelineStore struct {
	job          *content.ImportJob
	items        map[uuid.UUID]*content.ImportQueueItem
	order        []uuid.UUID
	tasksByHash  map[string]*content.Task
	external     []*content.ExternalTask
	matches      []*content.ExternalTaskMatch
	processed    []content.ImportItemStatus
	saved        []content.ImportItemStatus
	ensured      []content.KimTopic
	paused       bool
	completed    bool
	limitReached bool
}

func newFakePipelineStore(job *content.ImportJob) *fakePipelineStore {
	return &fakePipelineStore{
		job:         job,
		items:       make(map[uuid.UUID]*content.ImportQueueItem),
		tasksByHash: make(map[string]*content.Task),
	}
}

func (s *fakePipelineStore) GetImportJob(context.Context, uuid.UUID) (*content.ImportJob, error) {
	return s.job, nil
}

func (s *fakePipelineStore) SaveImportJob(_ context.Context, job *content.ImportJob) error {
	s.job = job
	return nil
}

func (s *fakePipelineStore) SetImportJobStatus(_ context.Context, _ uuid.UUID, status content.ImportJobStatus, _ string) error {
	s.job.Status = status
	if status == content.ImportJobCompleted {
		s.completed = true
	}
	return nil
}

func (s *fakePipelineStore) NextImportBatch(_ context.Context, _ uuid.UUID, limit int) ([]content.ImportQueueItem, error) {
	var result []content.ImportQueueItem
	for _, id := range s.order {
		item := s.items[id]
		if item.Status != content.ImportItemPending && item.Status != content.ImportItemMapped {
			continue
		}
		result = append(result, *item)
		if len(result) >= limit {
			break
		}
	}

	return result, nil
}

func (s *fakePipelineStore) AddImportItems(_ context.Context, _ uuid.UUID, items []content.ImportQueueItem) ([]content.ImportQueueItem, error) {
	created := make([]content.ImportQueueItem, 0, len(items))
	for index := range items {
		id := uuid.Must(uuid.NewV7())
		items[index].ID = id
		s.items[id] = &items[index]
		s.order = append(s.order, id)
		created = append(created, items[index])
	}

	return created, nil
}

func (s *fakePipelineStore) SaveImportItem(_ context.Context, item *content.ImportQueueItem, next content.ImportItemStatus) error {
	item.Status = next
	s.saved = append(s.saved, next)
	s.items[item.ID] = item
	return nil
}

func (s *fakePipelineStore) RecordProcessedItem(_ context.Context, _ *content.ImportJob, status content.ImportItemStatus) error {
	s.processed = append(s.processed, status)
	return nil
}

func (s *fakePipelineStore) DailyLimitReached(context.Context, *content.ImportJob) (bool, string) {
	if s.limitReached {
		return true, "достигнут суточный лимит заданий"
	}

	return false, ""
}

func (s *fakePipelineStore) PauseImportJobForLimit(_ context.Context, _ uuid.UUID, _ string) (*content.ImportJob, error) {
	s.paused = true
	s.job.Status = content.ImportJobPaused
	return s.job, nil
}

func (s *fakePipelineStore) MaterializeImportItem(_ context.Context, itemID uuid.UUID, _ *uuid.UUID) (*content.Task, error) {
	item := s.items[itemID]
	if item.TaskID != nil {
		return &content.Task{ID: *item.TaskID}, nil
	}
	taskID := uuid.Must(uuid.NewV7())
	item.TaskID = &taskID
	item.Status = content.ImportItemImported
	return &content.Task{ID: taskID}, nil
}

func (s *fakePipelineStore) FindDuplicateTask(_ context.Context, _ uuid.UUID, statementMD string, options []content.ImportOption) (*content.Task, error) {
	return s.tasksByHash[string(content.ImportContentHash(statementMD, options))], nil
}

func (s *fakePipelineStore) UpsertExternalTask(_ context.Context, task *content.ExternalTask) (*content.ExternalTask, error) {
	if task.ID == uuid.Nil {
		task.ID = uuid.Must(uuid.NewV7())
	}
	s.external = append(s.external, task)
	return task, nil
}

func (s *fakePipelineStore) CreateExternalMatch(_ context.Context, match *content.ExternalTaskMatch) (*content.ExternalTaskMatch, error) {
	if match.ID == uuid.Nil {
		match.ID = uuid.Must(uuid.NewV7())
	}
	s.matches = append(s.matches, match)
	return match, nil
}

func (s *fakePipelineStore) EnsureKimTopic(_ context.Context, kimNumberID, topicID uuid.UUID, weight float64) error {
	s.ensured = append(s.ensured, content.KimTopic{KimNumberID: kimNumberID, TopicID: topicID, Weight: weight})
	return nil
}

func (s *fakePipelineStore) AcceptedExternalAnswer(context.Context, uuid.UUID) (string, bool, error) {
	return "", false, nil
}

type fakeLister struct {
	entries []ListEntry
	calls   int
}

func (l *fakeLister) List(context.Context, *content.ImportJob) ([]ListEntry, bool, error) {
	l.calls++
	if l.calls > 1 {
		return nil, true, nil
	}

	return l.entries, false, nil
}

type fakeFetcher struct {
	tasks map[string]*ParsedTask
	err   error
}

func (f *fakeFetcher) Fetch(_ context.Context, rawURL string) (*ParsedTask, error) {
	if f.err != nil {
		return nil, f.err
	}
	task, ok := f.tasks[rawURL]
	if !ok {
		return nil, ErrUnavailable
	}

	return task, nil
}

type fakeImagePersister struct {
	sourceURL string
	stored    []content.ImportImage
	calls     int
}

func (p *fakeImagePersister) Persist(_ context.Context, sourceURL string, images []content.ImportImage) ([]content.ImportImage, error) {
	p.calls++
	p.sourceURL = sourceURL
	p.stored = make([]content.ImportImage, len(images))
	for index, image := range images {
		p.stored[index] = content.ImportImage{URL: "/media/tasks/stored/" + image.URL, Alt: image.Alt}
	}

	return p.stored, nil
}

type fakeResolver struct {
	number int
	found  bool
	calls  int
}

func (r *fakeResolver) Resolve(context.Context, string, []string) (int, bool, error) {
	r.calls++

	return r.number, r.found, nil
}

type pipelineFixture struct {
	store     *fakePipelineStore
	ai        *fakeSuggester
	source    *fakeSource
	resolver  *fakeResolver
	fetcher   *fakeFetcher
	pipeline  *Pipeline
	url       string
	catalog   *fakeCatalog
	yearID    uuid.UUID
	topicID   uuid.UUID
	kimID     uuid.UUID
	elementID uuid.UUID
}

func newPipelineFixture(t *testing.T, answerType string, verdicts map[string]Verdict, answers []string, degraded bool) *pipelineFixture {
	t.Helper()
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	taskURL := "https://ege.fipi.ru/bank/task.html?guid=AC437B34557F88EA4115D2F374B0A07B"

	job := &content.ImportJob{
		ID:         uuid.Must(uuid.NewV7()),
		Kind:       content.ImportKindFipiScan,
		ExamYearID: yearID,
		Status:     content.ImportJobRunning,
		Settings:   content.ImportJobSettings{PageSize: 10, MaxAttempts: 3},
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	store := newFakePipelineStore(job)

	elementID := uuid.Must(uuid.NewV7())
	kimAnswerType := content.AnswerTypeShort
	if answerType == string(content.AnswerTypeExtended) {
		kimAnswerType = content.AnswerTypeExtended
	}
	catalog := &fakeCatalog{
		year: &content.ExamYear{ID: yearID, ExamID: examID},
		elements: map[string]*content.KesElement{
			"1.1": {ID: elementID, Code: "1.1", Title: "Тема 1", TopicID: &topicID},
		},
		links: []content.KimTopic{{KimNumberID: kimID, TopicID: topicID}},
		kims:  map[uuid.UUID]*content.KimNumber{kimID: {ID: kimID, ExamYearID: yearID, Number: 1, Part: 1, AnswerType: kimAnswerType, MaxPrimaryScore: 2}},
	}

	lister := &fakeLister{entries: []ListEntry{{
		GUID: "AC437B34557F88EA4115D2F374B0A07B", ExternalID: "AC437B34557F88EA4115D2F374B0A07B",
		URL: taskURL, Number: 1, KESCodes: []string{"1.1"}, AnswerType: answerType,
	}}}
	fetcher := &fakeFetcher{tasks: map[string]*ParsedTask{
		taskURL: {
			GUID: "AC437B34557F88EA4115D2F374B0A07B", ExternalID: "AC437B34557F88EA4115D2F374B0A07B",
			URL: taskURL, Number: 1, KESCodes: []string{"1.1"}, AnswerType: answerType,
			Difficulty: content.DifficultyEasy, StatementMD: "2+2",
			Options: []content.ImportOption{{Label: "1", ContentMD: "4"}, {Label: "2", ContentMD: "5"}},
		},
	}}
	source := &fakeSource{verdicts: verdicts}
	ai := &fakeSuggester{answers: answers, degraded: degraded}
	strategy := NewStrategy(source, ai, 3)
	resolver := &fakeResolver{}

	pipeline := NewPipeline(PipelineOptions{
		Store:     store,
		Lister:    lister,
		Fetcher:   fetcher,
		Matcher:   NewMatcher(catalog),
		Strategy:  strategy,
		Source:    source,
		Positions: resolver,
	})

	return &pipelineFixture{
		store: store, ai: ai, source: source, resolver: resolver, fetcher: fetcher, pipeline: pipeline, url: taskURL,
		catalog: catalog, yearID: yearID, topicID: topicID, kimID: kimID, elementID: elementID,
	}
}

func (f *pipelineFixture) onlyItem(t *testing.T) *content.ImportQueueItem {
	t.Helper()
	if len(f.store.order) != 1 {
		t.Fatalf("элементов = %d, ожидался 1", len(f.store.order))
	}

	return f.store.items[f.store.order[0]]
}

func TestPipelineSuccess(t *testing.T) {
	fixture := newPipelineFixture(t, "short", map[string]Verdict{"4": VerdictCorrect}, []string{"4"}, false)

	if err := fixture.pipeline.Run(context.Background(), fixture.store.job.ID); err != nil {
		t.Fatalf("запустить конвейер: %v", err)
	}

	item := fixture.onlyItem(t)
	if item.Status != content.ImportItemImported {
		t.Fatalf("статус элемента = %s, ожидался imported", item.Status)
	}
	if item.TaskID == nil {
		t.Fatal("задание не материализовано")
	}
	if !fixture.store.completed {
		t.Fatal("работа не завершена")
	}
	if len(fixture.store.processed) != 1 || fixture.store.processed[0] != content.ImportItemVerified {
		t.Fatalf("обработанные статусы = %v", fixture.store.processed)
	}
	// Элемент должен пройти допустимую цепочку pending → parsed → mapped.
	assertSavedSequence(t, fixture.store.saved, content.ImportItemParsed, content.ImportItemMapped)
}

func TestPipelineStoresImagesAndRewritesStatement(t *testing.T) {
	fixture := newPipelineFixture(t, "short", map[string]Verdict{"4": VerdictCorrect}, []string{"4"}, false)
	imageURL := "https://oge.fipi.ru/docs/DE0E/questions/a.png"
	fixture.fetcher.tasks[fixture.url].StatementMD = "![](https://oge.fipi.ru/docs/DE0E/questions/a.png) 2+2"
	fixture.fetcher.tasks[fixture.url].Images = []content.ImportImage{{URL: imageURL, Alt: "Схема"}}
	persister := &fakeImagePersister{}
	fixture.pipeline.images = persister

	if err := fixture.pipeline.Run(context.Background(), fixture.store.job.ID); err != nil {
		t.Fatalf("запустить конвейер: %v", err)
	}

	item := fixture.onlyItem(t)
	if item.Status != content.ImportItemImported {
		t.Fatalf("статус элемента = %s, ожидался imported", item.Status)
	}
	if persister.calls != 1 || persister.sourceURL != fixture.url {
		t.Fatalf("вызовов сохранения = %d, источник = %q", persister.calls, persister.sourceURL)
	}
	if item.StatementMD != "![](/media/tasks/stored/"+imageURL+") 2+2" {
		t.Fatalf("условие = %q", item.StatementMD)
	}
	if len(item.Images) != 1 || item.Images[0].URL != "/media/tasks/stored/"+imageURL {
		t.Fatalf("изображения = %+v", item.Images)
	}
}

// assertSavedSequence проверяет, что статусы сохранены в указанном порядке.
func assertSavedSequence(t *testing.T, saved []content.ImportItemStatus, want ...content.ImportItemStatus) {
	t.Helper()
	index := 0
	for _, status := range saved {
		if index < len(want) && status == want[index] {
			index++
		}
	}
	if index != len(want) {
		t.Fatalf("сохранённые статусы = %v, ожидалась подпоследовательность %v", saved, want)
	}
}

func TestPipelineResolvesPriorityWhenNoTopicLink(t *testing.T) {
	fixture := newPipelineFixture(t, "short", map[string]Verdict{"4": VerdictCorrect}, []string{"4"}, false)
	// Связей темы с номером КИМ нет: номер определит резолвер внешнего банка.
	fixture.catalog.links = nil
	fixture.resolver.number = 1
	fixture.resolver.found = true

	if err := fixture.pipeline.Run(context.Background(), fixture.store.job.ID); err != nil {
		t.Fatalf("запустить конвейер: %v", err)
	}

	if fixture.resolver.calls != 1 {
		t.Fatalf("вызовов резолвера = %d, ожидался 1", fixture.resolver.calls)
	}
	item := fixture.onlyItem(t)
	if item.KimNumberID == nil || *item.KimNumberID != fixture.kimID {
		t.Fatalf("номер КИМ = %v, ожидался %s", item.KimNumberID, fixture.kimID)
	}
	if item.Status != content.ImportItemImported {
		t.Fatalf("статус элемента = %s, ожидался imported", item.Status)
	}
	if len(fixture.store.ensured) != 1 {
		t.Fatalf("созданных связей = %d, ожидалась 1", len(fixture.store.ensured))
	}
	link := fixture.store.ensured[0]
	if link.KimNumberID != fixture.kimID || link.TopicID != fixture.topicID || link.Weight != 1 {
		t.Fatalf("связь = %+v", link)
	}
}

func TestPipelineReportsBankSearchMiss(t *testing.T) {
	fixture := newPipelineFixture(t, "short", map[string]Verdict{"4": VerdictCorrect}, []string{"4"}, false)
	fixture.catalog.links = nil
	fixture.resolver.number = 0
	fixture.resolver.found = false

	if err := fixture.pipeline.Run(context.Background(), fixture.store.job.ID); err != nil {
		t.Fatalf("запустить конвейер: %v", err)
	}

	if fixture.resolver.calls != 1 {
		t.Fatalf("вызовов резолвера = %d, ожидался 1", fixture.resolver.calls)
	}
	item := fixture.onlyItem(t)
	if item.Status != content.ImportItemNeedsReview {
		t.Fatalf("статус элемента = %s, ожидался needs_review", item.Status)
	}
	if !strings.Contains(item.ReviewReason, "банк решений не определил номер задания") {
		t.Fatalf("причина = %q, ожидалось упоминание банка решений", item.ReviewReason)
	}
}

func TestPipelineDuplicateSkipsAI(t *testing.T) {
	fixture := newPipelineFixture(t, "short", map[string]Verdict{"4": VerdictCorrect}, []string{"4"}, false)
	options := []content.ImportOption{{Label: "1", ContentMD: "4"}, {Label: "2", ContentMD: "5"}}
	fixture.store.tasksByHash[string(content.ImportContentHash("2+2", options))] = &content.Task{ID: uuid.Must(uuid.NewV7())}

	if err := fixture.pipeline.Run(context.Background(), fixture.store.job.ID); err != nil {
		t.Fatalf("запустить конвейер: %v", err)
	}

	item := fixture.onlyItem(t)
	if item.Status != content.ImportItemDuplicate {
		t.Fatalf("статус элемента = %s, ожидался duplicate", item.Status)
	}
	if fixture.ai.calls != 0 || fixture.source.calls != 0 {
		t.Fatalf("для дубликата не должно быть вызовов AI (%d) и источника (%d)", fixture.ai.calls, fixture.source.calls)
	}
}

func TestPipelineUnconfirmedAnswerNeedsReview(t *testing.T) {
	fixture := newPipelineFixture(t, "short", map[string]Verdict{}, []string{"5"}, false)

	if err := fixture.pipeline.Run(context.Background(), fixture.store.job.ID); err != nil {
		t.Fatalf("запустить конвейер: %v", err)
	}

	item := fixture.onlyItem(t)
	if item.Status != content.ImportItemNeedsReview {
		t.Fatalf("статус элемента = %s, ожидался needs_review", item.Status)
	}
	if item.ReviewReason == "" {
		t.Fatal("не указана причина ручной проверки")
	}
}

func TestPipelinePausesAndResumes(t *testing.T) {
	fixture := newPipelineFixture(t, "short", map[string]Verdict{"4": VerdictCorrect}, []string{"4"}, true)

	if err := fixture.pipeline.Run(context.Background(), fixture.store.job.ID); err != nil {
		t.Fatalf("запустить конвейер: %v", err)
	}
	if !fixture.store.paused {
		t.Fatal("работа не поставлена на паузу")
	}
	item := fixture.onlyItem(t)
	if item.Status != content.ImportItemMapped {
		t.Fatalf("статус элемента после паузы = %s, ожидался mapped", item.Status)
	}

	fixture.ai.degraded = false
	fixture.store.job.Status = content.ImportJobRunning
	if err := fixture.pipeline.Run(context.Background(), fixture.store.job.ID); err != nil {
		t.Fatalf("возобновить конвейер: %v", err)
	}
	if fixture.onlyItem(t).Status != content.ImportItemImported {
		t.Fatalf("элемент не импортирован после возобновления: %s", fixture.onlyItem(t).Status)
	}
}

func TestPipelinePausesOnDailyLimit(t *testing.T) {
	fixture := newPipelineFixture(t, "short", map[string]Verdict{"4": VerdictCorrect}, []string{"4"}, false)
	fixture.store.limitReached = true

	if err := fixture.pipeline.Run(context.Background(), fixture.store.job.ID); err != nil {
		t.Fatalf("запустить конвейер: %v", err)
	}
	if !fixture.store.paused {
		t.Fatal("работа не поставлена на паузу при суточном пределе")
	}
	if len(fixture.store.order) != 0 {
		t.Fatal("элементы не должны обрабатываться при достигнутом пределе")
	}
}

func TestPipelineExtendedMaterializesWithoutAI(t *testing.T) {
	fixture := newPipelineFixture(t, "extended", nil, nil, false)

	if err := fixture.pipeline.Run(context.Background(), fixture.store.job.ID); err != nil {
		t.Fatalf("запустить конвейер: %v", err)
	}
	if fixture.ai.calls != 0 || fixture.source.calls != 0 {
		t.Fatal("часть 2 не должна проверяться через AI и источник")
	}
	if fixture.onlyItem(t).Status != content.ImportItemImported {
		t.Fatalf("статус = %s, ожидался imported", fixture.onlyItem(t).Status)
	}
}

func TestBankBaseURL(t *testing.T) {
	tests := []struct {
		name string
		bank content.ImportBank
		want string
	}{
		{name: "егэ по умолчанию", bank: "", want: "https://ege.fipi.ru"},
		{name: "егэ явно", bank: content.ImportBankEGE, want: "https://ege.fipi.ru"},
		{name: "огэ", bank: content.ImportBankOGE, want: "https://oge.fipi.ru"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BankBaseURL(tt.bank, "https://ege.fipi.ru", "https://oge.fipi.ru")
			if got != tt.want {
				t.Fatalf("BankBaseURL(%q) = %q, ожидалось %q", tt.bank, got, tt.want)
			}
		})
	}
}

func TestListURL(t *testing.T) {
	tests := []struct {
		name     string
		settings content.ImportJobSettings
		cursor   content.ImportCursor
		want     string
	}{
		{
			name:     "адрес по умолчанию",
			settings: content.ImportJobSettings{ProjectGUID: "DE0E276E497AB3784C3FC4CC20248DC0", PageSize: 50},
			cursor:   content.ImportCursor{Page: 2},
			want:     "https://oge.fipi.ru/bank/questions.php?page=2&pagesize=50&proj=DE0E276E497AB3784C3FC4CC20248DC0&search=1",
		},
		{
			name: "шаблон ссылки",
			settings: content.ImportJobSettings{
				ProjectGUID: "ABC",
				ListURL:     "https://example.invalid/list?proj={project}&page={page}&kes={kes}",
				KesCodes:    []string{"1.1", "1.2"},
			},
			cursor: content.ImportCursor{Page: 0},
			want:   "https://example.invalid/list?kes=1.1%2C1.2&page=0&proj=ABC&search=1",
		},
		{
			name: "готовая ссылка банка подменяет страницу",
			settings: content.ImportJobSettings{
				ProjectGUID: "DE0E276E497AB3784C3FC4CC20248DC0",
				ListURL:     "https://oge.fipi.ru/bank/questions.php?proj=DE0E276E497AB3784C3FC4CC20248DC0&page=3",
				PageSize:    50,
			},
			cursor: content.ImportCursor{Page: 0},
			want:   "https://oge.fipi.ru/bank/questions.php?page=0&pagesize=50&proj=DE0E276E497AB3784C3FC4CC20248DC0&search=1",
		},
		{
			name: "размер страницы ограничен возможностями банка",
			settings: content.ImportJobSettings{
				ProjectGUID: "DE0E276E497AB3784C3FC4CC20248DC0",
				ListURL:     "https://oge.fipi.ru/bank/questions.php?proj={project}&page={page}",
				PageSize:    200,
			},
			cursor: content.ImportCursor{Page: 5},
			want:   "https://oge.fipi.ru/bank/questions.php?page=5&pagesize=100&proj=DE0E276E497AB3784C3FC4CC20248DC0&search=1",
		},
		{
			name: "режим списка задаётся явно поверх ссылки с поиском",
			settings: content.ImportJobSettings{
				ProjectGUID: "DE0E276E497AB3784C3FC4CC20248DC0",
				ListURL:     "https://oge.fipi.ru/bank/questions.php?proj={project}&page={page}&search=0",
				PageSize:    50,
			},
			cursor: content.ImportCursor{Page: 1},
			want:   "https://oge.fipi.ru/bank/questions.php?page=1&pagesize=50&proj=DE0E276E497AB3784C3FC4CC20248DC0&search=1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			job := &content.ImportJob{Settings: tt.settings, Cursor: tt.cursor}
			if got := listURL("https://oge.fipi.ru", job); got != tt.want {
				t.Fatalf("listURL = %q, ожидалось %q", got, tt.want)
			}
		})
	}
}

func TestHTTPListerIgnoresSavedSessionSearch(t *testing.T) {
	fixture, err := os.ReadFile("testdata/bank_questions.html")
	if err != nil {
		t.Fatalf("прочитать фикстуру: %v", err)
	}
	fullList := strings.Replace(string(fixture), "setQCount(2, 1, 10)", "setQCount(3884, 1, 50)", 1)
	if fullList == string(fixture) {
		t.Fatal("в фикстуре не найден счётчик заданий")
	}

	const filteredList = `<div id="q45B944" class="qblock">
  <form><input type="hidden" name="guid" value="00048BBEB81FA06F4CD9D713B8A500DE"></form>
  <div class="cell_0"><p>Задание.</p></div>
</div>
<div id="i45B944">
  <div class="task-info-content"><table><tbody>
    <tr><td class="param-name">КЭС:</td><td>7 Геометрия</td></tr>
    <tr><td class="param-name">Тип ответа:</td><td>Краткий ответ</td></tr>
  </tbody></table></div>
  <div class="id-text">Номер: <span>45B944</span></div>
</div>
<script>window.parent.setQCount(1, 1, 50);</script>`

	var (
		mu      sync.Mutex
		session = make(map[string]string)
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bank/questions.php" {
			http.NotFound(w, r)
			return
		}
		sessionID := ""
		if cookie, err := r.Cookie("PHPSESSID"); err == nil {
			sessionID = cookie.Value
		}
		if sessionID == "" {
			sessionID = "test-session"
			http.SetCookie(w, &http.Cookie{Name: "PHPSESSID", Value: sessionID, Path: "/"})
		}
		if r.Method == http.MethodPost {
			if err := r.ParseForm(); err != nil {
				t.Errorf("разобрать форму: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if r.PostForm.Get("search") == "1" {
				mu.Lock()
				session[sessionID] = r.PostForm.Get("qid")
				mu.Unlock()
			}
			_, _ = w.Write([]byte(fullList))
			return
		}
		mu.Lock()
		savedQID := session[sessionID]
		mu.Unlock()
		if r.URL.Query().Get("search") == "1" || savedQID == "" {
			_, _ = w.Write([]byte(fullList))
			return
		}
		_, _ = w.Write([]byte(filteredList))
	}))
	defer server.Close()

	client := NewClient(Options{
		BaseURL:     server.URL,
		MaxAttempts: 1,
		Sleep:       func(context.Context, time.Duration) error { return nil },
	})
	fetcher := NewHTTPFetcher(client, server.URL)
	taskURL := server.URL + "/bank/questions.php?proj=DE0E276E497AB3784C3FC4CC20248DC0&qid=45B944"
	if _, err := fetcher.Fetch(context.Background(), taskURL); err != nil {
		t.Fatalf("загрузить задание: %v", err)
	}
	mu.Lock()
	savedQID := session["test-session"]
	mu.Unlock()
	if savedQID != "45B944" {
		t.Fatalf("в сессии сохранён qid %q, ожидался 45B944", savedQID)
	}

	lister := NewHTTPLister(client, server.URL)
	job := &content.ImportJob{
		Settings: content.ImportJobSettings{
			ProjectGUID: "DE0E276E497AB3784C3FC4CC20248DC0",
			PageSize:    50,
		},
		Cursor: content.ImportCursor{Page: 6},
	}
	entries, exhausted, err := lister.List(context.Background(), job)
	if err != nil {
		t.Fatalf("получить следующую страницу списка: %v", err)
	}
	if exhausted {
		t.Fatal("источник преждевременно признан исчерпанным")
	}
	if len(entries) != 2 {
		t.Fatalf("записей = %d, ожидалось 2", len(entries))
	}
}

func TestFillBatchStopsAtPageTo(t *testing.T) {
	job := &content.ImportJob{
		ID:       uuid.Must(uuid.NewV7()),
		Status:   content.ImportJobRunning,
		Settings: content.ImportJobSettings{PageTo: 2, PageSize: 50},
		Cursor:   content.ImportCursor{Page: 2},
	}
	store := newFakePipelineStore(job)
	lister := &fakeLister{}
	pipeline := NewPipeline(PipelineOptions{Store: store, Lister: lister})

	done, err := pipeline.fillBatch(context.Background(), job)
	if err != nil {
		t.Fatalf("fillBatch: %v", err)
	}
	if !done {
		t.Fatal("ожидалось завершение работы по верхней границе страниц")
	}
	if lister.calls != 0 {
		t.Fatalf("список запрашивался %d раз, ожидалось 0", lister.calls)
	}
	if store.job.Status != content.ImportJobCompleted {
		t.Fatalf("статус = %s, ожидался completed", store.job.Status)
	}
}

func TestFillBatchAdvancesWithinPageRange(t *testing.T) {
	job := &content.ImportJob{
		ID:       uuid.Must(uuid.NewV7()),
		Status:   content.ImportJobRunning,
		Settings: content.ImportJobSettings{PageFrom: 3, PageTo: 3, PageSize: 50},
		Cursor:   content.ImportCursor{Page: 2},
	}
	store := newFakePipelineStore(job)
	lister := &fakeLister{entries: []ListEntry{{
		GUID: "AC437B34557F88EA4115D2F374B0A07B", ExternalID: "AC437B34557F88EA4115D2F374B0A07B",
		URL: "https://example.invalid/task", AnswerType: "short",
	}}}
	pipeline := NewPipeline(PipelineOptions{Store: store, Lister: lister})

	done, err := pipeline.fillBatch(context.Background(), job)
	if err != nil {
		t.Fatalf("fillBatch: %v", err)
	}
	if done {
		t.Fatal("работа не должна завершаться до обработки страницы")
	}
	if job.Cursor.Page != 3 {
		t.Fatalf("курсор = %d, ожидалось 3", job.Cursor.Page)
	}
	if job.Total != 1 {
		t.Fatalf("всего элементов = %d, ожидался 1", job.Total)
	}
}

func TestPipelineIncompatibleAnswerTypeNeedsReview(t *testing.T) {
	fixture := newPipelineFixture(t, "extended", nil, nil, false)
	fixture.catalog.kims[fixture.kimID].AnswerType = content.AnswerTypeShort

	if err := fixture.pipeline.Run(context.Background(), fixture.store.job.ID); err != nil {
		t.Fatalf("запустить конвейер: %v", err)
	}

	item := fixture.onlyItem(t)
	if item.Status != content.ImportItemNeedsReview {
		t.Fatalf("статус элемента = %s, ожидался needs_review", item.Status)
	}
	for _, part := range []string{"нет совместимого", "extended", "short"} {
		if !strings.Contains(item.ReviewReason, part) {
			t.Fatalf("причина = %q, ожидалось упоминание %q", item.ReviewReason, part)
		}
	}
	if item.TaskID != nil {
		t.Fatal("при конфликте типов задание не должно создаваться")
	}
	if item.KimNumberID != nil {
		t.Fatalf("номер КИМ = %v, при конфликте типов не должен подставляться", item.KimNumberID)
	}
	if fixture.ai.calls != 0 || fixture.source.calls != 0 {
		t.Fatalf("при конфликте типов не должно быть вызовов AI (%d) и источника (%d)", fixture.ai.calls, fixture.source.calls)
	}
	if len(fixture.store.ensured) != 0 {
		t.Fatalf("при конфликте типов связи КИМ создаваться не должны: %+v", fixture.store.ensured)
	}
}

func TestPipelineFallbackIncompatibleKimTypeNeedsReview(t *testing.T) {
	fixture := newPipelineFixture(t, "extended", nil, nil, false)
	fixture.catalog.links = nil
	fixture.catalog.kims[fixture.kimID].AnswerType = content.AnswerTypeShort
	fixture.resolver.number = 1
	fixture.resolver.found = true

	if err := fixture.pipeline.Run(context.Background(), fixture.store.job.ID); err != nil {
		t.Fatalf("запустить конвейер: %v", err)
	}

	if fixture.resolver.calls != 1 {
		t.Fatalf("вызовов резолвера = %d, ожидался 1", fixture.resolver.calls)
	}
	item := fixture.onlyItem(t)
	if item.Status != content.ImportItemNeedsReview {
		t.Fatalf("статус элемента = %s, ожидался needs_review", item.Status)
	}
	if !strings.Contains(item.ReviewReason, "несовместим") {
		t.Fatalf("причина = %q, ожидалось упоминание несовместимости", item.ReviewReason)
	}
	if item.TaskID != nil {
		t.Fatal("при несовместимом номере из банка решений задание не должно создаваться")
	}
	if len(fixture.store.ensured) != 0 {
		t.Fatalf("при несовместимом номере из банка решений связь КИМ не должна создаваться: %+v", fixture.store.ensured)
	}
	if len(fixture.store.saved) == 0 || fixture.store.saved[len(fixture.store.saved)-1] != content.ImportItemNeedsReview {
		t.Fatalf("сохранённые статусы = %v, ожидался needs_review", fixture.store.saved)
	}
}

func TestPipelineKesBindingUnblocksItem(t *testing.T) {
	fixture := newPipelineFixture(t, "extended", nil, nil, false)
	fixture.catalog.elements["1.1"].TopicID = nil

	if err := fixture.pipeline.Run(context.Background(), fixture.store.job.ID); err != nil {
		t.Fatalf("запустить конвейер: %v", err)
	}
	item := fixture.onlyItem(t)
	if item.Status != content.ImportItemNeedsReview {
		t.Fatalf("статус элемента = %s, ожидался needs_review", item.Status)
	}
	if !strings.Contains(item.ReviewReason, "не привязан к теме") {
		t.Fatalf("причина = %q", item.ReviewReason)
	}

	topicID := fixture.topicID
	fixture.catalog.elements["1.1"].TopicID = &topicID
	item.Status = content.ImportItemPending
	item.ReviewReason = ""
	fixture.store.job.Status = content.ImportJobRunning

	if err := fixture.pipeline.Run(context.Background(), fixture.store.job.ID); err != nil {
		t.Fatalf("повторно запустить конвейер: %v", err)
	}
	item = fixture.onlyItem(t)
	if item.Status != content.ImportItemImported {
		t.Fatalf("статус элемента после привязки = %s, ожидался imported", item.Status)
	}
	if item.TaskID == nil {
		t.Fatal("задание не материализовано после привязки темы")
	}
}

func TestPipelineFailsImageWithoutAlt(t *testing.T) {
	fixture := newPipelineFixture(t, "short", map[string]Verdict{"4": VerdictCorrect}, []string{"4"}, false)
	imageURL := "https://oge.fipi.ru/docs/DE0E/questions/a.png"
	fixture.fetcher.tasks[fixture.url].StatementMD = "![](" + imageURL + ") 2+2"
	fixture.fetcher.tasks[fixture.url].Images = []content.ImportImage{{URL: imageURL, Alt: ""}}
	fixture.pipeline.images = &fakeImagePersister{}

	if err := fixture.pipeline.Run(context.Background(), fixture.store.job.ID); err != nil {
		t.Fatalf("запустить конвейер: %v", err)
	}
	item := fixture.onlyItem(t)
	if item.Status != content.ImportItemFailed || !strings.Contains(item.Error, "alt") {
		t.Fatalf("элемент = %+v, ожидалась ошибка для отсутствующего alt", item)
	}
}
