package review

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

type fakeRepo struct {
	items     []QueueItem
	decisions map[uuid.UUID]*Decision
	appeals   map[uuid.UUID]*Appeal
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{decisions: make(map[uuid.UUID]*Decision), appeals: make(map[uuid.UUID]*Appeal)}
}

func (f *fakeRepo) InsertQueue(_ context.Context, _ db.Querier, item *QueueItem) (bool, error) {
	for _, existing := range f.items {
		if existing.Kind == item.Kind && existing.RefID == item.RefID {
			return false, nil
		}
	}
	f.items = append(f.items, *item)
	return true, nil
}
func (f *fakeRepo) GetQueue(_ context.Context, _ db.Querier, id uuid.UUID) (*QueueItem, error) {
	for i := range f.items {
		if f.items[i].ID == id {
			return &f.items[i], nil
		}
	}
	return nil, ErrNotFound
}
func (f *fakeRepo) GetQueueForUpdate(ctx context.Context, q db.Querier, id uuid.UUID) (*QueueItem, error) {
	return f.GetQueue(ctx, q, id)
}
func (f *fakeRepo) ListQueue(_ context.Context, _ db.Querier, filter ListFilter) ([]QueueItem, error) {
	var result []QueueItem
	for _, item := range f.items {
		if filter.Status != nil && item.Status != *filter.Status {
			continue
		}
		if filter.Kind != nil && item.Kind != *filter.Kind {
			continue
		}
		result = append(result, item)
	}
	return result, nil
}
func (f *fakeRepo) CountPending(_ context.Context, _ db.Querier) (int, error) {
	return 0, nil
}

func (f *fakeRepo) ListByRef(_ context.Context, _ db.Querier, refID uuid.UUID) ([]QueueItem, error) {
	var result []QueueItem
	for _, item := range f.items {
		if item.RefID == refID {
			result = append(result, item)
		}
	}
	return result, nil
}
func (f *fakeRepo) Assign(_ context.Context, _ db.Querier, id, reviewerID uuid.UUID, now time.Time) (*QueueItem, error) {
	for i := range f.items {
		item := &f.items[i]
		if item.ID != id {
			continue
		}
		allowed := (item.Status == StatusPending || item.Status == StatusExpired) && item.AssigneeID == nil
		allowed = allowed || item.Status == StatusReturned
		allowed = allowed || ((item.Status == StatusAssigned || item.Status == StatusInReview) && item.AssigneeID != nil && *item.AssigneeID == reviewerID)
		if !allowed {
			return nil, ErrNotFound
		}
		item.AssigneeID = &reviewerID
		item.AssignedAt = &now
		if item.Status == StatusReturned || item.Status == StatusInReview {
			item.Status = StatusInReview
		} else {
			item.Status = StatusAssigned
		}
		return item, nil
	}
	return nil, ErrNotFound
}
func (f *fakeRepo) MarkReturned(_ context.Context, _ db.Querier, id, reviewerID uuid.UUID, now time.Time) (*QueueItem, error) {
	for i := range f.items {
		item := &f.items[i]
		if item.ID != id {
			continue
		}
		if item.AssigneeID == nil || *item.AssigneeID != reviewerID || (item.Status != StatusAssigned && item.Status != StatusInReview) {
			return nil, ErrNotFound
		}
		item.Status = StatusReturned
		item.UpdatedAt = now
		return item, nil
	}
	return nil, ErrNotFound
}

