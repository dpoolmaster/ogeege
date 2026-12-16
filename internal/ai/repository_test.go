package ai

import "testing"

func TestNormalizeRequestsPage(t *testing.T) {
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
			if got := normalizeRequestsPage(tt.page); got != tt.want {
				t.Fatalf("normalizeRequestsPage(%d) = %d, ожидалось %d", tt.page, got, tt.want)
			}
		})
	}
}

func TestNormalizeRequestsPageSize(t *testing.T) {
	tests := []struct {
		name string
		size int
		want int
	}{
		{name: "по умолчанию", size: 100, want: 100},
		{name: "ноль", size: 0, want: 100},
		{name: "отрицательный", size: -5, want: 100},
		{name: "максимум", size: 500, want: 500},
		{name: "больше максимума", size: 1000, want: 500},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeRequestsPageSize(tt.size); got != tt.want {
				t.Fatalf("normalizeRequestsPageSize(%d) = %d, ожидалось %d", tt.size, got, tt.want)
			}
		})
	}
}
