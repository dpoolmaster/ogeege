package markdown

import (
	"strings"
	"testing"
)

func TestRenderSanitizesHTML(t *testing.T) {
	tests := []struct {
		name     string
		source   string
		contains string
		absent   string
	}{
		{
			name:     "удаляет script",
			source:   `Текст <script>alert(1)</script>`,
			contains: "Текст",
			absent:   "<script>",
		},
		{
			name:     "удаляет обработчик события",
			source:   `<p onclick="alert(1)">Текст</p>`,
			contains: "<p>Текст</p>",
			absent:   "onclick",
		},
		{
			name:     "удаляет onerror",
			source:   `<img src="x" onerror="alert(1)">`,
			contains: "<img",
			absent:   "onerror",
		},
		{
			name:     "удаляет javascript-ссылку",
			source:   `<a href="javascript:alert(1)">Текст</a>`,
			contains: "Текст",
			absent:   "javascript:",
		},
		{
			name:     "удаляет iframe",
			source:   `<iframe src="https://evil.example"></iframe>Текст`,
			contains: "Текст",
			absent:   "<iframe",
		},
		{
			name:     "удаляет object",
			source:   `<object data="evil.swf"></object>Текст`,
			contains: "Текст",
			absent:   "<object",
		},
		{
			name:     "удаляет embed",
			source:   `<embed src="evil.swf">Текст`,
			contains: "Текст",
			absent:   "<embed",
		},
		{
			name:     "удаляет форму",
			source:   `<form action="/steal"><input name="secret"></form>Текст`,
			contains: "Текст",
			absent:   "<form",
		},
		{
			name:     "удаляет svg",
			source:   `<svg onload="alert(1)"><circle r="10"/></svg>Текст`,
			contains: "Текст",
			absent:   "<svg",
		},
		{
			name:     "сохраняет разметку",
			source:   "**жирный** и *курсив*\n\n- один\n- два",
			contains: "<strong>жирный</strong>",
			absent:   "<script>",
		},
		{
			name:     "сохраняет таблицу",
			source:   "| a | b |\n|---|---|\n| 1 | 2 |",
			contains: "<table>",
			absent:   "<script>",
		},
		{
			name:     "сохраняет формулу",
			source:   "Формула $x^2 + y^2$",
			contains: "$x^2 + y^2$",
			absent:   "<script>",
		},
		{
			name:     "сохраняет экранированный процент в формуле",
			source:   `Формула $50\%$ и $$1\%=\frac{1}{100}$$`,
			contains: `$50\%$ и $$1\%=\frac{1}{100}$$`,
			absent:   "<script>",
		},
		{
			name:     "не превращает подчёркивания в формуле в курсив",
			source:   `Формула $a_b + c_d$`,
			contains: `$a_b + c_d$`,
			absent:   "<em>",
		},
		{
			name:     "экранирует HTML внутри формулы",
			source:   `Формула $a < b$`,
			contains: `$a &lt; b$`,
			absent:   "<b>",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Render(tt.source)
			if err != nil {
				t.Fatalf("Render: %v", err)
			}
			if !strings.Contains(got, tt.contains) {
				t.Fatalf("в результате нет %q: %s", tt.contains, got)
			}
			if strings.Contains(got, tt.absent) {
				t.Fatalf("в результате остался %q: %s", tt.absent, got)
			}
		})
	}
}

