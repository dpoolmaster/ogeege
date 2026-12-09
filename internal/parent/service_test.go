package parent

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/notify"
	"oge-ege/internal/profile"
	"oge-ege/internal/progress"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func parentTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

type fakeParentRepo struct {
	Repository
	invites  []*Invite
	links    []*Link
	settings map[uuid.UUID]*ReportSettings
	reports  map[string]bool
}

func (r *fakeParentRepo) ReplaceActiveInvite(_ context.Context, _ db.Querier, studentUserID uuid.UUID, email string, now time.Time) error {
	for _, invite := range r.invites {
		if invite.StudentUserID == studentUserID && invite.Email == email && invite.Status == InviteActive {
			invite.Status = InviteReplaced
			invite.UpdatedAt = now
		}
	}

	return nil
}

func (r *fakeParentRepo) CreateInvite(_ context.Context, _ db.Querier, invite *Invite) error {
	r.invites = append(r.invites, invite)

	return nil
}

func (r *fakeParentRepo) GetInviteByHash(_ context.Context, _ db.Querier, tokenHash []byte) (*Invite, error) {
	for _, invite := range r.invites {
		if string(invite.TokenHash) == string(tokenHash) {
			return invite, nil
		}
	}

	return nil, ErrNotFound
}

func (r *fakeParentRepo) ConsumeInvite(_ context.Context, _ db.Querier, id uuid.UUID, now time.Time) error {
	for _, invite := range r.invites {
		if invite.ID == id && invite.Status == InviteActive {
			invite.Status = InviteConsumed
			invite.ConsumedAt = &now

			return nil
		}
	}

	return ErrInviteUsed
}

func (r *fakeParentRepo) GetLink(_ context.Context, _ db.Querier, id uuid.UUID) (*Link, error) {
	for _, link := range r.links {
		if link.ID == id {
			return link, nil
		}
	}

	return nil, ErrNotFound
}

func (r *fakeParentRepo) GetActiveLink(_ context.Context, _ db.Querier, parentUserID, studentUserID uuid.UUID) (*Link, error) {
	for _, link := range r.links {
		if link.ParentUserID == parentUserID && link.StudentUserID == studentUserID && link.Status == LinkActive {
			return link, nil
		}
	}

	return nil, ErrNotFound
}

func (r *fakeParentRepo) UpsertActiveLink(_ context.Context, _ db.Querier, link *Link) (*Link, error) {
	if existing, err := r.GetActiveLink(context.Background(), nil, link.ParentUserID, link.StudentUserID); err == nil {
		return existing, nil
	}
	r.links = append(r.links, link)

	return link, nil
}

func (r *fakeParentRepo) ListActiveLinksByParent(_ context.Context, _ db.Querier, parentUserID uuid.UUID) ([]Link, error) {
	var result []Link
	for _, link := range r.links {
		if link.ParentUserID == parentUserID && link.Status == LinkActive {
			result = append(result, *link)
		}
	}

	return result, nil
}

func (r *fakeParentRepo) RevokeLink(_ context.Context, _ db.Querier, id uuid.UUID, now time.Time) error {
	for _, link := range r.links {
		if link.ID == id && link.Status == LinkActive {
			link.Status = LinkRevoked
			link.RevokedAt = &now
		}
	}

	return nil
}

func (r *fakeParentRepo) GetReportSettings(_ context.Context, _ db.Querier, linkID uuid.UUID) (*ReportSettings, error) {
	if settings, ok := r.settings[linkID]; ok {
		return settings, nil
	}

	return nil, ErrNotFound
}

func (r *fakeParentRepo) UpsertReportSettings(_ context.Context, _ db.Querier, settings *ReportSettings) error {
	if r.settings == nil {
		r.settings = make(map[uuid.UUID]*ReportSettings)
	}
	r.settings[settings.LinkID] = settings

	return nil
}

func (r *fakeParentRepo) ListReportCandidates(context.Context, db.Querier) ([]Link, error) {
	var result []Link
	for _, link := range r.links {
		if link.Status == LinkActive {
			result = append(result, *link)
		}
	}

	return result, nil
}

func (r *fakeParentRepo) InsertWeeklyReport(_ context.Context, _ db.Querier, report *WeeklyReport) (bool, error) {
	if r.reports == nil {
		r.reports = make(map[string]bool)
	}
	key := report.ParentUserID.String() + ":" + report.StudentUserID.String() + ":" + report.WeekStart.Format("2006-01-02")
	if r.reports[key] {
		return false, nil
	}
	r.reports[key] = true

	return true, nil
}

