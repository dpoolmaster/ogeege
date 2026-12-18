package learning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/auth"
	"oge-ege/internal/billing"
	"oge-ege/internal/content"
	"oge-ege/internal/grading"
	"oge-ege/internal/notify"
	"oge-ege/internal/profile"
	"oge-ege/internal/review"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
)

const dateLayout = "2006-01-02"

const (
	defaultIntervalDays = 1
	defaultEase         = 2.0
	replanInterval      = 7 * 24 * time.Hour
	appealWindow        = 7 * 24 * time.Hour
	contentPageLimit    = 200
)

func isExtendedAnswerStatus(status AnswerStatus) bool {
	switch status {
	case AnswerPending, AnswerInReview, AnswerAIChecked, AnswerReviewed, AnswerLocked:
		return true
	default:
		return false
	}
}

// isFinalAnswerStatus сообщает, что ответ получил итоговый балл.
func isFinalAnswerStatus(status AnswerStatus) bool {
	switch status {
	case AnswerChecked, AnswerAIChecked, AnswerReviewed:
		return true
	default:
		return false
	}
}

// GoalProvider предоставляет учебную цель из модуля profile.
type GoalProvider interface {
	GetCurrentGoal(ctx context.Context, userID uuid.UUID) (*profile.StudyGoal, error)
	SaveGoal(ctx context.Context, userID uuid.UUID, in profile.GoalInput) (*profile.StudyGoal, error)
}

// ProfileProvider возвращает профиль и настройки ученика.
type ProfileProvider interface {
	GetProfile(ctx context.Context, userID uuid.UUID) (*profile.Profile, error)
	GetSettings(ctx context.Context, userID uuid.UUID) (*profile.Settings, error)
}

// AccountProvider возвращает учётную запись для email-напоминания.
type AccountProvider interface {
	GetUser(ctx context.Context, id uuid.UUID) (*auth.User, error)
}

// Notifier ставит email и in-app уведомления.
type Notifier interface {
	Enqueue(ctx context.Context, q db.Querier, msg notify.Message) error
	EnqueueInApp(ctx context.Context, q db.Querier, msg notify.InAppMessage) error
}

// ContentProvider предоставляет опубликованный контент из модуля content.
type ContentProvider interface {
	GetExam(ctx context.Context, id uuid.UUID) (*content.Exam, error)
	GetExamByCode(ctx context.Context, code string) (*content.Exam, error)
	ListPublishedExams(ctx context.Context) ([]content.Exam, error)
	GetExamYear(ctx context.Context, id uuid.UUID) (*content.ExamYear, error)
	GetExamYearByYear(ctx context.Context, examID uuid.UUID, year int) (*content.ExamYear, error)
	GetLatestPublishedExamYear(ctx context.Context, examID uuid.UUID) (*content.ExamYear, error)
	GetVariant(ctx context.Context, id uuid.UUID) (*content.Variant, error)
	ListVariants(ctx context.Context, filter content.VariantFilter) ([]content.Variant, error)
	ListScoreScales(ctx context.Context, examYearID uuid.UUID) ([]content.ScoreScale, error)
	ListKimNumbers(ctx context.Context, filter content.KimNumberFilter) ([]content.KimNumber, error)
	ListTopics(ctx context.Context, filter content.TopicFilter) ([]content.Topic, error)
	ListLearningUnits(ctx context.Context, examYearID uuid.UUID, kinds []string) ([]uuid.UUID, error)
	ListTopicSubtreeIDs(ctx context.Context, topicID uuid.UUID) ([]uuid.UUID, error)
	ListKimTopicsByExamYear(ctx context.Context, examYearID uuid.UUID) ([]content.KimTopic, error)
	ListPublicTasks(ctx context.Context, filter content.TaskFilter) ([]content.Task, error)
	GetTask(ctx context.Context, id uuid.UUID) (*content.Task, error)
	ListTaskAttachments(ctx context.Context, taskID uuid.UUID) ([]content.TaskAttachment, error)
	ListTaskOptions(ctx context.Context, taskID uuid.UUID) ([]content.TaskOption, error)
	GetActiveRubric(ctx context.Context, kimNumberID, examYearID uuid.UUID) (*content.Rubric, error)
}

// AIProvider описывает AI-проверку развёрнутого ответа и необязательные улучшения.
type AIProvider interface {
	CheckExtended(ctx context.Context, in ai.ExtendedCheckInput) (*ai.ExtendedCheckResult, error)
	ExplainError(ctx context.Context, in ai.ExplainInput) (string, error)
	SessionSummary(ctx context.Context, in ai.SummaryInput) (string, error)
}

// ReviewProvider описывает очередь ручной проверки и апелляции.
type ReviewProvider interface {
	Enqueue(ctx context.Context, in review.EnqueueInput) (*review.QueueItem, bool, error)
	EnqueueAppeal(ctx context.Context, in review.AppealInput) (*review.Appeal, *review.QueueItem, error)
	Get(ctx context.Context, id uuid.UUID) (*review.QueueItem, error)
	ListByRef(ctx context.Context, refID uuid.UUID) ([]review.QueueItem, error)
	ActiveAppeal(ctx context.Context, answerID uuid.UUID) (*review.Appeal, error)
}

// EntitlementsProvider предоставляет права доступа и суточные лимиты из billing.
type EntitlementsProvider interface {
	HasFeature(ctx context.Context, userID, examID uuid.UUID, feature string) (bool, error)
	Consume(ctx context.Context, userID uuid.UUID, feature string, limit int) (bool, error)
	Usage(ctx context.Context, userID uuid.UUID, feature string) (int, error)
	Entitlements(ctx context.Context, userID, examID uuid.UUID) (billing.EntitlementView, error)
}

// Shuffler перемешивает задания; подменяется в тестах.
type Shuffler interface {
	Shuffle(n int, swap func(i, j int))
}

type lockedShuffler struct {
	mu sync.Mutex
	r  *rand.Rand
}

func (s *lockedShuffler) Shuffle(n int, swap func(i, j int)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.r.Shuffle(n, swap)
}

// TxManager выполняет функцию в транзакции.
type TxManager interface {
	WithTx(ctx context.Context, fn func(q db.Querier) error) error
}

// Service содержит сценарии модуля learning.
type Service struct {
	repo         Repository
	db           db.Querier
	tx           TxManager
	clock        clock.Clock
	goals        GoalProvider
	content      ContentProvider
	theory       TheoryProvider
	ai           AIProvider
	review       ReviewProvider
	entitlements EntitlementsProvider
	shuffler     Shuffler
	logger       *slog.Logger

	profiles     ProfileProvider
	accounts     AccountProvider
	notifier     Notifier
	reminderHour int

	aiAutoApprove float64
	aiHuman       float64
	auditShare    float64
}

// NewService создаёт сервис learning без AI и очереди проверки.
func NewService(repo Repository, database db.Querier, tx TxManager, clk clock.Clock, goals GoalProvider, contentProvider ContentProvider, shuffler Shuffler, logger *slog.Logger) *Service {
	return NewServiceWithProviders(repo, database, tx, clk, goals, contentProvider, nil, nil, shuffler, logger)
}

// NewServiceWithProviders создаёт сервис learning с AI и очередью проверки.
func NewServiceWithProviders(repo Repository, database db.Querier, tx TxManager, clk clock.Clock, goals GoalProvider, contentProvider ContentProvider, aiProvider AIProvider, reviewProvider ReviewProvider, shuffler Shuffler, logger *slog.Logger) *Service {
	if shuffler == nil {
		shuffler = &lockedShuffler{r: rand.New(rand.NewSource(time.Now().UnixNano()))}
	}

	return &Service{
		repo:          repo,
		db:            database,
		tx:            tx,
		clock:         clk,
		goals:         goals,
		content:       contentProvider,
		ai:            aiProvider,
		review:        reviewProvider,
		shuffler:      shuffler,
		logger:        logger,
		aiAutoApprove: 0.85,
		aiHuman:       0.6,
		auditShare:    0.1,
	}
}

// CountSessions возвращает число учебных сессий за период.
func (s *Service) CountSessions(ctx context.Context, from, to time.Time) (int, error) {
	return s.repo.CountSessions(ctx, s.db, from, to)
}

// EnableNotifications подключает фоновые напоминания о сессиях.
func (s *Service) EnableNotifications(profiles ProfileProvider, accounts AccountProvider, notifier Notifier, reminderHour int) {
	s.profiles = profiles
	s.accounts = accounts
	s.notifier = notifier
	s.reminderHour = reminderHour
}

// ConfigureAI задаёт пороги уверенности и долю выборочного аудита.
func (s *Service) ConfigureAI(autoApprove, human, auditShare float64) {
	s.aiAutoApprove = autoApprove
	s.aiHuman = human
	s.auditShare = auditShare
}

// SetEntitlements подключает проверку прав и лимитов.
func (s *Service) SetEntitlements(provider EntitlementsProvider) {
	s.entitlements = provider
}

// SetTheoryProvider подключает получение опубликованной теории из content.
func (s *Service) SetTheoryProvider(provider TheoryProvider) {
	s.theory = provider
}

// topicsWithPublishedTheory возвращает множество учебных единиц трека с опубликованной теорией.
func (s *Service) topicsWithPublishedTheory(ctx context.Context, examID uuid.UUID) (map[uuid.UUID]bool, error) {
	if s.theory == nil {
		return nil, nil
	}
	available, err := s.theory.TopicsWithPublishedTheory(ctx, examID)
	if err != nil {
		return nil, fmt.Errorf("получить темы с опубликованной теорией: %w", err)
	}

	return available, nil
}

