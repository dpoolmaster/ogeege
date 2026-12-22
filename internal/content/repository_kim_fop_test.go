package content

import (
	"context"
	"testing"
)

func TestListFopCodeOccurrencesEmptyCodes(t *testing.T) {
	repo := NewPgRepository()
	result, err := repo.ListFopCodeOccurrences(context.Background(), nil, nil)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(result) != 0 {
		t.Fatalf("результат = %+v, ожидался пустой список", result)
	}
}