func (r *fakeParentRepo) RevokeLinksByUser(_ context.Context, _ db.Querier, userID uuid.UUID, now time.Time) error {
	for _, link := range r.links {
		if (link.ParentUserID == userID || link.StudentUserID == userID) && link.Status == LinkActive {
			link.Status = LinkRevoked
			link.RevokedAt = &now
		}
	}

	return nil
}

func (r *fakeParentRepo) DeleteInvitesByUser(_ context.Context, _ db.Querier, _ uuid.UUID, _ string) error {
	return nil
}

func (r *fakeParentRepo) DeleteReportsByUser(_ context.Context, _ db.Querier, _ uuid.UUID) error {
	return nil
}

type fakeAccount struct {
	user *auth.User
}

func (f fakeAccount) GetUser(context.Context, uuid.UUID) (*auth.User, error) {
	return f.user, nil
}

type fakeProfile struct {
	profile *profile.Profile
}

func (f fakeProfile) GetProfile(context.Context, uuid.UUID) (*profile.Profile, error) {
	return f.profile, nil
}

type fakeNotifier struct {
	count int
}

func (f *fakeNotifier) Enqueue(context.Context, db.Querier, notify.Message) error {
	f.count++

	return nil
}

func (f *fakeNotifier) EnqueueInApp(context.Context, db.Querier, notify.InAppMessage) error {
	f.count++

	return nil
}

type fakeProgressProvider struct {
	overview *progress.Overview
	weekly   *progress.WeeklySummary
	err      error
}

func (f fakeProgressProvider) Overview(context.Context, uuid.UUID) (*progress.Overview, error) {
	return f.overview, f.err
}

func (f fakeProgressProvider) WeeklySummary(context.Context, uuid.UUID, time.Time) (*progress.WeeklySummary, error) {
	return f.weekly, f.err
}

type fakeParentTx struct{}

func (fakeParentTx) WithTx(_ context.Context, fn func(q db.Querier) error) error {
	return fn(nil)
}

func newTestService(repo *fakeParentRepo, account fakeAccount, notifier *fakeNotifier, provider fakeProgressProvider) *Service {
	return NewService(
		repo, nil, fakeParentTx{}, clock.New(), provider, account,
		fakeProfile{profile: &profile.Profile{FirstName: "Иван", LastName: "Петров", Timezone: "Europe/Moscow"}},
		notifier, "https://example.test", parentTestLogger(),
	)
}

func TestCreateInvite(t *testing.T) {
	repo := &fakeParentRepo{}
	notifier := &fakeNotifier{}
	service := newTestService(repo, fakeAccount{}, notifier, fakeProgressProvider{})
	studentID := uuid.New()

	if _, err := service.CreateInvite(context.Background(), studentID, auth.RoleParent, "parent@example.ru"); err != ErrForbidden {
		t.Fatalf("родитель не должен создавать приглашение: %v", err)
	}
	if _, err := service.CreateInvite(context.Background(), studentID, auth.RoleStudent, "bad-email"); err != ErrInvalidEmail {
		t.Fatalf("некорректный email: %v", err)
	}
	if _, err := service.CreateInvite(context.Background(), studentID, auth.RoleStudent, "parent@example.ru"); err != nil {
		t.Fatalf("создать приглашение: %v", err)
	}
	if len(repo.invites) != 1 || notifier.count != 1 {
		t.Fatalf("invites = %d, писем = %d", len(repo.invites), notifier.count)
	}

	if _, err := service.CreateInvite(context.Background(), studentID, auth.RoleStudent, "parent@example.ru"); err != nil {
		t.Fatalf("повторное приглашение: %v", err)
	}
	active := 0
	for _, invite := range repo.invites {
		if invite.Status == InviteActive {
			active++
		}
	}
	if active != 1 {
		t.Fatalf("активных приглашений = %d, ожидалось одно", active)
	}
}

func TestAcceptInvite(t *testing.T) {
	repo := &fakeParentRepo{}
	notifier := &fakeNotifier{}
	studentID := uuid.New()
	parentID := uuid.New()
	account := fakeAccount{user: &auth.User{ID: parentID, Email: "parent@example.ru", Role: auth.RoleParent, EmailVerifiedAt: ptrTime(time.Now())}}
	service := newTestService(repo, account, notifier, fakeProgressProvider{})

	token, _, err := auth.NewToken()
	if err != nil {
		t.Fatalf("токен: %v", err)
	}
	now := time.Now()
	repo.invites = append(repo.invites, &Invite{
		ID: uuid.New(), StudentUserID: studentID, Email: "parent@example.ru",
		TokenHash: auth.HashToken(token), Status: InviteActive, ExpiresAt: now.Add(InviteTTL),
	})

	if _, err := service.AcceptInvite(context.Background(), parentID, auth.RoleStudent, token); err != ErrForbidden {
		t.Fatalf("ученик не должен принимать приглашение: %v", err)
	}
	link, err := service.AcceptInvite(context.Background(), parentID, auth.RoleParent, token)
	if err != nil {
		t.Fatalf("принять приглашение: %v", err)
	}
	if link.ParentUserID != parentID || link.StudentUserID != studentID {
		t.Fatalf("привязка = %+v", link)
	}
	if _, err := service.AcceptInvite(context.Background(), parentID, auth.RoleParent, token); err != ErrInviteUsed {
		t.Fatalf("повторное использование: %v", err)
	}
}

