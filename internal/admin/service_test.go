package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/content"
	"oge-ege/internal/shared/db"
)

type fakeContent struct {
	ContentAdmin
	created     []content.ExamInput
	createdTask *content.TaskInput
	theory      *content.Theory
	fullMockErr error
	tasks       []content.Task
	taskTotal   int
	lastFilter  content.TaskFilter
	reassigned  *content.ReassignTasksInput
	transferred *content.KimTopicTransferInput
	attachment  *content.TaskAttachment

	taskChanges       []content.TaskChange
	lastChangesTaskID uuid.UUID
	lastChangesCursor *content.TaskChangeCursor
	lastChangesLimit  int
}

func (f *fakeContent) ListTaskChanges(_ context.Context, taskID uuid.UUID, cursor *content.TaskChangeCursor, limit int) ([]content.TaskChange, error) {
	f.lastChangesTaskID = taskID
	f.lastChangesCursor = cursor
	f.lastChangesLimit = limit
	return f.taskChanges, nil
}

func (f *fakeContent) ReassignTasksTopic(_ context.Context, in content.ReassignTasksInput, _ *content.TaskChangeActor) (*content.ReassignTasksResult, error) {
	f.reassigned = &in
	return &content.ReassignTasksResult{Updated: 2, Skipped: 1}, nil
}

func (f *fakeContent) ListKimTopics(_ context.Context, _ uuid.UUID) ([]content.KimTopic, error) {
	return nil, nil
}

func (f *fakeContent) TransferKimTopicsToSubtopics(_ context.Context, in content.KimTopicTransferInput) ([]content.KimTopic, error) {
	f.transferred = &in
	return nil, nil
}

func (f *fakeContent) ListTasks(_ context.Context, filter content.TaskFilter) ([]content.Task, error) {
	f.lastFilter = filter
	return f.tasks, nil
}

func (f *fakeContent) ListTasksPage(_ context.Context, filter content.TaskFilter) ([]content.Task, int, error) {
	f.lastFilter = filter
	return f.tasks, f.taskTotal, nil
}

func (f *fakeContent) CountTasks(_ context.Context, filter content.TaskFilter) (int, error) {
	f.lastFilter = filter
	return f.taskTotal, nil
}

func (f *fakeContent) AddTaskAttachment(_ context.Context, taskID uuid.UUID, in content.TaskAttachmentInput) (*content.TaskAttachment, error) {
	f.attachment = &content.TaskAttachment{
		ID: uuid.Must(uuid.NewV7()), TaskID: taskID, Kind: in.Kind,
		StorageKey: in.StorageKey, URL: "/media/" + in.StorageKey, Alt: in.Alt,
	}
	return f.attachment, nil
}

func (f *fakeContent) CreateTask(_ context.Context, in content.TaskInput) (*content.Task, error) {
	f.createdTask = &in
	return &content.Task{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: in.ExamYearID, KimNumberID: in.KimNumberID,
		StatementMD: in.StatementMD, AnswerSpec: in.AnswerSpec, AnswerDisplay: in.AnswerDisplay,
		ReferenceSolutionMD: in.ReferenceSolutionMD, Status: content.StatusDraft, Version: 1,
	}, nil
}

func (f *fakeContent) CreateExam(_ context.Context, in content.ExamInput) (*content.Exam, error) {
	f.created = append(f.created, in)
	return &content.Exam{ID: uuid.Must(uuid.NewV7()), Code: in.Code, Title: in.Title, Subject: in.Subject, Status: content.StatusDraft}, nil
}

func (f *fakeContent) GenerateFullMockVariant(_ context.Context, in content.FullMockVariantInput) (*content.Variant, error) {
	if f.fullMockErr != nil {
		return nil, f.fullMockErr
	}

	return &content.Variant{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: in.ExamYearID, Title: in.Title,
		Kind: content.VariantMock, Status: content.StatusDraft,
		Tasks: []content.VariantTask{{Position: 1, TaskID: uuid.Must(uuid.NewV7()), Points: 1}},
	}, nil
}

func (f *fakeContent) GetTheory(_ context.Context, id uuid.UUID) (*content.Theory, error) {
	if f.theory == nil || f.theory.ID != id {
		return nil, content.ErrNotFound
	}
	return f.theory, nil
}

func (f *fakeContent) UpdateTheory(_ context.Context, id uuid.UUID, in content.TheoryInput) (*content.Theory, error) {
	if f.theory == nil || f.theory.ID != id {
		return nil, content.ErrNotFound
	}
	updated := *f.theory
	updated.ContentMD = in.ContentMD
	f.theory = &updated
	return &updated, nil
}

type fakeUsers struct {
	UserAdmin
	users map[uuid.UUID]*auth.User
}

