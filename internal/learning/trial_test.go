package learning

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/db"
)

type trialClock struct {
	now time.Time
}

func (c trialClock) Now() time.Time { return c.now }

type trialRepo struct {
	Repository
	session      *Session
	inProgress   *Session
	items        []SessionItem
	answers      []Answer
	result       *SessionResult
	expired      []Session
	activePlan   *Plan
	created      []*Session
	createdItems []SessionItem
	upserted     []Answer
	completed    int
	savedResults int
	savedTopics  []TopicMastery
	savedKims    []KimMastery
	createdPlan  *Plan
	history      []TrialHistoryRow
	sessionWrong []uuid.UUID
}

func (r *trialRepo) GetSessionByUser(_ context.Context, _ db.Querier, id, _ uuid.UUID) (*Session, error) {
	if r.session == nil || r.session.ID != id {
		return nil, ErrNotFound
	}

	return r.session, nil
}

func (r *trialRepo) GetSession(_ context.Context, _ db.Querier, id uuid.UUID) (*Session, error) {
	if r.session == nil || r.session.ID != id {
		return nil, ErrNotFound
	}

	return r.session, nil
}

func (r *trialRepo) LockUserProgress(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *trialRepo) LockAnswer(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *trialRepo) GetInProgressSession(context.Context, db.Querier, uuid.UUID, uuid.UUID, string) (*Session, error) {
	if r.inProgress == nil {
		return nil, ErrNotFound
	}

	return r.inProgress, nil
}

func (r *trialRepo) ListSessionItems(context.Context, db.Querier, uuid.UUID) ([]SessionItem, error) {
	return r.items, nil
}

func (r *trialRepo) GetSessionItem(_ context.Context, _ db.Querier, sessionID, itemID uuid.UUID) (*SessionItem, error) {
	for i := range r.items {
		if r.items[i].SessionID == sessionID && r.items[i].ID == itemID {
			return &r.items[i], nil
		}
	}

	return nil, ErrNotFound
}

func (r *trialRepo) GetSessionItemByID(_ context.Context, _ db.Querier, itemID uuid.UUID) (*SessionItem, error) {
	for i := range r.items {
		if r.items[i].ID == itemID {
			return &r.items[i], nil
		}
	}

	return nil, ErrNotFound
}

func (r *trialRepo) GetAnswer(_ context.Context, _ db.Querier, id uuid.UUID) (*Answer, error) {
	for i := range r.answers {
		if r.answers[i].ID == id {
			return &r.answers[i], nil
		}
	}

	return nil, ErrNotFound
}

func (r *trialRepo) ListAnswers(context.Context, db.Querier, uuid.UUID) ([]Answer, error) {
	return r.answers, nil
}

func (r *trialRepo) UpsertAnswer(_ context.Context, _ db.Querier, answer *Answer) error {
	r.upserted = append(r.upserted, *answer)
	replaced := false
	for i := range r.answers {
		if r.answers[i].SessionItemID == answer.SessionItemID {
			r.answers[i] = *answer
			replaced = true
			break
		}
	}
	if !replaced {
		r.answers = append(r.answers, *answer)
	}

	return nil
}

func (r *trialRepo) MarkSessionItemAnswered(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *trialRepo) CompleteSession(_ context.Context, _ db.Querier, _ uuid.UUID, _ time.Time, _ float64) (bool, error) {
	if r.session != nil && r.session.Status == SessionCompleted {
		return false, nil
	}
	if r.session != nil {
		r.session.Status = SessionCompleted
	}
	r.completed++

	return true, nil
}

func (r *trialRepo) ListExpiredMockSessions(context.Context, db.Querier, time.Time, int) ([]Session, error) {
	return r.expired, nil
}

func (r *trialRepo) ListCompletedMockSessions(context.Context, db.Querier, uuid.UUID, int) ([]TrialHistoryRow, error) {
	return r.history, nil
}

func (r *trialRepo) ListIncorrectTaskIDsForSession(context.Context, db.Querier, uuid.UUID) ([]uuid.UUID, error) {
	return r.sessionWrong, nil
}

func (r *trialRepo) UpsertSessionResult(_ context.Context, _ db.Querier, result *SessionResult) error {
	r.result = result
	r.savedResults++

	return nil
}

func (r *trialRepo) UpdateSessionScore(context.Context, db.Querier, uuid.UUID, float64) error {
	return nil
}