type examStructure struct {
	Exam   content.Exam
	Year   content.ExamYear
	Topics []content.Topic
	Units  map[uuid.UUID]bool
	Kims   []content.KimNumber
	Links  []content.KimTopic
}

// SetupGoal сохраняет учебную цель и создаёт первый недельный план.
func (s *Service) SetupGoal(ctx context.Context, userID uuid.UUID, in GoalInput) (*Plan, error) {
	examCode := strings.TrimSpace(in.ExamCode)
	if examCode == "" {
		return nil, ErrInvalidExamCode
	}
	examDate, err := time.Parse(dateLayout, strings.TrimSpace(in.ExamDate))
	if err != nil {
		return nil, ErrInvalidExamDate
	}
	now := s.clock.Now()
	if DateOnly(examDate).Before(DateOnly(now)) {
		return nil, ErrInvalidExamDate
	}
	if in.TargetScore < 0 || in.TargetScore > 100 {
		return nil, ErrInvalidTargetScore
	}
	if in.WeeklyMinutes < 1 || in.WeeklyMinutes > 10080 {
		return nil, ErrInvalidWeeklyMinutes
	}

	exam, err := s.content.GetExamByCode(ctx, examCode)
	if err != nil {
		return nil, ErrExamUnavailable
	}
	if exam.Status != content.StatusPublished {
		return nil, ErrExamUnavailable
	}

	if _, err := s.goals.SaveGoal(ctx, userID, profile.GoalInput{
		ExamID:        exam.ID.String(),
		ExamDate:      examDate.Format(dateLayout),
		TargetScore:   in.TargetScore,
		WeeklyMinutes: in.WeeklyMinutes,
	}); err != nil {
		return nil, err
	}

	year, err := s.resolveExamYear(ctx, userID, exam.ID)
	if err != nil {
		return nil, err
	}
	structure, err := s.loadStructure(ctx, exam.ID, year)
	if err != nil {
		return nil, err
	}
	topicMastery, _, err := s.loadMastery(ctx, s.db, userID)
	if err != nil {
		return nil, err
	}
	diagnosticDone, err := s.repo.HasCompletedDiagnostic(ctx, s.db, userID, exam.ID)
	if err != nil {
		return nil, err
	}

	priorities := BuildPriorities(structure.Topics, structure.Units, ComputeTopicWeights(structure.Topics, structure.Kims, structure.Links), topicMastery, now)
	theoryAvailable, err := s.topicsWithPublishedTheory(ctx, exam.ID)
	if err != nil {
		return nil, err
	}
	blueprints := BuildWeekBlueprints(now, examDate, in.WeeklyMinutes, priorities, diagnosticDone, theoryAvailable)

	version := 1
	var oldWeeks []Week
	var oldItems []PlanItem
	activePlan, err := s.repo.GetActivePlan(ctx, s.db, userID)
	if err == nil {
		version = activePlan.Version + 1
		oldWeeks, oldItems, err = s.loadPlanTree(ctx, activePlan.ID)
		if err != nil {
			return nil, err
		}
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	plan := &Plan{
		ID:              uuid.Nil,
		UserID:          userID,
		ExamID:          exam.ID,
		ExamDate:        DateOnly(examDate),
		TargetScore:     in.TargetScore,
		WeeklyMinutes:   in.WeeklyMinutes,
		Status:          PlanActive,
		Version:         version,
		LastReplannedAt: &now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	plan.ID, err = newID()
	if err != nil {
		return nil, err
	}

	weeks, items, err := s.materializePlan(*plan, oldWeeks, oldItems, blueprints, structure)
	if err != nil {
		return nil, err
	}

	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		if err := s.repo.SupersedeActivePlans(ctx, q, userID, now); err != nil {
			return err
		}
		if err := s.repo.CreatePlan(ctx, q, plan); err != nil {
			return err
		}
		if err := s.repo.CreateWeeks(ctx, q, weeks); err != nil {
			return err
		}

		return s.repo.CreateItems(ctx, q, items)
	}); err != nil {
		return nil, err
	}

	return plan, nil
}

// Today собирает данные экрана «Сегодня».
func (s *Service) Today(ctx context.Context, userID uuid.UUID) (TodayData, error) {
	goal, err := s.goals.GetCurrentGoal(ctx, userID)
	if errors.Is(err, profile.ErrNotFound) {
		return TodayData{
			HasGoal:  false,
			Empty:    true,
			NextStep: "Задайте цель: выберите трек и дату экзамена.",
			NextHref: "/app/goal",
		}, nil
	}
	if err != nil {
		return TodayData{}, err
	}

	data := TodayData{
		HasGoal:  true,
		Goal:     fmt.Sprintf("Цель: %d баллов к %s", goal.TargetScore, goal.ExamDate.Format("02.01.2006")),
		GoalMax:  100,
		NextHref: "/app/plan",
	}

	year, err := s.resolveExamYear(ctx, userID, goal.ExamID)
	if err != nil {
		return TodayData{}, err
	}
	structure, err := s.loadStructure(ctx, goal.ExamID, year)
	if err != nil {
		return TodayData{}, err
	}
	topicMastery, kimMastery, err := s.loadMastery(ctx, s.db, userID)
	if err != nil {
		return TodayData{}, err
	}
	gaps := BuildGapMap(structure.Topics, structure.Units, structure.Kims, structure.Links, topicMastery, kimMastery, s.clock.Now())
	data.Gaps = gaps.Recommendations

	plan, err := s.repo.GetActivePlan(ctx, s.db, userID)
	if errors.Is(err, ErrNotFound) {
		data.NextStep = "План ещё не создан. Задайте цель заново."
		data.NextHref = "/app/goal"
		return data, nil
	}
	if err != nil {
		return TodayData{}, err
	}
	data.HasPlan = true

	plan, err = s.maybeReplan(ctx, userID, plan)
	if err != nil {
		return TodayData{}, err
	}
	weeks, items, err := s.loadPlanTree(ctx, plan.ID)
	if err != nil {
		return TodayData{}, err
	}
	data.NextStep, data.NextHref = nextStep(plan, weeks, items)
	done, total := doneCount(items)
	if total > 0 {
		data.GoalCurrent = done * 100 / total
	}

	return data, nil
}

// GoalPageData возвращает данные формы учебной цели.
func (s *Service) GoalPageData(ctx context.Context, userID uuid.UUID) (GoalPageData, error) {
	exams, err := s.content.ListPublishedExams(ctx)
	if err != nil {
		return GoalPageData{}, err
	}
	data := GoalPageData{Exams: make([]ExamOption, 0, len(exams))}
	for _, exam := range exams {
		data.Exams = append(data.Exams, ExamOption{Code: exam.Code, Title: exam.Title})
	}

	goal, err := s.goals.GetCurrentGoal(ctx, userID)
	if errors.Is(err, profile.ErrNotFound) {
		return data, nil
	}
	if err != nil {
		return GoalPageData{}, err
	}

	data.AlreadyHasGoal = true
	data.Input = GoalInput{
		ExamDate:      goal.ExamDate.Format(dateLayout),
		TargetScore:   goal.TargetScore,
		WeeklyMinutes: goal.WeeklyMinutes,
	}
	if exam, err := s.content.GetExam(ctx, goal.ExamID); err == nil {
		data.Input.ExamCode = exam.Code
	}

	return data, nil
}

// PrepareDiagnostic рассчитывает выборку без создания сессии.
func (s *Service) PrepareDiagnostic(ctx context.Context, userID uuid.UUID, examCode string) (DiagnosticStartData, error) {
	exam, err := s.resolveExam(ctx, userID, examCode)
	if err != nil {
		return DiagnosticStartData{}, err
	}

	active, err := s.repo.GetInProgressSession(ctx, s.db, userID, exam.ID, SessionKindDiagnostic)
	if err == nil {
		return DiagnosticStartData{Available: true, HasActive: true, ActiveSessionID: active.ID}, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return DiagnosticStartData{}, err
	}

	year, err := s.resolveExamYear(ctx, userID, exam.ID)
	if err != nil {
		return DiagnosticStartData{}, err
	}

	sample, duration, err := s.buildSample(ctx, exam.ID, year)
	if errors.Is(err, ErrNoShortNumbers) {
		return DiagnosticStartData{
			Available: false,
			Reason:    "В выбранном учебном году нет номеров КИМ с коротким ответом. Диагностика недоступна.",
		}, nil
	}
	if errors.Is(err, ErrInsufficientContent) {
		return DiagnosticStartData{
			Available: false,
			Reason:    "Недостаточно опубликованных заданий, чтобы покрыть все короткие номера КИМ. Попробуйте позже.",
		}, nil
	}
	if err != nil {
		return DiagnosticStartData{}, err
	}

	return DiagnosticStartData{
		Available:       true,
		DurationMinutes: duration,
		TaskCount:       len(sample),
	}, nil
}