func (f *fakeRepo) MarkDecided(_ context.Context, _ db.Querier, id uuid.UUID, now time.Time) error {
	for i := range f.items {
		if f.items[i].ID == id {
			f.items[i].Status = StatusDecided
			f.items[i].DecidedAt = &now
		}
	}
	return nil
}
func (f *fakeRepo) MarkExpired(_ context.Context, _ db.Querier, now time.Time) (int, error) {
	count := 0
	for i := range f.items {
		item := &f.items[i]
		if item.SLAAt != nil && item.SLAAt.Before(now) && item.Status != StatusDecided {
			item.Status = StatusExpired
			count++
		}
	}
	return count, nil
}
func (f *fakeRepo) InsertDecision(_ context.Context, _ db.Querier, decision *Decision) (bool, error) {
	if _, ok := f.decisions[decision.QueueID]; ok {
		return false, nil
	}
	f.decisions[decision.QueueID] = decision
	return true, nil
}
func (f *fakeRepo) GetDecision(_ context.Context, _ db.Querier, queueID uuid.UUID) (*Decision, error) {
	decision, ok := f.decisions[queueID]
	if !ok {
		return nil, ErrNotFound
	}
	return decision, nil
}
func (f *fakeRepo) InsertAppeal(_ context.Context, _ db.Querier, appeal *Appeal) error {
	for _, existing := range f.appeals {
		if existing.AnswerID == appeal.AnswerID && existing.Status == "pending" {
			return ErrConflict
		}
	}
	f.appeals[appeal.ID] = appeal
	return nil
}
func (f *fakeRepo) GetActiveAppeal(_ context.Context, _ db.Querier, answerID uuid.UUID) (*Appeal, error) {
	for _, appeal := range f.appeals {
		if appeal.AnswerID == answerID && appeal.Status == "pending" {
			return appeal, nil
		}
	}
	return nil, ErrNotFound
}
func (f *fakeRepo) MarkAppealDecided(_ context.Context, _ db.Querier, id uuid.UUID, now time.Time) error {
	if appeal, ok := f.appeals[id]; ok {
		appeal.Status = "decided"
		appeal.DecidedAt = &now
	}
	return nil
}

type fakeTx struct{}

func (fakeTx) WithTx(ctx context.Context, fn func(db.Querier) error) error {
	return fn(nil)
}

func newTestService(repo Repository) *Service {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	return NewService(repo, nil, fakeTx{}, clock.New(), 48, logger)
}

func TestEnqueuePriorityAndIdempotency(t *testing.T) {
	repo := newFakeRepo()
	service := newTestService(repo)
	answerID := uuid.Must(uuid.NewV7())

	item, created, err := service.Enqueue(context.Background(), EnqueueInput{
		Kind: KindAppeal, RefID: answerID, Snapshot: json.RawMessage(`{"a":1}`), MaxPoints: 2,
	})
	if err != nil || !created {
		t.Fatalf("ошибка: %v, created=%v", err, created)
	}
	if item.Priority != PriorityAppeal {
		t.Fatalf("приоритет = %d", item.Priority)
	}

	again, created, err := service.Enqueue(context.Background(), EnqueueInput{
		Kind: KindAppeal, RefID: answerID, MaxPoints: 2,
	})
	if err != nil || created {
		t.Fatalf("повтор создал дубликат: %v", err)
	}
	if again.ID != item.ID {
		t.Fatalf("идентификатор изменился")
	}
	if len(repo.items) != 1 {
		t.Fatalf("работ = %d", len(repo.items))
	}
}

func TestAssignPreventsSecondReviewer(t *testing.T) {
	repo := newFakeRepo()
	service := newTestService(repo)
	answerID := uuid.Must(uuid.NewV7())
	item, _, err := service.Enqueue(context.Background(), EnqueueInput{Kind: KindLowConfidence, RefID: answerID, MaxPoints: 2})
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}

	first := uuid.Must(uuid.NewV7())
	if _, err := service.Assign(context.Background(), item.ID, first); err != nil {
		t.Fatalf("первое назначение: %v", err)
	}
	second := uuid.Must(uuid.NewV7())
	if _, err := service.Assign(context.Background(), item.ID, second); err != ErrConflict {
		t.Fatalf("ожидался конфликт, получено %v", err)
	}
}

