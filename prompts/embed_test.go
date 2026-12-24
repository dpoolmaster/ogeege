package prompts

import (
	"strings"
	"testing"
)

func TestResolveReadsEmbeddedFile(t *testing.T) {
	content, err := Resolve("prompts/themes-oge-math-rubriks-generator.md")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(content) == 0 {
		t.Fatal("файл промпта пуст")
	}
}

func TestResolveRejectsOutsidePromptSet(t *testing.T) {
	tests := []string{
		"docs/spec_dop_fields_of_topics.md",
		"/etc/passwd.md",
		"prompts/../docs/spec_dop_fields_of_topics.md",
		"prompts/missing.md",
		"themes-oge-math-rubriks-generator.md",
	}

	for _, path := range tests {
		t.Run(path, func(t *testing.T) {
			if _, err := Resolve(path); err == nil {
				t.Fatalf("ожидалась ошибка для %q", path)
			}
		})
	}
}

func TestEmbeddedPromptHasSubstitutions(t *testing.T) {
	content, err := Resolve("prompts/themes-oge-math-rubriks-generator.md")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	text := string(content)
	for _, placeholder := range []string{"{{theme_name}}", "{{subtheme_name}}", "{{topic_code}}", "{{spec_dop_fields}}"} {
		if !strings.Contains(text, placeholder) {
			t.Fatalf("в промпте нет подстановки %s", placeholder)
		}
	}
	if strings.Contains(text, "/home/") {
		t.Fatal("в промпте остался абсолютный путь")
	}
	for _, field := range []string{`"id":`, `"exam_id":`, `"parent_id":`, `"node_type":`} {
		if strings.Contains(text, field) {
			t.Fatalf("формат ответа содержит служебное поле %s", field)
		}
	}
}

func TestEmbeddedFopNodeTopicsPromptHasSubstitutions(t *testing.T) {
	content, err := Resolve("prompts/kim-fop-node-topics.md")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	text := string(content)
	for _, placeholder := range []string{
		"{{exam_code}}",
		"{{exam_year}}",
		"{{kim_number}}",
		"{{output_file}}",
		"docs/kim/{{exam_code}}/{{exam_year}}/kim-{{kim_number}}-fop-node-topics.json",
	} {
		if !strings.Contains(text, placeholder) {
			t.Fatalf("в промпте нет подстановки %s", placeholder)
		}
	}
	for _, absolute := range []string{"/home/", "/Users/", "/tmp/"} {
		if strings.Contains(text, absolute) {
			t.Fatalf("в промпте остался абсолютный путь %q", absolute)
		}
	}
	for _, want := range []string{"topic_code", "content.fop_node_topics"} {
		if !strings.Contains(text, want) {
			t.Fatalf("в промпте нет требования %q", want)
		}
	}
}

func TestEmbeddedPromptsEscapePercent(t *testing.T) {
	tests := []struct {
		path string
		want []string
	}{
		{
			path: "prompts/theory-generator.md",
			want: []string{`\%`, `$50\% = 0{,}5$`, "вне формул", "как комментарий"},
		},
		{
			path: "prompts/geometric_picture.md",
			want: []string{`\%`, `btex $50\%$ etex`, "btex ... etex", "как комментарий"},
		},
		{
			path: "prompts/illustration-chart.md",
			want: []string{`\%`, `btex $50\%$ etex`, "btex ... etex", "как комментарий"},
		},
		{
			path: "prompts/illustration-graph.md",
			want: []string{`\%`, `btex $50\%$ etex`, "btex ... etex", "как комментарий"},
		},
		{
			path: "prompts/illustration-scheme.md",
			want: []string{`\%`, `btex $50\%$ etex`, "btex ... etex", "как комментарий"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			content, err := Resolve(tt.path)
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}

			text := string(content)
			for _, want := range tt.want {
				if !strings.Contains(text, want) {
					t.Fatalf("в промпте нет правила экранирования процента %q", want)
				}
			}
		})
	}
}

