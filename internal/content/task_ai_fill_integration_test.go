package content

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand"
	"os"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type sequenceClock struct {
	mu      sync.Mutex
	current time.Time
}

func newSequenceClock() *sequenceClock {
	// Наносекунды в моменте времени проверяют совпадение UpdatedAt после
	// записи в PostgreSQL с точностью до микросекунд.
	return &sequenceClock{current: time.Date(2026, 12, 20, 10, 0, 0, 123456789, time.UTC)}
}

func (c *sequenceClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.current
	c.current = c.current.Add(time.Second)

	return now
}

func newAIFillIntegrationService(t *testing.T, ctx context.Context) (*Service, *PgRepository) {
	t.Helper()
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}
	pool, err := db.Open(ctx, databaseURL, 0, 2)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(pool.Close)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("начать транзакцию: %v", err)
	}
	t.Cleanup(func() {
		_ = tx.Rollback(context.Background())
	})
	repo := NewPgRepository()
	service := NewService(repo, tx, txOnly{tx: tx}, newSequenceClock(), rand.New(rand.NewSource(1)), discardLogger())

	return service, repo
}

func sortTaskIDs(tasks []Task) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(tasks))
	for _, task := range tasks {
		ids = append(ids, task.ID)
	}
	sort.Slice(ids, func(i, j int) bool {
		return ids[i].String() < ids[j].String()
	})

	return ids
}

func sortedUUIDs(ids ...uuid.UUID) []uuid.UUID {
	result := append([]uuid.UUID(nil), ids...)
	sort.Slice(result, func(i, j int) bool {
		return result[i].String() < result[j].String()
	})

	return result
}

func sameUUIDList(first, second []uuid.UUID) bool {
	if len(first) != len(second) {
		return false
	}
	for index := range first {
		if first[index] != second[index] {
			return false
		}
	}

	return true
}

