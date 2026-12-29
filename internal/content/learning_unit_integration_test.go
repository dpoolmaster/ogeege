package content

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/grading"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func newIntegrationService(t *testing.T) (*Service, context.Context, func()) {
	t.Helper()
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL, 0, 2)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		pool.Close()
		t.Fatalf("начать транзакцию: %v", err)
	}
	service := NewService(NewPgRepository(), tx, txOnly{tx: tx}, clock.New(), rand.New(rand.NewSource(1)), discardLogger())

	return service, ctx, func() {
		_ = tx.Rollback(context.Background())
		pool.Close()
	}
}

func publishNumberTask(t *testing.T, ctx context.Context, service *Service, yearID, kimID, topicID uuid.UUID, statement string) *Task {
	t.Helper()
	task := createTask(t, ctx, service, yearID, kimID, topicID, statement)
	published, err := service.PublishTask(ctx, task.ID, nil)
	if err != nil {
		t.Fatalf("опубликовать задание: %v", err)
	}

	return published
}

func TestListLearningUnitsIntegration(t *testing.T) {
	service, ctx, cleanup := newIntegrationService(t)
	defer cleanup()

	exam := createExam(t, ctx, service, "units_"+uuid.Must(uuid.NewV7()).String())
	year := createYear(t, ctx, service, exam.ID)
	kim := createKim(t, ctx, service, year.ID, 1, 1, AnswerTypeShort, 1)
	extendedKim := createKim(t, ctx, service, year.ID, 2, 2, AnswerTypeExtended, 2)

	section := createTopic(t, ctx, service, exam.ID, nil, "section", "Раздел")
	topic := createTopic(t, ctx, service, exam.ID, &section.ID, "topic", "Крупная тема")
	subtopic := createTopic(t, ctx, service, exam.ID, &topic.ID, "subtopic", "Подтема")
	emptyTopic := createTopic(t, ctx, service, exam.ID, &section.ID, "empty", "Без заданий")
	extendedTopic := createTopic(t, ctx, service, exam.ID, &section.ID, "extended", "Часть 2")

	links := make([]KimTopicInput, 0, 4)
	for _, topicID := range []uuid.UUID{topic.ID, subtopic.ID, emptyTopic.ID} {
		links = append(links, KimTopicInput{TopicID: topicID, Weight: 1})
	}
	if _, err := service.SetKimTopics(ctx, kim.ID, links); err != nil {
		t.Fatalf("связать темы: %v", err)
	}
	if _, err := service.SetKimTopics(ctx, extendedKim.ID, []KimTopicInput{{TopicID: extendedTopic.ID, Weight: 1}}); err != nil {
		t.Fatalf("связать тему части 2: %v", err)
	}

	publishNumberTask(t, ctx, service, year.ID, kim.ID, topic.ID, "Задание на крупной теме")
	publishNumberTask(t, ctx, service, year.ID, kim.ID, subtopic.ID, "Задание на подтеме")
	draft := createTask(t, ctx, service, year.ID, kim.ID, emptyTopic.ID, "Черновик на пустой теме")
	if draft.Status != StatusDraft {
		t.Fatalf("ожидался черновик: %+v", draft)
	}
	extended, err := service.CreateTask(ctx, TaskInput{
		ExamYearID: year.ID, KimNumberID: extendedKim.ID, TopicID: &extendedTopic.ID,
		Difficulty: DifficultyMedium, StatementMD: "Развёрнутое задание",
		AnswerSpec: json.RawMessage(`{"kind":"extended"}`), Source: "seed",
	})
	if err != nil {
		t.Fatalf("создать задание части 2: %v", err)
	}
	if _, err := service.PublishTask(ctx, extended.ID, nil); err != nil {
		t.Fatalf("опубликовать задание части 2: %v", err)
	}

	units, err := service.ListLearningUnits(ctx, year.ID, grading.Kinds())
	if err != nil {
		t.Fatalf("получить учебные единицы: %v", err)
	}
	got := make(map[uuid.UUID]bool, len(units))
	for _, id := range units {
		got[id] = true
	}
	if len(got) != 3 || !got[topic.ID] || !got[subtopic.ID] || !got[extendedTopic.ID] {
		t.Fatalf("единицы = %v, ожидались крупная тема, подтема и тема части 2", got)
	}
	if got[emptyTopic.ID] {
		t.Fatal("тема только с черновиком не должна быть учебной единицей")
	}
}