func TestEmbeddedTheoryPromptHasSubstitutions(t *testing.T) {
	content, err := Resolve("prompts/theory-generator.md")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	text := string(content)
	for _, placeholder := range []string{"{{exam_title}}", "{{grade}}", "{{topic_path}}", "{{topic_code}}", "{{topic_context}}"} {
		if !strings.Contains(text, placeholder) {
			t.Fatalf("в промпте нет подстановки %s", placeholder)
		}
	}
	for _, want := range []string{
		"Markdown", "LaTeX", "жирный", "курсив", "заголовки", "списки", "блоки кода", "только текст теории",
		"```illustration", "kind:", "caption:", "brief:", "geometry", "chart", "graph", "scheme", "MetaPost",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("в промпте нет требования %q", want)
		}
	}
	for _, want := range []string{
		"kind: geometry", "kind: chart", "kind: scheme", "kind: graph",
		"выбирай вид по смыслу материала",
		"для долей, процентов", "для числовой прямой", "для координатной плоскости", "для геометрических чертежей",
		"диапазон шкалы", "отмечено или закрашено",
		"не более десяти", "0–10", "не больше ли десяти",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("в промпте нет примера или правила иллюстраций %q", want)
		}
	}
}

func TestEmbeddedTheoryPromptRejectsBracketFormulas(t *testing.T) {
	content, err := Resolve("prompts/theory-generator.md")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	text := string(content)
	for _, want := range []string{
		"`[...]`", "`\\(...\\)`", "`\\[...\\]`", "`\\begin{...}...\\end{...}`",
		"вне `$...$`/`$$...$$`",
		"Квадратные скобки только внутри `$...$`/`$$...$$`",
		"Неправильно", "Правильно",
		"каждая ли формула обёрнута только в `$...$` или `$$...$$`",
		"не используются ли квадратные скобки вместо делимитеров",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("в промпте нет правила разметки формул %q", want)
		}
	}
}

func TestEmbeddedIllustrationPromptsRequireBtexForRussian(t *testing.T) {
	tests := []struct {
		path        string
		wantExample string
	}{
		{path: "prompts/geometric_picture.md", wantExample: `label.rt(btex высота etex`},
		{path: "prompts/illustration-chart.md", wantExample: `label.top(btex число учащихся etex`},
		{path: "prompts/illustration-graph.md", wantExample: `label.top(btex график функции etex`},
		{path: "prompts/illustration-scheme.md", wantExample: `label.top(btex числовая прямая etex`},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			content, err := Resolve(tt.path)
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}

			text := string(content)
			for _, want := range []string{
				"Русские слова, буквы и знаки записывай только внутри TeX-подписи btex ... etex",
				"label.bot(btex числитель — 3 доли etex, z.A)",
				`В строковых подписях в кавычках ("A", "x", "9") допустимы только короткие латинские и цифровые обозначения`,
				"русский текст в строковых литералах недопустим",
				tt.wantExample,
			} {
				if !strings.Contains(text, want) {
					t.Fatalf("в промпте нет требования или примера подписей %q", want)
				}
			}
		})
	}
}

func TestEmbeddedIllustrationPromptsHaveDescriptionPlaceholder(t *testing.T) {
	for _, path := range []string{
		"prompts/illustration-chart.md",
		"prompts/illustration-graph.md",
		"prompts/illustration-scheme.md",
	} {
		t.Run(path, func(t *testing.T) {
			content, err := Resolve(path)
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			text := string(content)
			if !strings.Contains(text, "{{task_text}}") {
				t.Fatal("в промпте нет подстановки {{task_text}}")
			}
			for _, want := range []string{"MetaPost", "z.A", "=", "dot", "setbounds", "btex ... etex", "outputformat"} {
				if !strings.Contains(text, want) {
					t.Fatalf("в промпте нет требования %q", want)
				}
			}
		})
	}
}
