package content

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestWrapWriteError(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		conflict bool
	}{
		{name: "нарушение внешнего ключа", err: &pgconn.PgError{Code: "23503"}, conflict: true},
		{name: "нарушение уникальности", err: &pgconn.PgError{Code: "23505"}, conflict: true},
		{name: "прочая ошибка", err: errors.New("boom"), conflict: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := wrapWriteError("удалить трек", tt.err)
			if got := errors.Is(err, ErrConflict); got != tt.conflict {
				t.Fatalf("errors.Is(ErrConflict) = %v, ожидалось %v", got, tt.conflict)
			}
		})
	}
}
