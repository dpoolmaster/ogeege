package fipi

import (
	"strings"
	"testing"

	"golang.org/x/net/html"

	"oge-ege/internal/shared/markdown"
)

func parseMath(t *testing.T, source string) *html.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader("<html><body>" + source + "</body></html>"))
	if err != nil {
		t.Fatalf("разобрать HTML: %v", err)
	}
	var math *html.Node
	walk(doc, func(node *html.Node) {
		if math == nil && node.Type == html.ElementNode && mathTag(node.Data) == "math" {
			math = node
		}
	})
	if math == nil {
		t.Fatal("формула не найдена")
	}

	return math
}

func TestConvertMathML(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{name: "переменная и операторы", source: `<m:math><m:mi>x</m:mi><m:mo>+</m:mo><m:mn>1</m:mn></m:math>`, want: "x+1"},
		{name: "дробь", source: `<m:math><m:mfrac><m:mi>a</m:mi><m:mi>b</m:mi></m:mfrac></m:math>`, want: `\frac{a}{b}`},
		{name: "корень", source: `<m:math><m:msqrt><m:mi>x</m:mi></m:msqrt></m:math>`, want: `\sqrt{x}`},
		{name: "степень", source: `<m:math><m:msup><m:mi>x</m:mi><m:mn>2</m:mn></m:msup></m:math>`, want: `{x}^{2}`},
		{name: "нижний и верхний индекс", source: `<m:math><m:msubsup><m:mi>x</m:mi><m:mn>1</m:mn><m:mn>2</m:mn></m:msubsup></m:math>`, want: `{x}_{1}^{2}`},
		{name: "корень с показателем", source: `<m:math><m:mroot><m:mi>x</m:mi><m:mn>3</m:mn></m:mroot></m:math>`, want: `\sqrt[3]{x}`},
		{name: "акцент", source: `<m:math><m:mover><m:mi>x</m:mi><m:mo>^</m:mo></m:mover></m:math>`, want: `\hat{x}`},
		{name: "подстрочный знак", source: `<m:math><m:munder><m:mi>x</m:mi><m:mn>1</m:mn></m:munder></m:math>`, want: `\underset{1}{x}`},
		{name: "текст", source: `<m:math><m:mtext>см</m:mtext></m:math>`, want: `\text{см}`},
		{name: "стиль", source: `<m:math><m:mstyle><m:mi>y</m:mi><m:mo>=</m:mo><m:mn>2</m:mn></m:mstyle></m:math>`, want: "y=2"},
		{name: "семантика", source: `<m:math><m:semantics><m:mi>x</m:mi><m:annotation>TeX</m:annotation></m:semantics></m:math>`, want: "x"},
		{name: "тригонометрическая функция перед переменной", source: `<m:math><m:mi>sin</m:mi><m:mi>B</m:mi><m:mo>=</m:mo><m:mfrac><m:mn>7</m:mn><m:mn>12</m:mn></m:mfrac></m:math>`, want: `\sin B=\frac{7}{12}`},
		{name: "минус и стрелка", source: `<m:math><m:mi>a</m:mi><m:mo>−</m:mo><m:mi>b</m:mi><m:mo>→</m:mo><m:mi>c</m:mi></m:math>`, want: `a-b\to c`},
		{name: "градус размечен как mi", source: `<m:math><m:mn>64</m:mn><m:mi>°</m:mi></m:math>`, want: `64^\circ`},
		{name: "градусы в одном mi", source: `<m:math><m:mi>90°</m:mi></m:math>`, want: `90^\circ`},
		{name: "градусы цельсия в mi", source: `<m:math><m:mi>°C</m:mi></m:math>`, want: `^\circ C`},
		{
			name:   "система неравенств",
			source: systemOfInequalitiesMathML,
			want:   `\begin{cases}2x-3<0\\5-x\ge 0\end{cases}`,
		},
		{
			name:   "таблица с выравниванием колонок",
			source: matrixMathML,
			want:   `\begin{array}{lc}1&2\\3&4\end{array}`,
		},
		{
			name:   "таблица без выравнивания",
			source: `<m:math><m:mtable><m:mtr><m:mtd><m:mn>1</m:mn></m:mtd><m:mtd><m:mn>2</m:mn></m:mtd></m:mtr><m:mtr><m:mtd><m:mn>3</m:mn></m:mtd><m:mtd><m:mn>4</m:mn></m:mtd></m:mtr></m:mtable></m:math>`,
			want:   `\begin{array}{cc}1&2\\3&4\end{array}`,
		},
		{
			name:   "одиночные фигурные скобки",
			source: `<m:math><m:mo>{</m:mo><m:mi>x</m:mi><m:mo>}</m:mo></m:math>`,
			want:   `\{x\}`,
		},
		{
			name: "таблица после скобки в mrow",
			source: `<m:math><m:mi>y</m:mi><m:mo>=</m:mo><m:mrow><m:mo>{</m:mo><m:mrow><m:mtable>` +
				`<m:mtr><m:mtd><m:mn>1</m:mn></m:mtd><m:mtd><m:mn>2</m:mn></m:mtd></m:mtr>` +
				`<m:mtr><m:mtd><m:mn>3</m:mn></m:mtd><m:mtd><m:mn>4</m:mn></m:mtd></m:mtr>` +
				`</m:mtable></m:mrow></m:mrow></m:math>`,
			want: `y=\left\{\begin{array}{cc}1&2\\3&4\end{array}\right.`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ConvertMathML(parseMath(t, tt.source))
			if err != nil {
				t.Fatalf("конвертировать: %v", err)
			}
			if got != tt.want {
				t.Fatalf("получено %q, ожидалось %q", got, tt.want)
			}
		})
	}
}

