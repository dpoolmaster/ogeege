package learning

import (
	"testing"

	"github.com/google/uuid"
)

func TestShouldNotifyReviewResult(t *testing.T) {
	tests := []struct {
		name     string
		previous ResultStatus
		next     ResultStatus
		want     bool
	}{
		{name: "ожидание в итог", previous: ResultPendingReview, next: ResultFinal, want: true},
		{name: "остаётся в ожидании", previous: ResultPendingReview, next: ResultPendingReview, want: false},
		{name: "уже итоговый", previous: ResultFinal, next: ResultFinal, want: false},
		{name: "первый результат", previous: "", next: ResultFinal, want: false},
		{name: "частичный", previous: ResultPendingReview, next: ResultPartial, want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := shouldNotifyReviewResult(test.previous, test.next); got != test.want {
				t.Fatalf("получено %v, ожидалось %v", got, test.want)
			}
		})
	}
}

func TestReviewResultLink(t *testing.T) {
	sessionID := uuid.Must(uuid.NewV7())
	tests := []struct {
		kind string
		want string
	}{
		{kind: SessionKindMock, want: "/app/trial/" + sessionID.String() + "/result"},
		{kind: SessionKindPractice, want: "/app/practice/" + sessionID.String() + "/result"},
		{kind: SessionKindReview, want: "/app/review/" + sessionID.String() + "/result"},
		{kind: SessionKindDiagnostic, want: "/app/diagnostics/" + sessionID.String() + "/result"},
	}

	for _, test := range tests {
		t.Run(test.kind, func(t *testing.T) {
			if got := reviewResultLink(&Session{ID: sessionID, Kind: test.kind}); got != test.want {
				t.Fatalf("ссылка = %q, ожидалась %q", got, test.want)
			}
		})
	}
}