func TestDecideValidatesMaxAndRecordsChange(t *testing.T) {
	repo := newFakeRepo()
	service := newTestService(repo)
	answerID := uuid.Must(uuid.NewV7())
	item, _, err := service.Enqueue(context.Background(), EnqueueInput{
		Kind: KindLowConfidence, RefID: answerID, MaxPoints: 2,
		AIDraft: json.RawMessage(`{"awarded_points":1}`),
	})
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	reviewer := uuid.Must(uuid.NewV7())
	if _, err := service.Decide(context.Background(), DecideInput{QueueID: item.ID, ReviewerID: reviewer, AwardedPoints: 3}); err == nil {
		t.Fatal("балл выше максимума должен отклоняться")
	}
	decision, err := service.Decide(context.Background(), DecideInput{QueueID: item.ID, ReviewerID: reviewer, AwardedPoints: 2})
	if err != nil {
		t.Fatalf("решение: %v", err)
	}
	if !decision.ChangedFromAI || decision.AIPoints == nil || *decision.AIPoints != 1 {
		t.Fatalf("решение = %+v", decision)
	}
	if _, err := service.Decide(context.Background(), DecideInput{QueueID: item.ID, ReviewerID: reviewer, AwardedPoints: 2}); err != ErrConflict {
		t.Fatalf("повторное решение должно отклоняться, получено %v", err)
	}
}

func TestAppealRejectsSecondActive(t *testing.T) {
	repo := newFakeRepo()
	service := newTestService(repo)
	answerID := uuid.Must(uuid.NewV7())
	userID := uuid.Must(uuid.NewV7())

	if _, _, err := service.EnqueueAppeal(context.Background(), AppealInput{AnswerID: answerID, UserID: userID, Comment: "не согласен", MaxPoints: 2}); err != nil {
		t.Fatalf("первая апелляция: %v", err)
	}
	if _, _, err := service.EnqueueAppeal(context.Background(), AppealInput{AnswerID: answerID, UserID: userID, Comment: "ещё раз", MaxPoints: 2}); err != ErrConflict {
		t.Fatalf("ожидался конфликт, получено %v", err)
	}
	appeal, err := service.ActiveAppeal(context.Background(), answerID)
	if err != nil || appeal.Comment != "не согласен" {
		t.Fatalf("апелляция = %+v, ошибка = %v", appeal, err)
	}
}

func TestMarkExpired(t *testing.T) {
	repo := newFakeRepo()
	service := newTestService(repo)
	answerID := uuid.Must(uuid.NewV7())
	item, _, err := service.Enqueue(context.Background(), EnqueueInput{Kind: KindAudit, RefID: answerID, MaxPoints: 2})
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	past := time.Now().Add(-time.Hour)
	repo.items[0].SLAAt = &past
	count, err := service.MarkExpired(context.Background())
	if err != nil || count != 1 {
		t.Fatalf("count=%d, ошибка=%v", count, err)
	}
	updated, err := service.Get(context.Background(), item.ID)
	if err != nil || updated.Status != StatusExpired {
		t.Fatalf("статус = %v, ошибка = %v", updated.Status, err)
	}
}

func TestReturnMakesWorkAvailableAgain(t *testing.T) {
	repo := newFakeRepo()
	service := newTestService(repo)
	answerID := uuid.Must(uuid.NewV7())
	item, _, err := service.Enqueue(context.Background(), EnqueueInput{Kind: KindLowConfidence, RefID: answerID, MaxPoints: 2})
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	first := uuid.Must(uuid.NewV7())
	if _, err := service.Assign(context.Background(), item.ID, first); err != nil {
		t.Fatalf("назначение: %v", err)
	}
	returned, err := service.Return(context.Background(), item.ID, first)
	if err != nil || returned.Status != StatusReturned {
		t.Fatalf("возврат = %+v, ошибка = %v", returned, err)
	}
	second := uuid.Must(uuid.NewV7())
	assigned, err := service.Assign(context.Background(), item.ID, second)
	if err != nil || assigned.Status != StatusInReview || assigned.AssigneeID == nil || *assigned.AssigneeID != second {
		t.Fatalf("повторное назначение = %+v, ошибка = %v", assigned, err)
	}
}
