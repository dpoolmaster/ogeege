package learning

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/billing"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

// fakeEntitlements управляет правами и лимитами в тестах.
type fakeEntitlements struct {
	features map[string]bool
	limits   map[string]int
	used     map[string]int
	consumed int
	err      error
}

func (f *fakeEntitlements) HasFeature(_ context.Context, _, _ uuid.UUID, feature string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}

	return f.features[feature], nil
}

func (f *fakeEntitlements) Consume(_ context.Context, _ uuid.UUID, feature string, limit int) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	if f.used == nil {
		f.used = map[string]int{}
	}
	if f.used[feature] >= limit {
		return false, nil
	}
	f.used[feature]++
	f.consumed++

	return true, nil
}

func (f *fakeEntitlements) Usage(_ context.Context, _ uuid.UUID, feature string) (int, error) {
	if f.err != nil {
		return 0, f.err
	}

	return f.used[feature], nil
}

func (f *fakeEntitlements) Entitlements(_ context.Context, _, _ uuid.UUID) (billing.EntitlementView, error) {
	if f.err != nil {
		return billing.EntitlementView{}, f.err
	}
	features := make([]string, 0, len(f.features))
	for feature, allowed := range f.features {
		if allowed {
			features = append(features, feature)
		}
	}

	return billing.EntitlementView{Features: features, Limits: f.limits}, nil
}

// limitRepo переопределяет только нужные методы репозитория.
type limitRepo struct {
	Repository
	trials    int
	answer    *Answer
	unlocked  int
	sessions  map[uuid.UUID]*Session
	unlockErr error
}

func (r *limitRepo) CountTrialSessions(context.Context, db.Querier, uuid.UUID, uuid.UUID) (int, error) {
	return r.trials, nil
}

func (r *limitRepo) GetAnswerByItem(context.Context, db.Querier, uuid.UUID) (*Answer, error) {
	if r.answer == nil {
		return nil, ErrNotFound
	}

	return r.answer, nil
}

func (r *limitRepo) UnlockLockedAnswers(_ context.Context, _ db.Querier, _, _ uuid.UUID) ([]uuid.UUID, error) {
	if r.unlockErr != nil {
		return nil, r.unlockErr
	}
	if r.unlocked > 0 {
		return nil, nil
	}
	r.unlocked++

	return []uuid.UUID{uuid.New()}, nil
}

func (r *limitRepo) GetSession(_ context.Context, _ db.Querier, id uuid.UUID) (*Session, error) {
	if r.sessions != nil {
		if session, ok := r.sessions[id]; ok {
			return session, nil
		}
	}

	return &Session{ID: id, Status: SessionInProgress}, nil
}

func limitTestService(repo Repository, entitlements EntitlementsProvider) *Service {
	service := NewService(repo, nil, fakeTx{}, clock.New(), nil, nil, nil, testLogger())
	service.SetEntitlements(entitlements)

	return service
}

func TestTrialLimitReached(t *testing.T) {
	userID := uuid.New()
	examID := uuid.New()

	tests := []struct {
		name      string
		entitled  bool
		trials    int
		wantLimit bool
	}{
		{name: "первый пробник", entitled: false, trials: 0, wantLimit: false},
		{name: "повторный отклонён", entitled: false, trials: 1, wantLimit: true},
		{name: "подписка снимает лимит", entitled: true, trials: 5, wantLimit: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &limitRepo{trials: tt.trials}
			service := limitTestService(repo, &fakeEntitlements{features: map[string]bool{billing.FeatureUnlimitedTrials: tt.entitled}})
			got, err := service.trialLimitReached(context.Background(), userID, examID)
			if err != nil {
				t.Fatalf("trialLimitReached: %v", err)
			}
			if got != tt.wantLimit {
				t.Fatalf("limit = %v, ожидалось %v", got, tt.wantLimit)
			}
		})
	}
}

