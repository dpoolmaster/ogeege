package content

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestNormalizePageSize(t *testing.T) {
	tests := []struct {
		name string
		size int
		want int
	}{
		{name: "10", size: 10, want: 10},
		{name: "20", size: 20, want: 20},
		{name: "50", size: 50, want: 50},
		{name: "100", size: 100, want: 100},
		{name: "ноль", size: 0, want: 20},
		{name: "отрицательный", size: -5, want: 20},
		{name: "недопустимый", size: 30, want: 20},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NormalizePageSize(tt.size); got != tt.want {
				t.Fatalf("NormalizePageSize(%d) = %d, ожидалось %d", tt.size, got, tt.want)
			}
		})
	}
}

func TestNormalizePage(t *testing.T) {
	tests := []struct {
		name string
		page int
		want int
	}{
		{name: "первая", page: 1, want: 1},
		{name: "третья", page: 3, want: 3},
		{name: "ноль", page: 0, want: 1},
		{name: "отрицательная", page: -2, want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NormalizePage(tt.page); got != tt.want {
				t.Fatalf("NormalizePage(%d) = %d, ожидалось %d", tt.page, got, tt.want)
			}
		})
	}
}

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
