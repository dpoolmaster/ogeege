// Package markdown рендерит Markdown в безопасный HTML и проверяет формулы LaTeX.
package markdown

import (
	"errors"
	"fmt"
	stdhtml "html"
	"regexp"
	"strconv"
	"strings"
	"unicode"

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

// Heading — заголовок отрендеренного документа для оглавления.
type Heading struct {
	Level int
	ID    string
	Title string
}

// Document — безопасный HTML и оглавление по его заголовкам.
type Document struct {
	HTML     string
	Headings []Heading
}

var (
	headingPattern = regexp.MustCompile(`(?is)<(h[1-6])>(.*?)</h[1-6]>`)
	tagPattern     = regexp.MustCompile(`<[^>]+>`)
	imageParaPatt  = regexp.MustCompile(`(?is)<p><img\s+([^>]*?)\s*/?></p>`)
	altPattern     = regexp.MustCompile(`(?i)\balt="([^"]*)"`)
)

// RenderDocument рендерит Markdown как Render, нумерует заголовки стабильными
// id и собирает оглавление для якорных ссылок без JavaScript.
func RenderDocument(source string) (Document, error) {
	rendered, err := Render(source)
	if err != nil {
		return Document{}, err
	}

	rendered = wrapIllustrations(rendered)
	used := make(map[string]int)
	var headings []Heading
	html := headingPattern.ReplaceAllStringFunc(rendered, func(match string) string {
		parts := headingPattern.FindStringSubmatch(match)
		if len(parts) != 3 {
			return match
		}
		tag := parts[1]
		inner := parts[2]
		title := headingText(inner)
		if title == "" {
			return match
		}
		base := headingSlug(title)
		count := used[base]
		used[base] = count + 1
		id := base
		if count > 0 {
			id = base + "-" + strconv.Itoa(count+1)
		}
		headings = append(headings, Heading{
			Level: int(tag[1] - '0'),
			ID:    id,
			Title: title,
		})

		return "<" + tag + ` id="` + id + `">` + inner + "</" + tag + ">"
	})

	return Document{HTML: html, Headings: headings}, nil
}

func headingText(inner string) string {
	text := stdhtml.UnescapeString(tagPattern.ReplaceAllString(inner, ""))
	return strings.Join(strings.Fields(text), " ")
}

func headingSlug(title string) string {
	var out strings.Builder
	lastDash := true
	for _, r := range strings.ToLower(title) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			out.WriteRune(r)
			lastDash = false
		case unicode.IsLetter(r), unicode.IsDigit(r):
			transliterated := transliterate(r)
			if transliterated != "" {
				out.WriteString(transliterated)
				lastDash = false
			}
		default:
			if !lastDash {
				out.WriteByte('-')
				lastDash = true
			}
		}
	}
	slug := strings.Trim(out.String(), "-")
	if slug == "" {
		return "section"
	}

	return slug
}

func transliterate(r rune) string {
	switch r {
	case 'а':
		return "a"
	case 'б':
		return "b"
	case 'в':
		return "v"
	case 'г':
		return "g"
	case 'д':
		return "d"
	case 'е', 'ё':
		return "e"
	case 'ж':
		return "zh"
	case 'з':
		return "z"
	case 'и':
		return "i"
	case 'й':
		return "y"
	case 'к':
		return "k"
	case 'л':
		return "l"
	case 'м':
		return "m"
	case 'н':
		return "n"
	case 'о':
		return "o"
	case 'п':
		return "p"
	case 'р':
		return "r"
	case 'с':
		return "s"
	case 'т':
		return "t"
	case 'у':
		return "u"
	case 'ф':
		return "f"
	case 'х':
		return "h"
	case 'ц':
		return "ts"
	case 'ч':
		return "ch"
	case 'ш':
		return "sh"
	case 'щ':
		return "sch"
	case 'ъ', 'ь':
		return ""
	case 'ы':
		return "y"
	case 'э':
		return "e"
	case 'ю':
		return "yu"
	case 'я':
		return "ya"
	default:
		return ""
	}
}

