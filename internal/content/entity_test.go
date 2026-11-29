package content

import "testing"

func TestExamYearAcademicYearLabel(t *testing.T) {
	tests := []struct {
		name string
		year int
		want string
	}{
		{name: "экзамен 2027", year: 2027, want: "2026/2027"},
		{name: "экзамен 2026", year: 2026, want: "2025/2026"},
		{name: "начало века", year: 2001, want: "2000/2001"},
		{name: "минимальный год", year: 1, want: "0/1"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := ExamYear{Year: test.year}.AcademicYearLabel()
			if got != test.want {
				t.Fatalf("подпись года = %q, ожидалось %q", got, test.want)
			}
		})
	}
}
