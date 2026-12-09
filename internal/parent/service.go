package parent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/notify"
	"oge-ege/internal/profile"
	"oge-ege/internal/progress"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
)

const reportCatchUpWeeks = 2

// ProgressProvider предоставляет прогресс ребёнка из модуля progress.
type ProgressProvider interface {
	Overview(ctx context.Context, userID uuid.UUID) (*progress.Overview, error)
	WeeklySummary(ctx context.Context, userID uuid.UUID, weekStart time.Time) (*progress.WeeklySummary, error)
}

// AccountProvider возвращает учётную запись из модуля auth.
type AccountProvider interface {
	GetUser(ctx context.Context, id uuid.UUID) (*auth.User, error)
}

// ProfileProvider возвращает профиль ребёнка из модуля profile.
type ProfileProvider interface {
	GetProfile(ctx context.Context, userID uuid.UUID) (*profile.Profile, error)
}

// Notifier ставит email и in-app уведомления модуля notify.
type Notifier interface {
	Enqueue(ctx context.Context, q db.Querier, msg notify.Message) error
	EnqueueInApp(ctx context.Context, q db.Querier, msg notify.InAppMessage) error
}

// InAppFeed читает и отмечает in-app уведомления модуля notify.
type InAppFeed interface {
	ListInApp(ctx context.Context, userID uuid.UUID, cursor *notify.InAppCursor, limit int) ([]notify.InAppNotification, *notify.InAppCursor, error)
	UnreadInAppCount(ctx context.Context, userID uuid.UUID) (int, error)
	MarkInAppRead(ctx context.Context, userID, id uuid.UUID) error
	MarkAllInAppRead(ctx context.Context, userID uuid.UUID) (int, error)
}

// TxManager выполняет функцию в транзакции.
type TxManager interface {
	WithTx(ctx context.Context, fn func(q db.Querier) error) error
}

// Service содержит сценарии модуля parent.
type Service struct {
	repo     Repository
	db       db.Querier
	tx       TxManager
	clock    clock.Clock
	progress ProgressProvider
	account  AccountProvider
	profile  ProfileProvider
	notifier Notifier
	feed     InAppFeed
	baseURL  string
	logger   *slog.Logger
}

// NewService создаёт сервис parent.
func NewService(
	repo Repository,
	database db.Querier,
	tx TxManager,
	clk clock.Clock,
	progressProvider ProgressProvider,
	accountProvider AccountProvider,
	profileProvider ProfileProvider,
	notifier Notifier,
	baseURL string,
	logger *slog.Logger,
) *Service {
	return &Service{
		repo:     repo,
		db:       database,
		tx:       tx,
		clock:    clk,
		progress: progressProvider,
		account:  accountProvider,
		profile:  profileProvider,
		notifier: notifier,
		baseURL:  strings.TrimRight(baseURL, "/"),
		logger:   logger,
	}
}

// SetInAppFeed подключает чтение in-app ленты.
func (s *Service) SetInAppFeed(feed InAppFeed) {
	s.feed = feed
}

// InAppNotifications возвращает страницу ленты родителя.
func (s *Service) InAppNotifications(ctx context.Context, parentID uuid.UUID, cursor *notify.InAppCursor, limit int) ([]notify.InAppNotification, *notify.InAppCursor, error) {
	if s.feed == nil {
		return nil, nil, nil
	}

	return s.feed.ListInApp(ctx, parentID, cursor, limit)
}

// UnreadInAppCount возвращает число непрочитанных уведомлений родителя.
func (s *Service) UnreadInAppCount(ctx context.Context, parentID uuid.UUID) (int, error) {
	if s.feed == nil {
		return 0, nil
	}

	return s.feed.UnreadInAppCount(ctx, parentID)
}

// MarkInAppRead отмечает уведомление родителя прочитанным.
func (s *Service) MarkInAppRead(ctx context.Context, parentID, id uuid.UUID) error {
	if s.feed == nil {
		return notify.ErrInAppNotFound
	}

	return s.feed.MarkInAppRead(ctx, parentID, id)
}

// MarkAllInAppRead отмечает все уведомления родителя прочитанными.
func (s *Service) MarkAllInAppRead(ctx context.Context, parentID uuid.UUID) (int, error) {
	if s.feed == nil {
		return 0, nil
	}

	return s.feed.MarkAllInAppRead(ctx, parentID)
}