func (r *trialRepo) GetSessionResult(context.Context, db.Querier, uuid.UUID) (*SessionResult, error) {
	if r.result == nil {
		return nil, ErrNotFound
	}

	return r.result, nil
}

func (r *trialRepo) ListTopicMastery(context.Context, db.Querier, uuid.UUID) ([]TopicMastery, error) {
	return nil, nil
}

func (r *trialRepo) ListKimMastery(context.Context, db.Querier, uuid.UUID) ([]KimMastery, error) {
	return nil, nil
}

func (r *trialRepo) UpsertTopicMastery(_ context.Context, _ db.Querier, mastery *TopicMastery) error {
	r.savedTopics = append(r.savedTopics, *mastery)

	return nil
}

func (r *trialRepo) UpsertKimMastery(_ context.Context, _ db.Querier, mastery *KimMastery) error {
	r.savedKims = append(r.savedKims, *mastery)

	return nil
}

func (r *trialRepo) GetActivePlan(context.Context, db.Querier, uuid.UUID) (*Plan, error) {
	if r.activePlan == nil {
		return nil, ErrNotFound
	}

	return r.activePlan, nil
}

func (r *trialRepo) HasCompletedDiagnostic(context.Context, db.Querier, uuid.UUID, uuid.UUID) (bool, error) {
	return false, nil
}

func (r *trialRepo) ListWeeks(context.Context, db.Querier, uuid.UUID) ([]Week, error) {
	return nil, nil
}

func (r *trialRepo) ListItemsByPlan(context.Context, db.Querier, uuid.UUID) ([]PlanItem, error) {
	return nil, nil
}

func (r *trialRepo) SupersedeActivePlans(context.Context, db.Querier, uuid.UUID, time.Time) error {
	return nil
}

func (r *trialRepo) CreatePlan(_ context.Context, _ db.Querier, plan *Plan) error {
	r.createdPlan = plan

	return nil
}

func (r *trialRepo) CreateWeeks(context.Context, db.Querier, []Week) error {
	return nil
}

func (r *trialRepo) CreateItems(context.Context, db.Querier, []PlanItem) error {
	return nil
}

func (r *trialRepo) CreateSession(_ context.Context, _ db.Querier, session *Session) error {
	r.created = append(r.created, session)

	return nil
}

func (r *trialRepo) CreateSessionItems(_ context.Context, _ db.Querier, items []SessionItem) error {
	r.createdItems = append(r.createdItems, items...)

	return nil
}

type trialFixture struct {
	service *Service
	repo    *trialRepo
	content *fakeContentProvider
	now     time.Time
	userID  uuid.UUID
	examID  uuid.UUID
	yearID  uuid.UUID
	kims    []content.KimNumber
	tasks   []content.Task
	variant content.Variant
}

