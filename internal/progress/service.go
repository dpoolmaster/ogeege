package progress

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/ai"
	"oge-ege/internal/auth"
	"oge-ege/internal/billing"
	"oge-ege/internal/content"
	"oge-ege/internal/learning"
	"oge-ege/internal/notify"
	"oge-ege/internal/profile"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

const (
	contentPageLimit   = 500
	reportCatchUpWeeks = 4
)

// LearningProvider предоставляет снимок учебных фактов из модуля learning.
type LearningProvider interface {
	ProgressSnapshot(ctx context.Context, userID, examYearID uuid.UUID) (learning.ProgressSnapshot, error)
}

// ContentProvider предоставляет номера КИМ и шкалы перевода из модуля content.
type ContentProvider interface {
	GetExam(ctx context.Context, id uuid.UUID) (*content.Exam, error)
	GetExamYear(ctx context.Context, id uuid.UUID) (*content.ExamYear, error)
	GetExamYearByYear(ctx context.Context, examID uuid.UUID, year int) (*content.ExamYear, error)
	GetLatestPublishedExamYear(ctx context.Context, examID uuid.UUID) (*content.ExamYear, error)
	ListKimNumbers(ctx context.Context, filter content.KimNumberFilter) ([]content.KimNumber, error)
	ListScoreScales(ctx context.Context, examYearID uuid.UUID) ([]content.ScoreScale, error)
}

// SettingsProvider предоставляет настройки, цель и профиль из модуля profile.
type SettingsProvider interface {
	GetSettings(ctx context.Context, userID uuid.UUID) (*profile.Settings, error)
	GetCurrentGoal(ctx context.Context, userID uuid.UUID) (*profile.StudyGoal, error)
	GetProfile(ctx context.Context, userID uuid.UUID) (*profile.Profile, error)
}

// AIProvider формирует необязательный текстовый комментарий к прогнозу.
type AIProvider interface {
	ForecastComment(ctx context.Context, in ai.ForecastCommentInput) (string, error)
}

// AccountProvider возвращает адрес получателя недельного отчёта из auth.
type AccountProvider interface {
	GetUser(ctx context.Context, id uuid.UUID) (*auth.User, error)
}

// Notifier ставит email и in-app уведомления модуля notify.
type Notifier interface {
	Enqueue(ctx context.Context, q db.Querier, msg notify.Message) error
	EnqueueInApp(ctx context.Context, q db.Querier, msg notify.InAppMessage) error
}

// EntitlementsProvider проверяет платные права ученика.
type EntitlementsProvider interface {
	HasFeature(ctx context.Context, userID, examID uuid.UUID, feature string) (bool, error)
}

// TxManager выполняет функцию в транзакции.
type TxManager interface {
	WithTx(ctx context.Context, fn func(q db.Querier) error) error
}

// Service содержит сценарии модуля progress.
type Service struct {
	repo         Repository
	db           db.Querier
	tx           TxManager
	clock        clock.Clock
	learning     LearningProvider
	content      ContentProvider
	settings     SettingsProvider
	ai           AIProvider
	account      AccountProvider
	notifier     Notifier
	baseURL      string
	logger       *slog.Logger
	entitlements EntitlementsProvider
}

// NewService создаёт сервис progress.
func NewService(
	repo Repository,
	database db.Querier,
	tx TxManager,
	clk clock.Clock,
	learningProvider LearningProvider,
	contentProvider ContentProvider,
	settingsProvider SettingsProvider,
	aiProvider AIProvider,
	accountProvider AccountProvider,
	notifier Notifier,
	baseURL string,
	logger *slog.Logger,
) *Service {
	return &Service{
		repo:     repo,
		db:       database,
		tx:       tx,
		clock:    clk,
		learning: learningProvider,
		content:  contentProvider,
		settings: settingsProvider,
		ai:       aiProvider,
		account:  accountProvider,
		notifier: notifier,
		baseURL:  strings.TrimRight(baseURL, "/"),
		logger:   logger,
	}
}

// SetEntitlements подключает проверку права на прогноз.
func (s *Service) SetEntitlements(provider EntitlementsProvider) {
	s.entitlements = provider
}

