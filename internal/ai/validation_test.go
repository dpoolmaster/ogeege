package ai

import (
	"errors"
	"strings"
	"testing"
)

func TestParseModelResponse(t *testing.T) {
	criteria := []RubricCriterion{
		{Code: "C1", MaxPoints: 1},
		{Code: "C2", MaxPoints: 1},
	}

	tests := []struct {
		name    string
		raw     string
		wantErr bool
	}{
		{
			name: "корректный ответ",
			raw:  `{"verdict":"partial","awarded_points":1,"confidence":0.8,"needs_human":false,"criteria":[{"code":"C1","points":1},{"code":"C2","points":0}]}`,
		},
		{
			name: "json в markdown",
			raw:  "```json\n{\"verdict\":\"correct\",\"awarded_points\":2,\"confidence\":0.9,\"needs_human\":false,\"criteria\":[{\"code\":\"C1\",\"points\":1},{\"code\":\"C2\",\"points\":1}]}\n```",
		},
		{
			name:    "неизвестный verdict",
			raw:     `{"verdict":"maybe","awarded_points":0,"confidence":0.5,"needs_human":true,"criteria":[]}`,
			wantErr: true,
		},
		{
			name:    "балл выше максимума",
			raw:     `{"verdict":"correct","awarded_points":3,"confidence":0.9,"needs_human":false,"criteria":[{"code":"C1","points":1},{"code":"C2","points":2}]}`,
			wantErr: true,
		},
		{
			name:    "уверенность вне диапазона",
			raw:     `{"verdict":"correct","awarded_points":2,"confidence":1.5,"needs_human":false,"criteria":[{"code":"C1","points":1},{"code":"C2","points":1}]}`,
			wantErr: true,
		},
		{
			name:    "сумма не равна итогу",
			raw:     `{"verdict":"partial","awarded_points":2,"confidence":0.8,"needs_human":false,"criteria":[{"code":"C1","points":1},{"code":"C2","points":0}]}`,
			wantErr: true,
		},
		{
			name:    "unclear без needs_human",
			raw:     `{"verdict":"unclear","awarded_points":0,"confidence":0.5,"needs_human":false,"criteria":[]}`,
			wantErr: true,
		},
		{
			name:    "неизвестный критерий",
			raw:     `{"verdict":"partial","awarded_points":1,"confidence":0.8,"needs_human":false,"criteria":[{"code":"X","points":1}]}`,
			wantErr: true,
		},
		{
			name:    "невалидный json",
			raw:     `не json`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseModelResponse(tt.raw, 2, criteria)
			if tt.wantErr {
				if !errors.Is(err, errInvalidResponse) {
					t.Fatalf("ожидалась ошибка схемы, получено %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
		})
	}
}

func TestStripCodeFence(t *testing.T) {
	got := stripCodeFence("```json\n{\"a\":1}\n```")
	if got != `{"a":1}` {
		t.Fatalf("получено %q", got)
	}
	if strings.Contains(stripCodeFence("просто текст"), "```") {
		t.Fatal("обычный текст изменён")
	}
}
