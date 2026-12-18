package seed

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/db"
)

type draftTheoryRepo struct {
	content.Repository
	topic        *content.Topic
	versions     []content.Theory
	created      *content.Theory
	statusChange int
}

func (r *draftTheoryRepo) GetTopic(_ context.Context, _ db.Querier, id uuid.UUID) (*content.Topic, error) {
	if r.topic == nil || r.topic.ID != id {
		return nil, content.ErrNotFound
	}

	return r.topic, nil
}

func (r *draftTheoryRepo) ListTheoryVersions(_ context.Context, _ db.Querier, _ uuid.UUID) ([]content.Theory, error) {
	return r.versions, nil
}

func (r *draftTheoryRepo) GetLatestTheoryVersion(_ context.Context, _ db.Querier, _ uuid.UUID) (int, error) {
	return len(r.versions), nil
}

func (r *draftTheoryRepo) CreateTheory(_ context.Context, _ db.Querier, theory *content.Theory) error {
	copied := *theory
	r.created = &copied
	r.versions = append(r.versions, copied)
	return nil
}

func (r *draftTheoryRepo) SetTheoryStatus(_ context.Context, _ db.Querier, _ uuid.UUID, _ content.Status, _ time.Time) error {
	r.statusChange++
	return nil
}

type draftTheoryTx struct{}

func (draftTheoryTx) WithTx(_ context.Context, fn func(q db.Querier) error) error {
	return fn(nil)
}

type draftTheoryClock struct{}

func (draftTheoryClock) Now() time.Time {
	return time.Date(2026, time.November, 27, 12, 0, 0, 0, time.UTC)
}

func TestEnsureTheoryCreatesDraftOnly(t *testing.T) {
	topic := content.Topic{ID: uuid.Must(uuid.NewV7()), Code: "numbers", Title: "Числа и вычисления"}
	repo := &draftTheoryRepo{topic: &topic}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	service := content.NewService(repo, nil, draftTheoryTx{}, draftTheoryClock{}, nil, logger)

	if err := ensureTheory(context.Background(), service, topic); err != nil {
		t.Fatalf("создать заглушку теории: %v", err)
	}
	if repo.created == nil {
		t.Fatal("заглушка теории не создана")
	}
	if repo.created.Status != content.StatusDraft {
		t.Fatalf("статус заглушки = %q, ожидался draft", repo.created.Status)
	}
	if repo.statusChange != 0 {
		t.Fatalf("заглушка теории автоматически сменила статус: %d", repo.statusChange)
	}
}