func TestTransferKimTopicsToSubtopicsIntegration(t *testing.T) {
	service, ctx, cleanup := newIntegrationService(t)
	defer cleanup()

	exam := createExam(t, ctx, service, "transfer_"+uuid.Must(uuid.NewV7()).String())
	year := createYear(t, ctx, service, exam.ID)
	kim := createKim(t, ctx, service, year.ID, 1, 1, AnswerTypeShort, 1)
	section := createTopic(t, ctx, service, exam.ID, nil, "section", "Раздел")
	topic := createTopic(t, ctx, service, exam.ID, &section.ID, "topic", "Крупная тема")
	first := createTopic(t, ctx, service, exam.ID, &topic.ID, "first", "Первая подтема")
	second := createTopic(t, ctx, service, exam.ID, &topic.ID, "second", "Вторая подтема")

	if _, err := service.SetKimTopics(ctx, kim.ID, []KimTopicInput{{TopicID: topic.ID, Weight: 1}}); err != nil {
		t.Fatalf("связать крупную тему: %v", err)
	}

	t.Run("перенос", func(t *testing.T) {
		links, err := service.TransferKimTopicsToSubtopics(ctx, KimTopicTransferInput{
			TopicID:     topic.ID,
			KimNumberID: kim.ID,
			Weights:     map[uuid.UUID]float64{first.ID: 0.6, second.ID: 0.4},
		})
		if err != nil {
			t.Fatalf("перенести связи: %v", err)
		}
		if len(links) != 2 {
			t.Fatalf("связей = %d, ожидалось 2", len(links))
		}
		stored, err := service.ListKimTopics(ctx, kim.ID)
		if err != nil {
			t.Fatalf("прочитать связи: %v", err)
		}
		if len(stored) != 2 {
			t.Fatalf("сохранённых связей = %d, ожидалось 2: %+v", len(stored), stored)
		}
		for _, link := range stored {
			if link.TopicID == topic.ID {
				t.Fatal("исходная связь крупной темы должна быть удалена")
			}
		}
	})

	t.Run("сумма больше 1", func(t *testing.T) {
		if _, err := service.SetKimTopics(ctx, kim.ID, []KimTopicInput{{TopicID: topic.ID, Weight: 1}}); err != nil {
			t.Fatalf("восстановить связь: %v", err)
		}
		_, err := service.TransferKimTopicsToSubtopics(ctx, KimTopicTransferInput{
			TopicID:     topic.ID,
			KimNumberID: kim.ID,
			Weights:     map[uuid.UUID]float64{first.ID: 0.7, second.ID: 0.5},
		})
		var validationErr *ValidationError
		if !errors.As(err, &validationErr) {
			t.Fatalf("ошибка = %v, ожидалась ошибка валидации", err)
		}
		stored, err := service.ListKimTopics(ctx, kim.ID)
		if err != nil {
			t.Fatalf("прочитать связи: %v", err)
		}
		if len(stored) != 1 || stored[0].TopicID != topic.ID {
			t.Fatalf("связи изменились при ошибке: %+v", stored)
		}
	})
}