func newTrialFixture(t *testing.T) *trialFixture {
	t.Helper()
	now := time.Date(2026, time.November, 28, 10, 0, 0, 0, time.UTC)
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	kim1 := content.KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, Number: 1, Part: 1, AnswerType: content.AnswerTypeShort, MaxPrimaryScore: 1}
	kim2 := content.KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, Number: 2, Part: 1, AnswerType: content.AnswerTypeShort, MaxPrimaryScore: 2}
	kim3 := content.KimNumber{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, Number: 3, Part: 2, AnswerType: content.AnswerTypeExtended, MaxPrimaryScore: 2}
	task1 := content.Task{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, KimNumberID: kim1.ID, TopicID: &topicID, Difficulty: content.DifficultyEasy, StatementMD: "Первое", AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["1"]}`), Status: content.StatusPublished, IsPublic: true, Version: 1}
	task2 := content.Task{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, KimNumberID: kim2.ID, TopicID: &topicID, Difficulty: content.DifficultyEasy, StatementMD: "Второе", AnswerSpec: json.RawMessage(`{"kind":"number","accepted":["2"]}`), Status: content.StatusPublished, IsPublic: true, Version: 1}
	task3 := content.Task{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, KimNumberID: kim3.ID, TopicID: &topicID, Difficulty: content.DifficultyMedium, StatementMD: "Третье", AnswerSpec: json.RawMessage(`{"kind":"extended"}`), Status: content.StatusPublished, IsPublic: true, Version: 1}
	variant := content.Variant{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, Title: "Пробник", Kind: content.VariantMock,
		DurationMinutes: 180, Status: content.StatusPublished, CreatedAt: now,
		Tasks: []content.VariantTask{
			{Position: 1, TaskID: task1.ID, Points: 1},
			{Position: 2, TaskID: task2.ID, Points: 2},
			{Position: 3, TaskID: task3.ID, Points: 2},
		},
	}
	provider := &fakeContentProvider{
		exam:     content.Exam{ID: examID, Code: "it_trial", Title: "Пробник", Subject: "math", Status: content.StatusPublished},
		year:     content.ExamYear{ID: yearID, ExamID: examID, Year: 2027, DurationMinutes: 180, Status: content.StatusPublished},
		topics:   []content.Topic{{ID: topicID, ExamID: examID, Code: "t", Title: "Тема"}},
		kims:     []content.KimNumber{kim1, kim2, kim3},
		tasks:    []content.Task{task1, task2, task3},
		variants: []content.Variant{variant},
		scales: []content.ScoreScale{
			{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, PrimaryScore: 0, TestScore: 0},
			{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, PrimaryScore: 1, TestScore: 12, Grade: intPointer(4)},
			{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, PrimaryScore: 2, TestScore: 24, Grade: intPointer(4)},
			{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, PrimaryScore: 3, TestScore: 36, Grade: intPointer(5)},
			{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, PrimaryScore: 4, TestScore: 48, Grade: intPointer(5)},
			{ID: uuid.Must(uuid.NewV7()), ExamYearID: yearID, PrimaryScore: 5, TestScore: 60, Grade: intPointer(5)},
		},
	}
	repo := &trialRepo{}
	service := NewService(repo, nil, fakeTx{}, trialClock{now: now}, &fakeGoalProvider{goal: nil}, provider, nil, testLogger())

	return &trialFixture{
		service: service, repo: repo, content: provider, now: now, userID: uuid.Must(uuid.NewV7()),
		examID: examID, yearID: yearID, kims: []content.KimNumber{kim1, kim2, kim3},
		tasks: []content.Task{task1, task2, task3}, variant: variant,
	}
}

func intPointer(value int) *int { return &value }

func (f *trialFixture) session(t *testing.T, extended bool) *Session {
	t.Helper()
	deadline := f.now.Add(180 * time.Minute)
	session := &Session{
		ID: uuid.Must(uuid.NewV7()), UserID: f.userID, ExamID: f.examID, Kind: SessionKindMock,
		Status: SessionInProgress, StartedAt: f.now, DeadlineAt: &deadline, CreatedAt: f.now,
	}
	variantID := f.variant.ID
	session.VariantID = &variantID

	items := []SessionItem{
		{ID: uuid.Must(uuid.NewV7()), SessionID: session.ID, Position: 1, TaskID: f.tasks[0].ID, MaxPoints: 1, TaskSnapshot: snapshotJSON(t, f.tasks[0], 1), Status: SessionItemAnswered},
		{ID: uuid.Must(uuid.NewV7()), SessionID: session.ID, Position: 2, TaskID: f.tasks[1].ID, MaxPoints: 2, TaskSnapshot: snapshotJSON(t, f.tasks[1], 2), Status: SessionItemAnswered},
	}
	if extended {
		items = append(items, SessionItem{
			ID: uuid.Must(uuid.NewV7()), SessionID: session.ID, Position: 3, TaskID: f.tasks[2].ID,
			MaxPoints: 2, TaskSnapshot: snapshotJSON(t, f.tasks[2], 2), Status: SessionItemAnswered,
		})
	}
	f.repo.session = session
	f.repo.items = items

	return session
}

func snapshotJSON(t *testing.T, task content.Task, points float64) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(TaskSnapshot{
		TaskID: task.ID, Version: task.Version, StatementMD: task.StatementMD, AnswerSpec: task.AnswerSpec,
		Difficulty: string(task.Difficulty), KimNumberID: task.KimNumberID, TopicID: task.TopicID, MaxPoints: points,
	})
	if err != nil {
		t.Fatalf("снимок задания: %v", err)
	}

	return raw
}

func TestTrialStartDataStates(t *testing.T) {
	t.Run("нет учебного года", func(t *testing.T) {
		fixture := newTrialFixture(t)
		fixture.content.yearErr = errors.New("нет года")
		data, err := fixture.service.TrialStartData(context.Background(), fixture.userID, "it_trial")
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if data.Available || data.Reason == "" {
			t.Fatalf("данные = %+v", data)
		}
	})

	t.Run("нет полного варианта", func(t *testing.T) {
		fixture := newTrialFixture(t)
		fixture.content.variants = nil
		data, err := fixture.service.TrialStartData(context.Background(), fixture.userID, "it_trial")
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if data.Available {
			t.Fatalf("пробник должен быть недоступен: %+v", data)
		}
	})

	t.Run("нет шкалы", func(t *testing.T) {
		fixture := newTrialFixture(t)
		fixture.content.scales = nil
		data, err := fixture.service.TrialStartData(context.Background(), fixture.userID, "it_trial")
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if data.Available {
			t.Fatalf("пробник должен быть недоступен: %+v", data)
		}
	})

	t.Run("незавершённая сессия", func(t *testing.T) {
		fixture := newTrialFixture(t)
		session := fixture.session(t, false)
		fixture.repo.inProgress = session
		data, err := fixture.service.TrialStartData(context.Background(), fixture.userID, "it_trial")
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if !data.HasActive || data.ActiveSessionID != session.ID {
			t.Fatalf("данные = %+v", data)
		}
	})

	t.Run("пробник доступен", func(t *testing.T) {
		fixture := newTrialFixture(t)
		data, err := fixture.service.TrialStartData(context.Background(), fixture.userID, "it_trial")
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if !data.Available || data.TaskCount != 3 || data.DurationMinutes != 180 || data.Year != 2027 {
			t.Fatalf("данные = %+v", data)
		}
	})
}

func TestStartTrialComposition(t *testing.T) {
	fixture := newTrialFixture(t)
	session, err := fixture.service.StartTrial(context.Background(), fixture.userID, "it_trial")
	if err != nil {
		t.Fatalf("начать пробник: %v", err)
	}
	if session.Kind != SessionKindMock || session.VariantID == nil || *session.VariantID != fixture.variant.ID {
		t.Fatalf("сессия = %+v", session)
	}
	if session.DeadlineAt == nil || !session.DeadlineAt.Equal(fixture.now.Add(180*time.Minute)) {
		t.Fatalf("дедлайн = %v", session.DeadlineAt)
	}
	if len(fixture.repo.createdItems) != 3 {
		t.Fatalf("заданий = %d", len(fixture.repo.createdItems))
	}
	wantPoints := []float64{1, 2, 2}
	for index, item := range fixture.repo.createdItems {
		if item.Position != index+1 || item.MaxPoints != wantPoints[index] || item.TaskID != fixture.variant.Tasks[index].TaskID {
			t.Fatalf("позиция %d = %+v", index+1, item)
		}
	}
}

func TestSaveTrialAnswerWithoutCheck(t *testing.T) {
	fixture := newTrialFixture(t)
	session := fixture.session(t, true)

	result, err := fixture.service.SaveTrialAnswer(context.Background(), fixture.userID, session.ID, fixture.repo.items[0].ID, "1")
	if err != nil {
		t.Fatalf("сохранить ответ: %v", err)
	}
	if result.Correct || len(result.Expected) != 0 {
		t.Fatalf("ответ не должен раскрывать проверку: %+v", result)
	}
	last := fixture.repo.upserted[len(fixture.repo.upserted)-1]
	if last.Status != AnswerSubmitted || last.IsCorrect != nil || last.AwardedPoints != 0 || last.NormalizedAnswer != "" {
		t.Fatalf("сохранённый ответ = %+v", last)
	}

	if _, err := fixture.service.SaveTrialAnswer(context.Background(), fixture.userID, session.ID, fixture.repo.items[2].ID, "решение"); err != nil {
		t.Fatalf("сохранить ответ части 2: %v", err)
	}
	last = fixture.repo.upserted[len(fixture.repo.upserted)-1]
	if last.Status != AnswerPending || last.IsCorrect != nil {
		t.Fatalf("ответ части 2 = %+v", last)
	}
}

func TestTrialDeadline(t *testing.T) {
	fixture := newTrialFixture(t)
	session := fixture.session(t, false)

	fixture.service.clock = trialClock{now: fixture.now.Add(181 * time.Minute)}
	if _, err := fixture.service.SaveTrialAnswer(context.Background(), fixture.userID, session.ID, fixture.repo.items[0].ID, "1"); !errors.Is(err, ErrTrialExpired) {
		t.Fatalf("ожидалось истечение дедлайна, получено %v", err)
	}
	if fixture.repo.completed != 1 {
		t.Fatalf("сессия не завершена: %d", fixture.repo.completed)
	}
}

func TestCompleteTrialPendingReview(t *testing.T) {
	fixture := newTrialFixture(t)
	session := fixture.session(t, true)
	fixture.repo.answers = []Answer{
		{ID: uuid.Must(uuid.NewV7()), SessionItemID: fixture.repo.items[0].ID, RawAnswer: "1", Status: AnswerSubmitted, AwardedPoints: 0},
		{ID: uuid.Must(uuid.NewV7()), SessionItemID: fixture.repo.items[1].ID, RawAnswer: "0", Status: AnswerSubmitted, AwardedPoints: 0},
		{ID: uuid.Must(uuid.NewV7()), SessionItemID: fixture.repo.items[2].ID, RawAnswer: "решение", Status: AnswerPending, AwardedPoints: 0},
	}

	result, err := fixture.service.CompleteSession(context.Background(), fixture.userID, session.ID)
	if err != nil {
		t.Fatalf("завершить пробник: %v", err)
	}
	if result.PrimaryScore != 1 || result.TestScore == nil || *result.TestScore != 12 || result.Grade == nil || *result.Grade != 4 {
		t.Fatalf("результат = %+v", result)
	}
	if result.Status != ResultPendingReview {
		t.Fatalf("статус = %s", result.Status)
	}
	var snapshot ScaleSnapshot
	if err := json.Unmarshal(result.ScaleSnapshot, &snapshot); err != nil {
		t.Fatalf("снимок шкалы: %v", err)
	}
	if snapshot.ExamYearID != fixture.yearID || snapshot.PrimaryScore != 1 || snapshot.TestScore != 12 {
		t.Fatalf("снимок = %+v", snapshot)
	}
	if len(fixture.repo.savedTopics) != 1 || fixture.repo.savedTopics[0].Attempts != 2 {
		t.Fatalf("освоение темы = %+v", fixture.repo.savedTopics)
	}
	checkedKims := 0
	for _, kim := range fixture.repo.savedKims {
		checkedKims += kim.Attempts
	}
	if checkedKims != 2 {
		t.Fatalf("освоение номеров КИМ = %+v", fixture.repo.savedKims)
	}
	if fixture.repo.answers[0].Status != AnswerChecked || fixture.repo.answers[0].IsCorrect == nil || !*fixture.repo.answers[0].IsCorrect {
		t.Fatalf("ответ 1 = %+v", fixture.repo.answers[0])
	}
	if fixture.repo.answers[1].Status != AnswerChecked || fixture.repo.answers[1].IsCorrect == nil || *fixture.repo.answers[1].IsCorrect {
		t.Fatalf("ответ 2 = %+v", fixture.repo.answers[1])
	}
	if fixture.repo.answers[2].Status != AnswerPending || fixture.repo.answers[2].AwardedPoints != 0 {
		t.Fatalf("ответ 3 = %+v", fixture.repo.answers[2])
	}
}

func TestCompleteTrialFinalAndIdempotent(t *testing.T) {
	fixture := newTrialFixture(t)
	session := fixture.session(t, false)
	fixture.repo.answers = []Answer{
		{ID: uuid.Must(uuid.NewV7()), SessionItemID: fixture.repo.items[0].ID, RawAnswer: "1", Status: AnswerSubmitted},
		{ID: uuid.Must(uuid.NewV7()), SessionItemID: fixture.repo.items[1].ID, RawAnswer: "2", Status: AnswerSubmitted},
	}

	first, err := fixture.service.CompleteSession(context.Background(), fixture.userID, session.ID)
	if err != nil {
		t.Fatalf("завершить пробник: %v", err)
	}
	if first.Status != ResultFinal || first.PrimaryScore != 3 {
		t.Fatalf("результат = %+v", first)
	}

	second, err := fixture.service.CompleteSession(context.Background(), fixture.userID, session.ID)
	if err != nil {
		t.Fatalf("повторное завершение: %v", err)
	}
	if second.PrimaryScore != first.PrimaryScore || fixture.repo.completed != 1 || fixture.repo.savedResults != 1 {
		t.Fatalf("повторное завершение изменило результат: %+v, completed=%d, saved=%d", second, fixture.repo.completed, fixture.repo.savedResults)
	}
}

func TestCompleteExpiredTrials(t *testing.T) {
	fixture := newTrialFixture(t)
	session := fixture.session(t, false)
	fixture.repo.answers = []Answer{
		{ID: uuid.Must(uuid.NewV7()), SessionItemID: fixture.repo.items[0].ID, RawAnswer: "1", Status: AnswerSubmitted},
	}
	fixture.repo.expired = []Session{*session}

	completed, err := fixture.service.CompleteExpiredTrials(context.Background())
	if err != nil {
		t.Fatalf("воркер дедлайна: %v", err)
	}
	if completed != 1 || fixture.repo.savedResults != 1 {
		t.Fatalf("завершено = %d, результатов = %d", completed, fixture.repo.savedResults)
	}
}

func TestApplyScaleCases(t *testing.T) {
	t.Run("тестовый балл", func(t *testing.T) {
		fixture := newTrialFixture(t)
		result := &SessionResult{PrimaryScore: 1}
		if err := fixture.service.applyScale(context.Background(), &Session{VariantID: &fixture.variant.ID}, nil, result); err != nil {
			t.Fatalf("перевод балла: %v", err)
		}
		if result.TestScore == nil || *result.TestScore != 12 {
			t.Fatalf("тестовый балл = %v", result.TestScore)
		}
	})

	t.Run("оценка", func(t *testing.T) {
		fixture := newTrialFixture(t)
		result := &SessionResult{PrimaryScore: 3}
		if err := fixture.service.applyScale(context.Background(), &Session{VariantID: &fixture.variant.ID}, nil, result); err != nil {
			t.Fatalf("перевод балла: %v", err)
		}
		if result.Grade == nil || *result.Grade != 5 {
			t.Fatalf("оценка = %v", result.Grade)
		}
	})

	t.Run("нет записи шкалы", func(t *testing.T) {
		fixture := newTrialFixture(t)
		result := &SessionResult{PrimaryScore: 99}
		if err := fixture.service.applyScale(context.Background(), &Session{VariantID: &fixture.variant.ID}, nil, result); !errors.Is(err, ErrScaleUnavailable) {
			t.Fatalf("ожидалась ошибка шкалы, получено %v", err)
		}
	})

	t.Run("нецелый балл", func(t *testing.T) {
		fixture := newTrialFixture(t)
		result := &SessionResult{PrimaryScore: 1.5}
		err := fixture.service.applyScale(context.Background(), &Session{VariantID: &fixture.variant.ID}, nil, result)
		var validation *ValidationError
		if !errors.As(err, &validation) {
			t.Fatalf("ожидалась ошибка валидации, получено %v", err)
		}
	})
}

func TestCompleteTrialRecalculatesPlan(t *testing.T) {
	fixture := newTrialFixture(t)
	session := fixture.session(t, false)
	fixture.repo.answers = []Answer{
		{ID: uuid.Must(uuid.NewV7()), SessionItemID: fixture.repo.items[0].ID, RawAnswer: "1", Status: AnswerSubmitted},
	}
	examDate := fixture.now.AddDate(0, 1, 0)
	fixture.repo.activePlan = &Plan{
		ID: uuid.Must(uuid.NewV7()), UserID: fixture.userID, ExamID: fixture.examID, ExamDate: examDate,
		TargetScore: 60, WeeklyMinutes: 300, Status: PlanActive, Version: 1, CreatedAt: fixture.now,
	}

	if _, err := fixture.service.CompleteSession(context.Background(), fixture.userID, session.ID); err != nil {
		t.Fatalf("завершить пробник: %v", err)
	}
	if fixture.repo.createdPlan == nil || fixture.repo.createdPlan.Version != 2 {
		t.Fatalf("план не пересчитан: %+v", fixture.repo.createdPlan)
	}
}

func TestStartTrialResumesActive(t *testing.T) {
	fixture := newTrialFixture(t)
	session := fixture.session(t, false)
	fixture.repo.inProgress = session

	resumed, err := fixture.service.StartTrial(context.Background(), fixture.userID, "it_trial")
	if err != nil {
		t.Fatalf("возобновить пробник: %v", err)
	}
	if resumed.ID != session.ID || len(fixture.repo.created) != 0 {
		t.Fatalf("создана новая сессия вместо возобновления: %+v", resumed)
	}
}

func TestStartTrialUnavailableCreatesNothing(t *testing.T) {
	fixture := newTrialFixture(t)
	fixture.content.variants = nil

	if _, err := fixture.service.StartTrial(context.Background(), fixture.userID, "it_trial"); !errors.Is(err, ErrTrialUnavailable) {
		t.Fatalf("ожидалась недоступность, получено %v", err)
	}
	if len(fixture.repo.created) != 0 || len(fixture.repo.createdItems) != 0 {
		t.Fatalf("создана частичная сессия: %d, %d", len(fixture.repo.created), len(fixture.repo.createdItems))
	}
}
