package tools

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"oge-ege/internal/shared/markdown"
)

// directivePrefixes — прелюдии, которые задают режим работы MetaPost.
//
// Раннер сам выставляет `outputformat`, `filenametemplate` и `defaultscale`,
// а `prologues` меняет режим вставки шрифтов. Повторные присваивания в файле
// модели дают `Improper ':='` или `Inconsistent equation` и останавливают
// mpost: например, `defaultscale := 1` вернул бы мелкие подписи.
var directivePrefixes = []string{
	"prologues",
	"outputformat",
	"outputtemplate",
	"filenametemplate",
	"defaultscale",
}

// CleanMetaPostSource очищает ответ модели перед запуском MetaPost.
//
// Модель нередко заворачивает код в ограждение markdown-блока и повторяет
// служебные директивы (`input plain`, прелюдии вывода), которые уже
// выставлены раннером. Она же использует `:=` вместо `=` и повторно
// присваивает вершины. Пустой после очистки код — ошибка: запускать mpost
// без рисунка бессмысленно.
func CleanMetaPostSource(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	text = stripCodeFence(text)

	lines := strings.Split(text, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		if isPlainInput(line) || isOutputDirective(line) {
			continue
		}
		kept = append(kept, normalizeAssignment(line))
	}
	kept = dedupeAssignments(kept)

	cleaned := strings.TrimSpace(strings.Join(kept, "\n"))
	if cleaned == "" {
		return "", fmt.Errorf("%w: модель вернула пустой рисунок", ErrInvalid)
	}

	return cleaned, nil
}

// ValidateMetaPostStrings проверяет строковые литералы MetaPost до запуска
// mpost.
//
// MetaPost через plain/infont записывает байты UTF-8 в SVG как символы
// шрифта и портит файл, поэтому русский текст должен находиться только в
// TeX-подписи btex ... etex. Комментарии MetaPost, ASCII-строки и содержимое
// btex ... etex пропускаются.
func ValidateMetaPostStrings(source string) error {
	for i := 0; i < len(source); {
		if isBtexKeyword(source, i) {
			end := indexEtexKeyword(source, i+len("btex"))
			if end < 0 {
				// Незакрытый btex разберёт сам mpost понятной ошибкой.
				return nil
			}
			i = end + len("etex")
			continue
		}

		switch source[i] {
		case '%':
			end := strings.IndexByte(source[i:], '\n')
			if end < 0 {
				return nil
			}
			i += end + 1
		case '"':
			i++
			for i < len(source) && source[i] != '"' {
				if source[i] >= utf8.RuneSelf {
					return fmt.Errorf("%w: не-ASCII символ в строковой подписи MetaPost; русский текст и буквы оформляйте через btex ... etex", ErrInvalid)
				}
				i++
			}
			if i < len(source) {
				i++
			}
		default:
			i++
		}
	}

	return nil
}

// NormalizeMetaPost экранирует неэкранированный `%` в LaTeX-фрагментах
// ответа модели до запуска MetaPost.
//
// Обрабатываются математические сегменты `$...$`/`$$...$$` и содержимое
// `btex ... etex` (включая формулы без долларов). Комментарии MetaPost вне
// `btex` и строковые литералы остаются без изменений.
func NormalizeMetaPost(source string) string {
	var out strings.Builder
	out.Grow(len(source))

	for i := 0; i < len(source); {
		if isBtexKeyword(source, i) {
			contentStart := i + len("btex")
			end := indexEtexKeyword(source, contentStart)
			if end < 0 {
				out.WriteString(source[i:])
				break
			}
			out.WriteString(source[i:contentStart])
			out.WriteString(markdown.EscapeMathPercent(source[contentStart:end]))
			out.WriteString("etex")
			i = end + len("etex")
			continue
		}

		switch source[i] {
		case '"':
			end := i + 1
			for end < len(source) && source[end] != '"' {
				end++
			}
			if end < len(source) {
				end++
			}
			out.WriteString(source[i:end])
			i = end
		case '%':
			end := strings.IndexByte(source[i:], '\n')
			if end < 0 {
				out.WriteString(source[i:])
				return out.String()
			}
			out.WriteString(source[i : i+end+1])
			i += end + 1
		case '$':
			delimiter := "$"
			start := i + 1
			if i+1 < len(source) && source[i+1] == '$' {
				delimiter = "$$"
				start = i + 2
			}
			end := findMathDelimiter(source, start, delimiter)
			if end < 0 {
				out.WriteString(source[i:start])
				i = start
				continue
			}
			out.WriteString(delimiter)
			out.WriteString(markdown.EscapeMathPercent(source[start:end]))
			out.WriteString(delimiter)
			i = end + len(delimiter)
		default:
			out.WriteByte(source[i])
			i++
		}
	}

	return out.String()
}

func isBtexKeyword(source string, index int) bool {
	if !strings.HasPrefix(source[index:], "btex") {
		return false
	}
	if index > 0 && isMetaPostIdentChar(source[index-1]) {
		return false
	}

	return index+len("btex") >= len(source) || !isMetaPostIdentChar(source[index+len("btex")])
}

func indexEtexKeyword(source string, start int) int {
	for i := start; i+len("etex") <= len(source); i++ {
		if !strings.HasPrefix(source[i:], "etex") {
			continue
		}
		if i > 0 && isMetaPostIdentChar(source[i-1]) {
			continue
		}
		if i+len("etex") < len(source) && isMetaPostIdentChar(source[i+len("etex")]) {
			continue
		}

		return i
	}

	return -1
}

