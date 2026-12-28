package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFillEmptyImageAlt(t *testing.T) {
	got := fillEmptyImageAlt("Текст\n\n![](/media/tasks/a/b.png)\n\n![Готово](/media/tasks/c/d.png)", "Рисунок к заданию")
	if !strings.Contains(got, "![Рисунок к заданию](/media/tasks/a/b.png)") {
		t.Fatalf("alt не заполнен: %q", got)
	}
	if !strings.Contains(got, "![Готово](/media/tasks/c/d.png)") {
		t.Fatalf("существующий alt изменён: %q", got)
	}
}

func TestImageAltFallback(t *testing.T) {
	tests := []struct {
		name      string
		statement string
		topic     string
		want      string
	}{
		{name: "графики", statement: "На рисунках изображены графики функций", want: "Графики к заданию"},
		{name: "геометрия", statement: "В равностороннем треугольнике", want: "Геометрический рисунок к заданию"},
		{name: "рисунок", statement: "На рисунке показана схема", want: "Рисунок к условию задания"},
		{name: "тема", statement: "Условие", topic: "Функции", want: "Рисунок к заданию по теме «Функции»"},
		{name: "без темы", statement: "Условие", want: "Изображение к условию задания"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := imageAltFallback(tt.statement, tt.topic); got != tt.want {
				t.Fatalf("imageAltFallback = %q, ожидалось %q", got, tt.want)
			}
		})
	}
}

func TestReferenceSolutionForShortAnswer(t *testing.T) {
	spec := json.RawMessage(`{"kind":"number","accepted":["2"]}`)
	got := referenceSolutionForTask(spec, "2", "Числа")
	if !strings.Contains(got, "Правильный ответ: **2**") || !strings.Contains(got, "Тема: Числа") {
		t.Fatalf("эталон = %q", got)
	}
	if ref := referenceSolutionForTask(json.RawMessage(`{"kind":"extended"}`), "", ""); ref != "" {
		t.Fatalf("для развёрнутого ответа эталон не должен генерироваться: %q", ref)
	}
	if ref := referenceSolutionForTask(json.RawMessage(`{"kind":"text","accepted":["-"]}`), "", ""); !strings.Contains(ref, "**-**") {
		t.Fatalf("эталон не взял accepted: %q", ref)
	}
}
