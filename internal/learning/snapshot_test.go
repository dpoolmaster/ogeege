package learning

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

type snapshotRepo struct {
	Repository
	userID   uuid.UUID
	sessions []SessionSnapshot
	items    []ItemSnapshot
	mocks    []MockResultSnapshot
	plan     *PlanSnapshot
	topics   []TopicMastery
	kims     []KimMastery
}

func (r *snapshotRepo) ListProgressSessions(_ context.Context, _ db.Querier, userID, _ uuid.UUID) ([]SessionSnapshot, error) {
	if userID != r.userID {
		return nil, nil
	}

	return r.sessions, nil
}

func (r *snapshotRepo) ListProgressItems(_ context.Context, _ db.Querier, userID, _ uuid.UUID) ([]ItemSnapshot, error) {
	if userID != r.userID {
		return nil, nil
	}

	return r.items, nil
}

func (r *snapshotRepo) ListProgressMockResults(_ context.Context, _ db.Querier, userID, _ uuid.UUID) ([]MockResultSnapshot, error) {
	if userID != r.userID {
		return nil, nil
	}

	return r.mocks, nil
}

func (r *snapshotRepo) GetProgressPlan(_ context.Context, _ db.Querier, userID uuid.UUID) (*PlanSnapshot, error) {
	if userID != r.userID || r.plan == nil {
		return nil, ErrNotFound
	}

	return r.plan, nil
}

func (r *snapshotRepo) ListTopicMastery(context.Context, db.Querier, uuid.UUID) ([]TopicMastery, error) {
	return r.topics, nil
}

func (r *snapshotRepo) ListKimMastery(context.Context, db.Querier, uuid.UUID) ([]KimMastery, error) {
	return r.kims, nil
}

