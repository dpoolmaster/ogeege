package content

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type importTestRepo struct {
	Repository
	years   map[uuid.UUID]*ExamYear
	jobs    map[uuid.UUID]*ImportJob
	presets map[uuid.UUID]*ImportPreset
	items   []ImportQueueItem
	tasks   []Task
	active  *ImportJob
	updated *ImportJob
}

func newImportTestRepo() *importTestRepo {
	return &importTestRepo{
		years:   map[uuid.UUID]*ExamYear{},
		jobs:    map[uuid.UUID]*ImportJob{},
		presets: map[uuid.UUID]*ImportPreset{},
	}
}

func (r *importTestRepo) GetExamYear(_ context.Context, _ db.Querier, id uuid.UUID) (*ExamYear, error) {
	year, ok := r.years[id]
	if !ok {
		return nil, ErrNotFound
	}

	return year, nil
}

func (r *importTestRepo) GetActiveImportJob(context.Context, db.Querier) (*ImportJob, error) {
	if r.active == nil {
		return nil, ErrNotFound
	}

	return r.active, nil
}

func (r *importTestRepo) CreateImportJob(_ context.Context, _ db.Querier, job *ImportJob) error {
	r.jobs[job.ID] = job
	r.active = job

	return nil
}

func (r *importTestRepo) GetImportJob(_ context.Context, _ db.Querier, id uuid.UUID) (*ImportJob, error) {
	job, ok := r.jobs[id]
	if !ok {
		return nil, ErrNotFound
	}

	return job, nil
}

func (r *importTestRepo) UpdateImportJob(_ context.Context, _ db.Querier, job *ImportJob) error {
	r.updated = job
	r.jobs[job.ID] = job

	return nil
}

func (r *importTestRepo) AdjustImportJobCounters(_ context.Context, _ db.Querier, id uuid.UUID, delta ImportJobCounterDelta, now time.Time) error {
	job, ok := r.jobs[id]
	if !ok {
		return ErrNotFound
	}
	job.Processed = clampNonNegative(job.Processed + delta.Processed)
	job.Verified = clampNonNegative(job.Verified + delta.Verified)
	job.NeedsReview = clampNonNegative(job.NeedsReview + delta.NeedsReview)
	job.Failed = clampNonNegative(job.Failed + delta.Failed)
	job.UpdatedAt = now

	return nil
}

func (r *importTestRepo) RecordImportJobProcessed(_ context.Context, _ db.Querier, id uuid.UUID, status ImportItemStatus, day time.Time, maxItemsPerDay int, now time.Time) (*ImportJob, error) {
	job, ok := r.jobs[id]
	if !ok {
		return nil, ErrNotFound
	}
	if job.DailyDate == nil || !job.DailyDate.Equal(day) {
		job.DailyProcessed = 0
		job.DailyDate = &day
	}
	job.DailyProcessed++
	job.Processed++
	switch status {
	case ImportItemVerified:
		job.Verified++
	case ImportItemNeedsReview:
		job.NeedsReview++
	case ImportItemFailed:
		job.Failed++
	}
	if maxItemsPerDay > 0 && job.DailyProcessed >= maxItemsPerDay {
		job.LimitReached = true
	}
	job.UpdatedAt = now

	return job, nil
}

func (r *importTestRepo) MarkImportJobLimitReached(_ context.Context, _ db.Querier, id uuid.UUID, reason string, now time.Time) error {
	job, ok := r.jobs[id]
	if !ok {
		return ErrNotFound
	}
	job.LimitReached = true
	job.LastError = reason
	job.UpdatedAt = now

	return nil
}

func clampNonNegative(value int) int {
	if value < 0 {
		return 0
	}

	return value
}

func (r *importTestRepo) DeleteImportJob(_ context.Context, _ db.Querier, id uuid.UUID) error {
	if _, ok := r.jobs[id]; !ok {
		return ErrNotFound
	}
	delete(r.jobs, id)
	if r.active != nil && r.active.ID == id {
		r.active = nil
	}

	return nil
}

func (r *importTestRepo) GetImportItemByExternal(_ context.Context, _ db.Querier, examYearID uuid.UUID, source, externalID string) (*ImportQueueItem, error) {
	for index := range r.items {
		item := r.items[index]
		if item.ExamYearID == examYearID && item.Source == source && item.ExternalID == externalID {
			return &item, nil
		}
	}

	return nil, ErrNotFound
}

func (r *importTestRepo) CreateImportItems(_ context.Context, _ db.Querier, items []ImportQueueItem) error {
	r.items = append(r.items, items...)

	return nil
}