// CreateInvite создаёт одноразовое приглашение родителя от имени ученика.
func (s *Service) CreateInvite(ctx context.Context, studentID uuid.UUID, role auth.Role, email string) (*Invite, error) {
	if role != auth.RoleStudent {
		return nil, ErrForbidden
	}
	normalized, err := auth.ValidateEmail(email)
	if err != nil {
		return nil, ErrInvalidEmail
	}
	token, tokenHash, err := auth.NewToken()
	if err != nil {
		return nil, err
	}
	inviteID, err := ids.New()
	if err != nil {
		return nil, err
	}

	now := s.clock.Now()
	invite := &Invite{
		ID:            inviteID,
		StudentUserID: studentID,
		Email:         normalized,
		TokenHash:     tokenHash,
		Status:        InviteActive,
		ExpiresAt:     now.Add(InviteTTL),
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	studentName := s.studentName(ctx, studentID)

	err = s.tx.WithTx(ctx, func(q db.Querier) error {
		if err := s.repo.ReplaceActiveInvite(ctx, q, studentID, normalized, now); err != nil {
			return err
		}
		if err := s.repo.CreateInvite(ctx, q, invite); err != nil {
			return err
		}

		return s.notifier.Enqueue(ctx, q, notify.Message{
			UserID:    studentID,
			Channel:   notify.ChannelEmail,
			Recipient: normalized,
			Template:  notify.TemplateCodeParentInvite,
			Payload: map[string]any{
				"student_name": studentName,
				"link":         s.baseURL + "/parent/invites/" + token,
			},
			DedupKey: fmt.Sprintf("parent_invite:%x", tokenHash),
		})
	})
	if err != nil {
		return nil, err
	}

	return invite, nil
}

// AcceptInvite принимает приглашение и создаёт активную привязку.
func (s *Service) AcceptInvite(ctx context.Context, parentID uuid.UUID, role auth.Role, token string) (*Link, error) {
	if role != auth.RoleParent {
		return nil, ErrForbidden
	}
	if strings.TrimSpace(token) == "" {
		return nil, ErrNotFound
	}

	tokenHash := auth.HashToken(token)
	now := s.clock.Now()
	var link *Link

	err := s.tx.WithTx(ctx, func(q db.Querier) error {
		invite, err := s.repo.GetInviteByHash(ctx, q, tokenHash)
		if err != nil {
			return err
		}
		switch invite.Status {
		case InviteConsumed:
			return ErrInviteUsed
		case InviteExpired, InviteReplaced:
			return ErrInviteExpired
		}
		if !now.Before(invite.ExpiresAt) {
			return ErrInviteExpired
		}

		account, err := s.account.GetUser(ctx, parentID)
		if err != nil {
			return err
		}
		if account.EmailVerifiedAt == nil || !strings.EqualFold(account.Email, invite.Email) {
			return ErrEmailMismatch
		}

		if err := s.repo.ConsumeInvite(ctx, q, invite.ID, now); err != nil {
			return err
		}

		linkID, err := ids.New()
		if err != nil {
			return err
		}
		link, err = s.repo.UpsertActiveLink(ctx, q, &Link{
			ID:            linkID,
			ParentUserID:  parentID,
			StudentUserID: invite.StudentUserID,
			ConfirmedAt:   &now,
		})
		if err != nil {
			return err
		}

		return s.ensureReportSettings(ctx, q, link, now)
	})
	if err != nil {
		return nil, err
	}

	return link, nil
}

// InviteState сообщает состояние приглашения по токену для публичной страницы.
func (s *Service) InviteState(ctx context.Context, token string) (InviteStatus, error) {
	if strings.TrimSpace(token) == "" {
		return "", ErrNotFound
	}
	invite, err := s.repo.GetInviteByHash(ctx, s.db, auth.HashToken(token))
	if err != nil {
		return "", err
	}
	switch invite.Status {
	case InviteConsumed:
		return InviteConsumed, nil
	case InviteExpired, InviteReplaced:
		return InviteExpired, nil
	}
	if !s.clock.Now().Before(invite.ExpiresAt) {
		return InviteExpired, nil
	}

	return InviteActive, nil
}

// ListChildren возвращает активные привязки родителя.
func (s *Service) ListChildren(ctx context.Context, parentID uuid.UUID) ([]ChildSummary, error) {
	links, err := s.repo.ListActiveLinksByParent(ctx, s.db, parentID)
	if err != nil {
		return nil, err
	}

	children := make([]ChildSummary, 0, len(links))
	for _, link := range links {
		children = append(children, ChildSummary{
			LinkID:        link.ID,
			StudentUserID: link.StudentUserID,
			StudentName:   s.studentName(ctx, link.StudentUserID),
		})
	}

	return children, nil
}

// ChildProgress возвращает безопасный прогресс ребёнка по активной привязке.
func (s *Service) ChildProgress(ctx context.Context, parentID, studentID uuid.UUID) (*ChildProgress, error) {
	link, err := s.repo.GetActiveLink(ctx, s.db, parentID, studentID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrForbidden
		}

		return nil, err
	}

	child := &ChildProgress{
		LinkID:        link.ID,
		StudentUserID: studentID,
		StudentName:   s.studentName(ctx, studentID),
	}
	overview, err := s.progress.Overview(ctx, studentID)
	if err != nil {
		if errors.Is(err, progress.ErrNoGoal) || errors.Is(err, progress.ErrExamUnavailable) {
			return child, nil
		}

		return nil, err
	}

	child.HasData = overview.HasData
	child.Today = overview.Today
	child.Week = overview.Week
	child.Topics = overview.Topics
	child.Mocks = overview.Mocks
	child.Plan = overview.Plan
	child.Forecast = overview.Forecast

	return child, nil
}