func TestProgressSnapshotFillsFields(t *testing.T) {
	examYearID := uuid.New()
	examID := uuid.New()
	topicID := uuid.New()
	kimID := uuid.New()
	userID := uuid.New()
	finished := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	started := finished.Add(-30 * time.Minute)
	primary := 12.0
	testScore := 45
	correct := true

	repo := &snapshotRepo{
		userID: userID,
		sessions: []SessionSnapshot{{
			SessionID: uuid.New(), Kind: SessionKindPractice, Status: SessionCompleted,
			StartedAt: started, FinishedAt: &finished, DurationSeconds: 1800, ScorePrimary: &primary,
		}},
		items: []ItemSnapshot{{
			SessionID: uuid.New(), ItemID: uuid.New(), TaskID: uuid.New(),
			KimNumberID: kimID, TopicID: &topicID, MaxPoints: 2, Status: AnswerChecked,
			IsCorrect: &correct, AwardedPoints: 2,
		}},
		mocks: []MockResultSnapshot{{
			SessionID: uuid.New(), ExamID: examID, FinishedAt: finished,
			PrimaryScore: primary, MaxScore: 32, TestScore: &testScore, ResultStatus: string(ResultFinal),
		}},
		plan: &PlanSnapshot{
			PlanID: uuid.New(), ExamID: examID, ExamDate: finished, TargetScore: 70,
			WeeklyMinutes: 300, Version: 2, Weeks: 4, TotalItems: 10, DoneItems: 3,
		},
		topics: []TopicMastery{{UserID: userID, TopicID: topicID, Mastery: 0.6, Attempts: 5, Correct: 3}},
		kims:   []KimMastery{{UserID: userID, KimNumberID: kimID, Mastery: 0.8, Attempts: 4, Correct: 3}},
	}
	contentProvider := &fakeContentProvider{
		year:   content.ExamYear{ID: examYearID, ExamID: examID, Status: content.StatusPublished},
		topics: []content.Topic{{ID: topicID, Title: "Тема", OrderIndex: 1}},
		units:  []uuid.UUID{topicID},
		kims:   []content.KimNumber{{ID: kimID, Number: 1, MaxPrimaryScore: 2}},
		links:  []content.KimTopic{{KimNumberID: kimID, TopicID: topicID, Weight: 1}},
	}
	service := NewService(repo, nil, fakeTx{}, clock.New(), nil, contentProvider, nil, testLogger())

	snapshot, err := service.ProgressSnapshot(context.Background(), userID, examYearID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	if snapshot.ExamYearID != examYearID {
		t.Fatalf("exam year = %s, ожидался %s", snapshot.ExamYearID, examYearID)
	}
	if len(snapshot.Sessions) != 1 || snapshot.Sessions[0].DurationSeconds != 1800 {
		t.Fatalf("сессии заполнены неверно: %+v", snapshot.Sessions)
	}
	if len(snapshot.Items) != 1 || snapshot.Items[0].KimNumberID != kimID {
		t.Fatalf("элементы заполнены неверно: %+v", snapshot.Items)
	}
	if len(snapshot.MockResults) != 1 || snapshot.MockResults[0].TestScore == nil {
		t.Fatalf("пробники заполнены неверно: %+v", snapshot.MockResults)
	}
	if snapshot.Plan == nil || snapshot.Plan.DoneItems != 3 {
		t.Fatalf("план заполнен неверно: %+v", snapshot.Plan)
	}
	if len(snapshot.TopicMastery) != 1 || len(snapshot.KimMastery) != 1 {
		t.Fatalf("освоение заполнено неверно: %+v / %+v", snapshot.TopicMastery, snapshot.KimMastery)
	}
	if len(snapshot.Priorities) != 1 || snapshot.Priorities[0].TopicID != topicID {
		t.Fatalf("приоритеты заполнены неверно: %+v", snapshot.Priorities)
	}
}

func TestProgressSnapshotDoesNotLeakForeignTypes(t *testing.T) {
	seen := map[reflect.Type]bool{}
	var walk func(reflect.Type)
	walk = func(typ reflect.Type) {
		if seen[typ] {
			return
		}
		seen[typ] = true
		if typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Array {
			walk(typ.Elem())

			return
		}
		if typ.Kind() != reflect.Struct {
			return
		}
		if strings.Contains(typ.PkgPath(), "internal/content") {
			t.Fatalf("снимок содержит тип чужого модуля: %s", typ)
		}
		for i := 0; i < typ.NumField(); i++ {
			walk(typ.Field(i).Type)
		}
	}
	walk(reflect.TypeOf(ProgressSnapshot{}))
}

func TestProgressSnapshotTwoUsersIsolated(t *testing.T) {
	examYearID := uuid.New()
	first := uuid.New()
	second := uuid.New()
	repo := &snapshotRepo{
		userID:   first,
		sessions: []SessionSnapshot{{SessionID: uuid.New(), Kind: SessionKindPractice, Status: SessionCompleted}},
	}
	contentProvider := &fakeContentProvider{year: content.ExamYear{ID: examYearID, ExamID: uuid.New()}}
	service := NewService(repo, nil, fakeTx{}, clock.New(), nil, contentProvider, nil, testLogger())

	snapshot, err := service.ProgressSnapshot(context.Background(), second, examYearID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(snapshot.Sessions) != 0 {
		t.Fatalf("в снимок попали чужие сессии: %+v", snapshot.Sessions)
	}
}

func TestFinalAnswerStatuses(t *testing.T) {
	tests := []struct {
		status AnswerStatus
		want   bool
	}{
		{status: AnswerSubmitted, want: false},
		{status: AnswerPending, want: false},
		{status: AnswerInReview, want: false},
		{status: AnswerChecked, want: true},
		{status: AnswerAIChecked, want: true},
		{status: AnswerReviewed, want: true},
	}
	for _, test := range tests {
		t.Run(string(test.status), func(t *testing.T) {
			if got := isFinalAnswerStatus(test.status); got != test.want {
				t.Fatalf("isFinalAnswerStatus(%q) = %t, ожидалось %t", test.status, got, test.want)
			}
		})
	}
}