func (r *importTestRepo) GetImportItem(_ context.Context, _ db.Querier, id uuid.UUID) (*ImportQueueItem, error) {
	for index := range r.items {
		if r.items[index].ID == id {
			return &r.items[index], nil
		}
	}

	return nil, ErrNotFound
}

func (r *importTestRepo) UpdateImportItem(_ context.Context, _ db.Querier, item *ImportQueueItem) error {
	for index := range r.items {
		if r.items[index].ID == item.ID {
			r.items[index] = *item
			return nil
		}
	}

	return ErrNotFound
}

func (r *importTestRepo) GetTaskByHashInYear(_ context.Context, _ db.Querier, examYearID uuid.UUID, hash []byte) (*Task, error) {
	for index := range r.tasks {
		task := r.tasks[index]
		if task.ExamYearID == examYearID && string(task.ContentHash) == string(hash) {
			return &task, nil
		}
	}

	return nil, ErrNotFound
}

func (r *importTestRepo) GetTask(_ context.Context, _ db.Querier, id uuid.UUID) (*Task, error) {
	for index := range r.tasks {
		if r.tasks[index].ID == id {
			return &r.tasks[index], nil
		}
	}

	return nil, ErrNotFound
}

func (r *importTestRepo) DeleteTask(_ context.Context, _ db.Querier, id uuid.UUID) error {
	for index := range r.tasks {
		if r.tasks[index].ID == id {
			r.tasks = append(r.tasks[:index], r.tasks[index+1:]...)
			return nil
		}
	}

	return ErrNotFound
}

func (r *importTestRepo) ListDeleteBlockers(context.Context, db.Querier, DeleteTarget, uuid.UUID) ([]RelatedObject, error) {
	return nil, nil
}

func (r *importTestRepo) GetImportPreset(_ context.Context, _ db.Querier, examID uuid.UUID) (*ImportPreset, error) {
	preset, ok := r.presets[examID]
	if !ok {
		return nil, ErrNotFound
	}

	return preset, nil
}

func (r *importTestRepo) UpsertImportPreset(_ context.Context, _ db.Querier, preset *ImportPreset, _ time.Time) error {
	r.presets[preset.ExamID] = preset

	return nil
}

func (r *importTestRepo) SetImportJobStatus(_ context.Context, _ db.Querier, id uuid.UUID, status ImportJobStatus, lastError string, now time.Time) error {
	job, ok := r.jobs[id]
	if !ok {
		return ErrNotFound
	}
	job.Status = status
	job.LastError = lastError
	job.UpdatedAt = now

	return nil
}

type importFixedClock struct {
	now time.Time
}

func (c importFixedClock) Now() time.Time { return c.now }

type testBudget struct {
	over bool
}

func (b testBudget) OverBudget(context.Context) bool { return b.over }

func newImportTestService(repo *importTestRepo, now time.Time) *Service {
	return NewService(repo, nil, nil, importFixedClock{now: now}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestImportItemTransitions(t *testing.T) {
	tests := []struct {
		name string
		from ImportItemStatus
		to   ImportItemStatus
		want bool
	}{
		{name: "ожидание в разбор", from: ImportItemPending, to: ImportItemParsed, want: true},
		{name: "разбор в сопоставление", from: ImportItemParsed, to: ImportItemMapped, want: true},
		{name: "сопоставление в ожидание ответа", from: ImportItemMapped, to: ImportItemAwaitingAnswer, want: true},
		{name: "ожидание ответа в подтверждение", from: ImportItemAwaitingAnswer, to: ImportItemVerified, want: true},
		{name: "подтверждение в импорт", from: ImportItemVerified, to: ImportItemImported, want: true},
		{name: "повтор статуса идемпотентен", from: ImportItemVerified, to: ImportItemVerified, want: true},
		{name: "импортированный черновик можно повторить", from: ImportItemImported, to: ImportItemPending, want: true},
		{name: "нельзя из дубликата в подтверждение", from: ImportItemDuplicate, to: ImportItemVerified, want: false},
		{name: "ошибку можно повторить", from: ImportItemFailed, to: ImportItemPending, want: true},
		{name: "нельзя из ожидания сразу в импорт", from: ImportItemPending, to: ImportItemImported, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := canTransitionImportItem(tt.from, tt.to); got != tt.want {
				t.Fatalf("canTransitionImportItem(%s, %s) = %v, ожидалось %v", tt.from, tt.to, got, tt.want)
			}
		})
	}
}

func TestCreateImportJobRejectsSecondActive(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	yearID := uuid.Must(uuid.NewV7())
	repo.years[yearID] = &ExamYear{ID: yearID}
	service := newImportTestService(repo, now)

	first, err := service.CreateImportJob(context.Background(), ImportJobInput{Kind: ImportKindFipiScan, ExamYearID: yearID, Settings: ImportJobSettings{ProjectGUID: "PROJECT"}})
	if err != nil {
		t.Fatalf("создать работу: %v", err)
	}
	if first.Status != ImportJobPending {
		t.Fatalf("статус = %s, ожидался pending", first.Status)
	}
	if first.Settings.PageSize != 50 || first.Settings.Concurrency != 1 {
		t.Fatalf("настройки по умолчанию не применены: %+v", first.Settings)
	}

	_, err = service.CreateImportJob(context.Background(), ImportJobInput{Kind: ImportKindFipiScan, ExamYearID: yearID, Settings: ImportJobSettings{ProjectGUID: "PROJECT"}})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("ожидался ErrConflict, получено %v", err)
	}
}

