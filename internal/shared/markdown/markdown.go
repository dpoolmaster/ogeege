// Package markdown рендерит Markdown в безопасный HTML и проверяет формулы LaTeX.
package markdown

import (
	"errors"
	"fmt"
	stdhtml "html"
	"strconv"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
)

var (
	renderer = goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithRendererOptions(html.WithUnsafe()),
	)
	policy = newPolicy()
)

// Render преобразует Markdown в HTML и санитизирует результат по allowlist.
//
// Формулы LaTeX защищаются от Markdown-экранирования на время работы goldmark,
// чтобы обратные слэши и знаки вроде `\%` дошли до KaTeX без изменений.
func Render(source string) (string, error) {
	protected, restore := protectMath(source)
	var buf strings.Builder
	if err := renderer.Convert([]byte(protected), &buf); err != nil {
		return "", fmt.Errorf("отрендерить Markdown: %w", err)
	}

	return restore(policy.Sanitize(buf.String())), nil
}

// Sanitize очищает HTML по тому же allowlist, что и Render.
func Sanitize(source string) string {
	return policy.Sanitize(source)
}

// NormalizeLaTeX экранирует неэкранированный знак процента внутри
// математических сегментов Markdown ($...$ и $$...$$).
//
// Текст вне формул, fenced code blocks, inline-код и экранированные \$ не
// изменяются. Функция идемпотентна.
func NormalizeLaTeX(source string) string {
	var out strings.Builder
	out.Grow(len(source))

	for i := 0; i < len(source); {
		line, next, hasNewline := nextLine(source, i)
		if fenceChar, fenceLen, ok := openingFence(line); ok {
			out.WriteString(line)
			if hasNewline {
				out.WriteByte('\n')
			}
			i = next
			for i < len(source) {
				inner, innerNext, innerNewline := nextLine(source, i)
				out.WriteString(inner)
				if innerNewline {
					out.WriteByte('\n')
				}
				i = innerNext
				if closingFence(inner, fenceChar, fenceLen) {
					break
				}
			}
			continue
		}

		// Копим подряд идущие строки вне ограждений, чтобы формулы могли
		// переноситься между строками.
		start := i
		for i < len(source) {
			line, next, hasNewline = nextLine(source, i)
			if i != start {
				if _, _, ok := openingFence(line); ok {
					break
				}
			}
			i = next
			if !hasNewline {
				break
			}
		}
		out.WriteString(transformMathSegments(source[start:i], EscapeMathPercent))
	}

	return out.String()
}

func protectMath(source string) (string, func(string) string) {
	prefix := "OGEMATHSEGMENT"
	for strings.Contains(source, prefix) {
		prefix += "X"
	}
	const suffix = "Z"

	var segments []string
	protected := transformMathSegments(source, func(inner string) string {
		token := prefix + strconv.Itoa(len(segments)) + suffix
		segments = append(segments, stdhtml.EscapeString(inner))

		return token
	})
	restore := func(rendered string) string {
		for index, segment := range segments {
			token := prefix + strconv.Itoa(index) + suffix
			rendered = strings.ReplaceAll(rendered, token, segment)
		}

		return rendered
	}

	return protected, restore
}

// EscapeMathPercent экранирует неэкранированный знак процента в уже
// изолированном фрагменте LaTeX.
//
// Символы, экранированные обратным слэшем, копируются парами, поэтому
// чётность числа слэшей перед процентом учитывается: `50%` -> `50\%`,
// `50\%` остаётся без изменений, `\\%` -> `\\\%`.
func EscapeMathPercent(formula string) string {
	if !strings.Contains(formula, "%") {
		return formula
	}

	var out strings.Builder
	out.Grow(len(formula) + strings.Count(formula, "%"))
	for i := 0; i < len(formula); {
		switch formula[i] {
		case '\\':
			out.WriteByte(formula[i])
			if i+1 < len(formula) {
				out.WriteByte(formula[i+1])
				i += 2
			} else {
				i++
			}
		case '%':
			out.WriteByte('\\')
			out.WriteByte('%')
			i++
		default:
			out.WriteByte(formula[i])
			i++
		}
	}

	return out.String()
}

// ValidateFormulas проверяет сбалансированность формул LaTeX в Markdown.
func ValidateFormulas(source string) error {
	for _, segment := range mathSegments(source) {
		if err := validateFormula(segment); err != nil {
			return err
		}
	}

	return nil
}

func newPolicy() *bluemonday.Policy {
	p := bluemonday.NewPolicy()

	p.AllowStandardURLs()
	p.AllowRelativeURLs(true)
	p.RequireNoFollowOnLinks(true)

	p.AllowElements(
		"p", "br", "hr",
		"h1", "h2", "h3", "h4", "h5", "h6",
		"strong", "b", "em", "i", "u", "s", "del", "sub", "sup", "mark",
		"ul", "ol", "li",
		"blockquote",
		"code", "pre",
		"table", "thead", "tbody", "tfoot", "tr", "th", "td",
		"div", "span",
	)
	p.AllowAttrs("class").OnElements("div", "span", "code", "pre", "table", "th", "td")
	p.AllowAttrs("href").OnElements("a")
	p.AllowAttrs("title").OnElements("a", "code", "span", "div")
	p.AllowAttrs("src", "alt", "title").OnElements("img")
	p.AllowAttrs("colspan", "rowspan").OnElements("th", "td")
	p.AllowElements("img")

	return p
}

func nextLine(source string, start int) (string, int, bool) {
	if end := strings.IndexByte(source[start:], '\n'); end >= 0 {
		return source[start : start+end], start + end + 1, true
	}

	return source[start:], len(source), false
}