// Overview собирает данные экрана прогресса для владельца.
func (s *Service) Overview(ctx context.Context, userID uuid.UUID) (*Overview, error) {
	year, exam, err := s.resolveYear(ctx, userID)
	if err != nil {
		return nil, err
	}

	snapshot, err := s.learning.ProgressSnapshot(ctx, userID, year.ID)
	if err != nil {
		return nil, fmt.Errorf("получить снимок прогресса: %w", err)
	}
	kims, err := s.content.ListKimNumbers(ctx, content.KimNumberFilter{ExamYearID: &year.ID, Limit: contentPageLimit})
	if err != nil {
		return nil, fmt.Errorf("получить номера КИМ: %w", err)
	}
	scales, err := s.content.ListScoreScales(ctx, year.ID)
	if err != nil {
		return nil, fmt.Errorf("получить шкалу перевода: %w", err)
	}

	loc := s.location(ctx, userID)
	now := s.clock.Now()
	stats, err := s.refreshDailyStats(ctx, userID, year.ID, snapshot, loc, now)
	if err != nil {
		return nil, err
	}

	today := localDate(now, loc)
	weekStart := startOfWeek(today)
	weekEnd := weekStart.AddDate(0, 0, 7)

	forecast, err := s.buildForecast(ctx, userID, year, exam, snapshot, kims, scales)
	if err != nil {
		return nil, err
	}

	overview := &Overview{
		HasGoal:       true,
		ExamTitle:     exam.Title,
		ExamYearLabel: year.AcademicYearLabel(),
		Today:         sumPeriod(stats, today, today.AddDate(0, 0, 1)),
		Week:          sumPeriod(stats, weekStart, weekEnd),
		Topics:        buildTopicRows(snapshot, loc, weekStart, weekEnd),
		Kims:          buildKimRows(kims, snapshot.KimMastery),
		Plan:          planSummary(snapshot.Plan),
		Mocks:         mockSummaries(snapshot.MockResults),
		Forecast:      *forecast,
	}
	overview.HasData = len(snapshot.Sessions) > 0 || len(snapshot.Items) > 0 || forecast.HasData

	return overview, nil
}

// Forecast возвращает только прогноз балла для владельца.
func (s *Service) Forecast(ctx context.Context, userID uuid.UUID) (*ForecastView, error) {
	year, exam, err := s.resolveYear(ctx, userID)
	if err != nil {
		return nil, err
	}
	snapshot, err := s.learning.ProgressSnapshot(ctx, userID, year.ID)
	if err != nil {
		return nil, fmt.Errorf("получить снимок прогресса: %w", err)
	}
	kims, err := s.content.ListKimNumbers(ctx, content.KimNumberFilter{ExamYearID: &year.ID, Limit: contentPageLimit})
	if err != nil {
		return nil, fmt.Errorf("получить номера КИМ: %w", err)
	}
	scales, err := s.content.ListScoreScales(ctx, year.ID)
	if err != nil {
		return nil, fmt.Errorf("получить шкалу перевода: %w", err)
	}

	return s.buildForecast(ctx, userID, year, exam, snapshot, kims, scales)
}

// WeeklySummary возвращает агрегаты указанной недели без ответов и условий.
func (s *Service) WeeklySummary(ctx context.Context, userID uuid.UUID, weekStart time.Time) (*WeeklySummary, error) {
	year, exam, err := s.resolveYear(ctx, userID)
	if err != nil {
		return nil, err
	}
	snapshot, err := s.learning.ProgressSnapshot(ctx, userID, year.ID)
	if err != nil {
		return nil, fmt.Errorf("получить снимок прогресса: %w", err)
	}
	kims, err := s.content.ListKimNumbers(ctx, content.KimNumberFilter{ExamYearID: &year.ID, Limit: contentPageLimit})
	if err != nil {
		return nil, fmt.Errorf("получить номера КИМ: %w", err)
	}
	scales, err := s.content.ListScoreScales(ctx, year.ID)
	if err != nil {
		return nil, fmt.Errorf("получить шкалу перевода: %w", err)
	}

	loc := s.location(ctx, userID)
	stats, err := s.refreshDailyStats(ctx, userID, year.ID, snapshot, loc, s.clock.Now())
	if err != nil {
		return nil, err
	}

	start := localDate(weekStart, loc)
	end := start.AddDate(0, 0, 7)
	period := sumPeriod(stats, start, end)
	forecast, err := s.buildForecast(ctx, userID, year, exam, snapshot, kims, scales)
	if err != nil {
		return nil, err
	}

	return &WeeklySummary{
		WeekStart:     start.Format("2006-01-02"),
		HasData:       period.HasData,
		Tasks:         period.Tasks,
		Correct:       period.Correct,
		Seconds:       period.Seconds,
		Sessions:      period.Sessions,
		ChangedTopics: changedTopics(snapshot, loc, start, end),
		Mocks:         mockSummariesInWeek(snapshot, loc, start, end),
		Forecast:      *forecast,
	}, nil
}

