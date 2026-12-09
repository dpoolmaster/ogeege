package progress

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/content"
	"oge-ege/internal/learning"
	"oge-ege/internal/notify"
	"oge-ege/internal/profile"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

type weeklyRepo struct {
	Repository
	existing   []DailyStat
	inserted   map[string]bool
	forecasts  map[string]*ScoreForecast
	candidates []uuid.UUID
}

func (r *weeklyRepo) ListDailyStats(context.Context, db.Querier, uuid.UUID, uuid.UUID) ([]DailyStat, error) {
	return r.existing, nil
}

func (r *weeklyRepo) ReplaceDailyStats(_ context.Context, _ db.Querier, _ uuid.UUID, _ uuid.UUID, stats []DailyStat) error {
	r.existing = stats

	return nil
}

func (r *weeklyRepo) InsertWeeklyReport(_ context.Context, _ db.Querier, report *WeeklyReport) (bool, error) {
	if r.inserted == nil {
		r.inserted = map[string]bool{}
	}
	key := report.UserID.String() + ":" + report.WeekStart.Format("2006-01-02")
	if r.inserted[key] {
		return false, nil
	}
	r.inserted[key] = true

	return true, nil
}

func (r *weeklyRepo) ListWeeklyReportCandidates(context.Context, db.Querier, time.Time, time.Time) ([]uuid.UUID, error) {
	if len(r.inserted) == 0 && r.candidates == nil {
		return nil, nil
	}

	return r.candidates, nil
}

func (r *weeklyRepo) UpsertForecast(_ context.Context, _ db.Querier, forecast *ScoreForecast) error {
	if r.forecasts == nil {
		r.forecasts = map[string]*ScoreForecast{}
	}
	r.forecasts[forecast.UserID.String()] = forecast

	return nil
}

type weeklyLearning struct {
	snapshot learning.ProgressSnapshot
}

func (w weeklyLearning) ProgressSnapshot(context.Context, uuid.UUID, uuid.UUID) (learning.ProgressSnapshot, error) {
	return w.snapshot, nil
}

type weeklyContent struct {
	ContentProvider
	year   content.ExamYear
	exam   content.Exam
	kims   []content.KimNumber
	scales []content.ScoreScale
}

func (w weeklyContent) GetExam(context.Context, uuid.UUID) (*content.Exam, error) {
	return &w.exam, nil
}
func (w weeklyContent) GetExamYear(context.Context, uuid.UUID) (*content.ExamYear, error) {
	return &w.year, nil
}
func (w weeklyContent) GetExamYearByYear(context.Context, uuid.UUID, int) (*content.ExamYear, error) {
	return &w.year, nil
}
func (w weeklyContent) GetLatestPublishedExamYear(context.Context, uuid.UUID) (*content.ExamYear, error) {
	return &w.year, nil
}
func (w weeklyContent) ListKimNumbers(context.Context, content.KimNumberFilter) ([]content.KimNumber, error) {
	return w.kims, nil
}
func (w weeklyContent) ListScoreScales(context.Context, uuid.UUID) ([]content.ScoreScale, error) {
	return w.scales, nil
}

type weeklySettings struct {
	settings profile.Settings
	goal     profile.StudyGoal
	record   profile.Profile
}

func (w weeklySettings) GetSettings(context.Context, uuid.UUID) (*profile.Settings, error) {
	return &w.settings, nil
}
func (w weeklySettings) GetCurrentGoal(context.Context, uuid.UUID) (*profile.StudyGoal, error) {
	return &w.goal, nil
}
func (w weeklySettings) GetProfile(context.Context, uuid.UUID) (*profile.Profile, error) {
	return &w.record, nil
}

type weeklyAccount struct {
	user auth.User
}

func (w weeklyAccount) GetUser(context.Context, uuid.UUID) (*auth.User, error) {
	return &w.user, nil
}

type capturedNotifier struct {
	messages []notify.Message
	inApp    []notify.InAppMessage
}

func (n *capturedNotifier) Enqueue(_ context.Context, _ db.Querier, msg notify.Message) error {
	n.messages = append(n.messages, msg)

	return nil
}