func newFakeUsers() *fakeUsers {
	return &fakeUsers{users: make(map[uuid.UUID]*auth.User)}
}

func (f *fakeUsers) GetUser(_ context.Context, id uuid.UUID) (*auth.User, error) {
	user, ok := f.users[id]
	if !ok {
		return nil, errors.New("пользователь не найден")
	}
	return user, nil
}

func (f *fakeUsers) SearchUsers(_ context.Context, _ string, _ uuid.UUID, _ int) ([]auth.User, error) {
	users := make([]auth.User, 0, len(f.users))
	for _, user := range f.users {
		users = append(users, *user)
	}
	return users, nil
}

func (f *fakeUsers) SetUserRole(_ context.Context, id uuid.UUID, role auth.Role) (*auth.User, error) {
	user, ok := f.users[id]
	if !ok {
		return nil, errors.New("пользователь не найден")
	}
	user.Role = role
	return user, nil
}

func (f *fakeUsers) SetUserStatus(_ context.Context, id uuid.UUID, status auth.Status) (*auth.User, error) {
	user, ok := f.users[id]
	if !ok {
		return nil, errors.New("пользователь не найден")
	}
	user.Status = status
	return user, nil
}

type fakeAuditRepo struct {
	Repository
	entries []*AuditEntry
	err     error
}

func (f *fakeAuditRepo) InsertAudit(_ context.Context, _ db.Querier, entry *AuditEntry) error {
	if f.err != nil {
		return f.err
	}
	f.entries = append(f.entries, entry)
	return nil
}

func (f *fakeAuditRepo) ListAudit(_ context.Context, _ db.Querier, _ AuditFilter) ([]AuditEntry, error) {
	entries := make([]AuditEntry, 0, len(f.entries))
	for _, entry := range f.entries {
		entries = append(entries, *entry)
	}
	return entries, nil
}

type fakeTx struct{}

func (fakeTx) WithTx(ctx context.Context, fn func(q db.Querier) error) error {
	return fn(nil)
}

type fixedClock struct{}

func (fixedClock) Now() time.Time {
	return time.Date(2026, time.November, 26, 12, 0, 0, 0, time.UTC)
}

func newAdminService(contentAdmin ContentAdmin, users UserAdmin, repo Repository) *Service {
	return NewService(contentAdmin, users, repo, nil, fakeTx{}, fixedClock{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestContentRoleMatrix(t *testing.T) {
	tests := []struct {
		name    string
		role    auth.Role
		wantErr bool
	}{
		{name: "методист", role: auth.RoleMethodist},
		{name: "администратор", role: auth.RoleAdmin},
		{name: "ученик", role: auth.RoleStudent, wantErr: true},
		{name: "родитель", role: auth.RoleParent, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{})
			_, err := service.CreateExam(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: tt.role}, content.ExamInput{Code: "x", Title: "x", Subject: "math"})
			if tt.wantErr && !errors.Is(err, ErrForbidden) {
				t.Fatalf("ожидалась ошибка доступа, получено %v", err)
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
		})
	}
}

func TestUserAndAuditRoleMatrix(t *testing.T) {
	userID := uuid.Must(uuid.NewV7())
	users := newFakeUsers()
	users.users[userID] = &auth.User{ID: userID, Email: "user@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}

	tests := []struct {
		name    string
		role    auth.Role
		wantErr bool
	}{
		{name: "администратор", role: auth.RoleAdmin},
		{name: "методист", role: auth.RoleMethodist, wantErr: true},
		{name: "ученик", role: auth.RoleStudent, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := newAdminService(&fakeContent{}, users, &fakeAuditRepo{})
			actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: tt.role}

			_, err := service.SetUserRole(context.Background(), actor, userID, auth.RoleMethodist)
			if tt.wantErr && !errors.Is(err, ErrForbidden) {
				t.Fatalf("смена роли: ожидалась ошибка доступа, получено %v", err)
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("смена роли: неожиданная ошибка: %v", err)
			}

			_, err = service.ListAudit(context.Background(), actor, AuditFilter{})
			if tt.wantErr && !errors.Is(err, ErrForbidden) {
				t.Fatalf("аудит: ожидалась ошибка доступа, получено %v", err)
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("аудит: неожиданная ошибка: %v", err)
			}
		})
	}
}