func TestCreateImportJobValidatesKindAndYear(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	service := newImportTestService(repo, now)

	if _, err := service.CreateImportJob(context.Background(), ImportJobInput{Kind: "unknown"}); err == nil {
		t.Fatal("ожидалась ошибка неизвестного вида работы")
	}
	if _, err := service.CreateImportJob(context.Background(), ImportJobInput{Kind: ImportKindFipiScan, ExamYearID: uuid.Must(uuid.NewV7())}); err == nil {
		t.Fatal("ожидалась ошибка отсутствующего учебного года")
	}
}

func TestRecordProcessedItemDailyCounterAndLimit(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	service := newImportTestService(repo, now)
	job := &ImportJob{
		ID:        uuid.Must(uuid.NewV7()),
		Status:    ImportJobRunning,
		Settings:  ImportJobSettings{MaxItemsPerDay: 2},
		DailyDate: nil,
		UpdatedAt: now,
		CreatedAt: now,
	}
	repo.jobs[job.ID] = job

	if err := service.RecordProcessedItem(context.Background(), job, ImportItemVerified); err != nil {
		t.Fatalf("учесть элемент: %v", err)
	}
	if job.DailyProcessed != 1 || job.Verified != 1 || job.Processed != 1 {
		t.Fatalf("неверные счётчики после первого элемента: %+v", job)
	}
	if job.LimitReached {
		t.Fatal("предел достигнут преждевременно")
	}

	if err := service.RecordProcessedItem(context.Background(), job, ImportItemNeedsReview); err != nil {
		t.Fatalf("учесть элемент: %v", err)
	}
	if job.DailyProcessed != 2 || !job.LimitReached {
		t.Fatalf("предел не достигнут: %+v", job)
	}

	reached, reason := service.DailyLimitReached(context.Background(), job)
	if !reached || reason == "" {
		t.Fatalf("ожидалось достижение предела, получено reached=%v reason=%q", reached, reason)
	}
}

func TestDailyCounterResetsNextDay(t *testing.T) {
	day := time.Date(2026, time.November, 29, 0, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	service := newImportTestService(repo, day.Add(25*time.Hour))
	job := &ImportJob{
		ID:             uuid.Must(uuid.NewV7()),
		Status:         ImportJobRunning,
		Settings:       ImportJobSettings{MaxItemsPerDay: 1},
		DailyProcessed: 1,
		DailyDate:      &day,
		LimitReached:   true,
	}
	repo.jobs[job.ID] = job

	if err := service.RecordProcessedItem(context.Background(), job, ImportItemVerified); err != nil {
		t.Fatalf("учесть элемент: %v", err)
	}
	if job.DailyProcessed != 1 {
		t.Fatalf("суточный счётчик не сброшен: %d", job.DailyProcessed)
	}
	if job.DailyDate == nil || !job.DailyDate.Equal(day.Add(24*time.Hour)) {
		t.Fatalf("дата счётчика не обновлена: %v", job.DailyDate)
	}
}

func TestDailyLimitReachedByBudget(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	service := newImportTestService(repo, now)
	service.SetAIBudget(testBudget{over: true})
	day := dayStart(now)
	job := &ImportJob{Settings: ImportJobSettings{}, DailyDate: &day}

	reached, reason := service.DailyLimitReached(context.Background(), job)
	if !reached || reason == "" {
		t.Fatalf("ожидалось достижение предела бюджета, получено reached=%v reason=%q", reached, reason)
	}
}

func TestValidateImportSettingsSourceBank(t *testing.T) {
	tests := []struct {
		name string
		bank ImportBank
		want bool
	}{
		{name: "не задан", bank: "", want: true},
		{name: "егэ", bank: ImportBankEGE, want: true},
		{name: "огэ", bank: ImportBankOGE, want: true},
		{name: "неизвестный", bank: "other", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateImportSettings(withImportDefaults(ImportJobSettings{SourceBank: tt.bank, ProjectGUID: "PROJECT"}))
			if tt.want && err != nil {
				t.Fatalf("ожидалось отсутствие ошибки, получено %v", err)
			}
			if !tt.want {
				var validationErr *ValidationError
				if !errors.As(err, &validationErr) || validationErr.Field != "source_bank" {
					t.Fatalf("ожидалась ошибка поля source_bank, получено %v", err)
				}
			}
		})
	}
}