func TestPracticeLimit(t *testing.T) {
	userID := uuid.New()
	examID := uuid.New()
	itemID := uuid.New()

	t.Run("в пределах лимита", func(t *testing.T) {
		entitlements := &fakeEntitlements{features: map[string]bool{}, limits: map[string]int{billing.FeaturePracticeCheck: 2}}
		service := limitTestService(&limitRepo{}, entitlements)
		ok, err := service.consumePracticeCheck(context.Background(), userID, examID, itemID)
		if err != nil || !ok {
			t.Fatalf("ожидалось разрешение: ok=%v err=%v", ok, err)
		}
		if entitlements.consumed != 1 {
			t.Fatalf("счётчик = %d", entitlements.consumed)
		}
	})

	t.Run("исчерпан", func(t *testing.T) {
		entitlements := &fakeEntitlements{
			features: map[string]bool{},
			limits:   map[string]int{billing.FeaturePracticeCheck: 1},
			used:     map[string]int{billing.FeaturePracticeCheck: 1},
		}
		service := limitTestService(&limitRepo{}, entitlements)
		ok, err := service.consumePracticeCheck(context.Background(), userID, examID, itemID)
		if err != nil || ok {
			t.Fatalf("ожидался отказ: ok=%v err=%v", ok, err)
		}
	})

	t.Run("повторная отправка не расходует лимит", func(t *testing.T) {
		entitlements := &fakeEntitlements{features: map[string]bool{}, limits: map[string]int{billing.FeaturePracticeCheck: 1}}
		service := limitTestService(&limitRepo{answer: &Answer{Status: AnswerChecked}}, entitlements)
		ok, err := service.consumePracticeCheck(context.Background(), userID, examID, itemID)
		if err != nil || !ok {
			t.Fatalf("ожидалось разрешение: ok=%v err=%v", ok, err)
		}
		if entitlements.consumed != 0 {
			t.Fatal("повторная отправка не должна увеличивать счётчик")
		}
	})

	t.Run("подписка снимает лимит", func(t *testing.T) {
		entitlements := &fakeEntitlements{features: map[string]bool{billing.FeaturePracticeCheck: true}, limits: map[string]int{billing.FeaturePracticeCheck: 1}}
		service := limitTestService(&limitRepo{}, entitlements)
		ok, err := service.consumePracticeCheck(context.Background(), userID, examID, itemID)
		if err != nil || !ok {
			t.Fatalf("ожидалось разрешение: ok=%v err=%v", ok, err)
		}
		if entitlements.consumed != 0 {
			t.Fatal("с подпиской счётчик не расходуется")
		}
	})
}

func TestPracticeLimitExhausted(t *testing.T) {
	userID := uuid.New()
	examID := uuid.New()
	entitlements := &fakeEntitlements{
		features: map[string]bool{},
		limits:   map[string]int{billing.FeaturePracticeCheck: 3},
		used:     map[string]int{billing.FeaturePracticeCheck: 3},
	}
	service := limitTestService(&limitRepo{}, entitlements)
	exhausted, err := service.practiceLimitExhausted(context.Background(), userID, examID)
	if err != nil {
		t.Fatalf("practiceLimitExhausted: %v", err)
	}
	if !exhausted {
		t.Fatal("лимит должен считаться исчерпанным")
	}
}