func TestAcceptInviteRejectsEmailMismatch(t *testing.T) {
	repo := &fakeParentRepo{}
	parentID := uuid.New()
	account := fakeAccount{user: &auth.User{ID: parentID, Email: "other@example.ru", Role: auth.RoleParent, EmailVerifiedAt: ptrTime(time.Now())}}
	service := newTestService(repo, account, &fakeNotifier{}, fakeProgressProvider{})
	token, _, _ := auth.NewToken()
	repo.invites = append(repo.invites, &Invite{
		ID: uuid.New(), StudentUserID: uuid.New(), Email: "parent@example.ru",
		TokenHash: auth.HashToken(token), Status: InviteActive, ExpiresAt: time.Now().Add(InviteTTL),
	})

	if _, err := service.AcceptInvite(context.Background(), parentID, auth.RoleParent, token); err != ErrEmailMismatch {
		t.Fatalf("ожидался отказ по email, получено %v", err)
	}
}

func TestRevokeLink(t *testing.T) {
	repo := &fakeParentRepo{}
	service := newTestService(repo, fakeAccount{}, &fakeNotifier{}, fakeProgressProvider{})
	parentID := uuid.New()
	studentID := uuid.New()
	link := &Link{ID: uuid.New(), ParentUserID: parentID, StudentUserID: studentID, Status: LinkActive}
	repo.links = append(repo.links, link)

	if err := service.RevokeLink(context.Background(), uuid.New(), link.ID); err != ErrForbidden {
		t.Fatalf("чужой пользователь не должен отзывать: %v", err)
	}
	if err := service.RevokeLink(context.Background(), studentID, link.ID); err != nil {
		t.Fatalf("отзыв учеником: %v", err)
	}
	if link.Status != LinkRevoked {
		t.Fatalf("статус = %s", link.Status)
	}
	if err := service.RevokeLink(context.Background(), studentID, link.ID); err != nil {
		t.Fatalf("повторный отзыв должен быть идемпотентен: %v", err)
	}
}

func TestChildProgressRequiresActiveLink(t *testing.T) {
	repo := &fakeParentRepo{}
	service := newTestService(repo, fakeAccount{}, &fakeNotifier{}, fakeProgressProvider{overview: &progress.Overview{HasData: true}})

	if _, err := service.ChildProgress(context.Background(), uuid.New(), uuid.New()); err != ErrForbidden {
		t.Fatalf("без привязки ожидался отказ, получено %v", err)
	}
}

func TestUpdateReportSettingsRequiresOwner(t *testing.T) {
	repo := &fakeParentRepo{}
	service := newTestService(repo, fakeAccount{}, &fakeNotifier{}, fakeProgressProvider{})
	parentID := uuid.New()
	link := &Link{ID: uuid.New(), ParentUserID: parentID, StudentUserID: uuid.New(), Status: LinkActive}
	repo.links = append(repo.links, link)

	if _, err := service.UpdateReportSettings(context.Background(), uuid.New(), link.ID, false); err != ErrForbidden {
		t.Fatalf("чужой родитель не должен менять настройки: %v", err)
	}
	if _, err := service.UpdateReportSettings(context.Background(), parentID, link.ID, false); err != nil {
		t.Fatalf("владелец меняет настройки: %v", err)
	}
}

func TestProcessWeeklyReportsIdempotent(t *testing.T) {
	repo := &fakeParentRepo{}
	parentID := uuid.New()
	studentID := uuid.New()
	link := &Link{ID: uuid.New(), ParentUserID: parentID, StudentUserID: studentID, Status: LinkActive}
	repo.links = append(repo.links, link)
	notifier := &fakeNotifier{}
	provider := fakeProgressProvider{weekly: &progress.WeeklySummary{HasData: true, Tasks: 5}}
	service := newTestService(repo, fakeAccount{user: &auth.User{ID: parentID, Email: "parent@example.ru"}}, notifier, provider)

	if _, err := service.ProcessWeeklyReports(context.Background()); err != nil {
		t.Fatalf("первый запуск: %v", err)
	}
	first := notifier.count
	if first == 0 {
		t.Fatal("письмо не поставлено")
	}
	if _, err := service.ProcessWeeklyReports(context.Background()); err != nil {
		t.Fatalf("второй запуск: %v", err)
	}
	if notifier.count != first {
		t.Fatalf("повторный запуск создал дубли: %d → %d", first, notifier.count)
	}
}