func TestReplaceSubtopicsUpsertIntegration(t *testing.T) {
	service, ctx, cleanup := newIntegrationService(t)
	defer cleanup()

	exam := createExam(t, ctx, service, "upsert_"+uuid.Must(uuid.NewV7()).String())
	year := createYear(t, ctx, service, exam.ID)
	kim := createKim(t, ctx, service, year.ID, 1, 1, AnswerTypeShort, 1)
	section := createTopic(t, ctx, service, exam.ID, nil, "section", "Раздел")
	topic := createTopic(t, ctx, service, exam.ID, &section.ID, "topic", "Крупная тема")

	first, err := service.ReplaceSubtopics(ctx, topic.ID, []SubtopicInput{
		{Code: "a", Title: "Первая", OrderIndex: 1},
		{Code: "b", Title: "Вторая", OrderIndex: 2},
	})
	if err != nil {
		t.Fatalf("создать подтемы: %v", err)
	}
	if first.Created != 2 || first.Updated != 0 || first.Deleted != 0 {
		t.Fatalf("результат создания = %+v", first)
	}

	before, err := service.ListTopics(ctx, TopicFilter{ParentID: &topic.ID, Limit: 100})
	if err != nil {
		t.Fatalf("прочитать подтемы: %v", err)
	}
	byCode := make(map[string]Topic, len(before))
	for _, subtopic := range before {
		byCode[subtopic.Code] = subtopic
	}
	kept := byCode["a"]

	if _, err := service.SetKimTopics(ctx, kim.ID, []KimTopicInput{{TopicID: kept.ID, Weight: 1}}); err != nil {
		t.Fatalf("связать подтему: %v", err)
	}
	published := publishNumberTask(t, ctx, service, year.ID, kim.ID, kept.ID, "Задание на подтеме")

	second, err := service.ReplaceSubtopics(ctx, topic.ID, []SubtopicInput{
		{Code: "a", Title: "Первая обновлённая", OrderIndex: 1},
		{Code: "c", Title: "Третья", OrderIndex: 3},
	})
	if err != nil {
		t.Fatalf("обновить подтемы: %v", err)
	}
	if second.Created != 1 || second.Updated != 1 || second.Deleted != 1 {
		t.Fatalf("результат обновления = %+v", second)
	}

	after, err := service.ListTopics(ctx, TopicFilter{ParentID: &topic.ID, Limit: 100})
	if err != nil {
		t.Fatalf("прочитать подтемы после обновления: %v", err)
	}
	afterByCode := make(map[string]Topic, len(after))
	for _, subtopic := range after {
		afterByCode[subtopic.Code] = subtopic
	}
	if afterByCode["a"].ID != kept.ID {
		t.Fatal("идентификатор существующей подтемы должен сохраняться")
	}
	if afterByCode["a"].Title != "Первая обновлённая" {
		t.Fatalf("название подтемы = %q", afterByCode["a"].Title)
	}
	if _, ok := afterByCode["b"]; ok {
		t.Fatal("исчезнувшая подтема без зависимостей должна быть удалена")
	}
	if _, ok := afterByCode["c"]; !ok {
		t.Fatal("новая подтема должна быть создана")
	}

	reloaded, err := service.GetTask(ctx, published.ID)
	if err != nil {
		t.Fatalf("прочитать задание: %v", err)
	}
	if reloaded.TopicID == nil || *reloaded.TopicID != kept.ID {
		t.Fatal("задание должно остаться привязанным к обновлённой подтеме")
	}

	_, err = service.ReplaceSubtopics(ctx, topic.ID, []SubtopicInput{{Code: "c", Title: "Третья", OrderIndex: 3}})
	var conflict *DeleteConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("ошибка = %v, ожидался конфликт", err)
	}
	remaining, err := service.ListTopics(ctx, TopicFilter{ParentID: &topic.ID, Limit: 100})
	if err != nil {
		t.Fatalf("прочитать подтемы после конфликта: %v", err)
	}
	if len(remaining) != 2 {
		t.Fatalf("подтем после конфликта = %d, ожидалось 2", len(remaining))
	}
}