func TestTaskAIFillStatsAndCandidatesIntegration(t *testing.T) {
	ctx := context.Background()
	service, _ := newAIFillIntegrationService(t, ctx)
	exam := createExam(t, ctx, service, "it_ai_fill_stats_"+uuid.Must(uuid.NewV7()).String())
	year := createYear(t, ctx, service, exam.ID)
	kim := createKim(t, ctx, service, year.ID, 1, 1, AnswerTypeShort, 1)

	section := createTopic(t, ctx, service, exam.ID, nil, "ai-section", "Раздел")
	topic := createTopic(t, ctx, service, exam.ID, &section.ID, "ai-topic", "Крупная тема")
	subtopic := createTopic(t, ctx, service, exam.ID, &topic.ID, "ai-sub", "Подтема")
	if _, err := service.SetKimTopics(ctx, kim.ID, []KimTopicInput{{TopicID: subtopic.ID, Weight: 1}}); err != nil {
		t.Fatalf("связать тему с КИМ: %v", err)
	}

	create := func(statement string, topicID *uuid.UUID, reference, answer string) *Task {
		t.Helper()
		task, err := service.CreateTask(ctx, TaskInput{
			ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: topicID,
			Difficulty: DifficultyEasy, StatementMD: statement,
			AnswerSpec:          json.RawMessage(`{"kind":"number","accepted":["1"]}`),
			ReferenceSolutionMD: reference, AnswerDisplay: answer, Source: "seed",
		})
		if err != nil {
			t.Fatalf("создать задание %q: %v", statement, err)
		}

		return task
	}

	noTopic := create("Задание без темы", nil, "", "")
	nonSubtopic := create("Задание на крупной теме", &topic.ID, "Решение", "1")
	noSolution := create("Нет решения", &subtopic.ID, "", "1")
	noAnswer := create("Нет ответа", &subtopic.ID, "Решение", "   ")
	illustration := create("Только рисунок", &subtopic.ID,
		"Решение\n```illustration\nkind: geometry\ncaption: Чертёж\nbrief: Описание\n```", "1")
	full := create("Полное задание", &subtopic.ID, "Решение", "1")
	overlap := create("Пересечение", &subtopic.ID, "", "")

	published := create("Опубликованное пустое", &subtopic.ID, "", "")
	if _, err := service.PublishTask(ctx, published.ID, nil); err != nil {
		t.Fatalf("опубликовать задание: %v", err)
	}
	archived := create("Архивное пустое", &subtopic.ID, "", "")
	if _, err := service.PublishTask(ctx, archived.ID, nil); err != nil {
		t.Fatalf("опубликовать архивное задание: %v", err)
	}
	if _, err := service.ArchiveTask(ctx, archived.ID, nil); err != nil {
		t.Fatalf("архивировать задание: %v", err)
	}

	stats, err := service.TaskAIFillStats(ctx, TaskFilter{})
	if err != nil {
		t.Fatalf("статистика: %v", err)
	}
	wantStats := TaskAIFillStats{
		TopicMissing: 2, SolutionMissing: 3, AnswerMissing: 3, IllustrationsMissing: 1, All: 6,
	}
	if stats != wantStats {
		t.Fatalf("статистика = %+v, ожидалось %+v", stats, wantStats)
	}

	candidates, err := service.ListTaskAIFillCandidates(ctx, TaskFilter{}, 20)
	if err != nil {
		t.Fatalf("выборка кандидатов: %v", err)
	}
	wantIDs := sortedUUIDs(noTopic.ID, nonSubtopic.ID, noSolution.ID, noAnswer.ID, illustration.ID, overlap.ID)
	if got := sortTaskIDs(candidates); !sameUUIDList(got, wantIDs) {
		t.Fatalf("кандидаты = %v, ожидалось %v", got, wantIDs)
	}
	for _, task := range candidates {
		if task.ID == full.ID || task.ID == published.ID || task.ID == archived.ID {
			t.Fatalf("в выборку попало заполненное или не-черновик задание: %+v", task)
		}
	}

	limited, err := service.ListTaskAIFillCandidates(ctx, TaskFilter{}, 2)
	if err != nil {
		t.Fatalf("выборка с лимитом: %v", err)
	}
	if len(limited) != 2 || !sameUUIDList(sortTaskIDs(limited), wantIDs[:2]) {
		t.Fatalf("выборка с лимитом = %v, ожидалось %v", sortTaskIDs(limited), wantIDs[:2])
	}

	draft := StatusDraft
	draftStats, err := service.TaskAIFillStats(ctx, TaskFilter{Status: &draft})
	if err != nil || draftStats != wantStats {
		t.Fatalf("статистика черновиков = %+v, ошибка %v", draftStats, err)
	}
	for _, status := range []Status{StatusPublished, StatusArchived} {
		status := status
		got, err := service.TaskAIFillStats(ctx, TaskFilter{Status: &status})
		if err != nil || got.All != 0 {
			t.Fatalf("статистика статуса %s = %+v, ошибка %v", status, got, err)
		}
		items, err := service.ListTaskAIFillCandidates(ctx, TaskFilter{Status: &status}, 10)
		if err != nil || len(items) != 0 {
			t.Fatalf("выборка статуса %s = %d, ошибка %v", status, len(items), err)
		}
	}

	otherYear := uuid.Must(uuid.NewV7())
	filtered, err := service.TaskAIFillStats(ctx, TaskFilter{ExamYearID: &otherYear})
	if err != nil || filtered.All != 0 {
		t.Fatalf("фильтр чужого года = %+v, ошибка %v", filtered, err)
	}
	byYear, err := service.TaskAIFillStats(ctx, TaskFilter{ExamYearID: &year.ID, KimNumberID: &kim.ID})
	if err != nil || byYear != wantStats {
		t.Fatalf("фильтр года и КИМ = %+v, ошибка %v", byYear, err)
	}
	byTopic, err := service.TaskAIFillStats(ctx, TaskFilter{TopicID: &subtopic.ID})
	if err != nil {
		t.Fatalf("фильтр темы: %v", err)
	}
	wantTopicStats := TaskAIFillStats{SolutionMissing: 2, AnswerMissing: 2, IllustrationsMissing: 1, All: 4}
	if byTopic != wantTopicStats {
		t.Fatalf("статистика по теме = %+v, ожидалось %+v", byTopic, wantTopicStats)
	}
	byQuery, err := service.TaskAIFillStats(ctx, TaskFilter{Query: "только рисунок"})
	if err != nil {
		t.Fatalf("фильтр поиска: %v", err)
	}
	wantQuery := TaskAIFillStats{IllustrationsMissing: 1, All: 1}
	if byQuery != wantQuery {
		t.Fatalf("статистика по поиску = %+v, ожидалось %+v", byQuery, wantQuery)
	}
	searchCandidates, err := service.ListTaskAIFillCandidates(ctx, TaskFilter{Query: "только рисунок"}, 10)
	if err != nil || len(searchCandidates) != 1 || searchCandidates[0].ID != illustration.ID {
		t.Fatalf("выборка по поиску = %+v, ошибка %v", searchCandidates, err)
	}
	byID, err := service.TaskAIFillStats(ctx, TaskFilter{TaskID: &illustration.ID})
	if err != nil {
		t.Fatalf("фильтр по ID задания: %v", err)
	}
	if byID != wantQuery {
		t.Fatalf("статистика по ID задания = %+v, ожидалось %+v", byID, wantQuery)
	}
	byIDCandidates, err := service.ListTaskAIFillCandidates(ctx, TaskFilter{TaskID: &illustration.ID}, 10)
	if err != nil || len(byIDCandidates) != 1 || byIDCandidates[0].ID != illustration.ID {
		t.Fatalf("выборка по ID задания = %+v, ошибка %v", byIDCandidates, err)
	}
}