// ExamForecastUsage считает прогнозы по треку для проверки удаления контента.
func (s *Service) ExamForecastUsage(ctx context.Context, examID uuid.UUID) (int, error) {
	return s.repo.CountForecastsByExam(ctx, s.db, examID)
}

// BuildWeeklyReport формирует недельный отчёт ученику и ставит письмо в outbox.
func (s *Service) BuildWeeklyReport(ctx context.Context, userID uuid.UUID, weekStart time.Time) (*WeeklyReport, error) {
	year, exam, err := s.resolveYear(ctx, userID)
	if err != nil {
		return nil, err
	}
	snapshot, err := s.learning.ProgressSnapshot(ctx, userID, year.ID)
	if err != nil {
		return nil, fmt.Errorf("получить снимок прогресса: %w", err)
	}
	kims, err := s.content.ListKimNumbers(ctx, content.KimNumberFilter{ExamYearID: &year.ID, Limit: contentPageLimit})
	if err != nil {
		return nil, fmt.Errorf("получить номера КИМ: %w", err)
	}
	scales, err := s.content.ListScoreScales(ctx, year.ID)
	if err != nil {
		return nil, fmt.Errorf("получить шкалу перевода: %w", err)
	}

	loc := s.location(ctx, userID)
	now := s.clock.Now()
	stats, err := s.refreshDailyStats(ctx, userID, year.ID, snapshot, loc, now)
	if err != nil {
		return nil, err
	}

	weekStart = localDate(weekStart, loc)
	weekEnd := weekStart.AddDate(0, 0, 7)
	period := sumPeriod(stats, weekStart, weekEnd)
	if !period.HasData {
		return nil, ErrNoData
	}

	forecast, err := s.buildForecast(ctx, userID, year, exam, snapshot, kims, scales)
	if err != nil {
		return nil, err
	}

	data := weeklyReportData{
		WeekStart:        weekStart.Format("2006-01-02"),
		Tasks:            period.Tasks,
		Correct:          period.Correct,
		Seconds:          period.Seconds,
		Sessions:         period.Sessions,
		ForecastExpected: forecast.ExpectedPrimary,
		ForecastLow:      forecast.IntervalLow,
		ForecastHigh:     forecast.IntervalHigh,
		LowConfidence:    forecast.LowConfidence,
		ChangedTopics:    changedTopics(snapshot, loc, weekStart, weekEnd),
		MockResults:      mockSummariesInWeek(snapshot, loc, weekStart, weekEnd),
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("собрать недельный отчёт: %w", err)
	}
	report := &WeeklyReport{UserID: userID, WeekStart: weekStart, Report: raw}

	inserted := false
	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		inserted, err = s.repo.InsertWeeklyReport(ctx, q, report)
		if err != nil {
			return err
		}
		if !inserted {
			return nil
		}

		payload := map[string]any{
			"tasks":    fmt.Sprintf("%d", period.Tasks),
			"correct":  fmt.Sprintf("%d", period.Correct),
			"minutes":  fmt.Sprintf("%d", period.Seconds/60),
			"sessions": fmt.Sprintf("%d", period.Sessions),
			"summary":  reportSummary(forecast),
			"link":     "/app/progress",
		}
		dedupKey := fmt.Sprintf("weekly_report:%s:%s", userID, weekStart.Format("2006-01-02"))

		// In-app лента не зависит от email-настроек.
		if err := s.notifier.EnqueueInApp(ctx, q, notify.InAppMessage{
			UserID:   userID,
			Template: notify.TemplateCodeWeeklyReport,
			Payload:  payload,
			Link:     "/app/progress",
			DedupKey: dedupKey,
		}); err != nil {
			return err
		}

		settings, err := s.settings.GetSettings(ctx, userID)
		if err != nil {
			return err
		}
		if !settings.WeeklyReport || !settings.EmailNotifications {
			return nil
		}
		accountEmail, err := s.recipient(ctx, userID)
		if err != nil || accountEmail == "" {
			return err
		}

		payload["link"] = s.baseURL + "/app/progress"
		return s.notifier.Enqueue(ctx, q, notify.Message{
			UserID:    userID,
			Channel:   notify.ChannelEmail,
			Recipient: accountEmail,
			Template:  notify.TemplateCodeWeeklyReport,
			Payload:   payload,
			DedupKey:  dedupKey,
		})
	}); err != nil {
		return nil, err
	}
	if !inserted {
		return nil, nil
	}

	return report, nil
}