// RevokeLink отзывает привязку участником. Повторный отзыв идемпотентен.
func (s *Service) RevokeLink(ctx context.Context, actorID, linkID uuid.UUID) error {
	link, err := s.repo.GetLink(ctx, s.db, linkID)
	if err != nil {
		return err
	}
	if actorID != link.ParentUserID && actorID != link.StudentUserID {
		return ErrForbidden
	}
	if link.Status == LinkRevoked {
		return nil
	}

	return s.tx.WithTx(ctx, func(q db.Querier) error {
		return s.repo.RevokeLink(ctx, q, linkID, s.clock.Now())
	})
}

// GetReportSettings возвращает настройки отчётов родителя по привязке.
func (s *Service) GetReportSettings(ctx context.Context, parentID, linkID uuid.UUID) (*ReportSettings, error) {
	link, err := s.repo.GetLink(ctx, s.db, linkID)
	if err != nil {
		return nil, err
	}
	if link.ParentUserID != parentID || link.Status != LinkActive {
		return nil, ErrForbidden
	}

	settings, err := s.repo.GetReportSettings(ctx, s.db, linkID)
	if errors.Is(err, ErrNotFound) {
		return &ReportSettings{LinkID: linkID, ParentUserID: parentID, WeeklyEmail: true}, nil
	}

	return settings, err
}

