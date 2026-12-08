package learning

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

// TestSubtopicScenarioIntegration проверяет сквозной сценарий переноса
// заданий крупной темы на подтемы и пересоздания подтем с теми же кодами.
func TestSubtopicScenarioIntegration(t *testing.T) {
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL, 0, 2)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	// t.Cleanup выполняется после defer, поэтому пул закрывается последним.
	t.Cleanup(pool.Close)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	contentService := content.NewService(content.NewPgRepository(), pool, db.NewTxManager(pool), clock.New(), nil, logger)

	exam, err := contentService.CreateExam(ctx, content.ExamInput{
		Code: "scenario_" + uuid.Must(uuid.NewV7()).String(), Title: "Сценарий", Subject: "math",
	})
	if err != nil {
		t.Fatalf("создать трек: %v", err)
	}
	if _, err := contentService.PublishExam(ctx, exam.ID); err != nil {
		t.Fatalf("опубликовать трек: %v", err)
	}
	year, err := contentService.CreateExamYear(ctx, content.ExamYearInput{ExamID: exam.ID, Year: 2027, DurationMinutes: 180})
	if err != nil {
		t.Fatalf("создать год: %v", err)
	}
	if _, err := contentService.PublishExamYear(ctx, year.ID); err != nil {
		t.Fatalf("опубликовать год: %v", err)
	}
	kim, err := contentService.CreateKimNumber(ctx, content.KimNumberInput{
		ExamYearID: year.ID, Number: 1, Part: 1, AnswerType: content.AnswerTypeShort, MaxPrimaryScore: 1,
	})
	if err != nil {
		t.Fatalf("создать номер КИМ: %v", err)
	}
	section, err := contentService.CreateTopic(ctx, content.TopicInput{ExamID: exam.ID, Code: "s", Title: "Раздел", OrderIndex: 1})
	if err != nil {
		t.Fatalf("создать раздел: %v", err)
	}
	topic, err := contentService.CreateTopic(ctx, content.TopicInput{
		ExamID: exam.ID, ParentID: &section.ID, Code: "t", Title: "Крупная тема", OrderIndex: 1,
	})
	if err != nil {
		t.Fatalf("создать крупную тему: %v", err)
	}
	if _, err := contentService.SetKimTopics(ctx, kim.ID, []content.KimTopicInput{{TopicID: topic.ID, Weight: 1}}); err != nil {
		t.Fatalf("связать тему: %v", err)
	}
	if _, err := contentService.ReplaceSubtopics(ctx, topic.ID, []content.SubtopicInput{
		{Code: "t/sub", Title: "Подтема", OrderIndex: 1},
	}); err != nil {
		t.Fatalf("создать подтему: %v", err)
	}
	subtopics, err := contentService.ListTopics(ctx, content.TopicFilter{ParentID: &topic.ID, Limit: 10})
	if err != nil || len(subtopics) != 1 {
		t.Fatalf("прочитать подтемы: %v, %d", err, len(subtopics))
	}
	subtopic := subtopics[0]

	task, err := contentService.CreateTask(ctx, content.TaskInput{
		ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: &topic.ID,
		Difficulty: content.DifficultyEasy, StatementMD: "Задание сценария",
		AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["1"]}`), Source: "seed",
	})
	if err != nil {
		t.Fatalf("создать задание: %v", err)
	}
	if _, err := contentService.PublishTask(ctx, task.ID); err != nil {
		t.Fatalf("опубликовать задание: %v", err)
	}

	units, err := contentService.ListLearningUnits(ctx, year.ID, supportedKinds())
	if err != nil || len(units) != 1 || units[0] != topic.ID {
		t.Fatalf("до переноса единицы = %v, %v", units, err)
	}

	if _, err := contentService.TransferKimTopicsToSubtopics(ctx, content.KimTopicTransferInput{
		TopicID: topic.ID, KimNumberID: kim.ID, Weights: map[uuid.UUID]float64{subtopic.ID: 1},
	}); err != nil {
		t.Fatalf("перенести связь: %v", err)
	}
	if _, err := contentService.ReassignTasksTopic(ctx, content.ReassignTasksInput{
		Filter: content.TaskFilter{ExamYearID: &year.ID, TopicID: &topic.ID}, TargetTopicID: subtopic.ID,
	}); err != nil {
		t.Fatalf("переназначить задание: %v", err)
	}

	units, err = contentService.ListLearningUnits(ctx, year.ID, supportedKinds())
	if err != nil || len(units) != 1 || units[0] != subtopic.ID {
		t.Fatalf("после переноса единицы = %v, %v", units, err)
	}

	userID := uuid.New()
	t.Cleanup(func() {
		background := context.Background()
		_, _ = pool.Exec(background, `DELETE FROM learning.sessions WHERE user_id = $1`, userID)
		_, _ = pool.Exec(background, `DELETE FROM learning.study_plans WHERE user_id = $1`, userID)
		_, _ = pool.Exec(background, `DELETE FROM learning.topic_mastery WHERE user_id = $1`, userID)
		_, _ = pool.Exec(background, `DELETE FROM learning.kim_mastery WHERE user_id = $1`, userID)
		_, _ = pool.Exec(background, `DELETE FROM content.task_versions WHERE task_id = $1`, task.ID)
		_, _ = pool.Exec(background, `DELETE FROM content.tasks WHERE exam_year_id = $1`, year.ID)
		_, _ = pool.Exec(background, `DELETE FROM content.kim_topics WHERE kim_number_id = $1`, kim.ID)
		_, _ = pool.Exec(background, `DELETE FROM content.topics WHERE exam_id = $1`, exam.ID)
		_, _ = pool.Exec(background, `DELETE FROM content.kim_numbers WHERE exam_year_id = $1`, year.ID)
		_, _ = pool.Exec(background, `DELETE FROM content.exam_years WHERE exam_id = $1`, exam.ID)
		_, _ = pool.Exec(background, `DELETE FROM content.exams WHERE id = $1`, exam.ID)
	})

	goals := &fakeGoalProvider{}
	service := NewService(NewPgRepository(), pool, db.NewTxManager(pool), clock.New(), goals, contentService, nil, logger)
	examDate := time.Now().UTC().AddDate(0, 0, 30).Format(dateLayout)
	if _, err := service.SetupGoal(ctx, userID, GoalInput{
		ExamCode: exam.Code, ExamDate: examDate, TargetScore: 60, WeeklyMinutes: 300,
	}); err != nil {
		t.Fatalf("сохранить цель: %v", err)
	}

	gaps, err := service.Gaps(ctx, userID)
	if err != nil {
		t.Fatalf("карта пробелов: %v", err)
	}
	if len(gaps.Topics) != 1 || gaps.Topics[0] != subtopic.Title {
		t.Fatalf("строки карты = %v, ожидалась только подтема", gaps.Topics)
	}

	planView, err := service.PlanView(ctx, userID)
	if err != nil {
		t.Fatalf("план: %v", err)
	}
	for _, week := range planView.Weeks {
		for _, item := range week.Items {
			if item.Item.TopicID == nil {
				continue
			}
			if *item.Item.TopicID != subtopic.ID {
				t.Fatalf("план ссылается на тему %s вместо подтемы", *item.Item.TopicID)
			}
		}
	}

	if _, err := contentService.ReplaceSubtopics(ctx, topic.ID, []content.SubtopicInput{
		{Code: subtopic.Code, Title: "Подтема обновлённая", OrderIndex: 1},
	}); err != nil {
		t.Fatalf("пересоздать подтемы: %v", err)
	}
	reloaded, err := contentService.GetTask(ctx, task.ID)
	if err != nil {
		t.Fatalf("прочитать задание: %v", err)
	}
	if reloaded.TopicID == nil || *reloaded.TopicID != subtopic.ID {
		t.Fatal("задание должно сохранить привязку к подтеме при пересоздании по коду")
	}
}