func isMetaPostIdentChar(char byte) bool {
	return char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' ||
		char >= '0' && char <= '9' || char == '_'
}

func findMathDelimiter(source string, start int, delimiter string) int {
	for i := start; i < len(source); {
		if source[i] == '\\' {
			if i+1 < len(source) {
				i += 2
			} else {
				i++
			}
			continue
		}
		if strings.HasPrefix(source[i:], delimiter) {
			return i
		}
		i++
	}

	return -1
}

// normalizeAssignment заменяет `:=` на `=` вне строковых литералов.
//
// Начальное присваивание `:=` допустимо только для новой переменной на
// верхнем уровне; внутри beginfig оно всегда ошибка, поэтому безопаснее
// привести все операторы к обычному присваиванию.
func normalizeAssignment(line string) string {
	if !strings.Contains(line, ":=") {
		return line
	}
	return replaceOutsideLiterals(line, ":=", "=")
}

// dedupeAssignments оставляет последнее присваивание для каждой переменной.
//
// Модель обычно «рассуждает» в коде: пишет вариант, комментирует его и
// переписывает заново. В MetaPost повторное `z.A = ...` превращается в
// уравнение, и несовместные значения дают `Inconsistent equation`. Рисунок
// должен описываться окончательным вариантом, поэтому промежуточные строки
// удаляются. `whatever`-присваивания не трогаются: это системы уравнений.
func dedupeAssignments(lines []string) []string {
	seen := make(map[string]struct{}, len(lines))
	kept := make([]string, len(lines))
	copy(kept, lines)

	for i := len(lines) - 1; i >= 0; i-- {
		target, ok := assignmentTarget(lines[i])
		if !ok {
			continue
		}
		if _, duplicate := seen[target]; duplicate {
			kept[i] = ""
			continue
		}
		seen[target] = struct{}{}
	}

	result := make([]string, 0, len(kept))
	for _, line := range kept {
		if line == "" {
			continue
		}
		result = append(result, line)
	}

	return result
}

// assignmentTarget возвращает имя переменной в начале простого присваивания
// `имя = значение;`. Уравнения с whatever, объявления и вызовы не считаются.
func assignmentTarget(line string) (string, bool) {
	code := strings.TrimSpace(line)
	if strings.HasPrefix(code, "%") {
		return "", false
	}

	index := strings.Index(code, "=")
	if index <= 0 || strings.Contains(code[index:], "==") {
		return "", false
	}
	// `:=` уже нормализован в `=`.
	target := strings.TrimSpace(code[:index])
	if target == "" || strings.ContainsAny(target, " (),+-*/[]{};\"'") {
		return "", false
	}
	if strings.Contains(strings.ToLower(code[index:]), "whatever") {
		return "", false
	}

	return target, true
}

// replaceOutsideLiterals заменяет подстроку, не затрагивая текст в кавычках.
func replaceOutsideLiterals(line, old, replacement string) string {
	var (
		builder   strings.Builder
		inLiteral bool
	)
	for i := 0; i < len(line); i++ {
		char := line[i]
		if char == '"' {
			inLiteral = !inLiteral
			builder.WriteByte(char)
			continue
		}
		if !inLiteral && strings.HasPrefix(line[i:], old) {
			builder.WriteString(replacement)
			i += len(old) - 1
			continue
		}
		builder.WriteByte(char)
	}

	return builder.String()
}

// stripCodeFence снимает первое обрамление вида ```mp ... ``` вместе с
// информационной строкой языка и пояснениями вокруг него.
//
// Модель часто начинает ответ пояснением и завершает его предложением о
// запуске mpost; в обработку должен попасть только код из ограждения.
func stripCodeFence(text string) string {
	start := strings.Index(text, "```")
	if start < 0 {
		return text
	}

	rest := text[start+len("```"):]
	// Строка языка после открывающего ограждения отбрасывается.
	lineEnd := strings.Index(rest, "\n")
	if lineEnd < 0 {
		return ""
	}
	body := rest[lineEnd+1:]

	end := strings.Index(body, "```")
	if end < 0 {
		return strings.TrimSpace(body)
	}

	return strings.TrimSpace(body[:end])
}

// codeLine отделяет код от комментария и отбрасывает пустые края.
func codeLine(line string) string {
	trimmed := strings.TrimSpace(line)
	if comment := strings.Index(trimmed, "%"); comment >= 0 {
		trimmed = strings.TrimSpace(trimmed[:comment])
	}
	trimmed = strings.TrimSuffix(trimmed, ";")
	trimmed = strings.TrimSpace(trimmed)

	return strings.ReplaceAll(trimmed, " ", "")
}

// isPlainInput проверяет служебную строку `input plain;` с необязательным
// завершающим `%`-комментарием. Строковые литералы рисунка сюда не попадают:
// команда input — верхнеуровневая инструкция.
func isPlainInput(line string) bool {
	return strings.EqualFold(codeLine(line), "inputplain")
}

// isOutputDirective проверяет присваивание прелюдии вывода: `prologues := 3;`,
// `outputformat = "svg";` и подобные. Строки внутри beginfig не трогаются:
// служебные прелюдии объявляются только на верхнем уровне.
func isOutputDirective(line string) bool {
	if strings.Contains(strings.TrimSpace(line), "beginfig") {
		return false
	}

	code := codeLine(line)
	if !strings.Contains(code, ":=") && !strings.Contains(code, "=") {
		return false
	}
	lower := strings.ToLower(code)
	for _, prefix := range directivePrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}

	return false
}
