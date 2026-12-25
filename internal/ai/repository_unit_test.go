package ai

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestWrapWriteErrorMapsUniqueViolation(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantConf bool
	}{
		{
			name:     "уникальность",
			err:      &pgconn.PgError{Code: "23505"},
			wantConf: true,
		},
		{
			name: "другая ошибка БД",
			err:  &pgconn.PgError{Code: "23503"},
		},
		{
			name: "не ошибка БД",
			err:  errors.New("network"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wrapped := wrapWriteError("операция", tt.err)
			if tt.wantConf != errors.Is(wrapped, ErrConflict) {
				t.Fatalf("ошибка = %v, ожидался конфликт = %t", wrapped, tt.wantConf)
			}
			if !tt.wantConf && !errors.Is(wrapped, tt.err) {
				t.Fatalf("исходная ошибка потеряна: %v", wrapped)
			}
		})
	}
}