// StartDiagnostic создаёт или возобновляет диагностическую сессию.
func (s *Service) StartDiagnostic(ctx context.Context, userID uuid.UUID, examCode string) (*Session, error) {
	exam, err := s.resolveExam(ctx, userID, examCode)
	if err != nil {
		return nil, err
	}

	active, err := s.repo.GetInProgressSession(ctx, s.db, userID, exam.ID, SessionKindDiagnostic)
	if err == nil {
		return active, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	year, err := s.resolveExamYear(ctx, userID, exam.ID)
	if err != nil {
		return nil, err
	}

	sample, _, err := s.buildSample(ctx, exam.ID, year)
	if err != nil {
		return nil, err
	}

	structure, err := s.loadStructure(ctx, exam.ID, year)
	if err != nil {
		return nil, err
	}
	kimByID := make(map[uuid.UUID]content.KimNumber, len(structure.Kims))
	for _, kim := range structure.Kims {
		kimByID[kim.ID] = kim
	}

	now := s.clock.Now()
	yearID := year.ID
	session := &Session{
		UserID:     userID,
		ExamID:     exam.ID,
		ExamYearID: &yearID,
		Kind:       SessionKindDiagnostic,
		Status:     SessionInProgress,
		StartedAt:  now,
		CreatedAt:  now,
	}
	session.ID, err = newID()
	if err != nil {
		return nil, err
	}

	items := make([]SessionItem, 0, len(sample))
	for index, task := range sample {
		kim := kimByID[task.KimNumberID]
		attachments, err := s.content.ListTaskAttachments(ctx, task.ID)
		if err != nil {
			return nil, err
		}
		options, err := s.content.ListTaskOptions(ctx, task.ID)
		if err != nil {
			return nil, err
		}
		snapshot := buildTaskSnapshot(task, kim, attachments, options, nil)
		raw, err := json.Marshal(snapshot)
		if err != nil {
			return nil, fmt.Errorf("собрать снимок задания: %w", err)
		}

		itemID, err := newID()
		if err != nil {
			return nil, err
		}
		items = append(items, SessionItem{
			ID:           itemID,
			SessionID:    session.ID,
			Position:     index + 1,
			TaskID:       task.ID,
			TaskSnapshot: raw,
			MaxPoints:    snapshot.MaxPoints,
			Status:       SessionItemPending,
		})
	}

	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		if err := s.repo.CreateSession(ctx, q, session); err != nil {
			return err
		}

		return s.repo.CreateSessionItems(ctx, q, items)
	}); err != nil {
		return nil, err
	}

	return session, nil
}

// SessionView собирает экран прохождения диагностики.
func (s *Service) SessionView(ctx context.Context, userID, sessionID uuid.UUID) (SessionView, error) {
	session, err := s.repo.GetSessionByUser(ctx, s.db, sessionID, userID)
	if err != nil {
		return SessionView{}, err
	}
	if session.Kind == SessionKindMock {
		expired, err := s.completeIfExpired(ctx, session)
		if err != nil {
			return SessionView{}, err
		}
		if expired {
			session, err = s.repo.GetSessionByUser(ctx, s.db, sessionID, userID)
			if err != nil {
				return SessionView{}, err
			}
		}
	}
	items, err := s.repo.ListSessionItems(ctx, s.db, sessionID)
	if err != nil {
		return SessionView{}, err
	}
	answers, err := s.repo.ListAnswers(ctx, s.db, sessionID)
	if err != nil {
		return SessionView{}, err
	}
	itemViews, err := buildSessionItemViews(items, answers)
	if err != nil {
		return SessionView{}, err
	}

	view := SessionView{Session: *session, Items: itemViews}
	current := 0
	foundCurrent := false
	for index, entry := range itemViews {
		if entry.Answer == nil {
			current = index
			foundCurrent = true
			break
		}
	}
	if !foundCurrent && len(itemViews) > 0 {
		current = len(itemViews) - 1
	}
	view.CurrentIndex = current
	view.Completed = session.Status == SessionCompleted
	if session.DeadlineAt != nil {
		remaining := session.DeadlineAt.Sub(s.clock.Now())
		if remaining < 0 {
			remaining = 0
		}
		view.RemainingSeconds = int(remaining.Seconds())
	}
	if view.Completed {
		result, err := s.repo.GetSessionResult(ctx, s.db, sessionID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return SessionView{}, err
		}
		view.Result = result
	}

	return view, nil
}

func buildSessionItemViews(items []SessionItem, answers []Answer) ([]SessionItemView, error) {
	byItem := make(map[uuid.UUID]Answer, len(answers))
	for _, answer := range answers {
		byItem[answer.SessionItemID] = answer
	}

	views := make([]SessionItemView, 0, len(items))
	for _, item := range items {
		var snapshot TaskSnapshot
		if err := json.Unmarshal(item.TaskSnapshot, &snapshot); err != nil {
			return nil, fmt.Errorf("разобрать снимок задания: %w", err)
		}
		entry := SessionItemView{Item: item, Snapshot: snapshot}
		if answer, ok := byItem[item.ID]; ok {
			copied := answer
			entry.Answer = &copied
		}
		views = append(views, entry)
	}

	return views, nil
}

// InspectSession собирает сессию для административного инспектора без побочных эффектов.
func (s *Service) InspectSession(ctx context.Context, sessionID uuid.UUID) (*SessionInspection, error) {
	session, err := s.repo.GetSession(ctx, s.db, sessionID)
	if err != nil {
		return nil, err
	}
	items, err := s.repo.ListSessionItems(ctx, s.db, sessionID)
	if err != nil {
		return nil, err
	}
	answers, err := s.repo.ListAnswers(ctx, s.db, sessionID)
	if err != nil {
		return nil, err
	}
	itemViews, err := buildSessionItemViews(items, answers)
	if err != nil {
		return nil, err
	}

	inspection := &SessionInspection{Session: *session, Items: itemViews}
	if session.Status == SessionCompleted {
		result, err := s.repo.GetSessionResult(ctx, s.db, sessionID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		inspection.Result = result
	}

	return inspection, nil
}

// InspectSessionByAnswer находит сессию по ответу ученика.
func (s *Service) InspectSessionByAnswer(ctx context.Context, answerID uuid.UUID) (*SessionInspection, error) {
	answer, err := s.repo.GetAnswer(ctx, s.db, answerID)
	if err != nil {
		return nil, err
	}
	item, err := s.repo.GetSessionItemByID(ctx, s.db, answer.SessionItemID)
	if err != nil {
		return nil, err
	}

	return s.InspectSession(ctx, item.SessionID)
}

// ListUserSessions возвращает последние сессии ученика.
func (s *Service) ListUserSessions(ctx context.Context, userID uuid.UUID, limit int) ([]SessionSummary, error) {
	return s.repo.ListSessionsByUser(ctx, s.db, userID, limit)
}

// SessionKind возвращает вид сессии владельца.
func (s *Service) SessionKind(ctx context.Context, userID, sessionID uuid.UUID) (string, error) {
	session, err := s.repo.GetSessionByUser(ctx, s.db, sessionID, userID)
	if err != nil {
		return "", err
	}

	return session.Kind, nil
}

// SaveAnswer проверяет и сохраняет ответ ученика.
func (s *Service) SaveAnswer(ctx context.Context, userID, sessionID, itemID uuid.UUID, raw string) (AnswerResult, error) {
	session, err := s.repo.GetSessionByUser(ctx, s.db, sessionID, userID)
	if err != nil {
		return AnswerResult{}, err
	}
	if session.Status == SessionCompleted {
		return AnswerResult{}, ErrSessionCompleted
	}

	item, err := s.repo.GetSessionItem(ctx, s.db, sessionID, itemID)
	if err != nil {
		return AnswerResult{}, err
	}
	var snapshot TaskSnapshot
	if err := json.Unmarshal(item.TaskSnapshot, &snapshot); err != nil {
		return AnswerResult{}, fmt.Errorf("разобрать снимок задания: %w", err)
	}

	kind := snapshotDifficultyKind(snapshot.AnswerSpec)
	if grading.RequiresReview(kind) && strings.TrimSpace(raw) == "" {
		return AnswerResult{}, invalid("answer", "Введите ответ: развёрнутый ответ не может быть пустым")
	}

	extended := grading.RequiresReview(kind)
	canReview := true
	if extended {
		canReview, err = s.canUseFeature(ctx, userID, session.ExamID, billing.FeatureExtendedReview)
		if err != nil {
			return AnswerResult{}, err
		}
	}

	now := s.clock.Now()
	answer := &Answer{
		SessionItemID: item.ID,
		RawAnswer:     strings.TrimSpace(raw),
		Status:        AnswerPending,
		CheckKind:     kind,
		CreatedAt:     now,
	}
	result := AnswerResult{
		Reason:   "ожидает проверки",
		Status:   AnswerPending,
		NextHref: s.nextItemHref(ctx, sessionID, session.Kind, item.Position),
	}
	if extended && !canReview {
		answer.Status = AnswerLocked
		result.Status = AnswerLocked
		result.Reason = "проверка части 2 входит в подписку"
	} else if !extended {
		if session.Kind == SessionKindPractice || session.Kind == SessionKindReview {
			consume, err := s.consumePracticeCheck(ctx, userID, session.ExamID, item.ID)
			if err != nil {
				return AnswerResult{}, err
			}
			if !consume {
				return AnswerResult{}, ErrPracticeLimitExceeded
			}
		}
		checked, awarded, err := evaluateAnswer(snapshot, raw)
		if err != nil {
			return AnswerResult{}, err
		}
		isCorrect := checked.Correct
		answer.NormalizedAnswer = checked.NormalizedAnswer
		answer.Status = AnswerChecked
		answer.IsCorrect = &isCorrect
		answer.AwardedPoints = awarded
		answer.CheckedAt = &now
		result.Correct = checked.Correct
		result.Status = AnswerChecked
		result.Reason = reasonLabel(checked.Correct)
		result.Normalized = checked.NormalizedAnswer
		result.Expected = checked.Expected
	}
	answer.ID, err = newID()
	if err != nil {
		return AnswerResult{}, err
	}

	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		if err := s.repo.UpsertAnswer(ctx, q, answer); err != nil {
			return err
		}

		return s.repo.MarkSessionItemAnswered(ctx, q, item.ID)
	}); err != nil {
		return AnswerResult{}, err
	}

	return result, nil
}

