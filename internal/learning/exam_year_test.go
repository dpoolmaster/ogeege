package learning

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/profile"
	"oge-ege/internal/shared/clock"
)

type examYearFixture struct {
	exam     content.Exam
	year2026 content.ExamYear
	year2027 content.ExamYear
	topic    content.Topic
	kim      content.KimNumber
	task     content.Task
	variant  content.Variant
	provider *fakeContentProvider
	goals    *fakeGoalProvider
	service  *Service
	userID   uuid.UUID
	examDate time.Time
}

func newExamYearFixture() *examYearFixture {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, time.UTC)
	exam := content.Exam{ID: uuid.Must(uuid.NewV7()), Code: "math", Title: "Математика", Status: content.StatusPublished}
	year2026 := content.ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2026, Status: content.StatusPublished}
	year2027 := content.ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027, Status: content.StatusPublished}
	topic := content.Topic{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: "t", Title: "Тема", OrderIndex: 1}
	kim := content.KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: year2027.ID, Number: 1, Part: 1, AnswerType: content.AnswerTypeShort, MaxPrimaryScore: 1}
	task := content.Task{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year2027.ID, KimNumberID: kim.ID, TopicID: &topic.ID,
		Difficulty: content.DifficultyEasy, StatementMD: "Задание 2027",
		AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["1"]}`),
		Status:     content.StatusPublished, IsPublic: true, Version: 1, CreatedAt: now,
	}
	variant := content.Variant{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year2027.ID, Title: "Пробник 2027", Kind: content.VariantMock,
		DurationMinutes: 180, Status: content.StatusPublished, CreatedAt: now,
		Tasks: []content.VariantTask{{Position: 1, TaskID: task.ID, Points: 1}},
	}
	provider := &fakeContentProvider{
		exam:       exam,
		year:       year2026,
		yearByYear: map[int]content.ExamYear{2026: year2026, 2027: year2027},
		topics:     []content.Topic{topic},
		kims:       []content.KimNumber{kim},
		tasks:      []content.Task{task},
		variants:   []content.Variant{variant},
		scales:     []content.ScoreScale{{ID: uuid.Must(uuid.NewV7()), ExamYearID: year2027.ID, PrimaryScore: 1, TestScore: 12}},
	}
	examDate := time.Date(2027, time.June, 1, 0, 0, 0, 0, time.UTC)
	goals := &fakeGoalProvider{goal: &profile.StudyGoal{ExamID: exam.ID, ExamDate: examDate}}

	return &examYearFixture{
		exam: exam, year2026: year2026, year2027: year2027, topic: topic, kim: kim, task: task,
		variant: variant, provider: provider, goals: goals, userID: uuid.Must(uuid.NewV7()), examDate: examDate,
	}
}

func (f *examYearFixture) newService(repo Repository) *Service {
	f.service = NewService(repo, nil, fakeTx{}, clock.New(), f.goals, f.provider, nil, testLogger())

	return f.service
}

func TestResolveExamYearSelection(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*examYearFixture)
		want   func(*examYearFixture) uuid.UUID
	}{
		{
			name:   "год даты экзамена опубликован",
			mutate: func(*examYearFixture) {},
			want:   func(f *examYearFixture) uuid.UUID { return f.year2027.ID },
		},
		{
			name: "год даты экзамена не опубликован",
			mutate: func(f *examYearFixture) {
				draft := f.year2027
				draft.Status = content.StatusDraft
				f.provider.yearByYear[2027] = draft
			},
			want: func(f *examYearFixture) uuid.UUID { return f.year2026.ID },
		},
		{
			name:   "нет цели",
			mutate: func(f *examYearFixture) { f.goals.goal = nil },
			want:   func(f *examYearFixture) uuid.UUID { return f.year2026.ID },
		},
		{
			name:   "другой трек в цели",
			mutate: func(f *examYearFixture) { f.goals.goal.ExamID = uuid.Must(uuid.NewV7()) },
			want:   func(f *examYearFixture) uuid.UUID { return f.year2026.ID },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := newExamYearFixture()
			tt.mutate(fixture)
			service := fixture.newService(nil)

			year, err := service.resolveExamYear(context.Background(), fixture.userID, fixture.exam.ID)
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if year.ID != tt.want(fixture) {
				t.Fatalf("год = %s, ожидался %s", year.ID, tt.want(fixture))
			}
		})
	}
}

func TestStartDiagnosticUsesGoalYear(t *testing.T) {
	fixture := newExamYearFixture()
	repo := &trialRepo{}
	service := fixture.newService(repo)

	session, err := service.StartDiagnostic(context.Background(), fixture.userID, "")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if session.ExamYearID == nil || *session.ExamYearID != fixture.year2027.ID {
		t.Fatalf("exam_year_id = %v, ожидался %s", session.ExamYearID, fixture.year2027.ID)
	}
	if fixture.provider.lastYearID != fixture.year2027.ID {
		t.Fatalf("структура построена по году %s, ожидался %s", fixture.provider.lastYearID, fixture.year2027.ID)
	}
	if len(repo.createdItems) != 1 || repo.createdItems[0].TaskID != fixture.task.ID {
		t.Fatalf("задания диагностики = %+v", repo.createdItems)
	}
}

func TestTodayUsesGoalYear(t *testing.T) {
	fixture := newExamYearFixture()
	service := fixture.newService(&trialRepo{})

	if _, err := service.Today(context.Background(), fixture.userID); err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if fixture.provider.lastYearID != fixture.year2027.ID {
		t.Fatalf("дневная карточка построена по году %s, ожидался %s", fixture.provider.lastYearID, fixture.year2027.ID)
	}
}

func TestStartPracticeUsesGoalYear(t *testing.T) {
	fixture := newExamYearFixture()
	repo := &trialRepo{}
	service := fixture.newService(repo)

	topicID := fixture.topic.ID
	session, err := service.StartPractice(context.Background(), fixture.userID, PracticeInput{TopicID: &topicID})
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if session.ExamYearID == nil || *session.ExamYearID != fixture.year2027.ID {
		t.Fatalf("exam_year_id = %v, ожидался %s", session.ExamYearID, fixture.year2027.ID)
	}
	if fixture.provider.lastTaskFilter.ExamYearID == nil || *fixture.provider.lastTaskFilter.ExamYearID != fixture.year2027.ID {
		t.Fatalf("задания выбраны не по году 2027: %+v", fixture.provider.lastTaskFilter)
	}
}

func TestStartTrialUsesGoalYear(t *testing.T) {
	fixture := newExamYearFixture()
	repo := &trialRepo{}
	service := fixture.newService(repo)

	session, err := service.StartTrial(context.Background(), fixture.userID, "")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if session.ExamYearID == nil || *session.ExamYearID != fixture.year2027.ID {
		t.Fatalf("exam_year_id = %v, ожидался %s", session.ExamYearID, fixture.year2027.ID)
	}
	if session.VariantID == nil || *session.VariantID != fixture.variant.ID {
		t.Fatalf("вариант = %v, ожидался %s", session.VariantID, fixture.variant.ID)
	}
}

func TestPlanAndGapsUseGoalYear(t *testing.T) {
	fixture := newExamYearFixture()
	now := time.Now().UTC()
	plan := &Plan{
		ID: uuid.Must(uuid.NewV7()), UserID: fixture.userID, ExamID: fixture.exam.ID,
		ExamDate: fixture.examDate, TargetScore: 80, WeeklyMinutes: 300, Status: PlanActive,
		Version: 1, LastReplannedAt: &now, CreatedAt: now, UpdatedAt: now,
	}
	repo := &trialRepo{activePlan: plan}
	service := fixture.newService(repo)

	if _, err := service.PlanView(context.Background(), fixture.userID); err != nil {
		t.Fatalf("план: неожиданная ошибка: %v", err)
	}
	if fixture.provider.lastYearID != fixture.year2027.ID {
		t.Fatalf("план построен по году %s, ожидался %s", fixture.provider.lastYearID, fixture.year2027.ID)
	}

	fixture.provider.lastYearID = uuid.Nil
	if _, err := service.Gaps(context.Background(), fixture.userID); err != nil {
		t.Fatalf("карта пробелов: неожиданная ошибка: %v", err)
	}
	if fixture.provider.lastYearID != fixture.year2027.ID {
		t.Fatalf("карта пробелов построена по году %s, ожидался %s", fixture.provider.lastYearID, fixture.year2027.ID)
	}
}

func TestResultKeepsSessionExamYear(t *testing.T) {
	t.Run("сессия 2026 после публикации 2027", func(t *testing.T) {
		fixture := newExamYearFixture()
		fixture.provider.year = fixture.year2027
		yearID := fixture.year2026.ID
		session := &Session{
			ID: uuid.Must(uuid.NewV7()), UserID: fixture.userID, ExamID: fixture.exam.ID,
			ExamYearID: &yearID, Kind: SessionKindPractice, Status: SessionCompleted,
		}
		repo := &trialRepo{session: session, result: completedResult(session.ID)}
		service := fixture.newService(repo)

		if _, err := service.Result(context.Background(), fixture.userID, session.ID); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if fixture.provider.lastYearID != fixture.year2026.ID {
			t.Fatalf("результат построен по году %s, ожидался %s", fixture.provider.lastYearID, fixture.year2026.ID)
		}
	})

	t.Run("старая сессия без года", func(t *testing.T) {
		fixture := newExamYearFixture()
		fixture.provider.year = fixture.year2027
		session := &Session{
			ID: uuid.Must(uuid.NewV7()), UserID: fixture.userID, ExamID: fixture.exam.ID,
			Kind: SessionKindPractice, Status: SessionCompleted,
		}
		repo := &trialRepo{session: session, result: completedResult(session.ID)}
		service := fixture.newService(repo)

		if _, err := service.Result(context.Background(), fixture.userID, session.ID); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if fixture.provider.lastYearID != fixture.year2027.ID {
			t.Fatalf("результат построен по году %s, ожидался %s", fixture.provider.lastYearID, fixture.year2027.ID)
		}
	})
}

func completedResult(sessionID uuid.UUID) *SessionResult {
	return &SessionResult{
		SessionID: sessionID, PrimaryScore: 1, MaxScore: 1, Status: ResultFinal,
		Breakdown: json.RawMessage(`{}`),
	}
}