func TestCreateImportJobUsesAndSavesPreset(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	repo.years[yearID] = &ExamYear{ID: yearID, ExamID: examID}
	repo.presets[examID] = &ImportPreset{ExamID: examID, SourceBank: ImportBankOGE, ProjectGUID: "DE0E276E497AB3784C3FC4CC20248DC0"}
	service := newImportTestService(repo, now)

	job, err := service.CreateImportJob(context.Background(), ImportJobInput{
		Kind: ImportKindFipiScan, ExamYearID: yearID,
		Settings: ImportJobSettings{PageFrom: 2, PageTo: 5},
	})
	if err != nil {
		t.Fatalf("создать работу: %v", err)
	}
	if job.Settings.ProjectGUID != "DE0E276E497AB3784C3FC4CC20248DC0" {
		t.Fatalf("proj = %q, ожидалось значение из сохранённых настроек", job.Settings.ProjectGUID)
	}
	if job.Settings.SourceBank != ImportBankOGE {
		t.Fatalf("банк = %q, ожидался oge", job.Settings.SourceBank)
	}
	if job.Cursor.Page != 1 {
		t.Fatalf("курсор = %d, ожидалось 1 (страница перед начальной)", job.Cursor.Page)
	}

	repo.active = nil
	second, err := service.CreateImportJob(context.Background(), ImportJobInput{
		Kind: ImportKindFipiScan, ExamYearID: yearID,
		Settings: ImportJobSettings{ProjectGUID: "NEWPROJ", SourceBank: ImportBankEGE},
	})
	if err != nil {
		t.Fatalf("создать вторую работу: %v", err)
	}
	if repo.presets[examID].ProjectGUID != "NEWPROJ" || repo.presets[examID].SourceBank != ImportBankEGE {
		t.Fatalf("сохранённые настройки = %+v, ожидались новые значения", repo.presets[examID])
	}
	if second.Cursor.Page != 0 {
		t.Fatalf("курсор = %d, ожидалось 0", second.Cursor.Page)
	}
}

func TestEnsureImportPreset(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	examID := uuid.Must(uuid.NewV7())

	t.Run("создаёт отсутствующие настройки", func(t *testing.T) {
		repo := newImportTestRepo()
		service := newImportTestService(repo, now)

		if err := service.EnsureImportPreset(context.Background(), examID, ImportBankEGE, " PROJECT "); err != nil {
			t.Fatalf("сохранить настройки: %v", err)
		}
		preset, ok := repo.presets[examID]
		if !ok || preset.ProjectGUID != "PROJECT" || preset.SourceBank != ImportBankEGE {
			t.Fatalf("сохранённые настройки = %+v", preset)
		}
	})

	t.Run("не перезаписывает существующие настройки", func(t *testing.T) {
		repo := newImportTestRepo()
		repo.presets[examID] = &ImportPreset{ExamID: examID, SourceBank: ImportBankOGE, ProjectGUID: "OLD"}
		service := newImportTestService(repo, now)

		if err := service.EnsureImportPreset(context.Background(), examID, ImportBankEGE, "NEW"); err != nil {
			t.Fatalf("сохранить настройки: %v", err)
		}
		if repo.presets[examID].ProjectGUID != "OLD" || repo.presets[examID].SourceBank != ImportBankOGE {
			t.Fatalf("настройки перезаписаны: %+v", repo.presets[examID])
		}
	})

	t.Run("проверяет банк и проект", func(t *testing.T) {
		repo := newImportTestRepo()
		service := newImportTestService(repo, now)

		if err := service.EnsureImportPreset(context.Background(), examID, ImportBank("bad"), "PROJECT"); err == nil {
			t.Fatal("ожидалась ошибка банка")
		}
		if err := service.EnsureImportPreset(context.Background(), examID, ImportBankEGE, "  "); err == nil {
			t.Fatal("ожидалась ошибка проекта")
		}
		if len(repo.presets) != 0 {
			t.Fatalf("настройки сохранены при ошибке: %+v", repo.presets)
		}
	})
}

