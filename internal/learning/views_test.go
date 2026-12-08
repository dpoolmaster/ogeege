package learning

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRenderStatementHTML(t *testing.T) {
	html := renderStatementHTML("Найдите значение выражения $x^2 + 1$.")
	if !strings.Contains(html, "$x^2 + 1$") {
		t.Fatalf("формула потеряна: %s", html)
	}
	if !strings.Contains(html, "Найдите значение выражения") {
		t.Fatalf("текст условия потерян: %s", html)
	}
}

func TestRenderStatementHTMLSanitizes(t *testing.T) {
	html := renderStatementHTML("Текст <script>alert(1)</script> и **жирный**")
	if strings.Contains(html, "<script>") {
		t.Fatalf("небезопасный HTML не удалён: %s", html)
	}
	if !strings.Contains(html, "<strong>жирный</strong>") {
		t.Fatalf("безопасная разметка потеряна: %s", html)
	}
}

func TestRenderOptionMarkdown(t *testing.T) {
	html := renderStatementHTML("![График](/media/tasks/01930000-0000-7000-8000-000000000001/01930000-0000-7000-8000-000000000002.png) и $x^2$")
	if !strings.Contains(html, `<img src="/media/tasks/01930000-0000-7000-8000-000000000001/01930000-0000-7000-8000-000000000002.png"`) {
		t.Fatalf("изображение варианта потеряно: %s", html)
	}
	if !strings.Contains(html, "$x^2$") {
		t.Fatalf("формула варианта потеряна: %s", html)
	}
}

func TestAnswerHint(t *testing.T) {
	tests := []struct {
		name string
		spec string
		want string
	}{
		{name: "последовательность цифр", spec: `{"kind":"digits"}`, want: "Введите цифры по порядку"},
		{name: "развёрнутый", spec: `{"kind":"extended"}`, want: "Развёрнутый ответ проверит методист; итоговый балл появится после проверки"},
		{name: "число", spec: `{"kind":"number"}`, want: ""},
		{name: "текст", spec: `{"kind":"text"}`, want: ""},
		{name: "пустые правила", spec: ``, want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := answerHint(json.RawMessage(tt.spec)); got != tt.want {
				t.Fatalf("answerHint = %q, ожидалось %q", got, tt.want)
			}
		})
	}
}

func TestIsExtendedSpec(t *testing.T) {
	if !isExtendedSpec(json.RawMessage(`{"kind":"extended"}`)) {
		t.Fatal("развёрнутый тип должен распознаваться")
	}
	for _, spec := range []string{`{"kind":"number"}`, ``, `{`} {
		if isExtendedSpec(json.RawMessage(spec)) {
			t.Fatalf("spec %q не должен считаться развёрнутым", spec)
		}
	}
}
