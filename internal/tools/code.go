package tools

import (
	"fmt"
	"strings"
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
