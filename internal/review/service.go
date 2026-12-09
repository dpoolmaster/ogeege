package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/ids"
)

// TxManager выполняет функцию в транзакции.
type TxManager interface {
	WithTx(ctx context.Context, fn func(q db.Querier) error) error
}

// Service реализует очередь ручной проверки и апелляции.
type Service struct {
	repo     Repository
	db       db.Querier
	tx       TxManager
	clock    clock.Clock
	slaHours int
	logger   *slog.Logger
}

// NewService создаёт сервис review.
func NewService(repo Repository, database db.Querier, tx TxManager, clk clock.Clock, slaHours int, logger *slog.Logger) *Service {
	if slaHours <= 0 {
		slaHours = 48
	}

	return &Service{repo: repo, db: database, tx: tx, clock: clk, slaHours: slaHours, logger: logger}
}

// Enqueue ставит работу в очередь; повтор с тем же видом не создаёт дубликат.
func (s *Service) Enqueue(ctx context.Context, in EnqueueInput) (*QueueItem, bool, error) {
	if in.RefID == uuid.Nil {
		return nil, false, fmt.Errorf("%w: идентификатор ответа обязателен", ErrInvalid)
	}
	now := s.clock.Now()
	sla := now.Add(time.Duration(s.slaHours) * time.Hour)
	item := &QueueItem{
		Kind:      in.Kind,
		RefID:     in.RefID,
		Priority:  priorityFor(in.Kind),
		Status:    StatusPending,
		Snapshot:  normalizeJSON(in.Snapshot),
		AIDraft:   normalizeJSON(in.AIDraft),
		MaxPoints: in.MaxPoints,
		SLAAt:     &sla,
		CreatedAt: now,
		UpdatedAt: now,
	}
	id, err := ids.New()
	if err != nil {
		return nil, false, err
	}
	item.ID = id

	created, err := s.repo.InsertQueue(ctx, s.db, item)
	if err != nil {
		return nil, false, err
	}
	if created {
		return item, true, nil
	}

	existing, err := s.findByKindRef(ctx, in.Kind, in.RefID)
	if err != nil {
		return nil, false, err
	}

	return existing, false, nil
}

// EnqueueAppeal создаёт апелляцию и ставит её в очередь с высшим приоритетом.
func (s *Service) EnqueueAppeal(ctx context.Context, in AppealInput) (*Appeal, *QueueItem, error) {
	comment := strings.TrimSpace(in.Comment)
	if comment == "" {
		return nil, nil, fmt.Errorf("%w: комментарий апелляции обязателен", ErrInvalid)
	}
	if _, err := s.repo.GetActiveAppeal(ctx, s.db, in.AnswerID); err == nil {
		return nil, nil, ErrConflict
	} else if !errors.Is(err, ErrNotFound) {
		return nil, nil, err
	}

	now := s.clock.Now()
	appeal := &Appeal{
		AnswerID:  in.AnswerID,
		UserID:    in.UserID,
		Comment:   comment,
		Status:    "pending",
		CreatedAt: now,
	}
	id, err := ids.New()
	if err != nil {
		return nil, nil, err
	}
	appeal.ID = id
	if err := s.repo.InsertAppeal(ctx, s.db, appeal); err != nil {
		return nil, nil, err
	}

	item, _, err := s.Enqueue(ctx, EnqueueInput{
		Kind:      KindAppeal,
		RefID:     in.AnswerID,
		Snapshot:  in.Snapshot,
		MaxPoints: in.MaxPoints,
	})
	if err != nil {
		return nil, nil, err
	}

	return appeal, item, nil
}

// List возвращает очередь с фильтрами.
func (s *Service) List(ctx context.Context, filter ListFilter) ([]QueueItem, error) {
	return s.repo.ListQueue(ctx, s.db, filter)
}

// Get возвращает работу по идентификатору.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*QueueItem, error) {
	return s.repo.GetQueue(ctx, s.db, id)
}

// GetTx возвращает работу по идентификатору в переданной транзакции.
func (s *Service) GetTx(ctx context.Context, q db.Querier, id uuid.UUID) (*QueueItem, error) {
	return s.repo.GetQueue(ctx, q, id)
}

// CountPending возвращает число работ, ожидающих ручной проверки.
func (s *Service) CountPending(ctx context.Context) (int, error) {
	return s.repo.CountPending(ctx, s.db)
}

// ListByRef возвращает работы по ответу.
func (s *Service) ListByRef(ctx context.Context, refID uuid.UUID) ([]QueueItem, error) {
	return s.repo.ListByRef(ctx, s.db, refID)
}

