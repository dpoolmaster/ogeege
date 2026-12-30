package content

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func TestIncompleteImportItemsFilterIntegration(t *testing.T) {
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL, 0, 2)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(pool.Close)

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("начать транзакцию: %v", err)
	}
	defer func() {
		_ = tx.Rollback(context.Background())
	}()

	service := NewService(NewPgRepository(), tx, txOnly{tx: tx}, clock.New(), nil, discardLogger())
	exam := createExam(t, ctx, service, "it_import_incomplete_"+uuid.Must(uuid.NewV7()).String())
	year := createYear(t, ctx, service, exam.ID)
	topic := createNestedTopic(t, ctx, service, exam.ID, "import-incomplete", "Импорт неполных")
	extendedKim := createKim(t, ctx, service, year.ID, 1, 2, AnswerTypeExtended, 2)

	missingReference, err := service.CreateTask(ctx, TaskInput{
		ExamYearID: year.ID, KimNumberID: extendedKim.ID, TopicID: &topic.ID,
		Difficulty: DifficultyMedium, StatementMD: "Импортированное задание без эталона",
		AnswerSpec: json.RawMessage(`{"kind":"extended"}`), Source: "fipi",
	})
	if err != nil {
		t.Fatalf("создать задание без эталона: %v", err)
	}
	complete, err := service.CreateTask(ctx, TaskInput{
		ExamYearID: year.ID, KimNumberID: extendedKim.ID, TopicID: &topic.ID,
		Difficulty: DifficultyMedium, StatementMD: "Импортированное полное задание",
		AnswerSpec: json.RawMessage(`{"kind":"extended"}`), Source: "fipi",
		ReferenceSolutionMD: "Эталонное решение",
	})
	if err != nil {
		t.Fatalf("создать полное задание: %v", err)
	}
	draftNoAnswer := &Task{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, KimNumberID: extendedKim.ID, TopicID: &topic.ID,
		Difficulty: DifficultyMedium, StatementMD: "Импортированный черновик без ответа",
		AnswerSpec: json.RawMessage(`{}`), Source: "fipi", Status: StatusDraft, Version: 1,
		ContentHash: TaskContentHash("Импортированный черновик без ответа", nil),
		CreatedAt:   clock.New().Now(), UpdatedAt: clock.New().Now(),
	}
	if err := service.repo.CreateTask(ctx, tx, draftNoAnswer); err != nil {
		t.Fatalf("создать черновик без правил: %v", err)
	}
	rubric, err := service.CreateRubric(ctx, RubricInput{
		KimNumberID: extendedKim.ID, ExamYearID: year.ID,
		Criteria: RubricCriteria{{Code: "K1", Description: "Решение", MaxPoints: 2}},
	})
	if err != nil {
		t.Fatalf("создать рубрику: %v", err)
	}
	if _, err := service.PublishRubric(ctx, rubric.ID); err != nil {
		t.Fatalf("опубликовать рубрику: %v", err)
	}

	now := clock.New().Now()
	job := &ImportJob{
		ID: uuid.Must(uuid.NewV7()), Kind: ImportKindFipiScan, ExamYearID: year.ID,
		Status: ImportJobCompleted, CreatedAt: now,
	}
	if err := service.repo.CreateImportJob(ctx, tx, job); err != nil {
		t.Fatalf("создать работу импорта: %v", err)
	}

	items := []ImportQueueItem{
		{
			ID: uuid.Must(uuid.NewV7()), JobID: job.ID, ExamYearID: year.ID, Source: "fipi",
			ExternalID: "incomplete-" + uuid.Must(uuid.NewV7()).String(), Status: ImportItemImported,
			AnswerType: string(AnswerTypeExtended), KesCodes: []string{}, Images: []ImportImage{}, Options: []ImportOption{},
			KimNumberID: &extendedKim.ID, TaskID: &missingReference.ID,
			StatementMD: missingReference.StatementMD, CreatedAt: now,
		},
		{
			ID: uuid.Must(uuid.NewV7()), JobID: job.ID, ExamYearID: year.ID, Source: "fipi",
			ExternalID: "complete-" + uuid.Must(uuid.NewV7()).String(), Status: ImportItemImported,
			AnswerType: string(AnswerTypeExtended), KesCodes: []string{}, Images: []ImportImage{}, Options: []ImportOption{},
			KimNumberID: &extendedKim.ID, TaskID: &complete.ID,
			StatementMD: complete.StatementMD, CreatedAt: now,
		},
		{
			ID: uuid.Must(uuid.NewV7()), JobID: job.ID, ExamYearID: year.ID, Source: "fipi",
			ExternalID: "needs-review-" + uuid.Must(uuid.NewV7()).String(), Status: ImportItemNeedsReview,
			AnswerType: string(AnswerTypeShort), KesCodes: []string{}, Images: []ImportImage{}, Options: []ImportOption{},
			StatementMD: "Элемент без задания", ReviewReason: "ответ не подтверждён источником", CreatedAt: now,
		},
		{
			ID: uuid.Must(uuid.NewV7()), JobID: job.ID, ExamYearID: year.ID, Source: "fipi",
			ExternalID: "draft-no-answer-" + uuid.Must(uuid.NewV7()).String(), Status: ImportItemImported,
			AnswerType: string(AnswerTypeShort), KesCodes: []string{}, Images: []ImportImage{}, Options: []ImportOption{},
			KimNumberID: &extendedKim.ID, TaskID: &draftNoAnswer.ID,
			StatementMD: draftNoAnswer.StatementMD, CreatedAt: now,
		},
	}
	if err := service.repo.CreateImportItems(ctx, tx, items); err != nil {
		t.Fatalf("сохранить элементы импорта: %v", err)
	}

	incomplete, err := service.ListImportItems(ctx, ImportItemFilter{JobID: job.ID, Incomplete: true, Limit: 50})
	if err != nil {
		t.Fatalf("список неполных элементов: %v", err)
	}
	if len(incomplete) != 3 {
		t.Fatalf("ожидалось три неполных элемента, получено %+v", incomplete)
	}
	foundByID := make(map[uuid.UUID]ImportQueueItem, len(incomplete))
	for _, item := range incomplete {
		foundByID[item.ID] = item
	}
	if it, ok := foundByID[items[0].ID]; !ok || !it.Incomplete {
		t.Fatal("элемент с неполным заданием не попал в фильтр или без признака Incomplete")
	}
	if it, ok := foundByID[items[2].ID]; !ok || !it.Incomplete {
		t.Fatal("элемент в состоянии needs_review не попал в фильтр или без признака Incomplete")
	}
	if it, ok := foundByID[items[3].ID]; !ok || !it.Incomplete {
		t.Fatal("элемент с черновиком без правил не попал в фильтр или без признака Incomplete")
	}
	if _, ok := foundByID[items[1].ID]; ok {
		t.Fatal("полный элемент попал в список неполных")
	}

	all, err := service.ListImportItems(ctx, ImportItemFilter{JobID: job.ID, Limit: 50})
	if err != nil {
		t.Fatalf("список всех элементов: %v", err)
	}
	if len(all) != 4 {
		t.Fatalf("ожидалось четыре элемента, получено %d", len(all))
	}
	for _, item := range all {
		if item.ID == items[1].ID && item.Incomplete {
			t.Fatal("у полного элемента выставлен признак Incomplete")
		}
		if item.ID == items[3].ID && !item.Incomplete {
			t.Fatal("у элемента с черновиком без правил не выставлен признак Incomplete")
		}
	}
}