func wrapIllustrations(html string) string {
	return imageParaPatt.ReplaceAllStringFunc(html, func(match string) string {
		parts := imageParaPatt.FindStringSubmatch(match)
		if len(parts) != 2 {
			return match
		}
		attrs := parts[1]
		alt := altPattern.FindStringSubmatch(attrs)
		if len(alt) != 2 || strings.TrimSpace(alt[1]) == "" {
			return match
		}
		caption := stdhtml.EscapeString(stdhtml.UnescapeString(alt[1]))

		return `<figure class="v-theory__figure"><img ` + attrs + `><figcaption>` + caption + `</figcaption></figure>`
	})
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

// ValidateTheoryFormulas проверяет разметку формул LaTeX в тексте теории:
// формулы допускаются только в делимитерах $...$ и $$...$$.
//
// Дополнительно отклоняются неподдерживаемые делимитеры \(...\) и \[...\],
// сырые окружения \begin{...} вне формул и математические выражения в
// квадратных скобках [...]. Fenced-блоки кода, inline-код, Markdown-ссылки и
// изображения пропускаются.
func ValidateTheoryFormulas(source string) error {
	return validateTheoryMarkup(source)
}

func validateTheoryMarkup(source string) error {
	for i := 0; i < len(source); {
		line, next, _ := nextLine(source, i)
		if fenceChar, fenceLen, ok := openingFence(line); ok {
			i = next
			for i < len(source) {
				inner, innerNext, innerNewline := nextLine(source, i)
				i = innerNext
				if closingFence(inner, fenceChar, fenceLen) {
					break
				}
				if !innerNewline {
					break
				}
			}
			continue
		}

		// Склеиваем подряд идущие строки вне ограждений, чтобы inline-код и
		// формулы могли переноситься между строками.
		start := i
		for i < len(source) {
			line, next, hasNewline := nextLine(source, i)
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
		if err := validateTheoryChunk(source[start:i]); err != nil {
			return err
		}
	}

	return nil
}

func validateTheoryChunk(text string) error {
	for i := 0; i < len(text); {
		switch text[i] {
		case '\\':
			if i+1 < len(text) {
				switch text[i+1] {
				case '(', ')', '[', ']':
					return errors.New("неподдерживаемый делимитер LaTeX: используйте только $...$ или $$...$$")
				}
				if strings.HasPrefix(text[i:], `\begin{`) || strings.HasPrefix(text[i:], `\end{`) {
					return errors.New("сырое окружение LaTeX вне формулы: поместите окружение внутрь $...$ или $$...$$")
				}
				i += 2
			} else {
				i++
			}
		case '`':
			runLength := backtickRun(text, i)
			if closeAt := findBacktickClose(text, i+runLength, runLength); closeAt >= 0 {
				i = closeAt + runLength
			} else {
				i += runLength
			}
		case '$':
			delimiter := "$"
			start := i + 1
			if i+1 < len(text) && text[i+1] == '$' {
				delimiter = "$$"
				start = i + 2
			}
			end := findMathDelimiter(text, start, delimiter)
			if end < 0 {
				if delimiter == "$$" {
					if err := validateFormula(text[start:]); err != nil {
						return err
					}
				}
				i = start
				continue
			}
			if err := validateFormula(text[start:end]); err != nil {
				return err
			}
			i = end + len(delimiter)
		case '[':
			closing := findClosingBracket(text, i+1)
			if closing < 0 {
				i++
				continue
			}
			if closing+1 < len(text) && text[closing+1] == '(' {
				if end := findClosingParen(text, closing+2); end >= 0 {
					i = end + 1
				} else {
					i = closing + 1
				}
				continue
			}
			if hasMathIndicators(text[i+1 : closing]) {
				return errors.New("математическое выражение в квадратных скобках вне формулы: используйте $...$ или $$...$$")
			}
			i = closing + 1
		default:
			i++
		}
	}

	return nil
}

func findClosingBracket(text string, start int) int {
	depth := 1
	for i := start; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i
			}
		}
	}

	return -1
}

func findClosingParen(text string, start int) int {
	depth := 1
	for i := start; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}

	return -1
}

func hasMathIndicators(text string) bool {
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\\', '^', '_', '{', '}', '+', '-', '*', '/', '=', '<', '>', ';':
			return true
		}
	}

	return false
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
	for i := 0; i < len(formula); i++ {
		switch formula[i] {
		case '\\':
			// Экранированные \{ и \} — литеральные символы, а не группы.
			i++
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
	if countLaTeXCommand(formula, "left") != countLaTeXCommand(formula, "right") {
		return errors.New("несбалансированные \\left и \\right в формуле LaTeX")
	}

	return nil
}

// countLaTeXCommand считает команды с точным именем, чтобы \leftrightarrow
// и \rightarrow не принимались за \left и \right.
func countLaTeXCommand(formula, name string) int {
	count := 0
	for i := 0; i < len(formula); i++ {
		if formula[i] != '\\' {
			continue
		}
		if i+1 < len(formula) && formula[i+1] == '\\' {
			i++
			continue
		}
		j := i + 1
		for j < len(formula) && ((formula[j] >= 'a' && formula[j] <= 'z') || (formula[j] >= 'A' && formula[j] <= 'Z')) {
			j++
		}
		if formula[i+1:j] == name {
			count++
		}
		i = j - 1
	}

	return count
}
