package content

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type theoryDeleteRepo struct {
	Repository
	theory  *Theory
	deleted bool
}

func (r *theoryDeleteRepo) GetTheory(_ context.Context, _ db.Querier, id uuid.UUID) (*Theory, error) {
	if r.theory == nil || r.theory.ID != id {
		return nil, ErrNotFound
	}
	return r.theory, nil
}

func (r *theoryDeleteRepo) DeleteTheory(_ context.Context, _ db.Querier, _ uuid.UUID) error {
	r.deleted = true
	return nil
}

func TestDeleteTheoryVersion(t *testing.T) {
	id := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		theory  *Theory
		wantErr error
		deleted bool
	}{
		{name: "черновик", theory: &Theory{ID: id, Status: StatusDraft}, deleted: true},
		{name: "архивная", theory: &Theory{ID: id, Status: StatusArchived}, deleted: true},
		{name: "опубликованная", theory: &Theory{ID: id, Status: StatusPublished}, wantErr: ErrConflict},
		{name: "нет версии", wantErr: ErrNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &theoryDeleteRepo{theory: tt.theory}
			service := newTheoryService(t, repo)

			err := service.DeleteTheoryVersion(context.Background(), id)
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