// CompleteSession завершает сессию, сохраняет результат и пересчитывает план.
func (s *Service) CompleteSession(ctx context.Context, userID, sessionID uuid.UUID) (*SessionResult, error) {
	session, err := s.repo.GetSessionByUser(ctx, s.db, sessionID, userID)
	if err != nil {
		return nil, err
	}

	return s.completeSession(ctx, session)
}

func (s *Service) completeSession(ctx context.Context, session *Session) (*SessionResult, error) {
	sessionID := session.ID
	userID := session.UserID
	if session.Status == SessionCompleted {
		return s.repo.GetSessionResult(ctx, s.db, sessionID)
	}

	items, err := s.repo.ListSessionItems(ctx, s.db, sessionID)
	if err != nil {
		return nil, err
	}
	answers, err := s.repo.ListAnswers(ctx, s.db, sessionID)
	if err != nil {
		return nil, err
	}
	answerByItem := make(map[uuid.UUID]Answer, len(answers))
	for _, answer := range answers {
		answerByItem[answer.SessionItemID] = answer
	}

	now := s.clock.Now()
	if session.Kind == SessionKindMock {
		answerByItem, err = ensureExtendedAnswers(items, answerByItem, now)
		if err != nil {
			return nil, err
		}
		answerByItem, err = checkTrialAnswers(items, answerByItem, now)
		if err != nil {
			return nil, err
		}
	}

	result, payload := buildResult(sessionID, items, answerByItem)
	if session.Kind == SessionKindMock {
		if err := s.applyScale(ctx, session, items, result); err != nil {
			return nil, err
		}
	}
	if (session.Kind == SessionKindPractice || session.Kind == SessionKindReview) && hasPendingExtendedAnswers(items, answerByItem) {
		result.Status = ResultPendingReview
	}
	if hasLockedExtendedAnswers(items, answerByItem) {
		result.Status = ResultPartial
	}

	// Снимок освоения нужен для приоритетов плана до транзакции.
	// Запись освоения и интервалов выполняется в транзакции под блокировкой ученика.
	topicMastery, _, err := s.loadMastery(ctx, s.db, userID)
	if err != nil {
		return nil, err
	}

	var (
		newPlan   *Plan
		weeks     []Week
		planItems []PlanItem
	)
	if session.Kind == SessionKindDiagnostic || session.Kind == SessionKindMock {
		year, err := s.sessionExamYear(ctx, session)
		if err != nil {
			return nil, err
		}
		structure, err := s.loadStructure(ctx, session.ExamID, year)
		if err != nil {
			return nil, err
		}
		priorities := BuildPriorities(structure.Topics, structure.Units, ComputeTopicWeights(structure.Topics, structure.Kims, structure.Links), topicMastery, now)
		diagnosticDone := true
		if session.Kind == SessionKindMock {
			diagnosticDone, err = s.repo.HasCompletedDiagnostic(ctx, s.db, userID, session.ExamID)
			if err != nil {
				return nil, err
			}
		}

		activePlan, err := s.repo.GetActivePlan(ctx, s.db, userID)
		hasPlan := true
		if errors.Is(err, ErrNotFound) {
			hasPlan = false
		} else if err != nil {
			return nil, err
		}
		if hasPlan {
			oldWeeks, oldItems, err := s.loadPlanTree(ctx, activePlan.ID)
			if err != nil {
				return nil, err
			}
			newPlan, err = clonePlan(*activePlan, now)
			if err != nil {
				return nil, err
			}
			theoryAvailable, err := s.topicsWithPublishedTheory(ctx, session.ExamID)
			if err != nil {
				return nil, err
			}
			blueprints := BuildWeekBlueprints(now, newPlan.ExamDate, newPlan.WeeklyMinutes, priorities, diagnosticDone, theoryAvailable)
			weeks, planItems, err = s.materializePlan(*newPlan, oldWeeks, oldItems, blueprints, structure)
			if err != nil {
				return nil, err
			}
		}
	}

	completed := false
	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		changed, err := s.repo.CompleteSession(ctx, q, sessionID, now, result.PrimaryScore)
		if err != nil {
			return err
		}
		if !changed {
			return nil
		}
		completed = true

		if err := s.repo.LockUserProgress(ctx, q, userID); err != nil {
			return err
		}
		topicMastery, kimMastery, err := s.loadMastery(ctx, q, userID)
		if err != nil {
			return err
		}
		touchedTopics, touchedKims := applyMastery(userID, topicMastery, kimMastery, items, answerByItem, nil, now)
		if session.Kind == SessionKindPractice || session.Kind == SessionKindReview {
			intervalTopics := applyCompletionIntervals(userID, topicMastery, items, answerByItem, now)
			touchedTopics = append(touchedTopics, intervalTopics...)
		}

		if session.Kind == SessionKindMock {
			for _, answer := range answerByItem {
				copied := answer
				if err := s.repo.UpsertAnswer(ctx, q, &copied); err != nil {
					return err
				}
			}
		}
		if err := s.repo.UpsertSessionResult(ctx, q, result); err != nil {
			return err
		}
		for _, topicID := range uniqueIDs(touchedTopics) {
			record := topicMastery[topicID]
			if err := s.repo.UpsertTopicMastery(ctx, q, &record); err != nil {
				return err
			}
		}
		for _, kimID := range uniqueIDs(touchedKims) {
			record := kimMastery[kimID]
			if err := s.repo.UpsertKimMastery(ctx, q, &record); err != nil {
				return err
			}
		}
		if session.PlanItemID != nil {
			if err := s.repo.MarkItemDone(ctx, q, *session.PlanItemID, userID); err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
		}
		if newPlan == nil {
			return nil
		}
		if err := s.repo.SupersedeActivePlans(ctx, q, userID, now); err != nil {
			return err
		}
		if err := s.repo.CreatePlan(ctx, q, newPlan); err != nil {
			return err
		}
		if err := s.repo.CreateWeeks(ctx, q, weeks); err != nil {
			return err
		}

		return s.repo.CreateItems(ctx, q, planItems)
	}); err != nil {
		return nil, err
	}
	if !completed {
		return s.repo.GetSessionResult(ctx, s.db, sessionID)
	}

	result.Breakdown = payload

	return result, nil
}

// Result возвращает сохранённый результат завершённой сессии.
func (s *Service) Result(ctx context.Context, userID, sessionID uuid.UUID) (*ResultView, error) {
	session, err := s.repo.GetSessionByUser(ctx, s.db, sessionID, userID)
	if err != nil {
		return nil, err
	}
	if session.Status != SessionCompleted {
		return nil, ErrResultNotReady
	}
	result, err := s.repo.GetSessionResult(ctx, s.db, sessionID)
	if err != nil {
		return nil, err
	}

	var payload breakdownPayload
	if err := json.Unmarshal(result.Breakdown, &payload); err != nil {
		return nil, fmt.Errorf("разобрать результат сессии: %w", err)
	}

	year, err := s.sessionExamYear(ctx, session)
	if err != nil {
		return nil, err
	}
	structure, err := s.loadStructure(ctx, session.ExamID, year)
	if err != nil {
		return nil, err
	}
	topicTitles := make(map[uuid.UUID]string, len(structure.Topics))
	for _, topic := range structure.Topics {
		topicTitles[topic.ID] = topic.Title
	}
	kimNumbers := make(map[uuid.UUID]int, len(structure.Kims))
	for _, kim := range structure.Kims {
		kimNumbers[kim.ID] = kim.Number
	}

	view := &ResultView{
		Session:      *session,
		Result:       *result,
		Preliminary:  result.Status == ResultPendingReview || result.Status == ResultPartial,
		ReviewStatus: "final",
	}
	var reviewPlan *trialReviewPlan
	if session.Kind == SessionKindMock {
		plan, err := s.planTrialReview(ctx, userID, session, structure)
		if err != nil {
			return nil, err
		}
		view.Review = &plan.data
		reviewPlan = &plan
	}
	hasExtended := false
	now := s.clock.Now()
	view.Items = make([]BreakdownItem, 0, len(payload.Items))
	for _, entry := range payload.Items {
		title := ""
		if entry.TopicID != nil {
			title = topicTitles[*entry.TopicID]
		}
		needsReview := false
		if reviewPlan != nil {
			_, needsReview = reviewPlan.pending[entry.Position]
		}
		item := BreakdownItem{
			Position:        entry.Position,
			AnswerID:        entry.AnswerID,
			SessionItemID:   entry.SessionItemID,
			KimNumber:       kimNumbers[entry.KimNumberID],
			TopicTitle:      title,
			Correct:         entry.Correct != nil && *entry.Correct,
			Awarded:         entry.Awarded,
			MaxPoints:       entry.MaxPoints,
			Status:          entry.Status,
			Reason:          entry.Reason,
			RawAnswer:       entry.RawAnswer,
			NeedsReview:     needsReview,
			Criteria:        entry.Criteria,
			Comment:         entry.Comment,
			Recommendations: entry.Recommendations,
		}
		if isExtendedAnswerStatus(entry.Status) {
			hasExtended = true
			view.Part2Awarded += entry.Awarded
			if entry.Status == AnswerPending || entry.Status == AnswerInReview {
				view.ReviewStatus = "pending"
			}
			if entry.Status == AnswerLocked && view.ReviewStatus == "final" {
				view.ReviewStatus = "partial"
			}
		}
		if s.review != nil && entry.AnswerID != uuid.Nil && (entry.Status == AnswerAIChecked || entry.Status == AnswerReviewed) &&
			(session.Kind == SessionKindMock || session.Kind == SessionKindPractice) {
			queueItems, err := s.review.ListByRef(ctx, entry.AnswerID)
			if err != nil {
				return nil, err
			}
			for _, queueItem := range queueItems {
				if queueItem.Kind == review.KindAppeal && queueItem.Status != review.StatusDecided {
					item.AppealPending = true
				}
			}
			reviewedAt := entry.ReviewedAt
			if reviewedAt == nil {
				reviewedAt = entry.CheckedAt
			}
			if reviewedAt != nil && now.Sub(*reviewedAt) <= appealWindow && !item.AppealPending {
				item.CanAppeal = true
			}
		}
		view.Items = append(view.Items, item)
	}
	if hasExtended && view.ReviewStatus != "pending" {
		view.ReviewStatus = "completed"
	}
	for _, entry := range payload.Topics {
		view.Topics = append(view.Topics, TopicBreakdown{TopicID: entry.TopicID, Title: topicTitles[entry.TopicID], Correct: entry.Correct, Total: entry.Total})
	}
	for _, entry := range payload.Kims {
		view.Kims = append(view.Kims, KimBreakdown{KimNumberID: entry.KimNumberID, Number: kimNumbers[entry.KimNumberID], Correct: entry.Correct, Total: entry.Total})
	}

	return view, nil
}