func TestValidateImportSettingsPageRange(t *testing.T) {
	tests := []struct {
		name     string
		settings ImportJobSettings
		field    string
	}{
		{name: "диапазон по умолчанию", settings: ImportJobSettings{PageFrom: 1, PageTo: 0}},
		{name: "границы совпадают", settings: ImportJobSettings{PageFrom: 3, PageTo: 3}},
		{name: "конец раньше начала", settings: ImportJobSettings{PageFrom: 5, PageTo: 2}, field: "page_to"},
		{name: "отрицательный конец", settings: ImportJobSettings{PageFrom: 1, PageTo: -1}, field: "page_to"},
		{name: "нулевое начало", settings: ImportJobSettings{PageFrom: 0, PageTo: 2}, field: "page_from"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			settings := ImportJobSettings{PageSize: 50, MaxAttempts: 3, Concurrency: 1, ProjectGUID: "PROJECT"}
			settings.PageFrom = tt.settings.PageFrom
			settings.PageTo = tt.settings.PageTo
			if settings.PageFrom == 0 && tt.field == "" {
				settings.PageFrom = 1
			}
			err := validateImportSettings(settings)
			if tt.field == "" {
				if err != nil {
					t.Fatalf("ожидалось отсутствие ошибки, получено %v", err)
				}
				return
			}
			var validationErr *ValidationError
			if !errors.As(err, &validationErr) || validationErr.Field != tt.field {
				t.Fatalf("ожидалась ошибка поля %s, получено %v", tt.field, err)
			}
		})
	}
}

func TestAddImportItemsScopesDuplicatesByYear(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	examID := uuid.Must(uuid.NewV7())
	yearA := uuid.Must(uuid.NewV7())
	yearB := uuid.Must(uuid.NewV7())
	repo.years[yearA] = &ExamYear{ID: yearA, ExamID: examID}
	repo.years[yearB] = &ExamYear{ID: yearB, ExamID: examID}
	service := newImportTestService(repo, now)

	jobA, err := service.CreateImportJob(context.Background(), ImportJobInput{Kind: ImportKindFipiScan, ExamYearID: yearA, Settings: ImportJobSettings{ProjectGUID: "PROJECT"}})
	if err != nil {
		t.Fatalf("создать работу года A: %v", err)
	}
	created, err := service.AddImportItems(context.Background(), jobA.ID, []ImportQueueItem{
		{Source: "fipi", ExternalID: "guid-1"},
	})
	if err != nil || len(created) != 1 {
		t.Fatalf("добавить элемент года A: %v, создано %d", err, len(created))
	}
	if created[0].ExamYearID != yearA {
		t.Fatalf("год элемента = %s, ожидался %s", created[0].ExamYearID, yearA)
	}

	repeated, err := service.AddImportItems(context.Background(), jobA.ID, []ImportQueueItem{
		{Source: "fipi", ExternalID: "guid-1"},
	})
	if err != nil {
		t.Fatalf("повторить добавление: %v", err)
	}
	if len(repeated) != 0 {
		t.Fatalf("в том же году элемент должен пропускаться, создано %d", len(repeated))
	}

	repo.active = nil
	jobB, err := service.CreateImportJob(context.Background(), ImportJobInput{Kind: ImportKindFipiScan, ExamYearID: yearB, Settings: ImportJobSettings{ProjectGUID: "PROJECT"}})
	if err != nil {
		t.Fatalf("создать работу года B: %v", err)
	}
	other, err := service.AddImportItems(context.Background(), jobB.ID, []ImportQueueItem{
		{Source: "fipi", ExternalID: "guid-1"},
	})
	if err != nil || len(other) != 1 {
		t.Fatalf("добавить элемент года B: %v, создано %d", err, len(other))
	}
	if other[0].ExamYearID != yearB {
		t.Fatalf("год элемента = %s, ожидался %s", other[0].ExamYearID, yearB)
	}
}