func (n *capturedNotifier) EnqueueInApp(_ context.Context, _ db.Querier, msg notify.InAppMessage) error {
	n.inApp = append(n.inApp, msg)

	return nil
}

func weeklyFixture() (*Service, *weeklyRepo, *capturedNotifier, uuid.UUID) {
	examYearID := uuid.New()
	examID := uuid.New()
	kimID := uuid.New()
	userID := uuid.New()
	sessionID := uuid.New()
	finished := time.Now().UTC()
	correct := true

	repo := &weeklyRepo{}
	notifier := &capturedNotifier{}
	settings := weeklySettings{
		settings: profile.Settings{UserID: userID, EmailNotifications: true, WeeklyReport: true},
		goal:     profile.StudyGoal{UserID: userID, ExamID: examID, ExamDate: finished.AddDate(0, 6, 0)},
		record:   profile.Profile{UserID: userID, Timezone: "UTC"},
	}
	contentProvider := weeklyContent{
		year:   content.ExamYear{ID: examYearID, ExamID: examID, Status: content.StatusPublished},
		exam:   content.Exam{ID: examID, Title: "Трек", Subject: "math"},
		kims:   []content.KimNumber{{ID: kimID, Number: 1, MaxPrimaryScore: 1}},
		scales: []content.ScoreScale{{PrimaryScore: 0, TestScore: 0}, {PrimaryScore: 1, TestScore: 5}},
	}
	snapshot := learning.ProgressSnapshot{
		Sessions: []learning.SessionSnapshot{{
			SessionID: sessionID, Status: learning.SessionCompleted,
			StartedAt: finished.Add(-20 * time.Minute), FinishedAt: &finished,
		}},
		Items: []learning.ItemSnapshot{{SessionID: sessionID, IsCorrect: &correct}},
	}
	service := &Service{
		repo: repo, db: nil, tx: statsTx{}, clock: clock.New(),
		learning: weeklyLearning{snapshot: snapshot},
		content:  contentProvider,
		settings: settings,
		account:  weeklyAccount{user: auth.User{ID: userID, Email: "student@example.ru"}},
		notifier: notifier,
		baseURL:  "https://example.test",
		logger:   progressTestLogger(),
	}

	return service, repo, notifier, userID
}

func TestProcessWeeklyReportsCatchUpWithoutDuplicates(t *testing.T) {
	service, repo, notifier, userID := weeklyFixture()
	repo.candidates = []uuid.UUID{userID}
	// Данные прошлой недели: догон должен сформировать отчёт за неё.
	finished := startOfWeek(time.Now().UTC()).AddDate(0, 0, -7).Add(12 * time.Hour)
	correct := true
	service.learning = weeklyLearning{snapshot: snapshotAt(uuid.New(), finished, &correct)}

	processed, err := service.ProcessWeeklyReports(context.Background())
	if err != nil {
		t.Fatalf("первый запуск: %v", err)
	}
	if processed == 0 {
		t.Fatal("догон прошедших недель не сформировал отчёты")
	}
	first := len(notifier.messages)
	if first != processed {
		t.Fatalf("писем = %d, отчётов = %d", first, processed)
	}

	second, err := service.ProcessWeeklyReports(context.Background())
	if err != nil {
		t.Fatalf("второй запуск: %v", err)
	}
	if second != 0 {
		t.Fatalf("повторный запуск создал %d отчётов", second)
	}
	if len(notifier.messages) != first {
		t.Fatalf("повторный запуск создал дубли: %d → %d", first, len(notifier.messages))
	}
}

func TestBuildWeeklyReportIdempotent(t *testing.T) {
	service, _, notifier, userID := weeklyFixture()
	weekStart := startOfWeek(time.Now().UTC())

	if _, err := service.BuildWeeklyReport(context.Background(), userID, weekStart); err != nil {
		t.Fatalf("первый отчёт: %v", err)
	}
	first := len(notifier.messages)
	if first != 1 {
		t.Fatalf("писем = %d, ожидалось одно", first)
	}
	if _, err := service.BuildWeeklyReport(context.Background(), userID, weekStart); err != nil {
		t.Fatalf("второй отчёт: %v", err)
	}
	if len(notifier.messages) != first {
		t.Fatalf("повторный запуск создал второе письмо: %d → %d", first, len(notifier.messages))
	}
}

