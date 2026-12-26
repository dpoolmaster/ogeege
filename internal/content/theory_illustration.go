package content

import (
	"strings"

	"github.com/google/uuid"

	"oge-ege/internal/shared/markdown"
)

// MaxTheoryIllustrations — максимальное число маркеров иллюстраций в теории.
const MaxTheoryIllustrations = 10

const illustrationFenceOpen = "```illustration"

// TheoryIllustration описывает маркер иллюстрации в тексте теории.
//
// Start и End — байтовые границы всего fenced-блока в исходном тексте
// (End не включает завершающий перевод строки), чтобы заменить маркер на
// Markdown-изображение без пересборки остального текста.
type TheoryIllustration struct {
	Kind    string
	Caption string
	Brief   string
	Start   int
	End     int
}

// Complete сообщает, заполнены ли обязательные поля маркера.
func (i TheoryIllustration) Complete() bool {
	return strings.TrimSpace(i.Kind) != "" &&
		strings.TrimSpace(i.Caption) != "" &&
		strings.TrimSpace(i.Brief) != ""
}

// ParseIllustrations находит все маркеры иллюстраций в тексте теории.
//
// Маркер ищется по строкам, поэтому байтовые границы точны даже при
// многобайтовых символах. Незакрытый блок считается маркером до конца текста:
// он всё равно блокирует публикацию и позволяет методисту увидеть проблему.
func ParseIllustrations(contentMD string) []TheoryIllustration {
	var (
		markers []TheoryIllustration
		current *TheoryIllustration
	)

	forEachLine(contentMD, func(start, contentEnd, _ int) {
		line := strings.TrimRight(contentMD[start:contentEnd], "\r")
		trimmed := strings.TrimSpace(line)

		if current == nil {
			if trimmed == illustrationFenceOpen {
				current = &TheoryIllustration{Start: start}
			}
			return
		}

		if trimmed == "```" {
			current.End = contentEnd
			markers = append(markers, *current)
			current = nil
			return
		}

		key, value, ok := strings.Cut(trimmed, ":")
		if !ok {
			return
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "kind":
			if current.Kind == "" {
				current.Kind = value
			}
		case "caption":
			if current.Caption == "" {
				current.Caption = value
			}
		case "brief":
			if current.Brief == "" {
				current.Brief = value
			}
		}
	})

	if current != nil {
		current.End = len(contentMD)
		markers = append(markers, *current)
	}

	return markers
}

// HasIllustrations сообщает, есть ли в тексте маркеры иллюстраций.
func HasIllustrations(contentMD string) bool {
	return len(ParseIllustrations(contentMD)) > 0
}

// NormalizeIllustrations оставляет в тексте первые MaxTheoryIllustrations
// маркеров иллюстраций, удаляя лишние блоки.
func NormalizeIllustrations(contentMD string) string {
	markers := ParseIllustrations(contentMD)
	if len(markers) <= MaxTheoryIllustrations {
		return contentMD
	}

	var out strings.Builder
	out.Grow(len(contentMD))
	cursor := 0
	for _, marker := range markers[MaxTheoryIllustrations:] {
		if marker.Start < cursor {
			continue
		}
		out.WriteString(contentMD[cursor:marker.Start])
		end := marker.End
		if end < len(contentMD) && contentMD[end] == '\r' {
			end++
		}
		if end < len(contentMD) && contentMD[end] == '\n' {
			end++
		}
		cursor = end
	}
	out.WriteString(contentMD[cursor:])

	return out.String()
}

// NormalizeMarkup нормализует LaTeX и маркеры иллюстраций в ответе модели.
func NormalizeMarkup(source string) string {
	return NormalizeIllustrations(markdown.NormalizeLaTeX(source))
}

// EscapeIllustrationCaption экранирует подпись иллюстрации для alt-текста
// Markdown-изображения.
func EscapeIllustrationCaption(caption string) string {
	return markdown.EscapeImageAlt(caption)
}