func TestTaskAIFillMarksAndApplyStepIntegration(t *testing.T) {
	ctx := context.Background()
	service, _ := newAIFillIntegrationService(t, ctx)
	exam := createExam(t, ctx, service, "it_ai_fill_marks_"+uuid.Must(uuid.NewV7()).String())
	year := createYear(t, ctx, service, exam.ID)
	kim1 := createKim(t, ctx, service, year.ID, 1, 1, AnswerTypeShort, 1)
	kim2 := createKim(t, ctx, service, year.ID, 2, 1, AnswerTypeShort, 1)

	section := createTopic(t, ctx, service, exam.ID, nil, "marks-section", "Раздел")
	topic := createTopic(t, ctx, service, exam.ID, &section.ID, "marks-topic", "Крупная тема")
	sub1 := createTopic(t, ctx, service, exam.ID, &topic.ID, "marks-sub1", "Подтема 1")
	sub2 := createTopic(t, ctx, service, exam.ID, &topic.ID, "marks-sub2", "Подтема 2")
	if _, err := service.SetKimTopics(ctx, kim1.ID, []KimTopicInput{{TopicID: sub1.ID, Weight: 1}, {TopicID: sub2.ID, Weight: 1}}); err != nil {
		t.Fatalf("связать КИМ 1: %v", err)
	}
	if _, err := service.SetKimTopics(ctx, kim2.ID, []KimTopicInput{{TopicID: sub2.ID, Weight: 1}}); err != nil {
		t.Fatalf("связать КИМ 2: %v", err)
	}
	actor := &TaskChangeActor{ID: uuid.Must(uuid.NewV7()), Role: "methodist"}

	create := func(statement string, topicID *uuid.UUID, reference, answer string) *Task {
		t.Helper()
		task, err := service.CreateTask(ctx, TaskInput{
			ExamYearID: year.ID, KimNumberID: kim1.ID, TopicID: topicID,
			Difficulty: DifficultyEasy, StatementMD: statement,
			AnswerSpec:          json.RawMessage(`{"kind":"number","accepted":["1"]}`),
			ReferenceSolutionMD: reference, AnswerDisplay: answer, Source: "seed",
		})
		if err != nil {
			t.Fatalf("создать задание %q: %v", statement, err)
		}

		return task
	}
	aiFillChanges := func(taskID uuid.UUID) []TaskChange {
		t.Helper()
		changes, err := service.ListTaskChanges(ctx, taskID, nil, 100)
		if err != nil {
			t.Fatalf("история задания: %v", err)
		}
		result := make([]TaskChange, 0)
		for _, change := range changes {
			if change.Action == TaskChangeAIFill {
				result = append(result, change)
			}
		}

		return result
	}
	fieldNames := func(fields []TaskChangeField) map[string]bool {
		result := make(map[string]bool, len(fields))
		for _, field := range fields {
			result[field.Field] = true
		}

		return result
	}

	topicTask := create("Задание для шага темы", nil, "", "")
	applied, err := service.ApplyTaskAIFillStep(ctx, topicTask.ID, topicTask.UpdatedAt, TaskAIFillStepPatch{
		TopicID: &sub2.ID, KimNumberID: &kim2.ID,
	}, actor)
	if err != nil {
		t.Fatalf("шаг темы и КИМ: %v", err)
	}
	if applied.Task.TopicID == nil || *applied.Task.TopicID != sub2.ID ||
		applied.Task.KimNumberID != kim2.ID || applied.Task.Version != topicTask.Version ||
		applied.Task.Status != StatusDraft || !applied.Task.TopicIsSubtopic {
		t.Fatalf("задание после шага темы = %+v", applied.Task)
	}
	if len(applied.ChangedFields) != 2 {
		t.Fatalf("изменившиеся поля шага темы = %+v", applied.ChangedFields)
	}
	if names := fieldNames(applied.ChangedFields); !names["topic_id"] || !names["kim_number_id"] {
		t.Fatalf("поля шага темы = %+v", applied.ChangedFields)
	}
	current, err := service.GetTask(ctx, topicTask.ID)
	if err != nil {
		t.Fatalf("прочитать задание: %v", err)
	}
	if current.KimChangedAt == nil || current.PreviousKimNumber == nil || *current.PreviousKimNumber != 1 {
		t.Fatalf("метка изменения КИМ не сохранена: %+v", current)
	}
	history := aiFillChanges(topicTask.ID)
	if len(history) != 1 || history[0].ActorID != actor.ID || history[0].ActorRole != actor.Role {
		t.Fatalf("журнал AI-заполнения = %+v", history)
	}
	if names := fieldNames(history[0].Changes); !names["topic_id"] || !names["kim_number_id"] || len(history[0].Changes) != 2 {
		t.Fatalf("дельта шага темы = %+v", history[0].Changes)
	}

	solution := "Решение с формулой $x^2$"
	answer := "42"
	applied, err = service.ApplyTaskAIFillStep(ctx, topicTask.ID, applied.Task.UpdatedAt, TaskAIFillStepPatch{
		ReferenceSolutionMD: &solution, AnswerDisplay: &answer,
	}, actor)
	if err != nil {
		t.Fatalf("шаг решения и ответа: %v", err)
	}
	if applied.Task.ReferenceSolutionMD != solution || applied.Task.AnswerDisplay != answer || applied.Task.Version != topicTask.Version {
		t.Fatalf("задание после шага решения = %+v", applied.Task)
	}
	if names := fieldNames(applied.ChangedFields); len(applied.ChangedFields) != 2 || !names["reference_solution_md"] || !names["answer_display"] {
		t.Fatalf("поля шага решения = %+v", applied.ChangedFields)
	}

	illustrationText := "Решение с рисунком\n\n![Чертёж](/drawings/" + uuid.Must(uuid.NewV7()).String() + ".svg)"
	applied, err = service.ApplyTaskAIFillStep(ctx, topicTask.ID, applied.Task.UpdatedAt, TaskAIFillStepPatch{
		ReferenceSolutionMD: &illustrationText,
	}, actor)
	if err != nil {
		t.Fatalf("шаг рисунка: %v", err)
	}
	if applied.Task.ReferenceSolutionMD != illustrationText || applied.Task.AnswerDisplay != answer {
		t.Fatalf("шаг рисунка изменил ответ или не сохранил решение: %+v", applied.Task)
	}
	if len(applied.ChangedFields) != 1 || applied.ChangedFields[0].Field != "reference_solution_md" {
		t.Fatalf("поля шага рисунка = %+v", applied.ChangedFields)
	}
	current, err = service.GetTask(ctx, topicTask.ID)
	if err != nil || current.PreviousKimNumber == nil || *current.PreviousKimNumber != 1 {
		t.Fatalf("метка КИМ пропала после шага рисунка: %+v, ошибка %v", current, err)
	}

	sameSolutionTask := create("Совпавшее решение", &sub1.ID, "Старое решение", "")
	sameSolution := "Старое решение"
	newAnswer := "Новый ответ"
	applied, err = service.ApplyTaskAIFillStep(ctx, sameSolutionTask.ID, sameSolutionTask.UpdatedAt, TaskAIFillStepPatch{
		ReferenceSolutionMD: &sameSolution, AnswerDisplay: &newAnswer,
	}, actor)
	if err != nil {
		t.Fatalf("шаг с совпавшим решением: %v", err)
	}
	if len(applied.ChangedFields) != 1 || applied.ChangedFields[0].Field != "answer_display" {
		t.Fatalf("совпавшее поле попало в изменения: %+v", applied.ChangedFields)
	}
	history = aiFillChanges(sameSolutionTask.ID)
	if len(history) != 1 || len(history[0].Changes) != 1 || history[0].Changes[0].Field != "answer_display" {
		t.Fatalf("журнал с совпавшим решением = %+v", history)
	}

	invalidTask := create("Ошибочный шаг", &sub1.ID, "Было", "1")
	invalidSolution := "$x^{2$"
	_, err = service.ApplyTaskAIFillStep(ctx, invalidTask.ID, invalidTask.UpdatedAt, TaskAIFillStepPatch{
		ReferenceSolutionMD: &invalidSolution,
	}, actor)
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.Field != "reference_solution_md" {
		t.Fatalf("ошибка шага = %v, ожидалась ValidationError reference_solution_md", err)
	}
	afterInvalid, err := service.GetTask(ctx, invalidTask.ID)
	if err != nil || afterInvalid.ReferenceSolutionMD != "Было" || afterInvalid.Version != invalidTask.Version {
		t.Fatalf("ошибочный шаг изменил задание: %+v, ошибка %v", afterInvalid, err)
	}
	if len(aiFillChanges(invalidTask.ID)) != 0 {
		t.Fatal("ошибочный шаг записал изменение в журнал")
	}

	conflictTask := create("Конфликт ручной правки", &sub1.ID, "Старое решение", "1")
	input := taskInputFromTask(*conflictTask)
	input.StatementMD = "Ручная правка"
	if _, err := service.UpdateTask(ctx, conflictTask.ID, input, actor); err != nil {
		t.Fatalf("ручное сохранение: %v", err)
	}
	overwrite := "Новое решение"
	_, err = service.ApplyTaskAIFillStep(ctx, conflictTask.ID, conflictTask.UpdatedAt, TaskAIFillStepPatch{
		ReferenceSolutionMD: &overwrite,
	}, actor)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("ошибка конфликта = %v, ожидался ErrConflict", err)
	}
	afterConflict, err := service.GetTask(ctx, conflictTask.ID)
	if err != nil || afterConflict.ReferenceSolutionMD != "Старое решение" || afterConflict.StatementMD != "Ручная правка" {
		t.Fatalf("конфликтный шаг перезаписал ручные правки: %+v, ошибка %v", afterConflict, err)
	}
	if len(aiFillChanges(conflictTask.ID)) != 0 {
		t.Fatal("конфликтный шаг записал изменение в журнал")
	}

	t.Run("ручное сохранение снимает обе метки и сохраняет историю AI", func(t *testing.T) {
		task := create("Ручное сохранение меток", &sub1.ID, "AI решение", "1")
		solution := "AI решение 2"
		if _, err := service.ApplyTaskAIFillStep(ctx, task.ID, task.UpdatedAt, TaskAIFillStepPatch{
			ReferenceSolutionMD: &solution,
		}, actor); err != nil {
			t.Fatalf("AI-шаг: %v", err)
		}
		if err := service.MarkTaskAIFillError(ctx, task.ID, TaskAIFillStepIllustrations, "ошибка рисунка"); err != nil {
			t.Fatalf("метка ошибки: %v", err)
		}
		if err := service.MarkTaskAIFillKimChange(ctx, task.ID, 5); err != nil {
			t.Fatalf("метка КИМ: %v", err)
		}
		current, err := service.GetTask(ctx, task.ID)
		if err != nil {
			t.Fatalf("прочитать задание: %v", err)
		}
		input := taskInputFromTask(*current)
		input.Difficulty = DifficultyHard
		if _, err := service.UpdateTask(ctx, task.ID, input, actor); err != nil {
			t.Fatalf("ручное сохранение: %v", err)
		}
		after, err := service.GetTask(ctx, task.ID)
		if err != nil {
			t.Fatalf("прочитать задание после сохранения: %v", err)
		}
		if after.AIFillErrorStep != "" || after.AIFillErrorMessage != "" || after.AIFillFailedAt != nil ||
			after.KimChangedAt != nil || after.PreviousKimNumber != nil {
			t.Fatalf("метки не сняты ручным сохранением: %+v", after)
		}
		if len(aiFillChanges(task.ID)) == 0 {
			t.Fatal("история AI-заполнения не сохранилась после снятия меток")
		}
	})

	t.Run("принятие темы снимает метки", func(t *testing.T) {
		task := create("Принятие темы меток", &sub1.ID, "Решение", "1")
		if err := service.MarkTaskAIFillError(ctx, task.ID, TaskAIFillStepTopic, "ошибка"); err != nil {
			t.Fatalf("метка ошибки: %v", err)
		}
		if err := service.MarkTaskAIFillKimChange(ctx, task.ID, 3); err != nil {
			t.Fatalf("метка КИМ: %v", err)
		}
		if _, err := service.SetTaskTopic(ctx, task.ID, sub2.ID, actor); err != nil {
			t.Fatalf("принять тему: %v", err)
		}
		after, err := service.GetTask(ctx, task.ID)
		if err != nil || after.AIFillErrorStep != "" || after.KimChangedAt != nil {
			t.Fatalf("метки не сняты принятием темы: %+v, ошибка %v", after, err)
		}
	})

	t.Run("переназначение темы снимает метки", func(t *testing.T) {
		task := create("ReassignMark", &sub1.ID, "Решение", "1")
		if err := service.MarkTaskAIFillError(ctx, task.ID, TaskAIFillStepTopic, "ошибка"); err != nil {
			t.Fatalf("метка ошибки: %v", err)
		}
		if err := service.MarkTaskAIFillKimChange(ctx, task.ID, 3); err != nil {
			t.Fatalf("метка КИМ: %v", err)
		}
		if _, err := service.ReassignTasksTopic(ctx, ReassignTasksInput{
			Filter: TaskFilter{Query: "ReassignMark"}, TargetTopicID: sub2.ID,
		}, actor); err != nil {
			t.Fatalf("переназначить тему: %v", err)
		}
		after, err := service.GetTask(ctx, task.ID)
		if err != nil || after.AIFillErrorStep != "" || after.KimChangedAt != nil {
			t.Fatalf("метки не сняты переназначением: %+v, ошибка %v", after, err)
		}
	})

	t.Run("смена статуса снимает метки", func(t *testing.T) {
		task := create("Смена статуса меток", &sub1.ID, "Решение", "1")
		mark := func() {
			t.Helper()
			if err := service.MarkTaskAIFillError(ctx, task.ID, TaskAIFillStepSolution, "ошибка"); err != nil {
				t.Fatalf("метка ошибки: %v", err)
			}
			if err := service.MarkTaskAIFillKimChange(ctx, task.ID, 3); err != nil {
				t.Fatalf("метка КИМ: %v", err)
			}
		}
		checkCleared := func(step string) {
			t.Helper()
			after, err := service.GetTask(ctx, task.ID)
			if err != nil {
				t.Fatalf("%s: прочитать задание: %v", step, err)
			}
			if after.AIFillErrorStep != "" || after.AIFillErrorMessage != "" || after.KimChangedAt != nil || after.PreviousKimNumber != nil {
				t.Fatalf("%s: метки не сняты: %+v", step, after)
			}
		}
		mark()
		if _, err := service.PublishTask(ctx, task.ID, actor); err != nil {
			t.Fatalf("опубликовать: %v", err)
		}
		checkCleared("публикация")
		mark()
		if _, err := service.ArchiveTask(ctx, task.ID, actor); err != nil {
			t.Fatalf("архивировать: %v", err)
		}
		checkCleared("архивация")
		mark()
		if _, err := service.DraftTask(ctx, task.ID, actor); err != nil {
			t.Fatalf("вернуть в черновик: %v", err)
		}
		checkCleared("черновик")
	})

	t.Run("успешное завершение снимает ошибку, но сохраняет метку КИМ", func(t *testing.T) {
		task := create("Завершение AI", &sub1.ID, "AI решение", "1")
		if err := service.MarkTaskAIFillKimChange(ctx, task.ID, 9); err != nil {
			t.Fatalf("метка КИМ: %v", err)
		}
		if err := service.MarkTaskAIFillError(ctx, task.ID, TaskAIFillStepIllustrations, "сбой рисунка"); err != nil {
			t.Fatalf("метка ошибки: %v", err)
		}
		if err := service.CompleteTaskAIFill(ctx, task.ID); err != nil {
			t.Fatalf("завершить AI-заполнение: %v", err)
		}
		after, err := service.GetTask(ctx, task.ID)
		if err != nil {
			t.Fatalf("прочитать задание: %v", err)
		}
		if after.AIFillErrorStep != "" || after.AIFillErrorMessage != "" || after.AIFillFailedAt != nil {
			t.Fatalf("метка ошибки не снята: %+v", after)
		}
		if after.KimChangedAt == nil || after.PreviousKimNumber == nil || *after.PreviousKimNumber != 9 {
			t.Fatalf("метка КИМ пропала после завершения: %+v", after)
		}
	})

	t.Run("удаление задания удаляет метки", func(t *testing.T) {
		task := create("Удаление меток", &sub1.ID, "Решение", "1")
		if err := service.MarkTaskAIFillError(ctx, task.ID, TaskAIFillStepTopic, "ошибка"); err != nil {
			t.Fatalf("метка ошибки: %v", err)
		}
		if err := service.MarkTaskAIFillKimChange(ctx, task.ID, 3); err != nil {
			t.Fatalf("метка КИМ: %v", err)
		}
		if err := service.DeleteTask(ctx, task.ID); err != nil {
			t.Fatalf("удалить задание: %v", err)
		}
		// После удаления задания обращение к нему возвращает ErrNotFound.
		if _, err := service.GetTask(ctx, task.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("удалённое задание доступно: %v", err)
		}
		var marks int
		if err := service.db.QueryRow(ctx, `SELECT COUNT(*) FROM content.task_ai_fill_marks WHERE task_id = $1`, task.ID).Scan(&marks); err != nil {
			t.Fatalf("посчитать метки удалённого задания: %v", err)
		}
		if marks != 0 {
			t.Fatalf("после удаления задания осталось меток: %d", marks)
		}
	})
}
