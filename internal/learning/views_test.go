package learning

import (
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