// Assign закрепляет работу за методистом без повторной выдачи.
func (s *Service) Assign(ctx context.Context, id, reviewerID uuid.UUID) (*QueueItem, error) {
	item, err := s.repo.Assign(ctx, s.db, id, reviewerID, s.clock.Now())
	if err == nil {
		return item, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if _, getErr := s.repo.GetQueue(ctx, s.db, id); getErr != nil {
		return nil, getErr
	}

	return nil, ErrConflict
}

// Return возвращает работу на повторную проверку.
func (s *Service) Return(ctx context.Context, id, reviewerID uuid.UUID) (*QueueItem, error) {
	item, err := s.repo.MarkReturned(ctx, s.db, id, reviewerID, s.clock.Now())
	if err == nil {
		return item, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if _, getErr := s.repo.GetQueue(ctx, s.db, id); getErr != nil {
		return nil, getErr
	}

	return nil, ErrConflict
}

// Decide сохраняет решение методиста и закрывает работу.
func (s *Service) Decide(ctx context.Context, in DecideInput) (*Decision, error) {
	var decision *Decision
	if err := s.tx.WithTx(ctx, func(q db.Querier) error {
		created, err := s.DecideTx(ctx, q, in)
		if err != nil {
			return err
		}
		decision = created

		return nil
	}); err != nil {
		return nil, err
	}

	return decision, nil
}

// DecideTx сохраняет решение методиста в переданной транзакции.
// Работа блокируется до конца транзакции, чтобы параллельные решения
// по одной работе применялись не более одного раза.
func (s *Service) DecideTx(ctx context.Context, q db.Querier, in DecideInput) (*Decision, error) {
	item, err := s.repo.GetQueueForUpdate(ctx, q, in.QueueID)
	if err != nil {
		return nil, err
	}
	if item.Status == StatusDecided {
		return nil, ErrConflict
	}
	if in.AwardedPoints < 0 || in.AwardedPoints > item.MaxPoints {
		return nil, fmt.Errorf("%w: балл должен быть от 0 до %g", ErrInvalid, item.MaxPoints)
	}

	aiPoints := aiAwarded(item.AIDraft)
	changed := aiPoints == nil || math.Abs(*aiPoints-in.AwardedPoints) > 0.001
	now := s.clock.Now()
	decision := &Decision{
		QueueID:       in.QueueID,
		ReviewerID:    in.ReviewerID,
		AwardedPoints: in.AwardedPoints,
		Comment:       strings.TrimSpace(in.Comment),
		ChangedFromAI: changed,
		AIPoints:      aiPoints,
		CreatedAt:     now,
	}
	id, err := ids.New()
	if err != nil {
		return nil, err
	}
	decision.ID = id

	created, err := s.repo.InsertDecision(ctx, q, decision)
	if err != nil {
		return nil, err
	}
	if !created {
		return nil, ErrConflict
	}
	if err := s.repo.MarkDecided(ctx, q, in.QueueID, now); err != nil {
		return nil, err
	}
	if item.Kind == KindAppeal {
		appeal, err := s.repo.GetActiveAppeal(ctx, q, item.RefID)
		if err == nil {
			if err := s.repo.MarkAppealDecided(ctx, q, appeal.ID, now); err != nil {
				return nil, err
			}
		} else if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}

	return decision, nil
}

// MarkExpired помечает просроченные работы.
func (s *Service) MarkExpired(ctx context.Context) (int, error) {
	return s.repo.MarkExpired(ctx, s.db, s.clock.Now())
}

// ActiveAppeal возвращает активную апелляцию по ответу.
func (s *Service) ActiveAppeal(ctx context.Context, answerID uuid.UUID) (*Appeal, error) {
	return s.repo.GetActiveAppeal(ctx, s.db, answerID)
}

func (s *Service) findByKindRef(ctx context.Context, kind Kind, refID uuid.UUID) (*QueueItem, error) {
	items, err := s.repo.ListByRef(ctx, s.db, refID)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].Kind == kind {
			return &items[i], nil
		}
	}

	return nil, ErrNotFound
}

func priorityFor(kind Kind) int {
	switch kind {
	case KindAppeal:
		return PriorityAppeal
	case KindAudit:
		return PriorityAudit
	default:
		return PriorityNeedsHuman
	}
}

func normalizeJSON(value json.RawMessage) json.RawMessage {
	if len(value) == 0 {
		return json.RawMessage(`{}`)
	}

	return value
}

func aiAwarded(draft json.RawMessage) *float64 {
	var payload struct {
		AwardedPoints *float64 `json:"awarded_points"`
	}
	if err := json.Unmarshal(draft, &payload); err != nil {
		return nil
	}

	return payload.AwardedPoints
}
