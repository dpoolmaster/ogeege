package fipi

import (
	"image"
	"image/color"
	"os"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/content"
)

func TestParseExternal(t *testing.T) {
	raw, err := os.ReadFile("testdata/external.html")
	if err != nil {
		t.Fatalf("прочитать фикстуру: %v", err)
	}

	task, err := ParseExternal("https://sdamgia.example/", "https://sdamgia.example/problem?id=12345", raw)
	if err != nil {
		t.Fatalf("разобрать снимок: %v", err)
	}
	if task.ExternalID != "12345" {
		t.Fatalf("внешний идентификатор = %q", task.ExternalID)
	}
	if task.AnswerText != "5" {
		t.Fatalf("ответ = %q, ожидался 5", task.AnswerText)
	}
	if task.StatementMD == "" || task.SolutionMD == "" {
		t.Fatalf("условие или решение пусты: %+v", task)
	}
}

func TestTextSimilarity(t *testing.T) {
	base := "Найдите значение выражения 2 + 3 при заданных условиях"
	tests := []struct {
		name  string
		other string
		min   float64
		max   float64
	}{
		{name: "идентичный", other: base, min: 0.99, max: 1.01},
		{name: "переписанный", other: "Вычислите значение выражения 2 + 3 при условиях", min: 0.5, max: 1.01},
		{name: "другой", other: "Решите уравнение с логарифмами", min: 0, max: 0.2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			score := TextSimilarity(base, tt.other)
			if score < tt.min || score > tt.max {
				t.Fatalf("сходство = %.3f, ожидался диапазон %.2f..%.2f", score, tt.min, tt.max)
			}
		})
	}
}

func TestImagePHash(t *testing.T) {
	left := gradientImage(true)
	right := gradientImage(false)

	leftHash := ImagePHash(left)
	if leftHash == "" {
		t.Fatal("hash не вычислен")
	}
	if PHashSimilarity(leftHash, leftHash) != 1 {
		t.Fatal("сходство одинаковых изображений должно быть 1")
	}
	if score := PHashSimilarity(leftHash, ImagePHash(right)); score >= 0.9 {
		t.Fatalf("сходство разных изображений слишком велико: %.3f", score)
	}
}

func TestExternalMatcherPropose(t *testing.T) {
	matcher := NewExternalMatcher(0.5)
	item := content.ImportQueueItem{
		ID:          mustUUID(t, "018f0000-0000-7000-8000-000000000001"),
		StatementMD: "Найдите значение выражения 2 + 3 при заданных условиях",
	}
	external := content.ExternalTask{
		ID:          mustUUID(t, "018f0000-0000-7000-8000-000000000002"),
		StatementMD: "Найдите значение выражения 2 + 3 при заданных условиях",
	}

	match, ok := matcher.Propose(item, external)
	if !ok {
		t.Fatal("ожидалась предложенная привязка")
	}
	if match.Status != content.ExternalMatchProposed {
		t.Fatalf("статус = %s", match.Status)
	}
	if match.Method != content.ExternalMatchTextShingle {
		t.Fatalf("способ = %s", match.Method)
	}
	if match.Score < 0.99 {
		t.Fatalf("оценка = %v", match.Score)
	}

	item.StatementMD = "Совсем другое задание про логарифмы"
	if _, ok := matcher.Propose(item, external); ok {
		t.Fatal("несвязанные задания не должны привязываться")
	}
}

func mustUUID(t *testing.T, value string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(value)
	if err != nil {
		t.Fatalf("разобрать UUID: %v", err)
	}

	return id
}

func gradientImage(leftToRight bool) image.Image {
	img := image.NewGray(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			value := uint8(0)
			if (x < 8) == leftToRight {
				value = 255
			}
			img.Set(x, y, color.Gray{Y: value})
		}
	}

	return img
}