func TestReassignTasksTopicIntegration(t *testing.T) {
	service, ctx, cleanup := newIntegrationService(t)
	defer cleanup()

	exam := createExam(t, ctx, service, "reassign_"+uuid.Must(uuid.NewV7()).String())
	year := createYear(t, ctx, service, exam.ID)
	kim := createKim(t, ctx, service, year.ID, 1, 1, AnswerTypeShort, 1)
	section := createTopic(t, ctx, service, exam.ID, nil, "section", "Раздел")
	topic := createTopic(t, ctx, service, exam.ID, &section.ID, "topic", "Крупная тема")
	subtopic := createTopic(t, ctx, service, exam.ID, &topic.ID, "subtopic", "Подтема")

	if _, err := service.SetKimTopics(ctx, kim.ID, []KimTopicInput{
		{TopicID: topic.ID, Weight: 1},
		{TopicID: subtopic.ID, Weight: 1},
	}); err != nil {
		t.Fatalf("связать темы: %v", err)
	}

	draft := createTask(t, ctx, service, year.ID, kim.ID, topic.ID, "Черновик на крупной теме")
	published := publishNumberTask(t, ctx, service, year.ID, kim.ID, topic.ID, "Опубликованное на крупной теме")
	createTask(t, ctx, service, year.ID, kim.ID, subtopic.ID, "Уже на подтеме")

	result, err := service.ReassignTasksTopic(ctx, ReassignTasksInput{
		Filter:        TaskFilter{ExamYearID: &year.ID, TopicID: &topic.ID},
		TargetTopicID: subtopic.ID,
	}, nil)
	if err != nil {
		t.Fatalf("переназначить задания: %v", err)
	}
	if result.Updated != 2 || result.Skipped != 0 || len(result.Rejected) != 0 {
		t.Fatalf("результат = %+v", result)
	}

	reloadedDraft, err := service.GetTask(ctx, draft.ID)
	if err != nil {
		t.Fatalf("прочитать черновик: %v", err)
	}
	if reloadedDraft.TopicID == nil || *reloadedDraft.TopicID != subtopic.ID || reloadedDraft.Version != draft.Version {
		t.Fatalf("черновик = %+v", reloadedDraft)
	}
	reloadedPublished, err := service.GetTask(ctx, published.ID)
	if err != nil {
		t.Fatalf("прочитать опубликованное задание: %v", err)
	}
	if reloadedPublished.TopicID == nil || *reloadedPublished.TopicID != subtopic.ID {
		t.Fatalf("опубликованное задание = %+v", reloadedPublished)
	}
	if reloadedPublished.Version != published.Version+1 {
		t.Fatalf("версия = %d, ожидалось %d", reloadedPublished.Version, published.Version+1)
	}
	versions, err := service.ListTaskVersions(ctx, published.ID)
	if err != nil || len(versions) != 1 {
		t.Fatalf("история версий = %v, %d", err, len(versions))
	}

	skipped, err := service.ReassignTasksTopic(ctx, ReassignTasksInput{
		Filter:        TaskFilter{ExamYearID: &year.ID, TopicID: &subtopic.ID},
		TargetTopicID: subtopic.ID,
	}, nil)
	if err != nil {
		t.Fatalf("повторное переназначение: %v", err)
	}
	if skipped.Skipped != 3 || skipped.Updated != 0 {
		t.Fatalf("пропущенные = %+v", skipped)
	}

	_, err = service.ReassignTasksTopic(ctx, ReassignTasksInput{
		Filter:        TaskFilter{ExamYearID: &year.ID},
		TargetTopicID: section.ID,
	}, nil)
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.Field != "target_topic_id" {
		t.Fatalf("раздел как цель: %v", err)
	}

	unlinked := createTopic(t, ctx, service, exam.ID, &topic.ID, "unlinked", "Без связи с КИМ")
	publishedStatus := StatusPublished
	unlinkedResult, err := service.ReassignTasksTopic(ctx, ReassignTasksInput{
		Filter:        TaskFilter{ExamYearID: &year.ID, TopicID: &subtopic.ID, Status: &publishedStatus},
		TargetTopicID: unlinked.ID,
	}, nil)
	if err != nil {
		t.Fatalf("переназначить на несвязанную тему: %v", err)
	}
	if unlinkedResult.Updated != 0 || len(unlinkedResult.Rejected) != 1 {
		t.Fatalf("опубликованное задание на несвязанную тему = %+v", unlinkedResult)
	}

	foreignExam := createExam(t, ctx, service, "foreign_"+uuid.Must(uuid.NewV7()).String())
	foreignYear := createYear(t, ctx, service, foreignExam.ID)
	foreignKim := createKim(t, ctx, service, foreignYear.ID, 1, 1, AnswerTypeShort, 1)
	foreignSection := createTopic(t, ctx, service, foreignExam.ID, nil, "section", "Раздел")
	foreignTopic := createTopic(t, ctx, service, foreignExam.ID, &foreignSection.ID, "topic", "Чужая тема")
	if _, err := service.SetKimTopics(ctx, foreignKim.ID, []KimTopicInput{{TopicID: foreignTopic.ID, Weight: 1}}); err != nil {
		t.Fatalf("связать чужую тему: %v", err)
	}
	createTask(t, ctx, service, foreignYear.ID, foreignKim.ID, foreignTopic.ID, "Чужое задание уникальное")

	foreignResult, err := service.ReassignTasksTopic(ctx, ReassignTasksInput{
		Filter:        TaskFilter{Query: "Чужое задание уникальное"},
		TargetTopicID: subtopic.ID,
	}, nil)
	if err != nil {
		t.Fatalf("переназначить чужое задание: %v", err)
	}
	if len(foreignResult.Rejected) != 1 {
		t.Fatalf("отклонённые = %+v, ожидалось одно задание другого трека", foreignResult.Rejected)
	}
}
