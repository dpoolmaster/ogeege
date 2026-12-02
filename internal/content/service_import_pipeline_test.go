package content

import (
	"encoding/json"
	"testing"

	"oge-ege/internal/grading"
)

func TestShortAnswerSpecKind(t *testing.T) {
	tests := []struct {
		name    string
		answer  string
		want    string
		length  int
		ordered bool
	}{
		{name: "последовательность цифр", answer: "321", want: "digits", length: 3, ordered: true},
		{name: "одна цифра", answer: "5", want: "number"},
		{name: "десятичное число", answer: "0.5", want: "number"},
		{name: "дробь", answer: "1/3", want: "number"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw, err := shortAnswerSpec(tt.answer)
			if err != nil {
				t.Fatalf("построить answer_spec: %v", err)
			}

			var spec struct {
				Kind         string `json:"kind"`
				Length       int    `json:"length"`
				OrderMatters *bool  `json:"order_matters"`
			}
			if err := json.Unmarshal(raw, &spec); err != nil {
				t.Fatalf("разобрать answer_spec: %v", err)
			}
			if spec.Kind != tt.want {
				t.Fatalf("kind = %q, ожидалось %q", spec.Kind, tt.want)
			}
			if tt.want != "digits" {
				return
			}
			if spec.Length != tt.length {
				t.Fatalf("length = %d, ожидалось %d", spec.Length, tt.length)
			}
			if spec.OrderMatters == nil || *spec.OrderMatters != tt.ordered {
				t.Fatalf("order_matters = %v, ожидалось %v", spec.OrderMatters, tt.ordered)
			}
		})
	}
}

func TestDigitsAnswerSpecCheck(t *testing.T) {
	raw, err := shortAnswerSpec("321")
	if err != nil {
		t.Fatalf("построить answer_spec: %v", err)
	}

	tests := []struct {
		name    string
		answer  string
		correct bool
	}{
		{name: "точная последовательность", answer: "321", correct: true},
		{name: "пробелы между цифрами", answer: "3 2 1", correct: true},
		{name: "десятичная запись", answer: "321.0", correct: false},
		{name: "лишний ноль", answer: "0321", correct: false},
		{name: "разделители", answer: "3,2,1", correct: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := grading.Check(raw, tt.answer)
			if err != nil {
				t.Fatalf("проверить ответ: %v", err)
			}
			if result.Correct != tt.correct {
				t.Fatalf("Correct = %v, ожидалось %v", result.Correct, tt.correct)
			}
		})
	}
}
