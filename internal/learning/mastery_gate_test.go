package learning

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

func masteryItem(topicID, kimID uuid.UUID) SessionItem {
	snapshot, _ := json.Marshal(TaskSnapshot{
		TaskID: uuid.Must(uuid.NewV7()), KimNumberID: kimID, TopicID: &topicID, MaxPoints: 2,
		Difficulty: "medium", AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["1"]}`),
	})

	return SessionItem{ID: uuid.Must(uuid.NewV7()), Position: 1, MaxPoints: 2, TaskSnapshot: snapshot}
}

func TestApplyMasteryStatusGate(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	userID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		current  AnswerStatus
		previous AnswerStatus
		want     bool
	}{
		{name: "checked из пустого", current: AnswerChecked, previous: "", want: true},
		{name: "checked из pending", current: AnswerChecked, previous: AnswerPending, want: true},
		{name: "ai_checked из pending", current: AnswerAIChecked, previous: AnswerPending, want: true},
		{name: "reviewed из in_review", current: AnswerReviewed, previous: AnswerInReview, want: true},
		{name: "reviewed из ai_checked", current: AnswerReviewed, previous: AnswerAIChecked, want: false},
		{name: "checked повторно", current: AnswerChecked, previous: AnswerChecked, want: false},
		{name: "pending не итоговый", current: AnswerPending, previous: "", want: false},
		{name: "in_review не итоговый", current: AnswerInReview, previous: AnswerPending, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item := masteryItem(topicID, kimID)
			topicMastery := map[uuid.UUID]TopicMastery{}
			kimMastery := map[uuid.UUID]KimMastery{}
			answers := map[uuid.UUID]Answer{item.ID: {
				SessionItemID: item.ID, Status: tt.current, IsCorrect: boolPointer(true),
			}}
			previous := map[uuid.UUID]AnswerStatus{item.ID: tt.previous}

			touchedTopics, touchedKims := applyMastery(userID, topicMastery, kimMastery, []SessionItem{item}, answers, previous, now)

			if tt.want {
				if topicMastery[topicID].Attempts != 1 || kimMastery[kimID].Attempts != 1 {
					t.Fatalf("освоение не обновлено: тема %+v, КИМ %+v", topicMastery[topicID], kimMastery[kimID])
				}
				if len(touchedTopics) != 1 || len(touchedKims) != 1 {
					t.Fatalf("затронутые: темы %v, КИМ %v", touchedTopics, touchedKims)
				}
				return
			}
			if len(topicMastery) != 0 || len(kimMastery) != 0 {
				t.Fatalf("освоение не должно меняться: тема %+v, КИМ %+v", topicMastery, kimMastery)
			}
			if len(touchedTopics) != 0 || len(touchedKims) != 0 {
				t.Fatalf("не должно быть затронутых: темы %v, КИМ %v", touchedTopics, touchedKims)
			}
		})
	}
}

func TestCompletePracticeWritesOnlyAnsweredTopics(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	sessionID := uuid.Must(uuid.NewV7())
	answeredTopic := uuid.Must(uuid.NewV7())
	unansweredTopic := uuid.Must(uuid.NewV7())
	answeredKim := uuid.Must(uuid.NewV7())
	unansweredKim := uuid.Must(uuid.NewV7())

	answeredItem := masteryItem(answeredTopic, answeredKim)
	unansweredItem := masteryItem(unansweredTopic, unansweredKim)
	repo := &completionRepo{
		session: &Session{ID: sessionID, Kind: SessionKindPractice, Status: SessionInProgress},
		items:   []SessionItem{answeredItem, unansweredItem},
		answers: []Answer{{
			ID: uuid.Must(uuid.NewV7()), SessionItemID: answeredItem.ID, Status: AnswerChecked,
			IsCorrect: boolPointer(true), AwardedPoints: 2,
		}},
		result: &SessionResult{SessionID: sessionID},
	}
	service := NewService(repo, nil, fakeTx{}, trialClock{now: now}, &fakeGoalProvider{}, &fakeContentProvider{}, nil, testLogger())

	if _, err := service.CompleteSession(context.Background(), uuid.New(), sessionID); err != nil {
		t.Fatalf("завершить практику: %v", err)
	}
	if len(repo.savedTopics) != 1 || repo.savedTopics[0].TopicID != answeredTopic {
		t.Fatalf("сохранённые темы = %+v, ожидалась только отвеченная", repo.savedTopics)
	}
	if len(repo.savedKims) != 1 || repo.savedKims[0].KimNumberID != answeredKim {
		t.Fatalf("сохранённые номера КИМ = %+v, ожидался только отвеченный", repo.savedKims)
	}
}

func TestApplyIntervalsSkipsPending(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	userID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	item := masteryItem(topicID, uuid.Must(uuid.NewV7()))
	item.TaskSnapshot, _ = json.Marshal(TaskSnapshot{
		TaskID: uuid.Must(uuid.NewV7()), KimNumberID: uuid.Must(uuid.NewV7()), TopicID: &topicID, MaxPoints: 2,
		AnswerSpec: json.RawMessage(`{"kind":"extended"}`),
	})

	topicMastery := map[uuid.UUID]TopicMastery{topicID: {UserID: userID, TopicID: topicID, IntervalDays: 5, Ease: 2.2}}
	answers := map[uuid.UUID]Answer{item.ID: {SessionItemID: item.ID, Status: AnswerPending}}

	applyCompletionIntervals(userID, topicMastery, []SessionItem{item}, answers, now)

	record := topicMastery[topicID]
	if record.IntervalDays != 5 || record.Ease != 2.2 {
		t.Fatalf("интервал = %d, легкость = %.2f, ожидались без изменений", record.IntervalDays, record.Ease)
	}
	if record.LastPracticedAt != nil {
		t.Fatal("ожидающий ответ не должен обновлять дату практики")
	}
}

func TestApplyDecisionRecalculatesMasteryOnce(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	sessionID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	item := masteryItem(topicID, kimID)
	item.SessionID = sessionID
	item.TaskSnapshot, _ = json.Marshal(TaskSnapshot{
		TaskID: uuid.Must(uuid.NewV7()), KimNumberID: kimID, TopicID: &topicID, MaxPoints: 2,
		Difficulty: "medium", AnswerSpec: json.RawMessage(`{"kind":"extended"}`),
	})
	answerID := uuid.Must(uuid.NewV7())
	repo := &trialRepo{
		session: &Session{ID: sessionID, Kind: SessionKindPractice, Status: SessionCompleted},
		items:   []SessionItem{item},
		answers: []Answer{{
			ID: answerID, SessionItemID: item.ID, Status: AnswerInReview, AwardedPoints: 0,
		}},
		result: &SessionResult{SessionID: sessionID, Status: ResultPendingReview},
	}
	service := NewService(repo, nil, fakeTx{}, trialClock{now: now}, nil, &fakeContentProvider{}, nil, testLogger())

	if err := service.ApplyDecision(context.Background(), answerID, 2, "", nil); err != nil {
		t.Fatalf("решение методиста: %v", err)
	}
	if len(repo.savedTopics) != 1 || repo.savedTopics[0].Attempts != 1 {
		t.Fatalf("освоение после решения = %+v", repo.savedTopics)
	}

	if err := service.ApplyDecision(context.Background(), answerID, 1, "", nil); err != nil {
		t.Fatalf("повторное решение: %v", err)
	}
	if len(repo.savedTopics) != 1 || repo.savedTopics[0].Attempts != 1 {
		t.Fatalf("повторное решение не должно менять освоение: %+v", repo.savedTopics)
	}
	if repo.result.Status != ResultFinal {
		t.Fatalf("статус результата = %q, ожидался итоговый", repo.result.Status)
	}
}