// Gaps собирает карту пробелов ученика.
func (s *Service) Gaps(ctx context.Context, userID uuid.UUID) (GapMapView, error) {
	goal, err := s.goals.GetCurrentGoal(ctx, userID)
	if errors.Is(err, profile.ErrNotFound) {
		return GapMapView{}, ErrNoGoal
	}
	if err != nil {
		return GapMapView{}, err
	}

	year, err := s.resolveExamYear(ctx, userID, goal.ExamID)
	if err != nil {
		return GapMapView{}, err
	}
	structure, err := s.loadStructure(ctx, goal.ExamID, year)
	if err != nil {
		return GapMapView{}, err
	}
	topicMastery, kimMastery, err := s.loadMastery(ctx, s.db, userID)
	if err != nil {
		return GapMapView{}, err
	}

	return BuildGapMap(structure.Topics, structure.Units, structure.Kims, structure.Links, topicMastery, kimMastery, s.clock.Now()), nil
}

// PlanView собирает экран недельного плана.
func (s *Service) PlanView(ctx context.Context, userID uuid.UUID) (PlanView, error) {
	goal, err := s.goals.GetCurrentGoal(ctx, userID)
	if errors.Is(err, profile.ErrNotFound) {
		return PlanView{HasGoal: false, Empty: true, Reason: "Цель не задана. Задайте цель, чтобы получить план."}, nil
	}
	if err != nil {
		return PlanView{}, err
	}

	if DateOnly(goal.ExamDate).Before(DateOnly(s.clock.Now())) {
		return PlanView{HasGoal: true, Empty: true, Reason: "Дата экзамена уже прошла. Обновите цель."}, nil
	}

	plan, err := s.repo.GetActivePlan(ctx, s.db, userID)
	if errors.Is(err, ErrNotFound) {
		return PlanView{HasGoal: true, Empty: true, Reason: "План ещё не создан. Задайте цель заново."}, nil
	}
	if err != nil {
		return PlanView{}, err
	}

	plan, err = s.maybeReplan(ctx, userID, plan)
	if err != nil {
		return PlanView{}, err
	}

	weeks, items, err := s.loadPlanTree(ctx, plan.ID)
	if err != nil {
		return PlanView{}, err
	}
	year, err := s.resolveExamYear(ctx, userID, plan.ExamID)
	if err != nil {
		return PlanView{}, err
	}
	structure, err := s.loadStructure(ctx, plan.ExamID, year)
	if err != nil {
		return PlanView{}, err
	}
	topicTitles := make(map[uuid.UUID]string, len(structure.Topics))
	for _, topic := range structure.Topics {
		topicTitles[topic.ID] = topic.Title
	}
	kimNumbers := make(map[uuid.UUID]int, len(structure.Kims))
	for _, kim := range structure.Kims {
		kimNumbers[kim.ID] = kim.Number
	}

	itemsByWeek := make(map[uuid.UUID][]PlanItem, len(weeks))
	for _, item := range items {
		itemsByWeek[item.WeekID] = append(itemsByWeek[item.WeekID], item)
	}

	view := PlanView{HasGoal: true, Plan: plan, Weeks: make([]WeekView, 0, len(weeks))}
	now := s.clock.Now()
	currentWeek := WeekStart(now)
	fullPlan, err := s.canUseFeature(ctx, userID, plan.ExamID, billing.FeatureFullPlan)
	if err != nil {
		return PlanView{}, err
	}
	view.Limited = !fullPlan
	for _, week := range weeks {
		weekView := WeekView{Week: week, Items: make([]PlanItemView, 0, len(itemsByWeek[week.ID]))}
		if view.Limited && week.WeekStart.After(currentWeek) {
			weekView.Locked = true
			weekView.TotalLoad = weekLoad(itemsByWeek[week.ID], topicTitles, kimNumbers)
			view.Weeks = append(view.Weeks, weekView)
			continue
		}
		for _, item := range itemsByWeek[week.ID] {
			if !planItemContentExists(item, topicTitles, kimNumbers) {
				continue
			}
			entry := PlanItemView{Item: item, Done: item.Status == ItemDone}
			if item.TopicID != nil {
				entry.TopicTitle = topicTitles[*item.TopicID]
			}
			if item.KimNumberID != nil {
				entry.KimNumber = kimNumbers[*item.KimNumberID]
			}
			weekView.TotalLoad += item.TaskCount
			weekView.Items = append(weekView.Items, entry)
		}
		view.Weeks = append(view.Weeks, weekView)
	}
	view.Empty = len(view.Weeks) == 0

	return view, nil
}

// weekLoad считает нагрузку недели без раскрытия закрытых пунктов.
func weekLoad(items []PlanItem, topicTitles map[uuid.UUID]string, kimNumbers map[uuid.UUID]int) int {
	total := 0
	for _, item := range items {
		if !planItemContentExists(item, topicTitles, kimNumbers) {
			continue
		}
		total += item.TaskCount
	}

	return total
}

// Replan принудительно пересобирает план.
func (s *Service) Replan(ctx context.Context, userID uuid.UUID) (*Plan, error) {
	plan, err := s.repo.GetActivePlan(ctx, s.db, userID)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNoPlan
	}
	if err != nil {
		return nil, err
	}

	return s.replan(ctx, userID, plan, true)
}

// MarkItemDone отмечает пункт плана выполненным.
func (s *Service) MarkItemDone(ctx context.Context, userID, itemID uuid.UUID) error {
	return s.repo.MarkItemDone(ctx, s.db, itemID, userID)
}

func (s *Service) maybeReplan(ctx context.Context, userID uuid.UUID, plan *Plan) (*Plan, error) {
	if plan.LastReplannedAt != nil && s.clock.Now().Sub(*plan.LastReplannedAt) < replanInterval {
		return plan, nil
	}

	replanned, err := s.replan(ctx, userID, plan, false)
	if err != nil {
		return nil, err
	}

	return replanned, nil
}

func (s *Service) replan(ctx context.Context, userID uuid.UUID, plan *Plan, force bool) (*Plan, error) {
	now := s.clock.Now()
	if !force && plan.LastReplannedAt != nil && now.Sub(*plan.LastReplannedAt) < replanInterval {
		return plan, nil
	}

	year, err := s.resolveExamYear(ctx, userID, plan.ExamID)
	if err != nil {
		return nil, err
	}
	structure, err := s.loadStructure(ctx, plan.ExamID, year)
	if err != nil {
		return nil, err
	}
	topicMastery, _, err := s.loadMastery(ctx, s.db, userID)
	if err != nil {
		return nil, err
	}
	diagnosticDone, err := s.repo.HasCompletedDiagnostic(ctx, s.db, userID, plan.ExamID)
	if err != nil {
		return nil, err
	}

	oldWeeks, oldItems, err := s.loadPlanTree(ctx, plan.ID)
	if err != nil {
		return nil, err
	}

	priorities := BuildPriorities(structure.Topics, structure.Units, ComputeTopicWeights(structure.Topics, structure.Kims, structure.Links), topicMastery, now)
	theoryAvailable, err := s.topicsWithPublishedTheory(ctx, plan.ExamID)
	if err != nil {
		return nil, err
	}
	blueprints := BuildWeekBlueprints(now, plan.ExamDate, plan.WeeklyMinutes, priorities, diagnosticDone, theoryAvailable)

	newPlan, err := clonePlan(*plan, now)
	if err != nil {
		return nil, err
	}
	weeks, items, err := s.materializePlan(*newPlan, oldWeeks, oldItems, blueprints, structure)
	if err != nil {
		return nil, err
	}

	currentWeek := WeekStart(now)
	if planSignature(oldWeeks, oldItems, currentWeek) == planSignature(weeks, items, currentWeek) {
		if err := s.repo.UpdatePlanLastReplanned(ctx, s.db, plan.ID, now); err != nil {
			return nil, err
		}
		plan.LastReplannedAt = &now
		plan.UpdatedAt = now

		return plan, nil
	}

	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		if err := s.repo.SupersedeActivePlans(ctx, q, userID, now); err != nil {
			return err
		}
		if err := s.repo.CreatePlan(ctx, q, newPlan); err != nil {
			return err
		}
		if err := s.repo.CreateWeeks(ctx, q, weeks); err != nil {
			return err
		}

		return s.repo.CreateItems(ctx, q, items)
	}); err != nil {
		return nil, err
	}

	return newPlan, nil
}