func TestBuildWeeklyReportUsesTemplateWithoutAnswers(t *testing.T) {
	service, _, notifier, userID := weeklyFixture()
	if _, err := service.BuildWeeklyReport(context.Background(), userID, startOfWeek(time.Now().UTC())); err != nil {
		t.Fatalf("отчёт: %v", err)
	}
	if len(notifier.messages) != 1 {
		t.Fatalf("писем = %d", len(notifier.messages))
	}
	msg := notifier.messages[0]
	if msg.Template != notify.TemplateCodeWeeklyReport {
		t.Fatalf("шаблон = %q, ожидался %q", msg.Template, notify.TemplateCodeWeeklyReport)
	}
	for key, value := range msg.Payload {
		text := strings.ToLower(key + " " + strings.TrimSpace(toString(value)))
		for _, forbidden := range []string{"answer", "statement", "rubric", "reference"} {
			if strings.Contains(text, forbidden) {
				t.Fatalf("письмо содержит запрещённое поле %q: %s", forbidden, text)
			}
		}
	}
}

func TestBuildWeeklyReportDisabledEmails(t *testing.T) {
	service, _, notifier, userID := weeklyFixture()
	service.settings = weeklySettings{
		settings: profile.Settings{UserID: userID, EmailNotifications: true, WeeklyReport: false},
		goal:     profile.StudyGoal{UserID: userID, ExamID: uuid.New(), ExamDate: time.Now().UTC().AddDate(0, 6, 0)},
		record:   profile.Profile{UserID: userID, Timezone: "UTC"},
	}
	// Подменяем провайдеры согласованно с отключённой настройкой.
	examYearID := uuid.New()
	examID := service.settings.(weeklySettings).goal.ExamID
	service.content = weeklyContent{
		year: content.ExamYear{ID: examYearID, ExamID: examID, Status: content.StatusPublished},
		exam: content.Exam{ID: examID, Title: "Трек", Subject: "math"},
	}
	if _, err := service.BuildWeeklyReport(context.Background(), userID, startOfWeek(time.Now().UTC())); err != nil {
		t.Fatalf("отчёт: %v", err)
	}
	if len(notifier.messages) != 0 {
		t.Fatalf("при отключённых письмах отправлено %d писем", len(notifier.messages))
	}
	if len(notifier.inApp) != 1 {
		t.Fatalf("in-app при отключённых письмах = %d, ожидалось одно", len(notifier.inApp))
	}
}

func TestBuildWeeklyReportInAppIndependentOfEmail(t *testing.T) {
	service, _, notifier, userID := weeklyFixture()
	service.settings = weeklySettings{
		settings: profile.Settings{UserID: userID, EmailNotifications: false, WeeklyReport: true},
		goal:     profile.StudyGoal{UserID: userID, ExamID: uuid.New(), ExamDate: time.Now().UTC().AddDate(0, 6, 0)},
		record:   profile.Profile{UserID: userID, Timezone: "UTC"},
	}
	examYearID := uuid.New()
	examID := service.settings.(weeklySettings).goal.ExamID
	service.content = weeklyContent{
		year: content.ExamYear{ID: examYearID, ExamID: examID, Status: content.StatusPublished},
		exam: content.Exam{ID: examID, Title: "Трек", Subject: "math"},
	}

	if _, err := service.BuildWeeklyReport(context.Background(), userID, startOfWeek(time.Now().UTC())); err != nil {
		t.Fatalf("отчёт: %v", err)
	}
	if len(notifier.messages) != 0 {
		t.Fatalf("при отключённом email отправлено %d писем", len(notifier.messages))
	}
	if len(notifier.inApp) != 1 {
		t.Fatalf("in-app при отключённом email = %d, ожидалось одно", len(notifier.inApp))
	}
}

func toString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case nil:
		return ""
	default:
		return "value"
	}
}
