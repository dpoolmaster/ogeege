package fipi

import (
	"context"
	"testing"

	"oge-ege/internal/content"
)

type fakeSource struct {
	verdicts map[string]Verdict
	calls    int
	err      error
}

func (f *fakeSource) Verify(_ context.Context, _ string, answer string) (Verdict, error) {
	f.calls++
	if f.err != nil {
		return VerdictUnknown, f.err
	}
	if verdict, ok := f.verdicts[answer]; ok {
		return verdict, nil
	}

	return VerdictIncorrect, nil
}

type fakeSuggester struct {
	answers  []string
	index    int
	degraded bool
	err      error
	calls    int
}

func (f *fakeSuggester) SuggestShortAnswer(context.Context, string) (string, bool, error) {
	f.calls++
	if f.err != nil {
		return "", false, f.err
	}
	if f.degraded {
		return "", true, nil
	}
	if f.index >= len(f.answers) {
		return "", false, nil
	}
	answer := f.answers[f.index]
	f.index++

	return answer, false, nil
}

func TestStrategyChoice(t *testing.T) {
	tests := []struct {
		name       string
		verdicts   map[string]Verdict
		wantAnswer string
		wantVerify bool
		wantReview bool
		wantSolve  int
	}{
		{
			name:       "единственный верный",
			verdicts:   map[string]Verdict{"1": VerdictCorrect, "2": VerdictIncorrect},
			wantAnswer: "1", wantVerify: true, wantSolve: 2,
		},
		{
			name:       "несколько верных",
			verdicts:   map[string]Verdict{"1": VerdictCorrect, "2": VerdictCorrect},
			wantReview: true, wantSolve: 2,
		},
		{
			name:       "ни одного верного",
			verdicts:   map[string]Verdict{"1": VerdictIncorrect, "2": VerdictIncorrect},
			wantReview: true, wantSolve: 2,
		},
		{
			name:       "источник не может проверить",
			verdicts:   map[string]Verdict{"1": VerdictUnverifiable},
			wantReview: true, wantSolve: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := &fakeSource{verdicts: tt.verdicts}
			strategy := NewStrategy(source, nil, 3)
			item := content.ImportQueueItem{
				AnswerType: "choice",
				SourceURL:  "https://example.invalid/task.html?guid=1",
				Options: []content.ImportOption{
					{Label: "1", ContentMD: "А"},
					{Label: "2", ContentMD: "Б"},
				},
			}
			result, err := strategy.Determine(context.Background(), item)
			if err != nil {
				t.Fatalf("определить ответ: %v", err)
			}
			if result.Answer != tt.wantAnswer {
				t.Fatalf("ответ = %q, ожидался %q", result.Answer, tt.wantAnswer)
			}
			if result.Verified != tt.wantVerify {
				t.Fatalf("verified = %v, ожидалось %v", result.Verified, tt.wantVerify)
			}
			if result.NeedsReview != tt.wantReview {
				t.Fatalf("needs_review = %v, ожидалось %v", result.NeedsReview, tt.wantReview)
			}
			if result.SolveAttempts != tt.wantSolve {
				t.Fatalf("попыток источника = %d, ожидалось %d", result.SolveAttempts, tt.wantSolve)
			}
		})
	}
}