func TestBuildResultPartial(t *testing.T) {
	sessionID := uuid.New()
	lockedItem := SessionItem{ID: uuid.New(), Position: 1, MaxPoints: 2}
	checkedItem := SessionItem{ID: uuid.New(), Position: 2, MaxPoints: 1}
	items := []SessionItem{lockedItem, checkedItem}
	correct := true
	answers := map[uuid.UUID]Answer{
		lockedItem.ID:  {ID: uuid.New(), SessionItemID: lockedItem.ID, Status: AnswerLocked, RawAnswer: "решение"},
		checkedItem.ID: {ID: uuid.New(), SessionItemID: checkedItem.ID, Status: AnswerChecked, AwardedPoints: 1, IsCorrect: &correct},
	}

	result, payloadRaw := buildResult(sessionID, items, answers)
	if result.PrimaryScore != 1 {
		t.Fatalf("первичный балл = %v, ожидалось 1", result.PrimaryScore)
	}
	if result.MaxScore != 1 {
		t.Fatalf("максимальный балл = %v, ожидалось 1 (без заблокированного)", result.MaxScore)
	}
	var payload breakdownPayload
	if err := json.Unmarshal(payloadRaw, &payload); err != nil {
		t.Fatalf("разобрать разбивку: %v", err)
	}
	if payload.Locked != 1 {
		t.Fatalf("число заблокированных = %d", payload.Locked)
	}
	if !hasLockedExtendedAnswers(items, answers) {
		t.Fatal("ожидалось наличие заблокированного ответа")
	}
	if hasPendingExtendedAnswers(items, answers) {
		t.Fatal("заблокированный ответ не считается ожидающим проверки")
	}
}

func TestUnlockExtendedReviewIdempotent(t *testing.T) {
	userID := uuid.New()
	examID := uuid.New()
	repo := &limitRepo{}
	service := limitTestService(repo, &fakeEntitlements{features: map[string]bool{}})

	count, err := service.UnlockExtendedReview(context.Background(), userID, examID)
	if err != nil {
		t.Fatalf("UnlockExtendedReview: %v", err)
	}
	if count != 1 {
		t.Fatalf("разблокировано = %d, ожидалось 1", count)
	}
	repeat, err := service.UnlockExtendedReview(context.Background(), userID, examID)
	if err != nil {
		t.Fatalf("повторный вызов: %v", err)
	}
	if repeat != 0 {
		t.Fatalf("повторный вызов разблокировал %d ответов", repeat)
	}
}

func TestSaveAnswerLockedWithoutExtendedReview(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	sessionID := uuid.New()
	itemID := uuid.New()
	examID := uuid.New()

	snapshot, err := json.Marshal(TaskSnapshot{AnswerSpec: json.RawMessage(`{"kind":"extended"}`), MaxPoints: 2})
	if err != nil {
		t.Fatalf("снимок: %v", err)
	}
	repo := &saveAnswerRepo{
		session: &Session{ID: sessionID, UserID: userID, ExamID: examID, Kind: SessionKindPractice, Status: SessionInProgress},
		item:    &SessionItem{ID: itemID, SessionID: sessionID, Position: 1, TaskSnapshot: snapshot, MaxPoints: 2},
	}
	service := limitTestService(repo, &fakeEntitlements{features: map[string]bool{}})
	result, err := service.SaveAnswer(ctx, userID, sessionID, itemID, "решение")
	if err != nil {
		t.Fatalf("SaveAnswer: %v", err)
	}
	if result.Status != AnswerLocked {
		t.Fatalf("статус = %s, ожидался locked", result.Status)
	}
	if repo.saved == nil || repo.saved.Status != AnswerLocked {
		t.Fatal("ответ должен сохраняться заблокированным")
	}
}

// saveAnswerRepo переопределяет чтение сессии и запись ответа.
type saveAnswerRepo struct {
	Repository
	session *Session
	item    *SessionItem
	saved   *Answer
}

func (r *saveAnswerRepo) GetSessionByUser(context.Context, db.Querier, uuid.UUID, uuid.UUID) (*Session, error) {
	return r.session, nil
}

func (r *saveAnswerRepo) GetSessionItem(context.Context, db.Querier, uuid.UUID, uuid.UUID) (*SessionItem, error) {
	return r.item, nil
}

func (r *saveAnswerRepo) UpsertAnswer(_ context.Context, _ db.Querier, answer *Answer) error {
	r.saved = answer

	return nil
}

func (r *saveAnswerRepo) MarkSessionItemAnswered(context.Context, db.Querier, uuid.UUID) error {
	return nil
}

func (r *saveAnswerRepo) ListSessionItems(context.Context, db.Querier, uuid.UUID) ([]SessionItem, error) {
	return []SessionItem{*r.item}, nil
}