func TestFindDuplicateTaskScopedByYear(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	yearA := uuid.Must(uuid.NewV7())
	yearB := uuid.Must(uuid.NewV7())
	statement := "Найдите значение выражения"
	repo.tasks = []Task{{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: yearA,
		StatementMD: statement, ContentHash: ContentHash(statement),
	}}
	service := newImportTestService(repo, now)

	found, err := service.FindDuplicateTask(context.Background(), yearA, statement, nil)
	if err != nil || found == nil {
		t.Fatalf("в исходном году дубликат должен найтись: %v", err)
	}
	missing, err := service.FindDuplicateTask(context.Background(), yearB, statement, nil)
	if err != nil {
		t.Fatalf("поиск в другом году: %v", err)
	}
	if missing != nil {
		t.Fatal("в другом году дубликата быть не должно")
	}
}

func TestFindDuplicateTaskComparesOptions(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	yearID := uuid.Must(uuid.NewV7())
	statement := "Какое из утверждений верно?"
	options := []TaskOptionInput{
		{Position: 1, ContentMD: "Все углы ромба равны."},
		{Position: 2, ContentMD: "Диагонали ромба равны."},
	}
	repo.tasks = []Task{{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID,
		StatementMD: statement, ContentHash: TaskContentHash(statement, options),
	}}
	service := newImportTestService(repo, now)

	found, err := service.FindDuplicateTask(context.Background(), yearID, statement, []ImportOption{
		{Label: "1", ContentMD: "Все углы ромба равны."},
		{Label: "2", ContentMD: "Диагонали ромба равны."},
	})
	if err != nil || found == nil {
		t.Fatalf("одинаковые условие и варианты должны считаться дубликатом: %v", err)
	}
	missing, err := service.FindDuplicateTask(context.Background(), yearID, statement, []ImportOption{
		{Label: "1", ContentMD: "Все углы ромба равны."},
		{Label: "2", ContentMD: "Диагонали ромба перпендикулярны."},
	})
	if err != nil {
		t.Fatalf("поиск с другими вариантами: %v", err)
	}
	if missing != nil {
		t.Fatal("при разных вариантах дубликата быть не должно")
	}
}

func TestFailImportJobMarksRunningJobFailed(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	id := uuid.Must(uuid.NewV7())
	repo.jobs[id] = &ImportJob{ID: id, Status: ImportJobRunning}
	service := newImportTestService(repo, now)

	if err := service.FailImportJob(context.Background(), id, "источник недоступен"); err != nil {
		t.Fatalf("пометить работу ошибкой: %v", err)
	}
	job := repo.jobs[id]
	if job.Status != ImportJobFailed {
		t.Fatalf("состояние работы = %s, ожидалось %s", job.Status, ImportJobFailed)
	}
	if job.LastError != "источник недоступен" {
		t.Fatalf("ошибка работы = %q", job.LastError)
	}
	if !job.UpdatedAt.Equal(now) {
		t.Fatalf("время обновления = %s, ожидалось %s", job.UpdatedAt, now)
	}
}

func TestFailImportJobKeepsNonRunningJob(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	id := uuid.Must(uuid.NewV7())
	repo.jobs[id] = &ImportJob{ID: id, Status: ImportJobCancelled}
	service := newImportTestService(repo, now)

	if err := service.FailImportJob(context.Background(), id, "ошибка"); err != nil {
		t.Fatalf("пометить отменённую работу ошибкой: %v", err)
	}
	job := repo.jobs[id]
	if job.Status != ImportJobCancelled {
		t.Fatalf("состояние работы = %s, ожидалось %s", job.Status, ImportJobCancelled)
	}
	if job.LastError != "" {
		t.Fatalf("ошибка работы = %q, ожидалась пустая", job.LastError)
	}
}

func TestDeleteImportJob(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		status    ImportJobStatus
		processed int
		wantErr   error
	}{
		{name: "работа ожидает запуска", status: ImportJobPending},
		{name: "завершённая работа без прогресса", status: ImportJobCompleted},
		{name: "выполняющуюся удалить нельзя", status: ImportJobRunning, wantErr: ErrConflict},
		{name: "работу с обработанными элементами удалить нельзя", status: ImportJobCompleted, processed: 1, wantErr: ErrConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newImportTestRepo()
			id := uuid.Must(uuid.NewV7())
			repo.jobs[id] = &ImportJob{ID: id, Status: tt.status, Processed: tt.processed}
			service := newImportTestService(repo, now)

			err := service.DeleteImportJob(context.Background(), id)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ошибка = %v, ожидалась %v", err, tt.wantErr)
			}
			_, exists := repo.jobs[id]
			if tt.wantErr == nil && exists {
				t.Fatal("работа не удалена")
			}
			if tt.wantErr != nil && !exists {
				t.Fatal("работа удалена, хотя удаление запрещено")
			}
		})
	}
}

