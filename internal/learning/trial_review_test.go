package learning

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
)

func TestTrialHistory(t *testing.T) {
	fixture := newTrialFixture(t)
	otherExamID := uuid.Must(uuid.NewV7())
	fixture.content.exams = map[uuid.UUID]content.Exam{
		fixture.examID: {ID: fixture.examID, Title: "Первый трек"},
		otherExamID:    {ID: otherExamID, Title: "Второй трек"},
	}
	newer := fixture.now
	older := newer.Add(-time.Hour)
	fixture.repo.history = []TrialHistoryRow{
		{SessionID: uuid.Must(uuid.NewV7()), ExamID: fixture.examID, FinishedAt: newer, PrimaryScore: 10, MaxScore: 20, ResultStatus: string(ResultFinal)},
		{
			SessionID: uuid.Must(uuid.NewV7()), ExamID: otherExamID, FinishedAt: older, PrimaryScore: 5, MaxScore: 18,
			TestScore: intPointer(40), Grade: intPointer(3), ResultStatus: string(ResultPendingReview),
		},
	}

	items, err := fixture.service.trialHistory(context.Background(), fixture.userID)
	if err != nil {
		t.Fatalf("история пробников: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("записей = %d", len(items))
	}
	if items[0].ExamTitle != "Первый трек" || items[1].ExamTitle != "Второй трек" {
		t.Fatalf("названия треков = %+v", items)
	}
	if !items[0].FinishedAt.Equal(newer) || !items[1].FinishedAt.Equal(older) {
		t.Fatalf("порядок нарушен: %+v", items)
	}
	if items[1].TestScore == nil || *items[1].TestScore != 40 || items[1].Grade == nil || *items[1].Grade != 3 {
		t.Fatalf("перевод = %+v", items[1])
	}
	if items[1].Status != ResultPendingReview {
		t.Fatalf("статус = %s", items[1].Status)
	}
}

func TestTrialHistoryEmpty(t *testing.T) {
	fixture := newTrialFixture(t)

	items, err := fixture.service.trialHistory(context.Background(), fixture.userID)
	if err != nil {
		t.Fatalf("история пробников: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("записей = %d", len(items))
	}
}

func TestPlanTrialReview(t *testing.T) {
	t.Run("нет проверенных ошибок", func(t *testing.T) {
		fixture := newTrialFixture(t)
		session := fixture.session(t, true)
		session.Status = SessionCompleted
		fixture.repo.answers = []Answer{
			{ID: uuid.Must(uuid.NewV7()), SessionItemID: fixture.repo.items[2].ID, Status: AnswerPending},
		}

		plan := planForTest(t, fixture, session)
		if plan.data.ErrorCount != 0 || plan.data.Available || plan.data.Reason == "" {
			t.Fatalf("план = %+v", plan.data)
		}
		if plan.data.PendingCount != 1 {
			t.Fatalf("ожидающих проверки = %d", plan.data.PendingCount)
		}
	})

	t.Run("доступные и недоступные задания", func(t *testing.T) {
		fixture := newTrialFixture(t)
		session := fixture.session(t, true)
		session.Status = SessionCompleted
		fixture.repo.sessionWrong = []uuid.UUID{fixture.tasks[0].ID, fixture.tasks[1].ID, fixture.tasks[2].ID}
		fixture.content.tasks[1].Status = content.StatusDraft

		plan := planForTest(t, fixture, session)
		if plan.data.ErrorCount != 2 || plan.data.UnavailableCount != 1 || plan.data.PendingCount != 1 {
			t.Fatalf("план = %+v", plan.data)
		}
		if len(plan.tasks) != 1 || plan.tasks[0].ID != fixture.tasks[0].ID {
			t.Fatalf("доступные задания = %+v", plan.tasks)
		}
		if !plan.data.Available {
			t.Fatalf("разбор должен быть доступен: %+v", plan.data)
		}
	})

	t.Run("все ошибки недоступны", func(t *testing.T) {
		fixture := newTrialFixture(t)
		session := fixture.session(t, true)
		session.Status = SessionCompleted
		fixture.repo.sessionWrong = []uuid.UUID{fixture.tasks[1].ID}
		fixture.content.tasks[1].IsPublic = false

		plan := planForTest(t, fixture, session)
		if plan.data.Available || plan.data.Reason == "" || plan.data.UnavailableCount != 1 {
			t.Fatalf("план = %+v", plan.data)
		}
	})

	t.Run("незавершённый разбор", func(t *testing.T) {
		fixture := newTrialFixture(t)
		session := fixture.session(t, true)
		session.Status = SessionCompleted
		active := &Session{ID: uuid.Must(uuid.NewV7()), Kind: SessionKindReview}
		fixture.repo.inProgress = active

		plan := planForTest(t, fixture, session)
		if !plan.data.HasActive || plan.data.ActiveSessionID != active.ID || !plan.data.Available {
			t.Fatalf("план = %+v", plan.data)
		}
	})
}

func planForTest(t *testing.T, fixture *trialFixture, session *Session) trialReviewPlan {
	t.Helper()
	year, err := fixture.service.sessionExamYear(context.Background(), session)
	if err != nil {
		t.Fatalf("учебный год сессии: %v", err)
	}
	structure, err := fixture.service.loadStructure(context.Background(), session.ExamID, year)
	if err != nil {
		t.Fatalf("структура трека: %v", err)
	}
	plan, err := fixture.service.planTrialReview(context.Background(), fixture.userID, session, structure)
	if err != nil {
		t.Fatalf("план разбора: %v", err)
	}

	return plan
}

func TestStartTrialReview(t *testing.T) {
	t.Run("создаёт разбор из доступных ошибок", func(t *testing.T) {
		fixture := newTrialFixture(t)
		session := fixture.session(t, true)
		session.Status = SessionCompleted
		fixture.repo.sessionWrong = []uuid.UUID{fixture.tasks[0].ID, fixture.tasks[1].ID}
		fixture.content.tasks[1].Status = content.StatusDraft

		review, err := fixture.service.StartTrialReview(context.Background(), fixture.userID, session.ID)
		if err != nil {
			t.Fatalf("начать разбор: %v", err)
		}
		if review.Kind != SessionKindReview {
			t.Fatalf("вид сессии = %s", review.Kind)
		}
		if len(fixture.repo.createdItems) != 1 || fixture.repo.createdItems[0].TaskID != fixture.tasks[0].ID {
			t.Fatalf("состав разбора = %+v", fixture.repo.createdItems)
		}
	})

	t.Run("возобновляет незавершённый разбор", func(t *testing.T) {
		fixture := newTrialFixture(t)
		session := fixture.session(t, true)
		session.Status = SessionCompleted
		active := &Session{ID: uuid.Must(uuid.NewV7()), Kind: SessionKindReview}
		fixture.repo.inProgress = active

		review, err := fixture.service.StartTrialReview(context.Background(), fixture.userID, session.ID)
		if err != nil {
			t.Fatalf("возобновить разбор: %v", err)
		}
		if review.ID != active.ID || len(fixture.repo.created) != 0 {
			t.Fatalf("создана новая сессия: %+v", review)
		}
	})

	t.Run("нет доступных ошибок", func(t *testing.T) {
		fixture := newTrialFixture(t)
		session := fixture.session(t, true)
		session.Status = SessionCompleted
		fixture.repo.sessionWrong = []uuid.UUID{fixture.tasks[1].ID}
		fixture.content.tasks[1].Status = content.StatusDraft

		_, err := fixture.service.StartTrialReview(context.Background(), fixture.userID, session.ID)
		if !errors.Is(err, ErrNoReviewTasks) {
			t.Fatalf("ошибка = %v", err)
		}
		if len(fixture.repo.created) != 0 {
			t.Fatalf("создана пустая сессия: %d", len(fixture.repo.created))
		}
	})

	t.Run("незавершённый пробник", func(t *testing.T) {
		fixture := newTrialFixture(t)
		session := fixture.session(t, false)

		_, err := fixture.service.StartTrialReview(context.Background(), fixture.userID, session.ID)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("ошибка = %v", err)
		}
	})
}
