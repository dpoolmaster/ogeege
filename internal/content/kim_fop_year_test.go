package content

import (
	"errors"
	"testing"
)

func TestExtractExamYearFromFilename(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		want     int
		wantErr  bool
	}{
		{name: "пример из спецификации", filename: "oge-2027-kim-content-codes.json", want: 2027},
		{name: "полный путь", filename: "/tmp/uploads/ege_2028_codes.json", want: 2028},
		{name: "год без расширения", filename: "2029", want: 2029},
		{name: "нет года", filename: "kim-content-codes.json", wantErr: true},
		{name: "короткий номер", filename: "oge-27-codes.json", wantErr: true},
		{name: "длинный номер", filename: "oge-20277-codes.json", wantErr: true},
		{name: "год внутри слова", filename: "codes2027.json", wantErr: true},
		{name: "несколько лет", filename: "oge-2027-2028-codes.json", wantErr: true},
		{name: "пустое имя", filename: "", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ExtractExamYearFromFilename(tt.filename)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ожидалась ошибка, получен год %d", got)
				}
				var validationErr *ValidationError
				if !errors.As(err, &validationErr) || validationErr.Field != "filename" {
					t.Fatalf("ошибка = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if got != tt.want {
				t.Fatalf("год = %d, ожидался %d", got, tt.want)
			}
		})
	}
}

func TestValidateExamYearFilename(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		expected int
		wantYear int
		wantErr  bool
	}{
		{name: "совпадает", filename: "oge-2027-kim-content-codes.json", expected: 2027, wantYear: 2027},
		{name: "не совпадает", filename: "oge-2028-kim-content-codes.json", expected: 2027, wantYear: 2028, wantErr: true},
		{name: "нет года", filename: "oge-kim-content-codes.json", expected: 2027, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			year, err := ValidateExamYearFilename(tt.filename, tt.expected)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ожидалась ошибка, получен год %d", year)
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if year != tt.wantYear {
				t.Fatalf("год = %d, ожидался %d", year, tt.wantYear)
			}
		})
	}
}