func TestProcessWeeklyReportsSkipsRevokedLink(t *testing.T) {
	repo := &fakeParentRepo{}
	link := &Link{ID: uuid.New(), ParentUserID: uuid.New(), StudentUserID: uuid.New(), Status: LinkRevoked}
	repo.links = append(repo.links, link)
	notifier := &fakeNotifier{}
	service := newTestService(repo, fakeAccount{}, notifier, fakeProgressProvider{weekly: &progress.WeeklySummary{HasData: true}})

	if _, err := service.ProcessWeeklyReports(context.Background()); err != nil {
		t.Fatalf("запуск: %v", err)
	}
	if notifier.count != 0 {
		t.Fatalf("отозванная привязка получила отчёт: %d", notifier.count)
	}
}

func ptrTime(value time.Time) *time.Time {
	return &value
}

type fakeInAppFeed struct {
	items  []notify.InAppNotification
	next   *notify.InAppCursor
	unread int
	marked int
	markID uuid.UUID
	err    error
}

func (f *fakeInAppFeed) ListInApp(context.Context, uuid.UUID, *notify.InAppCursor, int) ([]notify.InAppNotification, *notify.InAppCursor, error) {
	return f.items, f.next, f.err
}

func (f *fakeInAppFeed) UnreadInAppCount(context.Context, uuid.UUID) (int, error) {
	return f.unread, f.err
}

func (f *fakeInAppFeed) MarkInAppRead(_ context.Context, _ uuid.UUID, id uuid.UUID) error {
	f.markID = id

	return f.err
}

func (f *fakeInAppFeed) MarkAllInAppRead(context.Context, uuid.UUID) (int, error) {
	return f.marked, f.err
}

func TestInAppFeedWithoutProvider(t *testing.T) {
	service := newTestService(&fakeParentRepo{}, fakeAccount{}, &fakeNotifier{}, fakeProgressProvider{})
	parentID := uuid.Must(uuid.NewV7())

	if items, next, err := service.InAppNotifications(context.Background(), parentID, nil, 10); err != nil || items != nil || next != nil {
		t.Fatalf("лента без провайдера: items=%v next=%v err=%v", items, next, err)
	}
	if count, err := service.UnreadInAppCount(context.Background(), parentID); err != nil || count != 0 {
		t.Fatalf("непрочитанные без провайдера: %d %v", count, err)
	}
	if err := service.MarkInAppRead(context.Background(), parentID, uuid.Must(uuid.NewV7())); !errors.Is(err, notify.ErrInAppNotFound) {
		t.Fatalf("отметка без провайдера: %v", err)
	}
	if marked, err := service.MarkAllInAppRead(context.Background(), parentID); err != nil || marked != 0 {
		t.Fatalf("отметить все без провайдера: %d %v", marked, err)
	}
}

func TestInAppFeedDelegates(t *testing.T) {
	feed := &fakeInAppFeed{
		items:  []notify.InAppNotification{{ID: uuid.Must(uuid.NewV7()), Title: "Отчёт"}},
		unread: 2,
		marked: 2,
	}
	service := newTestService(&fakeParentRepo{}, fakeAccount{}, &fakeNotifier{}, fakeProgressProvider{})
	service.SetInAppFeed(feed)
	parentID := uuid.Must(uuid.NewV7())

	items, _, err := service.InAppNotifications(context.Background(), parentID, nil, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("лента: %d %v", len(items), err)
	}
	if count, err := service.UnreadInAppCount(context.Background(), parentID); err != nil || count != 2 {
		t.Fatalf("непрочитанные: %d %v", count, err)
	}

	notificationID := uuid.Must(uuid.NewV7())
	if err := service.MarkInAppRead(context.Background(), parentID, notificationID); err != nil {
		t.Fatalf("отметить одно: %v", err)
	}
	if feed.markID != notificationID {
		t.Fatalf("отмечен чужой идентификатор: %s", feed.markID)
	}
	if marked, err := service.MarkAllInAppRead(context.Background(), parentID); err != nil || marked != 2 {
		t.Fatalf("отметить все: %d %v", marked, err)
	}
}