func (s *Service) resolveExam(ctx context.Context, userID uuid.UUID, examCode string) (*content.Exam, error) {
	code := strings.TrimSpace(examCode)
	var (
		exam *content.Exam
		err  error
	)
	if code != "" {
		exam, err = s.content.GetExamByCode(ctx, code)
	} else {
		goal, goalErr := s.goals.GetCurrentGoal(ctx, userID)
		if goalErr != nil {
			return nil, ErrNoGoal
		}
		exam, err = s.content.GetExam(ctx, goal.ExamID)
	}
	if err != nil || exam.Status != content.StatusPublished {
		return nil, ErrExamUnavailable
	}

	return exam, nil
}

func (s *Service) resolveExamYear(ctx context.Context, userID, examID uuid.UUID) (*content.ExamYear, error) {
	goal, err := s.goals.GetCurrentGoal(ctx, userID)
	if err != nil && !errors.Is(err, profile.ErrNotFound) {
		return nil, err
	}
	if err == nil && goal != nil && goal.ExamID == examID {
		year, yearErr := s.content.GetExamYearByYear(ctx, examID, goal.ExamDate.Year())
		if yearErr == nil && year.Status == content.StatusPublished {
			return year, nil
		}
		if yearErr != nil && !errors.Is(yearErr, content.ErrNotFound) {
			return nil, yearErr
		}
	}

	year, err := s.content.GetLatestPublishedExamYear(ctx, examID)
	if err != nil {
		return nil, ErrInsufficientContent
	}

	return year, nil
}

func (s *Service) sessionExamYear(ctx context.Context, session *Session) (*content.ExamYear, error) {
	if session.ExamYearID != nil {
		year, err := s.content.GetExamYear(ctx, *session.ExamYearID)
		if err != nil {
			return nil, ErrInsufficientContent
		}

		return year, nil
	}

	year, err := s.content.GetLatestPublishedExamYear(ctx, session.ExamID)
	if err != nil {
		return nil, ErrInsufficientContent
	}

	return year, nil
}

func (s *Service) buildSample(ctx context.Context, examID uuid.UUID, year *content.ExamYear) ([]content.Task, int, error) {
	yearID := year.ID
	numbers, err := s.content.ListKimNumbers(ctx, content.KimNumberFilter{ExamYearID: &yearID, Limit: contentPageLimit})
	if err != nil {
		return nil, 0, err
	}
	shortNumbers := make([]content.KimNumber, 0, len(numbers))
	for _, kim := range numbers {
		if kim.AnswerType == content.AnswerTypeShort {
			shortNumbers = append(shortNumbers, kim)
		}
	}
	if len(shortNumbers) == 0 {
		return nil, 0, ErrNoShortNumbers
	}
	tasks, err := s.listAllPublicTasks(ctx, yearID)
	if err != nil {
		return nil, 0, err
	}

	return BuildDiagnosticSample(shortNumbers, tasks)
}

func (s *Service) listAllPublicTasks(ctx context.Context, examYearID uuid.UUID) ([]content.Task, error) {
	var tasks []content.Task
	cursor := uuid.Nil
	for {
		page, err := s.content.ListPublicTasks(ctx, content.TaskFilter{
			Cursor:               cursor,
			ExamYearID:           &examYearID,
			Kinds:                diagnosticKinds(),
			ExcludePublishedMock: true,
			Limit:                contentPageLimit,
		})
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, page...)
		if len(page) < contentPageLimit {
			return tasks, nil
		}
		cursor = page[len(page)-1].ID
	}
}

// unitKinds возвращает проверяемые типы для учебных единиц: любой тип,
// для которого зарегистрирована стратегия, включая развёрнутый ответ.
func unitKinds() []string {
	return grading.ReviewableKinds()
}

// practiceKinds возвращает типы, допустимые в тематической практике.
func practiceKinds() []string {
	return grading.ReviewableKinds()
}

// diagnosticKinds возвращает типы с мгновенной автопроверкой для диагностики.
func diagnosticKinds() []string {
	return grading.CheckableKinds()
}

func (s *Service) loadStructure(ctx context.Context, examID uuid.UUID, year *content.ExamYear) (*examStructure, error) {
	exam, err := s.content.GetExam(ctx, examID)
	if err != nil {
		return nil, ErrExamUnavailable
	}
	topics, err := s.listAllTopics(ctx, examID)
	if err != nil {
		return nil, err
	}
	yearID := year.ID
	kims, err := s.content.ListKimNumbers(ctx, content.KimNumberFilter{ExamYearID: &yearID, Limit: contentPageLimit})
	if err != nil {
		return nil, err
	}
	links, err := s.content.ListKimTopicsByExamYear(ctx, yearID)
	if err != nil {
		return nil, err
	}
	unitIDs, err := s.content.ListLearningUnits(ctx, yearID, unitKinds())
	if err != nil {
		return nil, err
	}
	units := make(map[uuid.UUID]bool, len(unitIDs))
	for _, unitID := range unitIDs {
		units[unitID] = true
	}

	return &examStructure{Exam: *exam, Year: *year, Topics: topics, Units: units, Kims: kims, Links: links}, nil
}

// listAllTopics читает дерево тем трека по курсору, чтобы ограничение одной
// страницы не обрезало список учебных единиц.
func (s *Service) listAllTopics(ctx context.Context, examID uuid.UUID) ([]content.Topic, error) {
	var (
		result []content.Topic
		cursor uuid.UUID
	)
	for {
		page, err := s.content.ListTopics(ctx, content.TopicFilter{ExamID: &examID, Cursor: cursor, Limit: contentPageLimit})
		if err != nil {
			return nil, err
		}
		result = append(result, page...)
		if len(page) < contentPageLimit {
			return result, nil
		}
		cursor = page[len(page)-1].ID
	}
}

func (s *Service) loadMastery(ctx context.Context, q db.Querier, userID uuid.UUID) (map[uuid.UUID]TopicMastery, map[uuid.UUID]KimMastery, error) {
	topicList, err := s.repo.ListTopicMastery(ctx, q, userID)
	if err != nil {
		return nil, nil, err
	}
	kimList, err := s.repo.ListKimMastery(ctx, q, userID)
	if err != nil {
		return nil, nil, err
	}

	topics := make(map[uuid.UUID]TopicMastery, len(topicList))
	for _, item := range topicList {
		topics[item.TopicID] = item
	}
	kims := make(map[uuid.UUID]KimMastery, len(kimList))
	for _, item := range kimList {
		kims[item.KimNumberID] = item
	}

	return topics, kims, nil
}

func (s *Service) loadPlanTree(ctx context.Context, planID uuid.UUID) ([]Week, []PlanItem, error) {
	weeks, err := s.repo.ListWeeks(ctx, s.db, planID)
	if err != nil {
		return nil, nil, err
	}
	items, err := s.repo.ListItemsByPlan(ctx, s.db, planID)
	if err != nil {
		return nil, nil, err
	}

	return weeks, items, nil
}

func planItemContentExists(item PlanItem, topicTitles map[uuid.UUID]string, kimNumbers map[uuid.UUID]int) bool {
	if item.TopicID != nil {
		if _, ok := topicTitles[*item.TopicID]; !ok {
			return false
		}
	}
	if item.KimNumberID != nil {
		if _, ok := kimNumbers[*item.KimNumberID]; !ok {
			return false
		}
	}

	return true
}

func filterExistingPlanItems(items []PlanItem, structure *examStructure) []PlanItem {
	topics := make(map[uuid.UUID]struct{}, len(structure.Topics))
	for _, topic := range structure.Topics {
		topics[topic.ID] = struct{}{}
	}
	kims := make(map[uuid.UUID]struct{}, len(structure.Kims))
	for _, kim := range structure.Kims {
		kims[kim.ID] = struct{}{}
	}

	result := make([]PlanItem, 0, len(items))
	for _, item := range items {
		if item.TopicID != nil {
			if _, ok := topics[*item.TopicID]; !ok {
				continue
			}
			if !structure.Units[*item.TopicID] {
				continue
			}
		}
		if item.KimNumberID != nil {
			if _, ok := kims[*item.KimNumberID]; !ok {
				continue
			}
		}
		result = append(result, item)
	}

	return result
}

