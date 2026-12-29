package content

import (
	"context"
	"encoding/json"
	"math/rand"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func TestDrawingReferencesIntegration(t *testing.T) {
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

	service := NewService(NewPgRepository(), tx, txOnly{tx: tx}, clock.New(), rand.New(rand.NewSource(1)), discardLogger())
	exam := createExam(t, ctx, service, "it_drawing_refs_"+uuid.Must(uuid.NewV7()).String())
	year := createYear(t, ctx, service, exam.ID)
	kim := createKim(t, ctx, service, year.ID, 1, 1, AnswerTypeShort, 1)
	topic := createNestedTopic(t, ctx, service, exam.ID, "drawings", "Рисунки")
	if _, err := service.SetKimTopics(ctx, kim.ID, []KimTopicInput{{TopicID: topic.ID, Weight: 1}}); err != nil {
		t.Fatalf("связать тему: %v", err)
	}

	drawingID := uuid.Must(uuid.NewV7())
	drawingURL := "/drawings/" + drawingID.String() + ".svg"
	markdown := "![Рисунок](" + drawingURL + ")"

	firstTheory, err := service.CreateTheoryVersion(ctx, TheoryInput{TopicID: topic.ID, ContentMD: "Теория " + markdown})
	if err != nil {
		t.Fatalf("создать теорию: %v", err)
	}
	if _, err := service.PublishTheory(ctx, firstTheory.ID); err != nil {
		t.Fatalf("опубликовать теорию: %v", err)
	}
	if _, err := service.CreateTheoryVersion(ctx, TheoryInput{TopicID: topic.ID, ContentMD: "Черновик " + markdown}); err != nil {
		t.Fatalf("создать черновик теории: %v", err)
	}
	archivedTheory, err := service.CreateTheoryVersion(ctx, TheoryInput{TopicID: topic.ID, ContentMD: "Архив " + markdown})
	if err != nil {
		t.Fatalf("создать архивную теорию: %v", err)
	}
	if err := service.repo.SetTheoryStatus(ctx, service.db, archivedTheory.ID, StatusArchived, service.clock.Now()); err != nil {
		t.Fatalf("перевести теорию в архив: %v", err)
	}

	optionID := uuid.Must(uuid.NewV7())
	otherOptionID := uuid.Must(uuid.NewV7())
	task, err := service.CreateTask(ctx, TaskInput{
		ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: &topic.ID,
		Difficulty: DifficultyEasy, StatementMD: "Условие " + markdown,
		ReferenceSolutionMD: "Решение " + markdown,
		AnswerSpec:          json.RawMessage(`{"kind":"choice","option_ids":["` + optionID.String() + `"]}`),
		Source:              "seed",
		Options: []TaskOptionInput{
			{ID: optionID, Position: 1, ContentMD: "Вариант " + markdown, IsCorrect: true},
			{ID: otherOptionID, Position: 2, ContentMD: "Другой вариант"},
		},
	})
	if err != nil {
		t.Fatalf("создать задание: %v", err)
	}
	if _, err := service.PublishTask(ctx, task.ID, nil); err != nil {
		t.Fatalf("опубликовать задание: %v", err)
	}
	if _, err := service.UpdateTask(ctx, task.ID, TaskInput{
		ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: &topic.ID,
		Difficulty: DifficultyEasy, StatementMD: "Новое условие",
		ReferenceSolutionMD: "Новое решение",
		AnswerSpec:          json.RawMessage(`{"kind":"choice","option_ids":["` + optionID.String() + `"]}`),
		Source:              "seed",
		Options: []TaskOptionInput{
			{ID: optionID, Position: 1, ContentMD: "Новый вариант", IsCorrect: true},
			{ID: otherOptionID, Position: 2, ContentMD: "Другой вариант"},
		},
	}, nil); err != nil {
		t.Fatalf("обновить задание: %v", err)
	}

	secondOptionID := uuid.Must(uuid.NewV7())
	secondTask, err := service.CreateTask(ctx, TaskInput{
		ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: &topic.ID,
		Difficulty: DifficultyEasy, StatementMD: "Текущее условие " + markdown,
		ReferenceSolutionMD: "Текущее решение " + markdown,
		AnswerSpec:          json.RawMessage(`{"kind":"choice","option_ids":["` + secondOptionID.String() + `"]}`),
		Source:              "seed",
		Options: []TaskOptionInput{
			{ID: secondOptionID, Position: 1, ContentMD: "Текущий вариант " + markdown, IsCorrect: true},
			{ID: uuid.Must(uuid.NewV7()), Position: 2, ContentMD: "Другой вариант"},
		},
	})
	if err != nil {
		t.Fatalf("создать второе задание: %v", err)
	}

	references, err := service.DrawingReferences(ctx, drawingURL)
	if err != nil {
		t.Fatalf("проверить ссылки: %v", err)
	}
	got := make(map[string]int)
	for _, ref := range references {
		got[ref.Kind+":"+ref.Field] += ref.Count
	}
	for _, key := range []string{
		RelatedTheory + ":content_md",
		RelatedTasks + ":statement_md",
		RelatedTasks + ":reference_solution_md",
		RelatedTaskOptions + ":content_md",
		RelatedTaskVersions + ":statement_md",
		RelatedTaskVersions + ":reference_solution_md",
	} {
		if got[key] == 0 {
			t.Fatalf("нет ссылки %s: %+v", key, got)
		}
	}

	otherURL := "/drawings/" + uuid.Must(uuid.NewV7()).String() + ".svg"
	empty, err := service.DrawingReferences(ctx, otherURL)
	if err != nil {
		t.Fatalf("проверить отсутствие ссылок: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("ожидалось пусто, получено %+v", empty)
	}

	usages, err := service.DrawingUsages(ctx, []string{drawingURL, otherURL})
	if err != nil {
		t.Fatalf("получить использование: %v", err)
	}
	if len(usages[otherURL]) != 0 {
		t.Fatalf("для неиспользуемого адреса ожидалось пусто, получено %+v", usages[otherURL])
	}

	items := usages[drawingURL]
	var (
		theoryEntries []DrawingUsage
		taskEntry     *DrawingUsage
		versionEntry  *DrawingUsage
	)
	for index := range items {
		item := &items[index]
		switch {
		case item.Kind == RelatedTheory:
			theoryEntries = append(theoryEntries, *item)
		case item.Kind == RelatedTasks && item.ID == secondTask.ID:
			taskEntry = item
		case item.Kind == RelatedTaskVersions && item.ID == task.ID:
			versionEntry = item
		}
	}

	if len(theoryEntries) != 3 {
		t.Fatalf("ожидались три версии теории, получено %+v", theoryEntries)
	}
	wantTheoryStatus := map[int]Status{1: StatusPublished, 2: StatusDraft, 3: StatusArchived}
	for _, entry := range theoryEntries {
		if entry.ID != topic.ID || entry.Title != topic.Title {
			t.Fatalf("запись теории = %+v", entry)
		}
		if entry.Status != wantTheoryStatus[entry.Version] {
			t.Fatalf("статус версии %d = %q, ожидался %q", entry.Version, entry.Status, wantTheoryStatus[entry.Version])
		}
		if !containsField(entry.Fields, DrawingFieldTheoryContent) {
			t.Fatalf("поля теории = %v", entry.Fields)
		}
	}

	if taskEntry == nil {
		t.Fatalf("нет записи использования текущего задания: %+v", items)
	}
	if taskEntry.Version != secondTask.Version || taskEntry.Status != secondTask.Status || taskEntry.Title == "" {
		t.Fatalf("запись задания = %+v", taskEntry)
	}
	for _, field := range []string{DrawingFieldStatement, DrawingFieldReferenceSolution, DrawingFieldOptionContent} {
		if !containsField(taskEntry.Fields, field) {
			t.Fatalf("в полях задания нет %q: %v", field, taskEntry.Fields)
		}
	}

	if versionEntry == nil {
		t.Fatalf("нет записи использования старой версии задания: %+v", items)
	}
	if versionEntry.Version != 1 || versionEntry.Status != StatusPublished {
		t.Fatalf("запись старой версии = %+v", versionEntry)
	}
	for _, field := range []string{DrawingFieldStatement, DrawingFieldReferenceSolution} {
		if !containsField(versionEntry.Fields, field) {
			t.Fatalf("в полях старой версии нет %q: %v", field, versionEntry.Fields)
		}
	}

	detailCounts := make(map[string]int)
	for _, item := range items {
		for _, field := range item.Fields {
			kind := item.Kind
			if kind == RelatedTasks && field == DrawingFieldOptionContent {
				kind = RelatedTaskOptions
				field = "content_md"
			}
			detailCounts[kind+":"+field]++
		}
	}
	for key, want := range got {
		if detailCounts[key] != want {
			t.Fatalf("материалов для %s: детально %d, агрегированно %d", key, detailCounts[key], want)
		}
	}
	for key, count := range detailCounts {
		if got[key] != count {
			t.Fatalf("согласованность %s: детально %d, агрегированно %d", key, count, got[key])
		}
	}
}