func openingFence(line string) (byte, int, bool) {
	trimmed := line
	spaces := 0
	for len(trimmed) > 0 && trimmed[0] == ' ' && spaces < 4 {
		trimmed = trimmed[1:]
		spaces++
	}
	if spaces > 3 || len(trimmed) < 3 {
		return 0, 0, false
	}
	char := trimmed[0]
	if char != '`' && char != '~' {
		return 0, 0, false
	}
	length := 0
	for length < len(trimmed) && trimmed[length] == char {
		length++
	}
	if length < 3 {
		return 0, 0, false
	}

	return char, length, true
}

func closingFence(line string, char byte, minLength int) bool {
	trimmed := line
	spaces := 0
	for len(trimmed) > 0 && trimmed[0] == ' ' && spaces < 4 {
		trimmed = trimmed[1:]
		spaces++
	}
	if spaces > 3 {
		return false
	}
	length := 0
	for length < len(trimmed) && trimmed[length] == char {
		length++
	}
	if length < minLength {
		return false
	}

	return strings.TrimSpace(trimmed[length:]) == ""
}

func transformMathSegments(text string, transform func(string) string) string {
	var out strings.Builder
	out.Grow(len(text))

	for i := 0; i < len(text); {
		switch text[i] {
		case '\\':
			out.WriteByte(text[i])
			if i+1 < len(text) {
				out.WriteByte(text[i+1])
				i += 2
			} else {
				i++
			}
		case '`':
			runLength := backtickRun(text, i)
			if closeAt := findBacktickClose(text, i+runLength, runLength); closeAt >= 0 {
				out.WriteString(text[i : closeAt+runLength])
				i = closeAt + runLength
				continue
			}
			out.WriteString(text[i : i+runLength])
			i += runLength
		case '$':
			delimiter := "$"
			start := i + 1
			if i+1 < len(text) && text[i+1] == '$' {
				delimiter = "$$"
				start = i + 2
			}
			end := findMathDelimiter(text, start, delimiter)
			if end < 0 {
				out.WriteString(text[i:start])
				i = start
				continue
			}
			out.WriteString(delimiter)
			out.WriteString(transform(text[start:end]))
			out.WriteString(delimiter)
			i = end + len(delimiter)
		default:
			out.WriteByte(text[i])
			i++
		}
	}

	return out.String()
}

func backtickRun(text string, start int) int {
	length := 0
	for start+length < len(text) && text[start+length] == '`' {
		length++
	}

	return length
}

func findBacktickClose(text string, start, runLength int) int {
	for i := start; i < len(text); {
		if text[i] != '`' {
			i++
			continue
		}
		length := backtickRun(text, i)
		if length == runLength {
			return i
		}
		i += length
	}

	return -1
}

func findMathDelimiter(text string, start int, delimiter string) int {
	for i := start; i < len(text); {
		if text[i] == '\\' {
			if i+1 < len(text) {
				i += 2
			} else {
				i++
			}
			continue
		}
		if strings.HasPrefix(text[i:], delimiter) {
			return i
		}
		i++
	}

	return -1
}

func mathSegments(source string) []string {
	var segments []string

	for i := 0; i < len(source); i++ {
		if source[i] != '$' {
			continue
		}

		delimiter := "$"
		start := i + 1
		if i+1 < len(source) && source[i+1] == '$' {
			delimiter = "$$"
			start = i + 2
		}

		end := strings.Index(source[start:], delimiter)
		if end < 0 {
			// Незакрытый $$ — ошибка разметки. Одиночный $ без пары считаем
			// литералом (цена, символ) и продолжаем поиск, чтобы не ломать
			// сохранение условий в треках без формул.
			if delimiter == "$$" {
				segments = append(segments, source[start:])
				break
			}
			continue
		}

		segments = append(segments, source[start:start+end])
		i = start + end + len(delimiter) - 1
	}

	return segments
}

// MaxImageAltRunes ограничивает длину alt-текста Markdown-изображения.
const MaxImageAltRunes = 200

// NormalizeImageAlt очищает alt-текст изображения: заменяет переводы строк и
// повторяющиеся пробелы одним пробелом и обрезает по разумной длине.
func NormalizeImageAlt(caption string) string {
	cleaned := strings.Join(strings.Fields(caption), " ")
	runes := []rune(cleaned)
	if len(runes) > MaxImageAltRunes {
		cleaned = strings.TrimSpace(string(runes[:MaxImageAltRunes]))
	}

	return cleaned
}

// EscapeImageAlt очищает alt-текст и экранирует символы, ломающие синтаксис
// Markdown-изображения.
func EscapeImageAlt(caption string) string {
	cleaned := NormalizeImageAlt(caption)
	replacer := strings.NewReplacer(
		`\`, `\\`,
		`[`, `\[`,
		`]`, `\]`,
	)

	return replacer.Replace(cleaned)
}

func validateFormula(formula string) error {
	if strings.TrimSpace(formula) == "" {
		return errors.New("пустая формула LaTeX")
	}

	depth := 0
	for _, r := range formula {
		switch r {
		case '{':
			depth++
		case '}':
			depth--
			if depth < 0 {
				return errors.New("несбалансированные скобки в формуле LaTeX")
			}
		}
	}
	if depth != 0 {
		return errors.New("несбалансированные скобки в формуле LaTeX")
	}

	if strings.Count(formula, `\begin{`) != strings.Count(formula, `\end{`) {
		return errors.New("несбалансированные окружения LaTeX")
	}
	if strings.Count(formula, `\left`) != strings.Count(formula, `\right`) {
		return errors.New("несбалансированные \\left и \\right в формуле LaTeX")
	}

	return nil
}
