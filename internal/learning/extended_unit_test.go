package learning

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
)

// extendedOnlyFixture строит структуру трека, где единственная учебная
// единица — тема с опубликованным заданием части 2.
func extendedOnlyFixture() (content.Topic, content.KimNumber, content.KimTopic, *examStructure) {
	topic := content.Topic{ID: uuid.Must(uuid.NewV7()), Title: "Тема только с частью 2", OrderIndex: 1}
	kim := content.KimNumber{ID: uuid.Must(uuid.NewV7()), Number: 20, MaxPrimaryScore: 2}
	link := content.KimTopic{KimNumberID: kim.ID, TopicID: topic.ID, Weight: 1}
	structure := &examStructure{
		Topics: []content.Topic{topic},
		Kims:   []content.KimNumber{kim},
		Links:  []content.KimTopic{link},
		Units:  map[uuid.UUID]bool{topic.ID: true},
	}

	return topic, kim, link, structure
}

func TestExtendedOnlyUnitAppearsInGapsAndPriorities(t *testing.T) {
	topic, kim, link, structure := extendedOnlyFixture()
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	mastery := map[uuid.UUID]TopicMastery{
		topic.ID: {TopicID: topic.ID, Mastery: 0.2, Attempts: 1, LastPracticedAt: &now},
	}

	priorities := BuildPriorities(structure.Topics, structure.Units, ComputeTopicWeights(structure.Topics, structure.Kims, structure.Links), mastery, now)
	if len(priorities) != 1 || priorities[0].TopicID != topic.ID {
		t.Fatalf("приоритеты = %+v, ожидалась тема части 2", priorities)
	}

	view := BuildGapMap(structure.Topics, structure.Units, structure.Kims, []content.KimTopic{link}, mastery, nil, now)
	if len(view.Topics) != 1 || view.Topics[0] != topic.Title {
		t.Fatalf("строки карты = %v, ожидалась тема части 2", view.Topics)
	}
	if len(view.KimNumbers) != 1 || view.KimNumbers[0] != kim.Number {
		t.Fatalf("столбцы карты = %v", view.KimNumbers)
	}
}

func TestExtendedOnlyUnitAppearsInPlan(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	topic, _, _, structure := extendedOnlyFixture()

	priorities := BuildPriorities(structure.Topics, structure.Units, ComputeTopicWeights(structure.Topics, structure.Kims, structure.Links), nil, now)
	weeks := BuildWeekBlueprints(now, now.AddDate(0, 0, 28), 600, priorities, true, nil)

	found := false
	for _, week := range weeks {
		for _, item := range week.Items {
			if item.TopicID != nil && *item.TopicID == topic.ID {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("план должен содержать тему только с частью 2")
	}
}

func TestPracticeStartDataShowsExtendedOnlyTopic(t *testing.T) {
	service, _, provider, _, _, topic, _ := practiceFixture(t, 0)
	provider.units = []uuid.UUID{topic.ID}

	data, err := service.PracticeStartData(context.Background(), uuid.New())
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	want := "topic:" + topic.ID.String()
	for _, choice := range data.Choices {
		if choice.Value == want {
			return
		}
	}
	t.Fatalf("выбор практики = %+v, ожидалась тема части 2", data.Choices)
}

func recalculateFixture(answerStatus AnswerStatus) (*Service, *trialRepo, uuid.UUID) {
	sessionID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	snapshot, _ := json.Marshal(TaskSnapshot{
		TaskID: uuid.Must(uuid.NewV7()), KimNumberID: kimID, TopicID: &topicID, MaxPoints: 2,
		Difficulty: "medium", AnswerSpec: json.RawMessage(`{"kind":"extended"}`),
	})
	answer := Answer{ID: uuid.Must(uuid.NewV7()), SessionItemID: itemID, Status: answerStatus, AwardedPoints: 2}
	if answerStatus == AnswerReviewed {
		answer.IsCorrect = boolPointer(true)
	}
	repo := &trialRepo{
		session: &Session{ID: sessionID, Kind: SessionKindPractice, Status: SessionCompleted},
		items: []SessionItem{{
			ID: itemID, SessionID: sessionID, Position: 1, MaxPoints: 2, TaskSnapshot: snapshot,
		}},
		answers: []Answer{answer},
		result:  &SessionResult{SessionID: sessionID, Status: ResultPendingReview, PrimaryScore: 0},
	}
	service := NewService(repo, nil, fakeTx{}, trialClock{now: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}, nil, &fakeContentProvider{}, nil, testLogger())

	return service, repo, sessionID
}

func TestRecalculatePracticeResultFinalizesAfterReview(t *testing.T) {
	service, repo, sessionID := recalculateFixture(AnswerReviewed)

	if err := service.recalculateTrialResult(context.Background(), nil, sessionID); err != nil {
		t.Fatalf("пересчитать результат: %v", err)
	}
	if repo.result.Status != ResultFinal {
		t.Fatalf("статус = %q, ожидался итоговый", repo.result.Status)
	}
	if repo.result.PrimaryScore != 2 {
		t.Fatalf("первичный балл = %v, ожидалось 2", repo.result.PrimaryScore)
	}
}

func TestRecalculatePracticeResultKeepsPending(t *testing.T) {
	service, repo, sessionID := recalculateFixture(AnswerPending)

	if err := service.recalculateTrialResult(context.Background(), nil, sessionID); err != nil {
		t.Fatalf("пересчитать результат: %v", err)
	}
	if repo.result.Status != ResultPendingReview {
		t.Fatalf("статус = %q, ожидался ожидающий проверки", repo.result.Status)
	}
}

func TestCompletePracticeSkipsUnansweredExtended(t *testing.T) {
	sessionID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	snapshot, err := json.Marshal(TaskSnapshot{
		TaskID: uuid.Must(uuid.NewV7()), KimNumberID: uuid.Must(uuid.NewV7()), TopicID: &topicID, MaxPoints: 2,
		AnswerSpec: json.RawMessage(`{"kind":"extended"}`),
	})
	if err != nil {
		t.Fatalf("собрать снимок: %v", err)
	}
	repo := &completionRepo{
		session: &Session{ID: sessionID, Kind: SessionKindPractice, Status: SessionInProgress},
		items: []SessionItem{{
			ID: uuid.Must(uuid.NewV7()), SessionID: sessionID, Position: 1, MaxPoints: 2,
			TaskSnapshot: snapshot, Status: SessionItemPending,
		}},
		result: &SessionResult{SessionID: sessionID},
	}
	service := NewService(repo, nil, fakeTx{}, trialClock{now: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}, &fakeGoalProvider{}, &fakeContentProvider{}, nil, testLogger())

	result, err := service.CompleteSession(context.Background(), uuid.New(), sessionID)
	if err != nil {
		t.Fatalf("завершить практику: %v", err)
	}
	if len(repo.upsertedAnswers) != 0 {
		t.Fatalf("пропущенный ответ не должен создавать строку: %+v", repo.upsertedAnswers)
	}
	if result.Status != ResultFinal {
		t.Fatalf("статус = %q, пропуск не должен делать результат предварительным", result.Status)
	}
}
