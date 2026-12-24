package content

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

type attachKimTopicsFromFopRepo struct {
	Repository
	kim         *KimNumber
	result      KimFopTopicsResult
	err         error
	calledID    uuid.UUID
	attachCalls int
}

func (r *attachKimTopicsFromFopRepo) GetKimNumber(_ context.Context, _ db.Querier, id uuid.UUID) (*KimNumber, error) {
	if r.kim == nil || r.kim.ID != id {
		return nil, ErrNotFound
	}
	return r.kim, nil
}

func (r *attachKimTopicsFromFopRepo) AttachKimTopicsFromFop(_ context.Context, _ db.Querier, kimNumberID uuid.UUID) (KimFopTopicsResult, error) {
	r.attachCalls++
	r.calledID = kimNumberID
	if r.err != nil {
		return KimFopTopicsResult{}, r.err
	}
	return r.result, nil
}

func TestAttachKimTopicsFromFopService(t *testing.T) {
	kimID := uuid.Must(uuid.NewV7())
	repoErr := errors.New("ошибка запроса")

	tests := []struct {
		name       string
		kimExists  bool
		result     KimFopTopicsResult
		repoErr    error
		want       KimFopTopicsResult
		wantErr    error
		wantCalled bool
	}{
		{
			name:       "успешное добавление",
			kimExists:  true,
			result:     KimFopTopicsResult{Added: 2, Existing: 1},
			want:       KimFopTopicsResult{Added: 2, Existing: 1},
			wantCalled: true,
		},
		{
			name:       "ноль добавленных",
			kimExists:  true,
			result:     KimFopTopicsResult{Added: 0, Existing: 0},
			want:       KimFopTopicsResult{},
			wantCalled: true,
		},
		{
			name:      "номер КИМ не найден",
			kimExists: false,
			wantErr:   ErrNotFound,
		},
		{
			name:       "ошибка операции",
			kimExists:  true,
			repoErr:    repoErr,
			wantErr:    repoErr,
			wantCalled: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &attachKimTopicsFromFopRepo{result: tt.result, err: tt.repoErr}
			if tt.kimExists {
				repo.kim = &KimNumber{ID: kimID}
			}
			service := NewService(repo, nil, fakeTx{}, fixedClock{}, nil, discardLogger())

			got, err := service.AttachKimTopicsFromFop(context.Background(), kimID)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("ошибка = %v, ожидалась %v", err, tt.wantErr)
				}
			} else if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if got != tt.want {
				t.Fatalf("результат = %+v, ожидался %+v", got, tt.want)
			}
			if tt.wantCalled {
				if repo.attachCalls != 1 || repo.calledID != kimID {
					t.Fatalf("операция вызвана %d раз с id %s", repo.attachCalls, repo.calledID)
				}
			} else if repo.attachCalls != 0 {
				t.Fatalf("операция вызвана %d раз, не ожидалась", repo.attachCalls)
			}
		})
	}
}