func TestStartImportJobFromFailed(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	id := uuid.Must(uuid.NewV7())
	repo.jobs[id] = &ImportJob{ID: id, Status: ImportJobFailed, LastError: "ошибка источника"}
	service := newImportTestService(repo, now)

	job, err := service.StartImportJob(context.Background(), id)
	if err != nil {
		t.Fatalf("перезапустить работу: %v", err)
	}
	if job.Status != ImportJobRunning {
		t.Fatalf("состояние работы = %s, ожидалось %s", job.Status, ImportJobRunning)
	}
	if job.LastError != "" {
		t.Fatalf("ошибка работы = %q, ожидалась пустая", job.LastError)
	}
}

func TestStartImportJobHydratesSdamgiaURLFromPreset(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	repo.years[yearID] = &ExamYear{ID: yearID, ExamID: examID}
	repo.presets[examID] = &ImportPreset{ExamID: examID, SdamgiaURL: "https://oge.sdamgia.ru"}
	id := uuid.Must(uuid.NewV7())
	repo.jobs[id] = &ImportJob{ID: id, ExamYearID: yearID, Status: ImportJobFailed}
	service := newImportTestService(repo, now)

	job, err := service.StartImportJob(context.Background(), id)
	if err != nil {
		t.Fatalf("перезапустить работу: %v", err)
	}
	if job.Settings.SdamgiaURL != "https://oge.sdamgia.ru" {
		t.Fatalf("адрес банка решений = %q, ожидался из настроек трека", job.Settings.SdamgiaURL)
	}
}

func TestCreateImportJobRequiresSource(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	yearID := uuid.Must(uuid.NewV7())
	repo.years[yearID] = &ExamYear{ID: yearID}
	service := newImportTestService(repo, now)

	_, err := service.CreateImportJob(context.Background(), ImportJobInput{Kind: ImportKindFipiScan, ExamYearID: yearID})
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.Field != "project_guid" {
		t.Fatalf("ожидалась ошибка поля project_guid, получено %v", err)
	}
}

func TestRetryImportItemResetsItemAndCounters(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	jobID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	repo.jobs[jobID] = &ImportJob{
		ID: jobID, Status: ImportJobRunning,
		Total: 5, Processed: 3, NeedsReview: 1, Failed: 1,
	}
	repo.items = []ImportQueueItem{{
		ID: itemID, JobID: jobID, Status: ImportItemNeedsReview,
		ReviewReason: "нет темы", Error: "ошибка", AnswerCandidate: "5", AnswerVerified: true, AIAttempts: 2,
	}}
	service := newImportTestService(repo, now)

	item, err := service.RetryImportItem(context.Background(), itemID)
	if err != nil {
		t.Fatalf("повторить элемент: %v", err)
	}
	if item.Status != ImportItemPending {
		t.Fatalf("статус элемента = %s", item.Status)
	}
	if item.ReviewReason != "" || item.Error != "" || item.AnswerCandidate != "" || item.AnswerVerified || item.AIAttempts != 0 {
		t.Fatalf("поля элемента не очищены: %+v", item)
	}
	if repo.items[0].Status != ImportItemPending {
		t.Fatalf("элемент не сохранён: %+v", repo.items[0])
	}
	job := repo.jobs[jobID]
	if job.Processed != 2 || job.NeedsReview != 0 {
		t.Fatalf("счётчики работы = processed %d, needs_review %d", job.Processed, job.NeedsReview)
	}
}

func TestRetryImportItemResumesPausedJob(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	jobID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	repo.jobs[jobID] = &ImportJob{
		ID: jobID, Status: ImportJobPaused,
		Total: 5, Processed: 3, Failed: 1,
	}
	repo.items = []ImportQueueItem{{
		ID: itemID, JobID: jobID, Status: ImportItemFailed, Error: "ошибка",
	}}
	service := newImportTestService(repo, now)

	item, err := service.RetryImportItem(context.Background(), itemID)
	if err != nil {
		t.Fatalf("повторить элемент приостановленной работы: %v", err)
	}
	if item.Status != ImportItemPending {
		t.Fatalf("статус элемента = %s", item.Status)
	}
	job := repo.jobs[jobID]
	if job.Status != ImportJobRunning || job.Failed != 0 || job.Processed != 2 {
		t.Fatalf("работа = %+v", job)
	}
}