// ProcessWeeklyReports формирует отчёты за прошедшие недели без дублей.
func (s *Service) ProcessWeeklyReports(ctx context.Context) (int, error) {
	now := s.clock.Now()
	candidates, err := s.repo.ListWeeklyReportCandidates(ctx, s.db, now.AddDate(0, 0, -35), now.AddDate(0, 0, 1))
	if err != nil {
		return 0, err
	}

	processed := 0
	for _, userID := range candidates {
		loc := s.location(ctx, userID)
		today := localDate(now, loc)
		for week := 1; week <= reportCatchUpWeeks; week++ {
			weekStart := startOfWeek(today).AddDate(0, 0, -7*week)
			report, err := s.BuildWeeklyReport(ctx, userID, weekStart)
			if err != nil {
				if errors.Is(err, ErrNoData) || errors.Is(err, ErrNoGoal) || errors.Is(err, ErrExamUnavailable) {
					continue
				}

				return processed, fmt.Errorf("сформировать недельный отчёт: %w", err)
			}
			if report != nil {
				processed++
			}
		}
	}

	return processed, nil
}

// refreshDailyStats пересчитывает агрегаты и перезаписывает их по ключу.
// При сбое записи возвращается ранее сохранённая статистика.
func (s *Service) refreshDailyStats(
	ctx context.Context,
	userID, examYearID uuid.UUID,
	snapshot learning.ProgressSnapshot,
	loc *time.Location,
	now time.Time,
) ([]DailyStat, error) {
	computed := buildDailyStats(snapshot, loc, now)
	for i := range computed {
		computed[i].UserID = userID
		computed[i].ExamYearID = examYearID
	}

	existing, listErr := s.repo.ListDailyStats(ctx, s.db, userID, examYearID)
	writeErr := s.tx.WithTx(ctx, func(q db.Querier) error {
		return s.repo.ReplaceDailyStats(ctx, q, userID, examYearID, computed)
	})
	if writeErr != nil {
		if listErr == nil {
			s.logger.Warn("не удалось пересчитать статистику, показана прежняя", "user_id", userID, "error", writeErr)

			return existing, nil
		}

		return nil, fmt.Errorf("пересчитать статистику: %w", writeErr)
	}

	return computed, nil
}