// UpdateReportSettings сохраняет настройки отчётов владельцем привязки.
func (s *Service) UpdateReportSettings(ctx context.Context, parentID, linkID uuid.UUID, weeklyEmail bool) (*ReportSettings, error) {
	link, err := s.repo.GetLink(ctx, s.db, linkID)
	if err != nil {
		return nil, err
	}
	if link.ParentUserID != parentID || link.Status != LinkActive {
		return nil, ErrForbidden
	}

	settingsID, err := ids.New()
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	settings := &ReportSettings{
		ID:           settingsID,
		LinkID:       linkID,
		ParentUserID: parentID,
		WeeklyEmail:  weeklyEmail,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.repo.UpsertReportSettings(ctx, s.db, settings); err != nil {
		return nil, err
	}

	return settings, nil
}

// ProcessWeeklyReports формирует недельные отчёты родителям без дублей.
func (s *Service) ProcessWeeklyReports(ctx context.Context) (int, error) {
	links, err := s.repo.ListReportCandidates(ctx, s.db)
	if err != nil {
		return 0, err
	}

	now := s.clock.Now()
	processed := 0
	for _, link := range links {
		loc := s.studentLocation(ctx, link.StudentUserID)
		for week := 1; week <= reportCatchUpWeeks; week++ {
			weekStart := startOfWeek(localDate(now, loc)).AddDate(0, 0, -7*week)
			inserted, err := s.buildWeeklyReport(ctx, link, weekStart)
			if err != nil {
				if errors.Is(err, ErrNoData) || errors.Is(err, progress.ErrNoGoal) || errors.Is(err, progress.ErrExamUnavailable) {
					continue
				}

				return processed, fmt.Errorf("сформировать отчёт родителю: %w", err)
			}
			if inserted {
				processed++
			}
		}
	}

	return processed, nil
}

// ErasePII отзывает привязки и удаляет приглашения и сохранённые отчёты.
func (s *Service) ErasePII(ctx context.Context, userID uuid.UUID) error {
	email := ""
	if account, err := s.account.GetUser(ctx, userID); err == nil && account != nil {
		email = account.Email
	}

	return s.tx.WithTx(ctx, func(q db.Querier) error {
		now := s.clock.Now()
		if err := s.repo.RevokeLinksByUser(ctx, q, userID, now); err != nil {
			return err
		}
		if err := s.repo.DeleteInvitesByUser(ctx, q, userID, email); err != nil {
			return err
		}

		return s.repo.DeleteReportsByUser(ctx, q, userID)
	})
}

func (s *Service) buildWeeklyReport(ctx context.Context, link Link, weekStart time.Time) (bool, error) {
	summary, err := s.progress.WeeklySummary(ctx, link.StudentUserID, weekStart)
	if err != nil {
		return false, err
	}
	if !summary.HasData {
		return false, ErrNoData
	}

	raw, err := json.Marshal(parentWeeklyReport{
		WeekStart:     summary.WeekStart,
		Tasks:         summary.Tasks,
		Correct:       summary.Correct,
		Seconds:       summary.Seconds,
		Sessions:      summary.Sessions,
		ChangedTopics: summary.ChangedTopics,
		Mocks:         summary.Mocks,
		Forecast:      summary.Forecast,
	})
	if err != nil {
		return false, fmt.Errorf("собрать отчёт родителю: %w", err)
	}
	reportID, err := ids.New()
	if err != nil {
		return false, err
	}
	report := &WeeklyReport{
		ID:            reportID,
		ParentUserID:  link.ParentUserID,
		StudentUserID: link.StudentUserID,
		WeekStart:     weekStart,
		Report:        raw,
	}

	inserted := false
	err = s.tx.WithTx(ctx, func(q db.Querier) error {
		var insertErr error
		inserted, insertErr = s.repo.InsertWeeklyReport(ctx, q, report)
		if insertErr != nil || !inserted {
			return insertErr
		}

		linkPath := "/parent/children/" + link.StudentUserID.String()
		payload := map[string]any{
			"tasks":    fmt.Sprintf("%d", summary.Tasks),
			"correct":  fmt.Sprintf("%d", summary.Correct),
			"minutes":  fmt.Sprintf("%d", summary.Seconds/60),
			"sessions": fmt.Sprintf("%d", summary.Sessions),
			"summary":  parentReportSummary(summary),
			"link":     linkPath,
		}
		dedupKey := fmt.Sprintf("parent_weekly:%s:%s:%s", link.ParentUserID, link.StudentUserID, weekStart.Format("2006-01-02"))

		if err := s.notifier.EnqueueInApp(ctx, q, notify.InAppMessage{
			UserID:   link.ParentUserID,
			Template: notify.TemplateCodeWeeklyReport,
			Payload:  payload,
			Link:     linkPath,
			DedupKey: dedupKey,
		}); err != nil {
			return err
		}

		parent, err := s.account.GetUser(ctx, link.ParentUserID)
		if err != nil || parent == nil || parent.Email == "" {
			return err
		}

		payload["link"] = s.baseURL + linkPath
		return s.notifier.Enqueue(ctx, q, notify.Message{
			UserID:    link.ParentUserID,
			Channel:   notify.ChannelEmail,
			Recipient: parent.Email,
			Template:  notify.TemplateCodeWeeklyReport,
			Payload:   payload,
			DedupKey:  dedupKey,
		})
	})
	if err != nil {
		return false, err
	}

	return inserted, nil
}

func (s *Service) ensureReportSettings(ctx context.Context, q db.Querier, link *Link, now time.Time) error {
	existing, err := s.repo.GetReportSettings(ctx, q, link.ID)
	if err == nil && existing != nil {
		return nil
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}

	settingsID, err := ids.New()
	if err != nil {
		return err
	}

	return s.repo.UpsertReportSettings(ctx, q, &ReportSettings{
		ID:           settingsID,
		LinkID:       link.ID,
		ParentUserID: link.ParentUserID,
		WeeklyEmail:  true,
		CreatedAt:    now,
		UpdatedAt:    now,
	})
}

func (s *Service) studentName(ctx context.Context, studentID uuid.UUID) string {
	record, err := s.profile.GetProfile(ctx, studentID)
	if err != nil || record == nil {
		return "Ученик"
	}
	name := strings.TrimSpace(record.FirstName + " " + record.LastName)
	if name == "" {
		return "Ученик"
	}

	return name
}

func (s *Service) studentLocation(ctx context.Context, studentID uuid.UUID) *time.Location {
	record, err := s.profile.GetProfile(ctx, studentID)
	if err != nil || record == nil || strings.TrimSpace(record.Timezone) == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(record.Timezone)
	if err != nil {
		return time.UTC
	}

	return loc
}

func localDate(value time.Time, loc *time.Location) time.Time {
	local := value.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
}

func startOfWeek(date time.Time) time.Time {
	weekday := int(date.Weekday())
	if weekday == 0 {
		weekday = 7
	}

	return date.AddDate(0, 0, -(weekday - 1))
}

func parentReportSummary(summary *progress.WeeklySummary) string {
	if !summary.Forecast.Available {
		return "Прогноз балла входит в подписку ученика."
	}
	if !summary.Forecast.HasData {
		return "Прогноз появится после проверки ответов."
	}

	return fmt.Sprintf(
		"Прогноз первичного балла: %.1f из %.0f (интервал %.1f–%.1f).",
		summary.Forecast.ExpectedPrimary, summary.Forecast.MaxPrimary,
		summary.Forecast.IntervalLow, summary.Forecast.IntervalHigh,
	)
}
