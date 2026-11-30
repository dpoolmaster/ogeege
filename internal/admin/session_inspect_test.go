package admin

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/learning"
	"oge-ege/internal/review"
)

type fakeSessionInspector struct {
	inspection *learning.SessionInspection
	summaries  []learning.SessionSummary
	err        error
}

func (f *fakeSessionInspector) InspectSession(context.Context, uuid.UUID) (*learning.SessionInspection, error) {
	if f.err != nil {
		return nil, f.err
	}

	return f.inspection, nil
}

func (f *fakeSessionInspector) InspectSessionByAnswer(context.Context, uuid.UUID) (*learning.SessionInspection, error) {
	if f.err != nil {
		return nil, f.err
	}

	return f.inspection, nil
}

func (f *fakeSessionInspector) ListUserSessions(context.Context, uuid.UUID, int) ([]learning.SessionSummary, error) {
	if f.err != nil {
		return nil, f.err
	}

	return f.summaries, nil
}

func testInspection(sessionID uuid.UUID) *learning.SessionInspection {
	return &learning.SessionInspection{
		Session: learning.Session{
			ID: sessionID, UserID: uuid.Must(uuid.NewV7()), ExamID: uuid.Must(uuid.NewV7()),
			Kind: learning.SessionKindPractice, Status: learning.SessionInProgress,
			StartedAt: time.Now(), CreatedAt: time.Now(),
		},
		Items: []learning.SessionItemView{
			{
				Item: learning.SessionItem{
					ID: uuid.Must(uuid.NewV7()), SessionID: sessionID, Position: 1,
					MaxPoints: 2, Status: learning.SessionItemPending,
				},
				Snapshot: learning.TaskSnapshot{StatementMD: "Условие задания"},
			},
		},
	}
}

func TestInspectSessionAccess(t *testing.T) {
	sessionID := uuid.Must(uuid.NewV7())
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
			repo := &fakeAuditRepo{}
			service := newAdminService(&fakeContent{}, newFakeUsers(), repo)
			service.SetSessionInspector(&fakeSessionInspector{inspection: testInspection(sessionID)})

			_, err := service.InspectSession(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: tt.role}, sessionID)
			if tt.wantErr {
				if !errors.Is(err, ErrForbidden) {
					t.Fatalf("ошибка = %v, ожидалось ErrForbidden", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if len(repo.entries) != 1 || repo.entries[0].Action != "view_session" || repo.entries[0].Entity != "session" {
				t.Fatalf("аудит не записан: %+v", repo.entries)
			}
			if repo.entries[0].EntityID == nil || *repo.entries[0].EntityID != sessionID {
				t.Fatalf("аудит указывает не на ту сессию: %+v", repo.entries[0])
			}
		})
	}
}

func TestInspectSessionAuditFailure(t *testing.T) {
	sessionID := uuid.Must(uuid.NewV7())
	service := newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{err: errors.New("db down")})
	service.SetSessionInspector(&fakeSessionInspector{inspection: testInspection(sessionID)})

	_, err := service.InspectSession(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, sessionID)
	if err == nil {
		t.Fatal("просмотр должен завершаться ошибкой при сбое аудита")
	}
}

func TestInspectReviewSession(t *testing.T) {
	sessionID := uuid.Must(uuid.NewV7())
	queueID := uuid.Must(uuid.NewV7())
	repo := &fakeAuditRepo{}
	service := newAdminService(&fakeContent{}, newFakeUsers(), repo)
	service.SetSessionInspector(&fakeSessionInspector{inspection: testInspection(sessionID)})
	service.ConfigureIntegrations(&fakePrompts{}, &decidingReviews{item: &review.QueueItem{ID: queueID, RefID: uuid.Must(uuid.NewV7())}}, &fakeLearningAdmin{})

	got, err := service.InspectReviewSession(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, queueID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if got.Session.ID != sessionID {
		t.Fatalf("сессия = %s, ожидалась %s", got.Session.ID, sessionID)
	}
	if len(repo.entries) != 1 {
		t.Fatalf("аудит не записан: %+v", repo.entries)
	}
}

func TestListUserSessionsRequiresAdmin(t *testing.T) {
	userID := uuid.Must(uuid.NewV7())
	service := newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{})
	service.SetSessionInspector(&fakeSessionInspector{summaries: []learning.SessionSummary{{ID: uuid.Must(uuid.NewV7())}}})

	if _, err := service.ListUserSessions(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleMethodist}, userID, 10); !errors.Is(err, ErrForbidden) {
		t.Fatalf("методист: ошибка = %v, ожидалось ErrForbidden", err)
	}
	items, err := service.ListUserSessions(context.Background(), Actor{ID: uuid.Must(uuid.NewV7()), Role: auth.RoleAdmin}, userID, 10)
	if err != nil {
		t.Fatalf("администратор: неожиданная ошибка: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("сессий = %d, ожидалась 1", len(items))
	}
}