func TestAuditRecordedAfterMutation(t *testing.T) {
	repo := &fakeAuditRepo{}
	service := newAdminService(&fakeContent{}, newFakeUsers(), repo)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist, IP: "127.0.0.1"}

	exam, err := service.CreateExam(context.Background(), actor, content.ExamInput{Code: "oge", Title: "ОГЭ", Subject: "math"})
	if err != nil {
		t.Fatalf("создать трек: %v", err)
	}
	if len(repo.entries) != 1 {
		t.Fatalf("записей аудита = %d", len(repo.entries))
	}

	entry := repo.entries[0]
	if entry.Action != "create" || entry.Entity != "exam" || entry.EntityID == nil || *entry.EntityID != exam.ID {
		t.Fatalf("запись аудита = %+v", entry)
	}
	if entry.ActorID != actor.ID || entry.ActorRole != string(auth.RoleMethodist) || entry.IP != actor.IP {
		t.Fatalf("актор аудита = %+v", entry)
	}
	if len(entry.Before) != 0 || len(entry.After) == 0 {
		t.Fatalf("снимки аудита: before=%s after=%s", entry.Before, entry.After)
	}
}

func TestUpdateTheoryRecordsAudit(t *testing.T) {
	theoryID := uuid.Must(uuid.NewV7())
	contentAdmin := &fakeContent{theory: &content.Theory{
		ID: theoryID, TopicID: uuid.Must(uuid.NewV7()), ContentMD: "Старый текст", Version: 1, Status: content.StatusDraft,
	}}
	repo := &fakeAuditRepo{}
	service := newAdminService(contentAdmin, newFakeUsers(), repo)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	updated, err := service.UpdateTheory(context.Background(), actor, theoryID, content.TheoryInput{ContentMD: "Новый текст"})
	if err != nil {
		t.Fatalf("обновить теорию: %v", err)
	}
	if updated.ContentMD != "Новый текст" {
		t.Fatalf("текст = %q", updated.ContentMD)
	}
	if len(repo.entries) != 1 {
		t.Fatalf("записей аудита = %d", len(repo.entries))
	}
	entry := repo.entries[0]
	if entry.Action != "update" || entry.Entity != "theory" || entry.EntityID == nil || *entry.EntityID != theoryID {
		t.Fatalf("запись аудита = %+v", entry)
	}
	if len(entry.Before) == 0 || len(entry.After) == 0 {
		t.Fatalf("снимки аудита: before=%s after=%s", entry.Before, entry.After)
	}
}

func TestUpdateTheoryForbidden(t *testing.T) {
	theoryID := uuid.Must(uuid.NewV7())
	service := newAdminService(&fakeContent{theory: &content.Theory{ID: theoryID, Status: content.StatusDraft}}, newFakeUsers(), &fakeAuditRepo{})

	_, err := service.UpdateTheory(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleStudent}, theoryID, content.TheoryInput{ContentMD: "Новый текст"})
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("ожидалась ошибка доступа, получено %v", err)
	}
}

func TestAuditHasNoSecrets(t *testing.T) {
	userID := uuid.Must(uuid.NewV7())
	users := newFakeUsers()
	users.users[userID] = &auth.User{
		ID: userID, Email: "user@example.ru", PasswordHash: "secret-password-hash",
		Role: auth.RoleStudent, Status: auth.StatusActive,
	}
	repo := &fakeAuditRepo{}
	service := newAdminService(&fakeContent{}, users, repo)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleAdmin}

	if _, err := service.SetUserRole(context.Background(), actor, userID, auth.RoleMethodist); err != nil {
		t.Fatalf("сменить роль: %v", err)
	}
	if len(repo.entries) != 1 {
		t.Fatalf("записей аудита = %d", len(repo.entries))
	}

	payload, err := json.Marshal(repo.entries[0])
	if err != nil {
		t.Fatalf("сериализовать аудит: %v", err)
	}
	for _, secret := range []string{"secret-password-hash", "password_hash", "token"} {
		if strings.Contains(string(payload), secret) {
			t.Fatalf("в аудите найден секрет %q: %s", secret, payload)
		}
	}
}

func TestAuditFailureDoesNotRollback(t *testing.T) {
	repo := &fakeAuditRepo{err: errors.New("БД недоступна")}
	service := newAdminService(&fakeContent{}, newFakeUsers(), repo)
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}

	exam, err := service.CreateExam(context.Background(), actor, content.ExamInput{Code: "oge", Title: "ОГЭ", Subject: "math"})
	if err != nil {
		t.Fatalf("изменение должно остаться применённым: %v", err)
	}
	if exam == nil || len(repo.entries) != 0 {
		t.Fatalf("некорректное состояние: exam=%v entries=%d", exam, len(repo.entries))
	}
}

type fakeAccountDeleter struct {
	calls []uuid.UUID
}

func (f *fakeAccountDeleter) DeleteAccount(_ context.Context, userID uuid.UUID) error {
	f.calls = append(f.calls, userID)
	return nil
}