// IllustrationImageMarkdown формирует Markdown-изображение с экранированной
// подписью и видимую строку-подпись под ним.
func IllustrationImageMarkdown(caption, url string) string {
	escaped := EscapeIllustrationCaption(caption)

	return "![" + escaped + "](" + url + ")\n\n*" + escaped + "*"
}

// ReplaceIllustrationMarker заменяет маркер иллюстрации с указанным индексом
// на replacement, сохраняя остальной текст без изменений.
func ReplaceIllustrationMarker(contentMD string, index int, replacement string) (string, TheoryIllustration, bool) {
	markers := ParseIllustrations(contentMD)
	if index < 0 || index >= len(markers) {
		return contentMD, TheoryIllustration{}, false
	}
	marker := markers[index]

	var out strings.Builder
	out.Grow(len(contentMD) - (marker.End - marker.Start) + len(replacement))
	out.WriteString(contentMD[:marker.Start])
	out.WriteString(replacement)
	out.WriteString(contentMD[marker.End:])

	return out.String(), marker, true
}

// DrawingImageURL возвращает адрес сохранённого рисунка в Markdown.
func DrawingImageURL(id uuid.UUID) string {
	return "/drawings/" + id.String() + ".svg"
}

// HasDrawingImage сообщает, есть ли в тексте Markdown-изображение с указанным
// адресом рисунка.
func HasDrawingImage(contentMD, url string) bool {
	_, _, ok := findDrawingImage(contentMD, url)

	return ok
}

// ReplaceDrawingImage заменяет первое Markdown-изображение с адресом url на
// replacement, сохраняя окружающий текст без изменений.
func ReplaceDrawingImage(contentMD, url, replacement string) (string, bool) {
	start, end, ok := findDrawingImage(contentMD, url)
	if !ok {
		return contentMD, false
	}

	var out strings.Builder
	out.Grow(len(contentMD) - (end - start) + len(replacement))
	out.WriteString(contentMD[:start])
	out.WriteString(replacement)
	out.WriteString(contentMD[end:])

	return out.String(), true
}

// findDrawingImage находит первое изображение вида ![alt](url).
func findDrawingImage(contentMD, url string) (int, int, bool) {
	for offset := 0; offset+1 < len(contentMD); {
		rel := strings.Index(contentMD[offset:], "![")
		if rel < 0 {
			return 0, 0, false
		}
		start := offset + rel
		altEnd := start + 2
		for altEnd < len(contentMD) {
			if contentMD[altEnd] == '\\' {
				altEnd += 2
				continue
			}
			if contentMD[altEnd] == ']' {
				break
			}
			altEnd++
		}
		if altEnd+1 >= len(contentMD) || contentMD[altEnd] != ']' || contentMD[altEnd+1] != '(' {
			offset = start + 2
			continue
		}
		urlStart := altEnd + 2
		urlEnd := urlStart
		for urlEnd < len(contentMD) && contentMD[urlEnd] != ')' &&
			contentMD[urlEnd] != '\n' && contentMD[urlEnd] != '\r' {
			urlEnd++
		}
		if urlEnd >= len(contentMD) || contentMD[urlEnd] != ')' {
			offset = start + 2
			continue
		}
		if strings.TrimSpace(contentMD[urlStart:urlEnd]) == url {
			return start, urlEnd + 1, true
		}
		offset = urlEnd + 1
	}

	return 0, 0, false
}

// forEachLine перебирает строки текста, передавая байтовые границы начала
// строки, конца содержимого без перевода строки и начала следующей строки.
func forEachLine(text string, fn func(start, contentEnd, next int)) {
	for start := 0; start < len(text); {
		rel := strings.IndexByte(text[start:], '\n')
		if rel < 0 {
			contentEnd := len(text)
			if contentEnd > start && text[contentEnd-1] == '\r' {
				contentEnd--
			}
			fn(start, contentEnd, len(text))
			return
		}
		newline := start + rel
		contentEnd := newline
		if contentEnd > start && text[contentEnd-1] == '\r' {
			contentEnd--
		}
		fn(start, contentEnd, newline+1)
		start = newline + 1
	}
}