// historicalPlanItems возвращает прошедшие выполненные пункты на узлах,
// которые перестали быть учебными единицами, но продолжают существовать.
func historicalPlanItems(items []PlanItem, structure *examStructure, startByWeek map[uuid.UUID]time.Time, currentWeek time.Time) []PlanItem {
	topics := make(map[uuid.UUID]struct{}, len(structure.Topics))
	for _, topic := range structure.Topics {
		topics[topic.ID] = struct{}{}
	}

	var result []PlanItem
	for _, item := range items {
		if item.Status != ItemDone || item.TopicID == nil || structure.Units[*item.TopicID] {
			continue
		}
		if _, ok := topics[*item.TopicID]; !ok {
			continue
		}
		start, ok := startByWeek[item.WeekID]
		if !ok || !start.Before(currentWeek) {
			continue
		}
		result = append(result, item)
	}

	return result
}

func (s *Service) materializePlan(plan Plan, oldWeeks []Week, oldItems []PlanItem, blueprints []WeekBlueprint, structure *examStructure) ([]Week, []PlanItem, error) {
	currentWeek := WeekStart(plan.CreatedAt)
	startByWeek := make(map[uuid.UUID]time.Time, len(oldWeeks))
	for _, week := range oldWeeks {
		startByWeek[week.ID] = week.WeekStart
	}
	// Прошедшие выполненные пункты на узле, переставшем быть учебной единицей,
	// сохраняются в истории: их нельзя терять при пересчёте.
	historical := historicalPlanItems(oldItems, structure, startByWeek, currentWeek)
	oldItems = filterExistingPlanItems(oldItems, structure)
	oldItems = append(oldItems, historical...)
	doneByStart := make(map[time.Time][]PlanItem)
	for _, item := range oldItems {
		start, ok := startByWeek[item.WeekID]
		if !ok || item.Status != ItemDone || start.Before(currentWeek) {
			continue
		}
		doneByStart[start] = append(doneByStart[start], item)
	}

	var weeks []Week
	var items []PlanItem
	for _, week := range oldWeeks {
		if !week.WeekStart.Before(currentWeek) {
			continue
		}
		id, err := newID()
		if err != nil {
			return nil, nil, err
		}
		copied := Week{ID: id, PlanID: plan.ID, WeekStart: week.WeekStart, Phase: week.Phase, Goals: week.Goals}
		weeks = append(weeks, copied)
		for _, item := range oldItems {
			if item.WeekID != week.ID {
				continue
			}
			copiedItem, err := copyItem(item, copied.ID)
			if err != nil {
				return nil, nil, err
			}
			items = append(items, copiedItem)
		}
	}

	for _, blueprint := range blueprints {
		id, err := newID()
		if err != nil {
			return nil, nil, err
		}
		goals, err := json.Marshal(map[string]string{"phase": string(blueprint.Phase)})
		if err != nil {
			return nil, nil, err
		}
		week := Week{ID: id, PlanID: plan.ID, WeekStart: blueprint.WeekStart, Phase: blueprint.Phase, Goals: goals}
		weeks = append(weeks, week)

		occupied := make(map[int]struct{})
		for _, item := range doneByStart[blueprint.WeekStart] {
			copiedItem, err := copyItem(item, week.ID)
			if err != nil {
				return nil, nil, err
			}
			items = append(items, copiedItem)
			occupied[item.DayOfWeek] = struct{}{}
		}
		for _, entry := range blueprint.Items {
			if _, ok := occupied[entry.DayOfWeek]; ok {
				continue
			}
			itemID, err := newID()
			if err != nil {
				return nil, nil, err
			}
			items = append(items, PlanItem{
				ID:          itemID,
				WeekID:      week.ID,
				DayOfWeek:   entry.DayOfWeek,
				Kind:        entry.Kind,
				TopicID:     entry.TopicID,
				KimNumberID: entry.KimNumberID,
				TaskCount:   entry.TaskCount,
				Status:      ItemPending,
			})
		}
	}

	return weeks, items, nil
}

func (s *Service) nextItemHref(ctx context.Context, sessionID uuid.UUID, kind string, position int) string {
	base := sessionPath(kind)
	items, err := s.repo.ListSessionItems(ctx, s.db, sessionID)
	if err != nil {
		return fmt.Sprintf("%s/%s", base, sessionID)
	}
	for _, item := range items {
		if item.Position > position && item.Status != SessionItemAnswered {
			return fmt.Sprintf("%s/%s?item=%s", base, sessionID, item.ID)
		}
	}

	return fmt.Sprintf("%s/%s", base, sessionID)
}

func sessionPath(kind string) string {
	switch kind {
	case SessionKindPractice:
		return "/app/practice"
	case SessionKindReview:
		return "/app/review"
	default:
		return "/app/diagnostics"
	}
}

func buildResult(sessionID uuid.UUID, items []SessionItem, answers map[uuid.UUID]Answer) (*SessionResult, json.RawMessage) {
	payload := breakdownPayload{}
	topicTotals := make(map[uuid.UUID]*topicEntry)
	kimTotals := make(map[uuid.UUID]*kimEntry)

	var primary, maxScore float64
	for _, item := range items {
		var snapshot TaskSnapshot
		_ = json.Unmarshal(item.TaskSnapshot, &snapshot)
		answer, answered := answers[item.ID]
		var correct *bool
		awarded := 0.0
		raw := ""
		status := AnswerSubmitted
		reason := "нет ответа"
		if answered {
			status = answer.Status
			raw = answer.RawAnswer
			switch answer.Status {
			case AnswerPending:
				reason = "ожидает проверки"
			case AnswerInReview:
				reason = "проверяется методистом"
			case AnswerLocked:
				reason = "часть 2 не оценена: нужна подписка"
				payload.Locked++
			case AnswerChecked, AnswerAIChecked, AnswerReviewed:
				awarded = answer.AwardedPoints
				value := answerCorrect(answer)
				correct = &value
				reason = reasonLabel(value)
			default:
				reason = "не проверено"
			}
		}
		primary += awarded
		if status != AnswerLocked {
			maxScore += item.MaxPoints
		}

		entry := breakdownEntry{
			Position:      item.Position,
			TaskID:        item.TaskID,
			SessionItemID: item.ID,
			KimNumberID:   snapshot.KimNumberID,
			TopicID:       snapshot.TopicID,
			Correct:       correct,
			Awarded:       awarded,
			MaxPoints:     item.MaxPoints,
			Status:        status,
			Reason:        reason,
			RawAnswer:     raw,
		}
		if answered {
			entry.AnswerID = answer.ID
			entry.Criteria = answer.Criteria
			entry.Comment = answer.ReviewComment
			entry.Recommendations = answer.Recommendations
			entry.CheckedAt = answer.CheckedAt
			entry.ReviewedAt = answer.ReviewedAt
		}
		payload.Items = append(payload.Items, entry)

		kimTotal := kimTotals[snapshot.KimNumberID]
		if kimTotal == nil {
			kimTotal = &kimEntry{KimNumberID: snapshot.KimNumberID}
			kimTotals[snapshot.KimNumberID] = kimTotal
		}
		kimTotal.Total++
		if correct != nil && *correct {
			kimTotal.Correct++
		}

		if snapshot.TopicID != nil {
			topicTotal := topicTotals[*snapshot.TopicID]
			if topicTotal == nil {
				topicTotal = &topicEntry{TopicID: *snapshot.TopicID}
				topicTotals[*snapshot.TopicID] = topicTotal
			}
			topicTotal.Total++
			if correct != nil && *correct {
				topicTotal.Correct++
			}
		}
	}

	for _, entry := range topicTotals {
		payload.Topics = append(payload.Topics, *entry)
	}
	sort.Slice(payload.Topics, func(i, j int) bool { return payload.Topics[i].TopicID.String() < payload.Topics[j].TopicID.String() })
	for _, entry := range kimTotals {
		payload.Kims = append(payload.Kims, *entry)
	}
	sort.Slice(payload.Kims, func(i, j int) bool {
		return payload.Kims[i].KimNumberID.String() < payload.Kims[j].KimNumberID.String()
	})

	breakdown, _ := json.Marshal(payload)
	result := &SessionResult{
		SessionID:    sessionID,
		PrimaryScore: primary,
		MaxScore:     maxScore,
		Status:       ResultFinal,
		Breakdown:    breakdown,
	}

	return result, breakdown
}

// hasPendingExtendedAnswers сообщает, есть ли развёрнутые ответы, ожидающие
// проверки. Пропущенные развёрнутые задания без ответа не считаются ожидающими.
func hasPendingExtendedAnswers(items []SessionItem, answers map[uuid.UUID]Answer) bool {
	for _, item := range items {
		var snapshot TaskSnapshot
		if err := json.Unmarshal(item.TaskSnapshot, &snapshot); err != nil {
			continue
		}
		if !grading.RequiresReview(snapshotDifficultyKind(snapshot.AnswerSpec)) {
			continue
		}
		answer, ok := answers[item.ID]
		if ok && (answer.Status == AnswerPending || answer.Status == AnswerInReview) {
			return true
		}
	}

	return false
}

// hasLockedExtendedAnswers сообщает, что часть 2 не оценена из-за отсутствия права.
func hasLockedExtendedAnswers(items []SessionItem, answers map[uuid.UUID]Answer) bool {
	for _, item := range items {
		answer, ok := answers[item.ID]
		if ok && answer.Status == AnswerLocked {
			return true
		}
	}

	return false
}

