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

func TestEmbeddedIllustrationPromptsUsePaletteAndEmphasis(t *testing.T) {
	palette := []string{
		"#1f2937", "(0.122, 0.161, 0.216)",
		"#6b7280", "(0.420, 0.447, 0.502)",
		"#1d4ed8", "(0.114, 0.306, 0.847)",
		"#c2410c", "(0.761, 0.255, 0.047)",
		"#dbeafe", "(0.859, 0.918, 0.996)",
		"#ffedd5", "(1.000, 0.929, 0.835)",
	}
	rules := []string{
		"Визуальное оформление",
		"литеральными RGB-тройками",
		"не более двух акцентных цветов и двух заливок",
		"заливку рисуй до линий и подписей",
		"подписи остаются тёмными",
		"цвет не является единственным носителем смысла",
		"градиенты, прозрачность и тени",
	}
	tests := []struct {
		path    string
		example []string
	}{
		{
			path: "prompts/illustration-chart.md",
			example: []string{
				"fill (2.5u,0)", "withcolor (0.859, 0.918, 0.996)",
				"withcolor (1.000, 0.929, 0.835)", "withcolor (0.761, 0.255, 0.047)",
			},
		},
		{
			path: "prompts/illustration-graph.md",
			example: []string{
				"fill (-2u,0)", "withcolor (0.859, 0.918, 0.996)",
				"withcolor (0.114, 0.306, 0.847)",
			},
		},
		{
			path: "prompts/illustration-scheme.md",
			example: []string{
				"fill (-2u,-0.2u)", "def odot(expr p)", "odot((-2u,0))",
				"dot((0,0))", "fill fullcircle", "withcolor (1.000, 0.929, 0.835)",
			},
		},
		{
			path: "prompts/geometric_picture.md",
			example: []string{
				"dashed evenly", "withcolor (0.420, 0.447, 0.502)",
				"draw z.C -- z.H withcolor (0.761, 0.255, 0.047)",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			content, err := Resolve(tt.path)
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}

			text := string(content)
			for _, want := range append(append([]string{}, palette...), rules...) {
				if !strings.Contains(text, want) {
					t.Fatalf("в промпте нет палитры или правила %q", want)
				}
			}
			for _, want := range tt.example {
				if !strings.Contains(text, want) {
					t.Fatalf("в примере рисунка нет заливки или акцента %q", want)
				}
			}
		})
	}
}

func TestEmbeddedTheoryPromptRequiresIllustrationAccents(t *testing.T) {
	content, err := Resolve("prompts/theory-generator.md")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	text := string(content)
	for _, want := range []string{
		"для всех видов иллюстраций",
		"искомый или выделяемый объект",
		"какую область, долю или промежуток нужно закрасить",
		"какие элементы вспомогательные",
		"не задавай конкретные цвета и код MetaPost",
		"смысловой акцент",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("в промпте теории нет требования к смысловому акценту %q", want)
		}
	}
}