func TestEscapeMathPercent(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "без процента", in: "x^2", want: "x^2"},
		{name: "неэкранированный процент", in: "50%", want: `50\%`},
		{name: "уже экранированный", in: `50\%`, want: `50\%`},
		{name: "два слэша перед процентом", in: `\\%`, want: `\\\%`},
		{name: "три слэша перед процентом", in: `\\\%`, want: `\\\%`},
		{name: "несколько процентов", in: `a%b%c`, want: `a\%b\%c`},
		{name: "слэш в конце", in: `x\`, want: `x\`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := EscapeMathPercent(tt.in)
			if got != tt.want {
				t.Fatalf("EscapeMathPercent(%q) = %q, ожидалось %q", tt.in, got, tt.want)
			}
			if again := EscapeMathPercent(got); again != got {
				t.Fatalf("повторный вызов изменил результат: %q -> %q", got, again)
			}
		})
	}
}

func TestNormalizeLaTeX(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "текст вне формул не меняется", in: "Скидка 50%", want: "Скидка 50%"},
		{name: "строчная формула", in: `Ответ: $50%$.`, want: `Ответ: $50\%$.`},
		{name: "выносная формула", in: `$$100% = 1$$`, want: `$$100\% = 1$$`},
		{name: "уже экранированный процент", in: `$50\%$`, want: `$50\%$`},
		{name: "чётное число слэшей", in: `$\\%$`, want: `$\\\%$`},
		{name: "формула и текст", in: `Скидка 50%: $50%$`, want: `Скидка 50%: $50\%$`},
		{name: "несколько формул", in: `$a%$ и $$b%$$`, want: `$a\%$ и $$b\%$$`},
		{name: "fenced code block с обратными кавычками", in: "```\n$50%$\n```", want: "```\n$50%$\n```"},
		{name: "fenced code block с тильдами", in: "~~~\n$x%$\n~~~", want: "~~~\n$x%$\n~~~"},
		{name: "inline-код", in: "`$50%$`", want: "`$50%$`"},
		{name: "экранированный доллар", in: `\$50%\$`, want: `\$50%\$`},
		{name: "экранированный доллар внутри формулы", in: `$a \$ b %$`, want: `$a \$ b \%$`},
		{name: "формула на нескольких строках", in: "$$\na % b\n$$", want: "$$\na \\% b\n$$"},
		{name: "незакрытая формула не меняется", in: `$50%`, want: `$50%`},
		{
			name: "текст вокруг code block",
			in:   "до $a%$\n```\n$x%$\n```\nпосле $b%$",
			want: "до $a\\%$\n```\n$x%$\n```\nпосле $b\\%$",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NormalizeLaTeX(tt.in)
			if got != tt.want {
				t.Fatalf("NormalizeLaTeX(%q) = %q, ожидалось %q", tt.in, got, tt.want)
			}
			if again := NormalizeLaTeX(got); again != got {
				t.Fatalf("повторный вызов неидемпотентен: %q -> %q", got, again)
			}
		})
	}
}

func TestValidateFormulas(t *testing.T) {
	tests := []struct {
		name    string
		source  string
		wantErr bool
	}{
		{name: "корректная формула", source: `$x^2$`},
		{name: "корректная дробь", source: `$$\frac{1}{2}$$`},
		{name: "корректное окружение", source: `$\begin{matrix}1\end{matrix}$`},
		{name: "незакрытая скобка", source: `$x^{2$`, wantErr: true},
		{name: "лишняя скобка", source: `$x^2}$`, wantErr: true},
		{name: "незакрытое окружение", source: `$\begin{matrix}1$`, wantErr: true},
		{name: "несбалансированный left", source: `$\left( x$`, wantErr: true},
		{name: "leftrightarrow не считается left", source: `$$A\leftrightarrow A_1,\qquad B\leftrightarrow B_1,\qquad C\leftrightarrow C_1.$$`},
		{name: "rightarrow не считается right", source: `$A\rightarrow B$`},
		{name: "сбалансированные left и right", source: `$\left( x \right)$`},
		{name: "экранированные фигурные скобки", source: `$\left\{x\right\}$`},
		{name: "экранированная фигурная скобка без пары", source: `$\{x$`},
		{name: "несбалансированный right", source: `$x \right)$`, wantErr: true},
		{name: "пустая формула", source: `$$`, wantErr: true},
		{name: "одиночный доллар в тексте", source: `цена 5$`},
		{name: "доллар в середине текста", source: `стоимость $5 без формулы`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateFormulas(tt.source)
			if tt.wantErr && err == nil {
				t.Fatal("ожидалась ошибка")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
		})
	}
}

func TestValidateTheoryFormulas(t *testing.T) {
	tests := []struct {
		name    string
		source  string
		wantErr bool
	}{
		{name: "строчная формула", source: `Найдите $x^2$`},
		{name: "выносная формула", source: `$$\frac{1}{2}$$`},
		{name: "квадратные скобки в формуле", source: `Отрезок $[0; 1]$`},
		{name: "markdown-ссылка", source: `Смотрите [учебник](https://example.ru/x^2)`},
		{name: "markdown-изображение", source: `![График](/drawings/a-b.svg)`},
		{name: "сноска", source: `Определение [1].`},
		{name: "обычные скобки", source: `Смотрите [см. рисунок] и [1]`},
		{name: "fenced code block", source: "```\n[x^2], \\(x\\) и $x^{2$\n```"},
		{name: "inline-код с плохой формулой", source: "Запись `$x^{2$`"},
		{name: "fenced illustration", source: "```illustration\nkind: scheme\ncaption: [x^2]\n```"},
		{name: "inline-код", source: "Запись `[x^2]` и `\\(x\\)`"},
		{name: "формула в скобках", source: `Найдите [x^2 + 1]`, wantErr: true},
		{name: "дробь в скобках", source: `Вычислите [\frac{1}{2}]`, wantErr: true},
		{name: "операторы в скобках", source: `Ответ [2x + 3]`, wantErr: true},
		{name: "интервал в скобках", source: `Ответ [0; 1]`, wantErr: true},
		{name: "круглые делимитеры", source: `Формула \(x^2\)`, wantErr: true},
		{name: "квадратные делимитеры", source: `Формула \[x^2\]`, wantErr: true},
		{name: "сырое окружение", source: "\\begin{matrix}1\\end{matrix}", wantErr: true},
		{name: "несбалансированная скобка в формуле", source: `$x^{2$`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateTheoryFormulas(tt.source)
			if tt.wantErr && err == nil {
				t.Fatal("ожидалась ошибка")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
		})
	}
}

func TestRenderDocumentBuildsTOCWithStableIDs(t *testing.T) {
	source := "# Введение\n\n## Формула корня\n\nТекст.\n\n## Формула корня\n\nЕщё текст."

	first, err := RenderDocument(source)
	if err != nil {
		t.Fatalf("RenderDocument: %v", err)
	}
	if len(first.Headings) != 3 {
		t.Fatalf("заголовков = %d, ожидалось 3: %+v", len(first.Headings), first.Headings)
	}
	if first.Headings[1].ID == "" || !strings.Contains(first.HTML, `id="`+first.Headings[1].ID+`"`) {
		t.Fatalf("id заголовка не подставлен: %+v, %s", first.Headings[1], first.HTML)
	}
	if first.Headings[1].ID == first.Headings[2].ID {
		t.Fatalf("дубликаты заголовков получили одинаковый id: %+v", first.Headings)
	}
	if first.Headings[1].Title != "Формула корня" || first.Headings[1].Level != 2 {
		t.Fatalf("заголовок = %+v", first.Headings[1])
	}

	second, err := RenderDocument(source)
	if err != nil {
		t.Fatalf("RenderDocument повторно: %v", err)
	}
	for index := range first.Headings {
		if first.Headings[index].ID != second.Headings[index].ID {
			t.Fatal("id заголовков должны быть детерминированными")
		}
	}
}

func TestRenderDocumentSanitizesAndWrapsIllustrations(t *testing.T) {
	source := "## Раздел\n\nТекст <script>alert(1)</script>\n\n![График параболы](/drawings/01930000-0000-7000-8000-000000000001.svg)\n\nФормула $x^2$."

	document, err := RenderDocument(source)
	if err != nil {
		t.Fatalf("RenderDocument: %v", err)
	}
	for _, absent := range []string{"<script>", "alert(1)"} {
		if strings.Contains(document.HTML, absent) {
			t.Fatalf("небезопасный фрагмент %q остался: %s", absent, document.HTML)
		}
	}
	for _, present := range []string{
		`<figure class="v-theory__figure">`,
		`<figcaption>График параболы</figcaption>`,
		`/drawings/01930000-0000-7000-8000-000000000001.svg`,
		"$x^2$",
	} {
		if !strings.Contains(document.HTML, present) {
			t.Fatalf("документ не содержит %q: %s", present, document.HTML)
		}
	}
}
