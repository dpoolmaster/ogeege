package learning

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

type testTheoryProvider struct {
	content *content.Service
}

func (p testTheoryProvider) GetPublishedTheory(ctx context.Context, topicID uuid.UUID) (*TheoryMaterial, error) {
	published, err := p.content.GetPublishedTheory(ctx, topicID)
	if err != nil {
		if errors.Is(err, content.ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	ancestors := make([]TheoryAncestor, 0, len(published.Ancestors))
	for _, ancestor := range published.Ancestors {
		ancestors = append(ancestors, TheoryAncestor{
			ID: ancestor.ID, Title: ancestor.Title, NodeType: string(ancestor.NodeType),
		})
	}

	return &TheoryMaterial{
		TopicID: published.Topic.ID, TopicTitle: published.Topic.Title,
		TopicExamID: published.Topic.ExamID, ContentMD: published.Theory.ContentMD,
		Version: published.Theory.Version, Ancestors: ancestors,
	}, nil
}

func (p testTheoryProvider) ListPublishedTheory(ctx context.Context, examID, examYearID uuid.UUID) ([]TheoryGroup, error) {
	groups, err := p.content.ListPublishedTheory(ctx, examID, examYearID)
	if err != nil {
		return nil, err
	}
	result := make([]TheoryGroup, 0, len(groups))
	for _, group := range groups {
		mapped := TheoryGroup{KimNumber: group.KimNumber}
		if group.KimNumberID != nil {
			id := *group.KimNumberID
			mapped.KimNumberID = &id
		}
		for _, entry := range group.Entries {
			ancestors := make([]TheoryAncestor, 0, len(entry.Ancestors))
			for _, ancestor := range entry.Ancestors {
				ancestors = append(ancestors, TheoryAncestor{
					ID: ancestor.ID, Title: ancestor.Title, NodeType: string(ancestor.NodeType),
				})
			}
			item := TheoryCatalogEntry{
				TopicID: entry.TopicID, TopicTitle: entry.TopicTitle, TopicCode: entry.TopicCode,
				NodeType: string(entry.NodeType), Ancestors: ancestors, KimNumber: entry.KimNumber,
			}
			if entry.KimNumberID != nil {
				id := *entry.KimNumberID
				item.KimNumberID = &id
			}
			mapped.Entries = append(mapped.Entries, item)
		}
		result = append(result, mapped)
	}

	return result, nil
}

func (p testTheoryProvider) TopicsWithPublishedTheory(ctx context.Context, examID uuid.UUID) (map[uuid.UUID]bool, error) {
	return p.content.TopicsWithPublishedTheory(ctx, examID)
}

func TestTheoryScenarioIntegration(t *testing.T) {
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

	txManager := db.NewTxManager(pool)
	clk := clock.New()
	contentService := content.NewService(content.NewPgRepository(), pool, txManager, clk, nil, testLogger())

	exam, err := contentService.CreateExam(ctx, content.ExamInput{
		Code: "theory_it_" + uuid.Must(uuid.NewV7()).String(), Title: "Интеграционный трек", Subject: "math",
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
	section, err := contentService.CreateTopic(ctx, content.TopicInput{ExamID: exam.ID, Code: "algebra", Title: "Алгебра", OrderIndex: 1})
	if err != nil {
		t.Fatalf("создать раздел: %v", err)
	}
	major, err := contentService.CreateTopic(ctx, content.TopicInput{ExamID: exam.ID, ParentID: &section.ID, Code: "equations", Title: "Уравнения", OrderIndex: 1})
	if err != nil {
		t.Fatalf("создать тему: %v", err)
	}
	topic, err := contentService.CreateTopic(ctx, content.TopicInput{ExamID: exam.ID, ParentID: &major.ID, Code: "quadratic", Title: "Квадратные уравнения", OrderIndex: 1})
	if err != nil {
		t.Fatalf("создать подтему: %v", err)
	}
	if _, err := contentService.SetKimTopics(ctx, kim.ID, []content.KimTopicInput{{TopicID: topic.ID, Weight: 1}}); err != nil {
		t.Fatalf("связать тему с КИМ: %v", err)
	}
	theory, err := contentService.CreateTheoryVersion(ctx, content.TheoryInput{
		TopicID:   topic.ID,
		ContentMD: "## Формула\n\n![График](/drawings/01930000-0000-7000-8000-000000000001.svg)\n\nКорень $x^2$.",
	})
	if err != nil {
		t.Fatalf("создать теорию: %v", err)
	}
	if _, err := contentService.PublishTheory(ctx, theory.ID); err != nil {
		t.Fatalf("опубликовать теорию: %v", err)
	}
	task, err := contentService.CreateTask(ctx, content.TaskInput{
		ExamYearID: year.ID, KimNumberID: kim.ID, TopicID: &topic.ID,
		Difficulty: content.DifficultyEasy, StatementMD: "Решите $x^2=4$",
		AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["2"]}`), Source: "seed",
	})
	if err != nil {
		t.Fatalf("создать задание: %v", err)
	}
	if _, err := contentService.PublishTask(ctx, task.ID, nil); err != nil {
		t.Fatalf("опубликовать задание: %v", err)
	}

	userID := uuid.Must(uuid.NewV7())
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM learning.sessions WHERE user_id = $1`, userID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM learning.study_plans WHERE user_id = $1`, userID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM learning.topic_mastery WHERE user_id = $1`, userID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM learning.kim_mastery WHERE user_id = $1`, userID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM learning.answers WHERE session_item_id IN (SELECT id FROM learning.session_items WHERE session_id IN (SELECT id FROM learning.sessions WHERE user_id = $1))`, userID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.tasks WHERE exam_year_id = $1`, year.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exams WHERE id = $1`, exam.ID)
	})

	goals := &fakeGoalProvider{}
	service := NewServiceWithProviders(
		NewPgRepository(), pool, txManager, clk, goals, contentService, nil, nil, nil, testLogger(),
	)
	service.SetTheoryProvider(testTheoryProvider{content: contentService})

	if _, err := service.SetupGoal(ctx, userID, GoalInput{
		ExamCode:      exam.Code,
		ExamDate:      "2027-06-01",
		TargetScore:   60,
		WeeklyMinutes: 300,
	}); err != nil {
		t.Fatalf("сохранить цель и план: %v", err)
	}
	plan, err := service.repo.GetActivePlan(ctx, pool, userID)
	if err != nil {
		t.Fatalf("получить план: %v", err)
	}
	_, items, err := service.loadPlanTree(ctx, plan.ID)
	if err != nil {
		t.Fatalf("прочитать план: %v", err)
	}
	var theoryItem *PlanItem
	for index := range items {
		if items[index].Kind == KindTheory && items[index].TopicID != nil && *items[index].TopicID == topic.ID {
			theoryItem = &items[index]
			break
		}
	}
	if theoryItem == nil {
		t.Fatalf("в плане нет пункта теории по опубликованной теме: %+v", items)
	}

	catalog, err := service.TheoryCatalog(ctx, userID, "")
	if err != nil {
		t.Fatalf("каталог теории: %v", err)
	}
	if len(catalog.Groups) != 1 || len(catalog.Groups[0].Items) != 1 || catalog.Groups[0].Items[0].TopicID != topic.ID {
		t.Fatalf("каталог = %+v", catalog)
	}

	reader, err := service.TheoryReader(ctx, userID, topic.ID, &theoryItem.ID)
	if err != nil {
		t.Fatalf("читалка теории: %v", err)
	}
	if !reader.Available || reader.ContentMD == "" || reader.PlanItemID == nil || *reader.PlanItemID != theoryItem.ID {
		t.Fatalf("читалка = %+v", reader)
	}
	if len(reader.Breadcrumbs) < 4 {
		t.Fatalf("хлебные крошки = %+v", reader.Breadcrumbs)
	}

	if err := service.CompleteTheoryItem(ctx, userID, theoryItem.ID); err != nil {
		t.Fatalf("отметить пункт теории: %v", err)
	}
	if err := service.CompleteTheoryItem(ctx, userID, theoryItem.ID); err != nil {
		t.Fatalf("повторная отметка пункта теории: %v", err)
	}
	done, _, err := service.repo.GetPlanItemForUser(ctx, pool, theoryItem.ID, userID)
	if err != nil || done.Status != ItemDone {
		t.Fatalf("пункт плана = %+v, ошибка %v", done, err)
	}

	session, err := service.StartPractice(ctx, userID, PracticeInput{TopicID: &topic.ID})
	if err != nil {
		t.Fatalf("начать практику по теме: %v", err)
	}
	if session.Kind != SessionKindPractice {
		t.Fatalf("вид сессии = %q", session.Kind)
	}
	sessionItems, err := service.repo.ListSessionItems(ctx, pool, session.ID)
	if err != nil || len(sessionItems) != 1 {
		t.Fatalf("задания практики = %v, %d", err, len(sessionItems))
	}
}