func (s *Service) buildForecast(
	ctx context.Context,
	userID uuid.UUID,
	year *content.ExamYear,
	exam *content.Exam,
	snapshot learning.ProgressSnapshot,
	kims []content.KimNumber,
	scales []content.ScoreScale,
) (*ForecastView, error) {
	allowed := true
	if s.entitlements != nil {
		var err error
		allowed, err = s.entitlements.HasFeature(ctx, userID, exam.ID, billing.FeatureForecast)
		if err != nil {
			return nil, fmt.Errorf("проверить право на прогноз: %w", err)
		}
	}
	if !allowed {
		return &ForecastView{
			Available: false,
			Reason:    "Прогноз балла входит в подписку на трек. Оформите подписку, чтобы видеть ожидаемый результат.",
		}, nil
	}

	mathResult := computeForecastMath(kims, snapshot.KimMastery)
	view := &ForecastView{
		Available:      true,
		Contributions:  buildContributions(kims, snapshot.KimMastery),
		PriorityTopics: buildForecastTopics(snapshot.Priorities, mathResult.TotalMax),
	}
	if !mathResult.HasData {
		return view, nil
	}

	scaleSnapshot, ok := scaleFor(year.ID, scales, mathResult.ExpectedPrimary)
	if !ok {
		return view, nil
	}

	view.HasData = true
	view.ExpectedPrimary = mathResult.ExpectedPrimary
	view.IntervalLow = mathResult.IntervalLow
	view.IntervalHigh = mathResult.IntervalHigh
	view.MaxPrimary = mathResult.TotalMax
	view.Coverage = mathResult.Coverage
	view.Confidence = mathResult.Confidence
	view.LowConfidence = mathResult.LowConfidence
	view.TestScore = &scaleSnapshot.TestScore
	view.Grade = scaleSnapshot.Grade

	basis, err := json.Marshal(forecastBasis{
		Contributions:  view.Contributions,
		PriorityTopics: view.PriorityTopics,
	})
	if err != nil {
		return nil, fmt.Errorf("собрать объяснение прогноза: %w", err)
	}
	scaleRaw, err := json.Marshal(scaleSnapshot)
	if err != nil {
		return nil, fmt.Errorf("сохранить снимок шкалы: %w", err)
	}

	forecast := &ScoreForecast{
		UserID:          userID,
		ExamYearID:      year.ID,
		ExamID:          year.ExamID,
		ExpectedPrimary: mathResult.ExpectedPrimary,
		IntervalLow:     mathResult.IntervalLow,
		IntervalHigh:    mathResult.IntervalHigh,
		Coverage:        mathResult.Coverage,
		Confidence:      mathResult.Confidence,
		LowConfidence:   mathResult.LowConfidence,
		TestScore:       view.TestScore,
		Grade:           view.Grade,
		Basis:           basis,
		ScaleSnapshot:   scaleRaw,
	}
	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		return s.repo.UpsertForecast(ctx, q, forecast)
	}); err != nil {
		s.logger.Warn("не удалось сохранить прогноз", "user_id", userID, "error", err)
	}

	if s.ai != nil {
		comment, err := s.ai.ForecastComment(ctx, ai.ForecastCommentInput{
			UserID:          userID,
			Subject:         exam.Subject,
			ExpectedPrimary: mathResult.ExpectedPrimary,
			MaxPrimary:      mathResult.TotalMax,
			TestScore:       view.TestScore,
			Grade:           view.Grade,
			IntervalLow:     mathResult.IntervalLow,
			IntervalHigh:    mathResult.IntervalHigh,
			LowConfidence:   mathResult.LowConfidence,
			PriorityTopics:  topicTitles(view.PriorityTopics),
		})
		if err != nil {
			s.logger.Warn("AI-комментарий к прогнозу недоступен", "error", err)
		} else {
			view.Comment = comment
		}
	}

	return view, nil
}

func (s *Service) resolveYear(ctx context.Context, userID uuid.UUID) (*content.ExamYear, *content.Exam, error) {
	goal, err := s.settings.GetCurrentGoal(ctx, userID)
	if err != nil {
		return nil, nil, ErrNoGoal
	}
	year, err := s.content.GetExamYearByYear(ctx, goal.ExamID, goal.ExamDate.Year())
	if err != nil {
		year, err = s.content.GetLatestPublishedExamYear(ctx, goal.ExamID)
		if err != nil {
			return nil, nil, ErrExamUnavailable
		}
	}
	exam, err := s.content.GetExam(ctx, year.ExamID)
	if err != nil {
		return nil, nil, ErrExamUnavailable
	}

	return year, exam, nil
}

func (s *Service) location(ctx context.Context, userID uuid.UUID) *time.Location {
	record, err := s.settings.GetProfile(ctx, userID)
	if err != nil || record == nil || strings.TrimSpace(record.Timezone) == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(record.Timezone)
	if err != nil {
		return time.UTC
	}

	return loc
}

func (s *Service) recipient(ctx context.Context, userID uuid.UUID) (string, error) {
	if s.account == nil {
		return "", nil
	}
	user, err := s.account.GetUser(ctx, userID)
	if err != nil || user == nil {
		return "", nil
	}

	return user.Email, nil
}

// buildContributions объясняет вклад каждого номера КИМ в первичный балл.
func buildContributions(kims []content.KimNumber, mastery []learning.KimMasterySnapshot) []ForecastContribution {
	records := make(map[uuid.UUID]learning.KimMasterySnapshot, len(mastery))
	for _, record := range mastery {
		records[record.KimNumberID] = record
	}

	contributions := make([]ForecastContribution, 0, len(kims))
	for _, kim := range kims {
		record := records[kim.ID]
		probability := 0.0
		if record.Attempts > 0 {
			probability = record.Mastery
		}
		contributions = append(contributions, ForecastContribution{
			KimNumberID:     kim.ID,
			Number:          kim.Number,
			MaxPrimaryScore: kim.MaxPrimaryScore,
			Probability:     probability,
			Contribution:    probability * float64(kim.MaxPrimaryScore),
		})
	}
	sortContributions(contributions)

	return contributions
}

func topicTitles(topics []ForecastTopic) []string {
	titles := make([]string, 0, len(topics))
	for _, topic := range topics {
		titles = append(titles, topic.Title)
	}

	return titles
}