func TestSetUserStatusAnonymizedRunsDeletion(t *testing.T) {
	userID := uuid.Must(uuid.NewV7())
	users := newFakeUsers()
	users.users[userID] = &auth.User{ID: userID, Email: "user@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}

	deleter := &fakeAccountDeleter{}
	service := newAdminService(&fakeContent{}, users, &fakeAuditRepo{})
	service.SetAccountDeleter(deleter)

	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleAdmin}
	if _, err := service.SetUserStatus(context.Background(), actor, userID, auth.StatusAnonymized); err != nil {
		t.Fatalf("смена статуса: %v", err)
	}
	if len(deleter.calls) != 1 || deleter.calls[0] != userID {
		t.Fatalf("сценарий удаления не вызван: %v", deleter.calls)
	}
}

func TestReassignTasksTopicWritesAudit(t *testing.T) {
	contentAdmin := &fakeContent{}
	audit := &fakeAuditRepo{}
	service := newAdminService(contentAdmin, newFakeUsers(), audit)

	target := uuid.Must(uuid.NewV7())
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
	result, err := service.ReassignTasksTopic(context.Background(), actor, content.ReassignTasksInput{
		Filter:        content.TaskFilter{Query: "дроби"},
		TargetTopicID: target,
	})
	if err != nil {
		t.Fatalf("переназначить задания: %v", err)
	}
	if result.Updated != 2 || result.Skipped != 1 {
		t.Fatalf("результат = %+v", result)
	}
	if len(audit.entries) != 1 {
		t.Fatalf("записей аудита = %d, ожидалась 1", len(audit.entries))
	}
	entry := audit.entries[0]
	if entry.Action != "reassign_tasks" || entry.EntityID == nil || *entry.EntityID != target {
		t.Fatalf("аудит = %+v", entry)
	}
}

func TestTransferKimTopicsWritesAudit(t *testing.T) {
	contentAdmin := &fakeContent{}
	audit := &fakeAuditRepo{}
	service := newAdminService(contentAdmin, newFakeUsers(), audit)

	topicID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	actor := Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}
	if _, err := service.TransferKimTopicsToSubtopics(context.Background(), actor, content.KimTopicTransferInput{
		TopicID:     topicID,
		KimNumberID: kimID,
		Weights:     map[uuid.UUID]float64{uuid.Must(uuid.NewV7()): 1},
	}); err != nil {
		t.Fatalf("перенести связи: %v", err)
	}
	if len(audit.entries) != 1 || audit.entries[0].Action != "transfer_kim_topics" {
		t.Fatalf("аудит = %+v", audit.entries)
	}
}

type fakeUserCounter struct {
	count int
	err   error
}

func (f fakeUserCounter) CountUsers(context.Context) (int, error) { return f.count, f.err }

type fakeSessionCounter struct {
	count int
	err   error
}

func (f fakeSessionCounter) CountSessions(context.Context, time.Time, time.Time) (int, error) {
	return f.count, f.err
}

type fakePendingCounter struct {
	count int
	err   error
}

func (f fakePendingCounter) CountPending(context.Context) (int, error) { return f.count, f.err }

type fakeAIUsage struct {
	cost float64
	err  error
}

func (f fakeAIUsage) UsageTotal(context.Context, time.Time, time.Time) (float64, error) {
	return f.cost, f.err
}

func TestPlatformMetrics(t *testing.T) {
	from := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 30)

	service := newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{})
	service.SetMetricsProviders(
		fakeUserCounter{count: 12},
		fakeSessionCounter{count: 5},
		fakePendingCounter{count: 3},
		fakeAIUsage{cost: 2.5},
	)

	metrics, err := service.Metrics(context.Background(), from, to)
	if err != nil {
		t.Fatalf("метрики: %v", err)
	}
	if metrics.Users != 12 || metrics.Sessions != 5 || metrics.PendingReview != 3 || metrics.AICost != 2.5 {
		t.Fatalf("метрики = %+v", metrics)
	}
	if !metrics.From.Equal(from) || !metrics.To.Equal(to) {
		t.Fatalf("период = %s..%s", metrics.From, metrics.To)
	}
}

func TestPlatformMetricsAIDisabled(t *testing.T) {
	service := newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{})
	service.SetMetricsProviders(
		fakeUserCounter{count: 1},
		fakeSessionCounter{count: 2},
		fakePendingCounter{count: 0},
		nil,
	)

	metrics, err := service.Metrics(context.Background(), time.Now(), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("метрики: %v", err)
	}
	if metrics.AICost != 0 {
		t.Fatalf("стоимость AI = %v, ожидался ноль", metrics.AICost)
	}
}

func TestPlatformMetricsProviderError(t *testing.T) {
	service := newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{})
	service.SetMetricsProviders(
		fakeUserCounter{err: errors.New("сбой")},
		fakeSessionCounter{count: 1},
		fakePendingCounter{count: 1},
		nil,
	)

	if _, err := service.Metrics(context.Background(), time.Now(), time.Now()); err == nil {
		t.Fatal("ожидалась ошибка источника")
	}
}