func TestRetryImportItemDeletesDraftAndResetsItem(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	jobID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	taskID := uuid.Must(uuid.NewV7())
	repo.jobs[jobID] = &ImportJob{ID: jobID, Status: ImportJobCompleted, Processed: 1, Verified: 1}
	repo.tasks = []Task{{ID: taskID, Status: StatusDraft}}
	repo.items = []ImportQueueItem{{
		ID: itemID, JobID: jobID, Status: ImportItemImported, TaskID: &taskID,
	}}
	service := newImportTestService(repo, now)

	item, err := service.RetryImportItem(context.Background(), itemID)
	if err != nil {
		t.Fatalf("повторить импортированный элемент: %v", err)
	}
	if item.Status != ImportItemPending || item.TaskID != nil {
		t.Fatalf("элемент = %+v", item)
	}
	if len(repo.tasks) != 0 {
		t.Fatalf("черновик не удалён: %+v", repo.tasks)
	}
	job := repo.jobs[jobID]
	if job.Processed != 0 || job.Verified != 0 || job.Status != ImportJobRunning {
		t.Fatalf("работа = %+v", job)
	}
}

func TestRetryImportItemKeepsPublishedTask(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	jobID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	taskID := uuid.Must(uuid.NewV7())
	repo.jobs[jobID] = &ImportJob{ID: jobID, Status: ImportJobCompleted, Processed: 1, Verified: 1}
	repo.tasks = []Task{{ID: taskID, Status: StatusPublished}}
	repo.items = []ImportQueueItem{{
		ID: itemID, JobID: jobID, Status: ImportItemImported, TaskID: &taskID,
	}}
	service := newImportTestService(repo, now)

	_, err := service.RetryImportItem(context.Background(), itemID)
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.Field != "status" {
		t.Fatalf("ожидалась ошибка поля status, получено %v", err)
	}
	if len(repo.tasks) != 1 || repo.items[0].TaskID == nil {
		t.Fatalf("опубликованное задание затронуто: tasks=%+v item=%+v", repo.tasks, repo.items[0])
	}
}

func TestRetryImportItemRejectsProcessedItem(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	jobID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	repo.jobs[jobID] = &ImportJob{ID: jobID, Status: ImportJobRunning}
	repo.items = []ImportQueueItem{{ID: itemID, JobID: jobID, Status: ImportItemAwaitingAnswer}}
	service := newImportTestService(repo, now)

	_, err := service.RetryImportItem(context.Background(), itemID)
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.Field != "status" {
		t.Fatalf("ожидалась ошибка поля status, получено %v", err)
	}
}

func TestRetryImportItemAllowsVerifiedWithoutTask(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	jobID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	repo.jobs[jobID] = &ImportJob{ID: jobID, Status: ImportJobCompleted, Total: 1, Processed: 1, Verified: 1}
	repo.items = []ImportQueueItem{{
		ID: itemID, JobID: jobID, Status: ImportItemVerified,
		AnswerCandidate: "0", AnswerVerified: true,
	}}
	service := newImportTestService(repo, now)

	item, err := service.RetryImportItem(context.Background(), itemID)
	if err != nil {
		t.Fatalf("повторить подтверждённый элемент без задания: %v", err)
	}
	if item.Status != ImportItemPending || item.TaskID != nil {
		t.Fatalf("элемент = %+v, ожидался pending без задания", item)
	}
	if item.AnswerCandidate != "" || item.AnswerVerified {
		t.Fatalf("ответ не очищен: %+v", item)
	}
	job := repo.jobs[jobID]
	if job.Processed != 0 || job.Verified != 0 || job.Status != ImportJobRunning {
		t.Fatalf("работа = %+v", job)
	}
}

func TestRetryImportItemAllowsDuplicate(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	repo := newImportTestRepo()
	jobID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	taskID := uuid.Must(uuid.NewV7())
	repo.jobs[jobID] = &ImportJob{ID: jobID, Status: ImportJobCompleted, Processed: 1}
	repo.items = []ImportQueueItem{{ID: itemID, JobID: jobID, Status: ImportItemDuplicate, TaskID: &taskID}}
	service := newImportTestService(repo, now)

	item, err := service.RetryImportItem(context.Background(), itemID)
	if err != nil {
		t.Fatalf("повторить дубликат: %v", err)
	}
	if item.Status != ImportItemPending || item.TaskID != nil {
		t.Fatalf("элемент = %+v, ожидался pending без задания", item)
	}
	if len(repo.tasks) != 0 {
		t.Fatal("задание существующего дубликата не должно удаляться")
	}
}
