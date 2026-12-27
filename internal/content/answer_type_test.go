package content

import "testing"

func TestAnswerTypeCompatible(t *testing.T) {
	tests := []struct {
		name          string
		answerKind    string
		kimAnswerType AnswerType
		want          bool
	}{
		{name: "развёрнутый на развёрнутом", answerKind: "extended", kimAnswerType: AnswerTypeExtended, want: true},
		{name: "развёрнутый на коротком", answerKind: "extended", kimAnswerType: AnswerTypeShort, want: false},
		{name: "развёрнутый на пустом", answerKind: "extended", kimAnswerType: "", want: false},
		{name: "краткий на коротком", answerKind: "short", kimAnswerType: AnswerTypeShort, want: true},
		{name: "краткий на развёрнутом", answerKind: "short", kimAnswerType: AnswerTypeExtended, want: false},
		{name: "выбор на коротком", answerKind: "choice", kimAnswerType: AnswerTypeShort, want: true},
		{name: "выбор на развёрнутом", answerKind: "choice", kimAnswerType: AnswerTypeExtended, want: false},
		{name: "пустой вид на коротком", answerKind: "", kimAnswerType: AnswerTypeShort, want: true},
		{name: "пустой вид на развёрнутом", answerKind: "", kimAnswerType: AnswerTypeExtended, want: false},
		{name: "пустой вид на пустом типе КИМ", answerKind: "", kimAnswerType: "", want: true},
		{name: "неизвестный вид на коротком", answerKind: "unknown", kimAnswerType: AnswerTypeShort, want: true},
		{name: "неизвестный вид на развёрнутом", answerKind: "unknown", kimAnswerType: AnswerTypeExtended, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := AnswerTypeCompatible(tt.answerKind, tt.kimAnswerType); got != tt.want {
				t.Fatalf("AnswerTypeCompatible(%q, %q) = %v, ожидалось %v", tt.answerKind, tt.kimAnswerType, got, tt.want)
			}
		})
	}
}
