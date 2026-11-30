package learning

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

type inspectRepo struct {
	Repository
	session      *Session
	items        []SessionItem
	answers      []Answer
	result       *SessionResult
	summaries    []SessionSummary
	answer       *Answer
	itemByID     *SessionItem
	lastUserID   uuid.UUID
	lastLimit    int
	listSessions bool
}

func (r *inspectRepo) GetSession(context.Context, db.Querier, uuid.UUID) (*Session, error) {
	if r.session == nil {
		return nil, ErrNotFound
	}

	return r.session, nil
}

func (r *inspectRepo) ListSessionItems(context.Context, db.Querier, uuid.UUID) ([]SessionItem, error) {
	return r.items, nil
}

func (r *inspectRepo) ListAnswers(context.Context, db.Querier, uuid.UUID) ([]Answer, error) {
	return r.answers, nil
}

func (r *inspectRepo) GetSessionResult(context.Context, db.Querier, uuid.UUID) (*SessionResult, error) {
	if r.result == nil {
		return nil, ErrNotFound
	}

	return r.result, nil
}

func (r *inspectRepo) GetAnswer(context.Context, db.Querier, uuid.UUID) (*Answer, error) {
	if r.answer == nil {
		return nil, ErrNotFound
	}

	return r.answer, nil
}

func (r *inspectRepo) GetSessionItemByID(context.Context, db.Querier, uuid.UUID) (*SessionItem, error) {
	if r.itemByID == nil {
		return nil, ErrNotFound
	}

	return r.itemByID, nil
}

func (r *inspectRepo) ListSessionsByUser(_ context.Context, _ db.Querier, userID uuid.UUID, limit int) ([]SessionSummary, error) {
	r.listSessions = true
	r.lastUserID = userID
	r.lastLimit = limit

	return r.summaries, nil
}

func inspectSnapshot(t *testing.T) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(TaskSnapshot{TaskID: uuid.Must(uuid.NewV7()), StatementMD: "Условие"})
	if err != nil {
		t.Fatalf("собрать снимок: %v", err)
	}

	return raw
}

func TestInspectSession(t *testing.T) {
	sessionID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	result := &SessionResult{SessionID: sessionID, PrimaryScore: 4, MaxScore: 10}
	now := time.Now()

	tests := []struct {
		name        string
		repo        *inspectRepo
		wantItems   int
		wantResult  bool
		wantAnswers int
		wantErr     error
	}{
		{
			name: "завершённая сессия с результатом",
			repo: &inspectRepo{
				session: &Session{ID: sessionID, Status: SessionCompleted, StartedAt: now, CreatedAt: now},
				items:   []SessionItem{{ID: itemID, SessionID: sessionID, Position: 1, TaskSnapshot: inspectSnapshot(t)}},
				answers: []Answer{{ID: uuid.Must(uuid.NewV7()), SessionItemID: itemID}},
				result:  result,
			},
			wantItems:   1,
			wantResult:  true,
			wantAnswers: 1,
		},
		{
			name: "незавершённая сессия без результата",
			repo: &inspectRepo{
				session: &Session{ID: sessionID, Status: SessionInProgress, StartedAt: now, CreatedAt: now},
				items:   []SessionItem{{ID: itemID, SessionID: sessionID, Position: 1, TaskSnapshot: inspectSnapshot(t)}},
			},
			wantItems: 1,
		},
		{
			name:    "сессия не найдена",
			repo:    &inspectRepo{},
			wantErr: ErrNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := NewService(tt.repo, nil, nil, clock.New(), nil, nil, nil, testLogger())

			got, err := service.InspectSession(context.Background(), sessionID)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ошибка = %v, ожидалось %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				return
			}
			if len(got.Items) != tt.wantItems {
				t.Fatalf("элементов = %d, ожидалось %d", len(got.Items), tt.wantItems)
			}
			if (got.Result != nil) != tt.wantResult {
				t.Fatalf("результат = %v, ожидалось наличие %v", got.Result, tt.wantResult)
			}
			answered := 0
			for _, item := range got.Items {
				if item.Answer != nil {
					answered++
				}
			}
			if answered != tt.wantAnswers {
				t.Fatalf("ответов = %d, ожидалось %d", answered, tt.wantAnswers)
			}
		})
	}
}

func TestInspectSessionByAnswer(t *testing.T) {
	sessionID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	answerID := uuid.Must(uuid.NewV7())
	repo := &inspectRepo{
		session:  &Session{ID: sessionID, Status: SessionInProgress, StartedAt: time.Now(), CreatedAt: time.Now()},
		items:    []SessionItem{{ID: itemID, SessionID: sessionID, Position: 1, TaskSnapshot: inspectSnapshot(t)}},
		answer:   &Answer{ID: answerID, SessionItemID: itemID},
		itemByID: &SessionItem{ID: itemID, SessionID: sessionID},
	}
	service := NewService(repo, nil, nil, clock.New(), nil, nil, nil, testLogger())

	got, err := service.InspectSessionByAnswer(context.Background(), answerID)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if got.Session.ID != sessionID {
		t.Fatalf("сессия = %s, ожидалась %s", got.Session.ID, sessionID)
	}
}

func TestListUserSessions(t *testing.T) {
	userID := uuid.Must(uuid.NewV7())
	repo := &inspectRepo{summaries: []SessionSummary{{ID: uuid.Must(uuid.NewV7()), Kind: SessionKindPractice}}}
	service := NewService(repo, nil, nil, clock.New(), nil, nil, nil, testLogger())

	got, err := service.ListUserSessions(context.Background(), userID, 10)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("сессий = %d, ожидалась 1", len(got))
	}
	if !repo.listSessions || repo.lastUserID != userID || repo.lastLimit != 10 {
		t.Fatalf("параметры выборки переданы неверно: %+v", repo)
	}
}