// applyMastery пересчитывает освоение только для ответов, перешедших из
// неитогового статуса в итоговый. Возвращает затронутые темы и номера КИМ.
func applyMastery(
	userID uuid.UUID,
	topicMastery map[uuid.UUID]TopicMastery,
	kimMastery map[uuid.UUID]KimMastery,
	items []SessionItem,
	answers map[uuid.UUID]Answer,
	previous map[uuid.UUID]AnswerStatus,
	now time.Time,
) ([]uuid.UUID, []uuid.UUID) {
	touchedTopics := make(map[uuid.UUID]struct{})
	touchedKims := make(map[uuid.UUID]struct{})

	for _, item := range items {
		answer, ok := answers[item.ID]
		if !ok || !isFinalAnswerStatus(answer.Status) || isFinalAnswerStatus(previous[item.ID]) {
			continue
		}
		if answer.IsCorrect == nil {
			continue
		}
		var snapshot TaskSnapshot
		if err := json.Unmarshal(item.TaskSnapshot, &snapshot); err != nil {
			continue
		}
		correct := *answer.IsCorrect

		if snapshot.TopicID != nil {
			record := topicMastery[*snapshot.TopicID]
			record.UserID = userID
			record.TopicID = *snapshot.TopicID
			if record.IntervalDays == 0 {
				record.IntervalDays = defaultIntervalDays
			}
			if record.Ease == 0 {
				record.Ease = defaultEase
			}
			record.Mastery = NextMastery(record.Mastery, correct, snapshot.Difficulty)
			record.Attempts++
			if correct {
				record.Correct++
			}
			record.LastPracticedAt = &now
			topicMastery[*snapshot.TopicID] = record
			touchedTopics[*snapshot.TopicID] = struct{}{}
		}

		record := kimMastery[snapshot.KimNumberID]
		record.UserID = userID
		record.KimNumberID = snapshot.KimNumberID
		record.Mastery = NextMastery(record.Mastery, correct, snapshot.Difficulty)
		record.Attempts++
		if correct {
			record.Correct++
		}
		record.LastPracticedAt = &now
		kimMastery[snapshot.KimNumberID] = record
		touchedKims[snapshot.KimNumberID] = struct{}{}
	}

	return keys(touchedTopics), keys(touchedKims)
}

func clonePlan(plan Plan, now time.Time) (*Plan, error) {
	cloned := plan
	cloned.Status = PlanActive
	cloned.Version = plan.Version + 1
	cloned.LastReplannedAt = &now
	cloned.CreatedAt = now
	cloned.UpdatedAt = now
	id, err := newID()
	if err != nil {
		return nil, err
	}
	cloned.ID = id

	return &cloned, nil
}

func copyItem(item PlanItem, weekID uuid.UUID) (PlanItem, error) {
	id, err := newID()
	if err != nil {
		return PlanItem{}, err
	}
	copied := item
	copied.ID = id
	copied.WeekID = weekID

	return copied, nil
}

func buildTaskSnapshot(task content.Task, kim content.KimNumber, attachments []content.TaskAttachment, options []content.TaskOption, rubric *content.Rubric) TaskSnapshot {
	criteria := rubricSnapshots(rubric)
	kind := snapshotDifficultyKind(task.AnswerSpec)

	return TaskSnapshot{
		TaskID:              task.ID,
		Version:             task.Version,
		StatementMD:         task.StatementMD,
		AnswerSpec:          task.AnswerSpec,
		AnswerDisplay:       task.AnswerDisplay,
		Difficulty:          string(task.Difficulty),
		KimNumberID:         task.KimNumberID,
		TopicID:             task.TopicID,
		MaxPoints:           float64(kim.MaxPrimaryScore),
		ReferenceSolutionMD: task.ReferenceSolutionMD,
		Rubric:              criteria,
		AutoCheckable:       kind == string(content.AnswerTypeExtended) && strings.TrimSpace(task.ReferenceSolutionMD) != "" && len(criteria) > 0,
		Attachments:         attachmentSnapshots(attachments),
		Options:             optionSnapshots(options),
	}
}

func rubricSnapshots(rubric *content.Rubric) []RubricCriterionSnapshot {
	if rubric == nil {
		return nil
	}
	result := make([]RubricCriterionSnapshot, 0, len(rubric.Criteria))
	for _, criterion := range rubric.Criteria {
		result = append(result, RubricCriterionSnapshot{
			Code: criterion.Code, Description: criterion.Description, MaxPoints: float64(criterion.MaxPoints),
		})
	}

	return result
}

func optionSnapshots(options []content.TaskOption) []OptionSnapshot {
	result := make([]OptionSnapshot, 0, len(options))
	for _, option := range options {
		result = append(result, OptionSnapshot{ID: option.ID, Position: option.Position, ContentMD: option.ContentMD})
	}

	return result
}

func evaluateAnswer(snapshot TaskSnapshot, raw string) (grading.Result, float64, error) {
	checked, err := grading.Check(snapshot.AnswerSpec, raw)
	if err != nil {
		return grading.Result{}, 0, invalid("answer", "Не удалось проверить ответ. Проверьте формат.")
	}
	awarded := 0.0
	if checked.Correct {
		awarded = snapshot.MaxPoints
	}

	return checked, awarded, nil
}

func attachmentSnapshots(attachments []content.TaskAttachment) []AttachmentSnapshot {
	result := make([]AttachmentSnapshot, 0, len(attachments))
	for _, attachment := range attachments {
		result = append(result, AttachmentSnapshot{Kind: attachment.Kind, URL: attachment.URL, Alt: attachment.Alt})
	}

	return result
}

func planSignature(weeks []Week, items []PlanItem, currentWeek time.Time) string {
	startByWeek := make(map[uuid.UUID]time.Time, len(weeks))
	phaseByWeek := make(map[uuid.UUID]Phase, len(weeks))
	for _, week := range weeks {
		startByWeek[week.ID] = week.WeekStart
		phaseByWeek[week.ID] = week.Phase
	}

	var parts []string
	for _, item := range items {
		start, ok := startByWeek[item.WeekID]
		if !ok || start.Before(currentWeek) {
			continue
		}
		topic := ""
		if item.TopicID != nil {
			topic = item.TopicID.String()
		}
		kim := ""
		if item.KimNumberID != nil {
			kim = item.KimNumberID.String()
		}
		parts = append(parts, fmt.Sprintf("%s|%s|%d|%s|%s|%s|%d|%s",
			start.Format(dateLayout), phaseByWeek[item.WeekID], item.DayOfWeek, item.Kind, topic, kim, item.TaskCount, item.Status))
	}
	sort.Strings(parts)

	return strings.Join(parts, ";")
}

func nextStep(plan *Plan, weeks []Week, items []PlanItem) (string, string) {
	if plan == nil {
		return "Задайте цель.", "/app/goal"
	}
	weekStart := make(map[uuid.UUID]time.Time, len(weeks))
	weekPhase := make(map[uuid.UUID]Phase, len(weeks))
	for _, week := range weeks {
		weekStart[week.ID] = week.WeekStart
		weekPhase[week.ID] = week.Phase
	}

	sort.SliceStable(items, func(i, j int) bool {
		leftStart := weekStart[items[i].WeekID]
		rightStart := weekStart[items[j].WeekID]
		if !leftStart.Equal(rightStart) {
			return leftStart.Before(rightStart)
		}

		return items[i].DayOfWeek < items[j].DayOfWeek
	})

	for _, item := range items {
		if item.Status == ItemDone {
			continue
		}
		switch item.Kind {
		case KindDiagnostic:
			return "Пройдите диагностику, чтобы построить карту пробелов.", "/app/diagnostics"
		case KindReview:
			return "Повторите темы с наибольшим приоритетом.", "/app/review"
		case KindPractice:
			return "Практика по темам из плана.", "/app/practice?plan=" + item.ID.String()
		case KindTheory:
			if item.TopicID != nil {
				return "Изучите теорию и закрепите материал.",
					"/app/theory/" + item.TopicID.String() + "?plan=" + item.ID.String()
			}

			return "Изучите теорию и закрепите материал.", "/app/theory"
		default:
			phase := weekPhase[item.WeekID]
			if phase == PhasePractice {
				return "Практика по темам из плана.", "/app/practice"
			}

			return "Изучите теорию и закрепите материал.", "/app/plan"
		}
	}

	return "Все пункты плана выполнены. Поддерживайте форму практикой.", "/app/gaps"
}

func doneCount(items []PlanItem) (int, int) {
	done := 0
	for _, item := range items {
		if item.Status == ItemDone {
			done++
		}
	}

	return done, len(items)
}

func answerCorrect(answer Answer) bool {
	return answer.IsCorrect != nil && *answer.IsCorrect
}

func reasonLabel(correct bool) string {
	if correct {
		return "совпало"
	}

	return "не совпало"
}

func snapshotDifficultyKind(spec json.RawMessage) string {
	var payload struct {
		Kind string `json:"kind"`
	}
	_ = json.Unmarshal(spec, &payload)

	return payload.Kind
}

func keys[V any](items map[uuid.UUID]V) []uuid.UUID {
	result := make([]uuid.UUID, 0, len(items))
	for key := range items {
		result = append(result, key)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].String() < result[j].String() })

	return result
}

func newID() (uuid.UUID, error) {
	id, err := ids.New()
	if err != nil {
		return uuid.Nil, fmt.Errorf("сгенерировать идентификатор: %w", err)
	}

	return id, nil
}
