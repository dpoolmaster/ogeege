package tools

import (
	"fmt"
	"strings"
)

// CleanMetaPostSource очищает ответ модели перед запуском MetaPost.
//
// Модель нередко заворачивает код в ограждение markdown-блока и повторяет
// команду `input plain`: plain уже предзагружен mpost, поэтому повторный
// ввод даёт `Redundant equation` и `Emergency stop`. Пустой после очистки
// код — ошибка: запускать mpost без рисунка бессмысленно.
func CleanMetaPostSource(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	text = stripCodeFence(text)

	lines := strings.Split(text, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		if isPlainInput(line) {
			continue
		}
		kept = append(kept, line)
	}

	cleaned := strings.TrimSpace(strings.Join(kept, "\n"))
	if cleaned == "" {
		return "", fmt.Errorf("%w: модель вернула пустой рисунок", ErrInvalid)
	}

	return cleaned, nil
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

// isPlainInput проверяет служебную строку `input plain;` с необязательным
// завершающим `%`-комментарием. Строковые литералы рисунка сюда не попадают:
// команда input — верхнеуровневая инструкция.
func isPlainInput(line string) bool {
	trimmed := strings.TrimSpace(line)
	if comment := strings.Index(trimmed, "%"); comment >= 0 {
		trimmed = strings.TrimSpace(trimmed[:comment])
	}
	trimmed = strings.TrimSuffix(trimmed, ";")
	trimmed = strings.TrimSpace(trimmed)

	return strings.EqualFold(trimmed, "input plain")
}