func TestAdminSessionRoutes(t *testing.T) {
	sessionID := uuid.Must(uuid.NewV7())
	queueID := uuid.Must(uuid.NewV7())
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	student := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "student@example.ru", Role: auth.RoleStudent, Status: auth.StatusActive}

	t.Run("методист открывает сессию и review-сессию", func(t *testing.T) {
		repo := &fakeAuditRepo{}
		service := newAdminService(&fakeContent{}, newFakeUsers(), repo)
		service.SetSessionInspector(&fakeSessionInspector{inspection: testInspection(sessionID)})
		service.ConfigureIntegrations(&fakePrompts{}, &decidingReviews{item: &review.QueueItem{ID: queueID, RefID: uuid.Must(uuid.NewV7())}}, &fakeLearningAdmin{})
		router := newAdminRouter(methodist, &fakeContent{}, service)

		rec := perform(t, router, http.MethodGet, "/api/admin/sessions/"+sessionID.String(), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("сессия: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("нет запрета кеширования: %q", rec.Header().Get("Cache-Control"))
		}
		if !strings.Contains(rec.Body.String(), "statement_md") {
			t.Fatalf("нет снимка задания: %s", rec.Body.String())
		}

		rec = perform(t, router, http.MethodGet, "/api/admin/reviews/"+queueID.String()+"/session", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("review-сессия: статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("ученик получает отказ", func(t *testing.T) {
		service := newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{})
		service.SetSessionInspector(&fakeSessionInspector{inspection: testInspection(sessionID)})
		router := newAdminRouter(student, &fakeContent{}, service)

		if rec := perform(t, router, http.MethodGet, "/api/admin/sessions/"+sessionID.String(), ""); rec.Code != http.StatusForbidden {
			t.Fatalf("статус = %d", rec.Code)
		}
	})

	t.Run("неизвестная сессия", func(t *testing.T) {
		service := newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{})
		service.SetSessionInspector(&fakeSessionInspector{err: learning.ErrNotFound})
		router := newAdminRouter(methodist, &fakeContent{}, service)

		if rec := perform(t, router, http.MethodGet, "/api/admin/sessions/"+sessionID.String(), ""); rec.Code != http.StatusNotFound {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
	})
}

func TestAdminListUserSessionsRoute(t *testing.T) {
	userID := uuid.Must(uuid.NewV7())
	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	admin := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "admin@example.ru", Role: auth.RoleAdmin, Status: auth.StatusActive}

	service := newAdminService(&fakeContent{}, newFakeUsers(), &fakeAuditRepo{})
	service.SetSessionInspector(&fakeSessionInspector{summaries: []learning.SessionSummary{{ID: uuid.Must(uuid.NewV7()), Kind: learning.SessionKindPractice}}})

	if rec := perform(t, newAdminRouter(methodist, &fakeContent{}, service), http.MethodGet, "/api/admin/users/"+userID.String()+"/sessions", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("методист: статус = %d", rec.Code)
	}
	rec := perform(t, newAdminRouter(admin, &fakeContent{}, service), http.MethodGet, "/api/admin/users/"+userID.String()+"/sessions", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("администратор: статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "items") {
		t.Fatalf("нет списка сессий: %s", rec.Body.String())
	}
}

func TestToSessionInspectionResponse(t *testing.T) {
	sessionID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	correct := true
	inspection := testInspection(sessionID)
	inspection.Items[0].Answer = &learning.Answer{
		ID: uuid.Must(uuid.NewV7()), SessionItemID: itemID, RawAnswer: "2", NormalizedAnswer: "2",
		Status: learning.AnswerChecked, IsCorrect: &correct, AwardedPoints: 2,
		Criteria: []learning.CriterionAward{{Code: "C1", Points: 2}},
	}
	inspection.Result = &learning.SessionResult{SessionID: sessionID, PrimaryScore: 2, MaxScore: 2, Status: learning.ResultFinal}

	response := toSessionInspectionResponse(inspection)
	if response.Session.ID != sessionID {
		t.Fatalf("сессия = %s, ожидалась %s", response.Session.ID, sessionID)
	}
	if len(response.Items) != 1 || response.Items[0].Snapshot.StatementMD != "Условие задания" {
		t.Fatalf("снимок не перенесён: %+v", response.Items)
	}
	if response.Items[0].Answer == nil || response.Items[0].Answer.AwardedPoints != 2 {
		t.Fatalf("ответ не перенесён: %+v", response.Items[0].Answer)
	}
	if response.Result == nil || response.Result.PrimaryScore != 2 {
		t.Fatalf("результат не перенесён: %+v", response.Result)
	}
}