const systemOfInequalitiesMathML = `<m:math><m:mstyle><m:semantics><m:mrow><m:mrow>
    <m:mo>{</m:mo>
    <m:mtable columnalign="left">
      <m:mtr><m:mtd><m:mn>2</m:mn><m:mi>x</m:mi><m:mo>−</m:mo><m:mn>3</m:mn><m:mo>&lt;</m:mo><m:mn>0</m:mn></m:mtd></m:mtr>
      <m:mtr><m:mtd><m:mn>5</m:mn><m:mo>−</m:mo><m:mi>x</m:mi><m:mo>≥</m:mo><m:mn>0</m:mn></m:mtd></m:mtr>
    </m:mtable>
  </m:mrow></m:mrow><m:annotation>TeX</m:annotation></m:semantics></m:mstyle></m:math>`

const matrixMathML = `<m:math><m:mtable columnalign="left center"><m:mtr><m:mtd><m:mn>1</m:mn></m:mtd><m:mtd><m:mn>2</m:mn></m:mtd></m:mtr><m:mtr><m:mtd><m:mn>3</m:mn></m:mtd><m:mtd><m:mn>4</m:mn></m:mtd></m:mtr></m:mtable></m:math>`

func TestConvertMathMLTablePassesValidateFormulas(t *testing.T) {
	tests := []struct {
		name   string
		source string
	}{
		{name: "система неравенств", source: systemOfInequalitiesMathML},
		{name: "таблица", source: matrixMathML},
		{name: "одиночные скобки", source: `<m:math><m:mo>{</m:mo><m:mi>x</m:mi><m:mo>}</m:mo></m:math>`},
		{
			name:   "таблица после скобки в mrow",
			source: `<m:math><m:mrow><m:mo>{</m:mo><m:mrow><m:mtable><m:mtr><m:mtd><m:mn>1</m:mn></m:mtd></m:mtr></m:mtable></m:mrow></m:mrow></m:math>`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			formula, err := ConvertMathML(parseMath(t, tt.source))
			if err != nil {
				t.Fatalf("конвертировать: %v", err)
			}
			if err := markdown.ValidateFormulas("$" + formula + "$"); err != nil {
				t.Fatalf("проверить формулу %q: %v", formula, err)
			}
		})
	}
}

func TestConvertMathMLUnsupported(t *testing.T) {
	_, err := ConvertMathML(parseMath(t, `<m:math><m:foo>x</m:foo></m:math>`))
	if err == nil {
		t.Fatal("ожидалась ошибка неподдержанной конструкции")
	}
	if !strings.Contains(err.Error(), "foo") {
		t.Fatalf("ошибка не называет конструкцию: %v", err)
	}
}

func TestNormalizeOperators(t *testing.T) {
	got := normalizeOperators("a\u2212b\u2009\u22C5\u200Ac 90\u00B0")
	if got != "a-b\\cdot c 90^\\circ" {
		t.Fatalf("нормализация = %q", got)
	}
}

func TestConvertMathMLUnderOver(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name:   "пустые пределы не ломают основание",
			source: `<m:math><m:mi>y</m:mi><m:mo>=</m:mo><m:munderover><m:mi>x</m:mi><m:mrow></m:mrow><m:mrow></m:mrow></m:munderover></m:math>`,
			want:   "y=x",
		},
		{
			name:   "нижний и верхний пределы",
			source: `<m:math><m:munderover><m:mo>∑</m:mo><m:mi>i</m:mi><m:mi>n</m:mi></m:munderover></m:math>`,
			want:   `\underset{i}{\overset{n}{∑}}`,
		},
		{
			name:   "пустой верхний индекс",
			source: `<m:math><m:msubsup><m:mi>x</m:mi><m:mn>1</m:mn><m:mrow></m:mrow></m:msubsup></m:math>`,
			want:   `{x}_{1}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ConvertMathML(parseMath(t, tt.source))
			if err != nil {
				t.Fatalf("конвертировать: %v", err)
			}
			if got != tt.want {
				t.Fatalf("получено %q, ожидалось %q", got, tt.want)
			}
		})
	}
}