func TestStrategyShort(t *testing.T) {
	tests := []struct {
		name       string
		answers    []string
		verdicts   map[string]Verdict
		degraded   bool
		wantAnswer string
		wantVerify bool
		wantReview bool
		wantPause  bool
		wantAI     int
		wantSolve  int
	}{
		{
			name:       "подтверждён",
			answers:    []string{"29"},
			verdicts:   map[string]Verdict{"29": VerdictCorrect},
			wantAnswer: "29", wantVerify: true, wantAI: 1, wantSolve: 1,
		},
		{
			name:       "подтверждён со второй попытки",
			answers:    []string{"28", "29"},
			verdicts:   map[string]Verdict{"29": VerdictCorrect},
			wantAnswer: "29", wantVerify: true, wantAI: 2, wantSolve: 2,
		},
		{
			name:       "не подтверждён",
			answers:    []string{"28", "27", "26"},
			verdicts:   map[string]Verdict{},
			wantReview: true, wantAI: 3, wantSolve: 3,
		},
		{
			name:      "AI недоступен",
			degraded:  true,
			wantPause: true,
		},
		{
			name:       "AI не дал корректный ответ",
			answers:    []string{},
			verdicts:   map[string]Verdict{},
			wantReview: true, wantAI: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := &fakeSource{verdicts: tt.verdicts}
			ai := &fakeSuggester{answers: tt.answers, degraded: tt.degraded}
			strategy := NewStrategy(source, ai, 3)
			item := content.ImportQueueItem{
				AnswerType:  "short",
				SourceURL:   "https://example.invalid/task.html?guid=1",
				StatementMD: "Вычислите",
			}
			result, err := strategy.Determine(context.Background(), item)
			if err != nil {
				t.Fatalf("определить ответ: %v", err)
			}
			if result.Answer != tt.wantAnswer {
				t.Fatalf("ответ = %q, ожидался %q", result.Answer, tt.wantAnswer)
			}
			if result.Verified != tt.wantVerify || result.NeedsReview != tt.wantReview || result.Pause != tt.wantPause {
				t.Fatalf("флаги = %+v", result)
			}
			if result.AIAttempts != tt.wantAI {
				t.Fatalf("попыток AI = %d, ожидалось %d", result.AIAttempts, tt.wantAI)
			}
			if result.SolveAttempts != tt.wantSolve {
				t.Fatalf("попыток источника = %d, ожидалось %d", result.SolveAttempts, tt.wantSolve)
			}
		})
	}
}

func TestStrategyExtendedSkipsChecking(t *testing.T) {
	source := &fakeSource{}
	ai := &fakeSuggester{}
	strategy := NewStrategy(source, ai, 3)
	result, err := strategy.Determine(context.Background(), content.ImportQueueItem{AnswerType: "extended"})
	if err != nil {
		t.Fatalf("определить ответ: %v", err)
	}
	if !result.Extended || result.Verified || result.NeedsReview {
		t.Fatalf("неверный результат для части 2: %+v", result)
	}
	if source.calls != 0 || ai.calls != 0 {
		t.Fatal("для части 2 не должно быть обращений к источнику и AI")
	}
}

func TestStrategySourceError(t *testing.T) {
	source := &fakeSource{err: ErrUnavailable}
	strategy := NewStrategy(source, nil, 3)
	_, err := strategy.Determine(context.Background(), content.ImportQueueItem{
		AnswerType: "choice",
		Options:    []content.ImportOption{{Label: "1"}, {Label: "2"}},
	})
	if err == nil {
		t.Fatal("ожидалась ошибка источника")
	}
}

func TestParseVerdict(t *testing.T) {
	tests := map[string]Verdict{
		"3":              VerdictCorrect,
		"<div>2</div>":   VerdictIncorrect,
		" 1 ":            VerdictUnverifiable,
		"неизвестно":     VerdictUnknown,
		"<span>3</span>": VerdictCorrect,
	}
	for body, want := range tests {
		if got := parseVerdict([]byte(body)); got != want {
			t.Fatalf("parseVerdict(%q) = %s, ожидалось %s", body, got, want)
		}
	}
}

func TestSolveURLFor(t *testing.T) {
	tests := map[string]string{
		"https://ege.fipi.ru/bank/task.html?guid=ABC":       "https://ege.fipi.ru/bank/solve.php",
		"https://oge.fipi.ru/bank/questions.php?qid=45B944": "https://oge.fipi.ru/bank/solve.php",
	}
	for taskURL, want := range tests {
		if got := solveURLFor(taskURL); got != want {
			t.Fatalf("solveURLFor(%q) = %q, ожидалось %q", taskURL, got, want)
		}
	}
}

func TestNormalizeAnswer(t *testing.T) {
	if got := NormalizeAnswer("  29,0 "); got != "29.0" {
		t.Fatalf("нормализация = %q", got)
	}
}
