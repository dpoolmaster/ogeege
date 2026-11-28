package learning

import (
	"errors"
	"testing"
)

func TestValidateDecisionCriteria(t *testing.T) {
	rubric := []RubricCriterionSnapshot{
		{Code: "C1", MaxPoints: 1},
		{Code: "C2", MaxPoints: 1},
	}

	tests := []struct {
		name     string
		criteria []CriterionAward
		points   float64
		wantErr  bool
	}{
		{name: "пусто", points: 1},
		{name: "корректно", criteria: []CriterionAward{{Code: "C1", Points: 1}, {Code: "C2", Points: 1}}, points: 2},
		{name: "сумма не равна", criteria: []CriterionAward{{Code: "C1", Points: 1}}, points: 2, wantErr: true},
		{name: "выше максимума", criteria: []CriterionAward{{Code: "C1", Points: 2}}, points: 2, wantErr: true},
		{name: "отрицательный", criteria: []CriterionAward{{Code: "C1", Points: -1}}, points: 0, wantErr: true},
		{name: "повтор", criteria: []CriterionAward{{Code: "C1", Points: 1}, {Code: "C1", Points: 1}}, points: 2, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := validateDecisionCriteria(tt.criteria, tt.points, rubric)
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidCriteria) {
					t.Fatalf("ожидалась ошибка критериев, получено %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
		})
	}
}
