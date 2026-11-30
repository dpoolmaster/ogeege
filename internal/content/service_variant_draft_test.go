package content

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type variantStatusRepo struct {
	Repository
	variant *Variant
	status  Status
	updated bool
}

func (r *variantStatusRepo) GetVariant(_ context.Context, _ db.Querier, id uuid.UUID) (*Variant, error) {
	if r.variant == nil || r.variant.ID != id {
		return nil, ErrNotFound
	}
	return r.variant, nil
}

func (r *variantStatusRepo) SetVariantStatus(_ context.Context, _ db.Querier, _ uuid.UUID, status Status, _ time.Time) error {
	r.status = status
	r.updated = true
	return nil
}

func TestDraftVariant(t *testing.T) {
	id := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		status     Status
		wantStatus Status
		wantUpdate bool
	}{
		{name: "опубликованный вариант", status: StatusPublished, wantStatus: StatusDraft, wantUpdate: true},
		{name: "архивный вариант", status: StatusArchived, wantStatus: StatusDraft, wantUpdate: true},
		{name: "уже черновик", status: StatusDraft, wantStatus: StatusDraft, wantUpdate: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &variantStatusRepo{variant: &Variant{ID: id, Status: tt.status}}
			service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

			variant, err := service.DraftVariant(context.Background(), id)
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if variant.Status != tt.wantStatus {
				t.Fatalf("статус варианта = %q, ожидалось %q", variant.Status, tt.wantStatus)
			}
			if repo.updated != tt.wantUpdate {
				t.Fatalf("запись статуса = %v, ожидалось %v", repo.updated, tt.wantUpdate)
			}
		})
	}
}
