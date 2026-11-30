package content

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type variantDeleteRepo struct {
	Repository
	variant *Variant
	deleted bool
}

func (r *variantDeleteRepo) GetVariant(_ context.Context, _ db.Querier, id uuid.UUID) (*Variant, error) {
	if r.variant == nil || r.variant.ID != id {
		return nil, ErrNotFound
	}
	return r.variant, nil
}

func (r *variantDeleteRepo) DeleteVariant(_ context.Context, _ db.Querier, _ uuid.UUID) error {
	r.deleted = true
	return nil
}

func TestDeleteVariant(t *testing.T) {
	id := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		status  Status
		wantErr error
		deleted bool
	}{
		{name: "черновик", status: StatusDraft, deleted: true},
		{name: "опубликованный", status: StatusPublished, wantErr: ErrConflict},
		{name: "архивный", status: StatusArchived, wantErr: ErrConflict},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &variantDeleteRepo{variant: &Variant{ID: id, Status: tt.status}}
			service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

			err := service.DeleteVariant(context.Background(), id)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("ошибка = %v, ожидалось %v", err, tt.wantErr)
				}
			} else if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if repo.deleted != tt.deleted {
				t.Fatalf("удаление = %v, ожидалось %v", repo.deleted, tt.deleted)
			}
		})
	}
}
