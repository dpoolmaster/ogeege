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
