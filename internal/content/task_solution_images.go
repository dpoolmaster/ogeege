package content

import (
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"

	"oge-ege/internal/shared/storage"
)

// Лимиты изображений при генерации эталонного решения.
const (
	// MaxTaskSolutionImages — максимальное число рисунков в условии и вариантах.
	MaxTaskSolutionImages = 10
	// MaxTaskSolutionImagesBytes — максимальный суммарный размер изображений.
	MaxTaskSolutionImagesBytes int64 = 10 << 20
)

// Виды допустимых изображений задания.
const (
	TaskSolutionImageMedia   = "media"
	TaskSolutionImageDrawing = "drawing"
)

// TaskSolutionImage описывает извлечённое из текста задания изображение.
// Number — сквозной номер рисунка (с 1) в порядке появления; Field — поле формы
// для ошибки валидации; Placement — человекочитаемое место («условие» или
// «вариант ответа N»).
type TaskSolutionImage struct {
	Number     int
	Kind       string
	URL        string
	StorageKey string
	DrawingID  uuid.UUID
	Caption    string
	Placement  string
	Field      string
}

// ExtractTaskSolutionImages извлекает Markdown-изображения из условия и
// вариантов ответа в порядке появления (сначала условие, затем варианты по
// позиции), заменяя каждую ссылку на «[рисунок N]». Допустимы только адреса
// /media/tasks/... и /drawings/<uuid>.svg; любой другой адрес — ошибка.
func ExtractTaskSolutionImages(
	statementMD string, options []TaskOptionInput,
) (string, []TaskOptionInput, []TaskSolutionImage, error) {
	images := make([]TaskSolutionImage, 0)
	statement, err := replaceTaskSolutionImages(statementMD, "условие", "statement_md", &images)
	if err != nil {
		return "", nil, nil, err
	}

	transformed := append([]TaskOptionInput(nil), options...)
	order := make([]int, len(transformed))
	for index := range transformed {
		order[index] = index
	}
	sort.SliceStable(order, func(i, j int) bool {
		return transformed[order[i]].Position < transformed[order[j]].Position
	})
	for _, index := range order {
		option := transformed[index]
		placement := "вариант ответа"
		if option.Position > 0 {
			placement = fmt.Sprintf("вариант ответа %d", option.Position)
		}
		content, err := replaceTaskSolutionImages(option.ContentMD, placement, "options", &images)
		if err != nil {
			return "", nil, nil, err
		}
		transformed[index].ContentMD = content
	}

	return statement, transformed, images, nil
}

// ValidateTaskSolutionImagesTotalSize проверяет суммарный размер изображений.
func ValidateTaskSolutionImagesTotalSize(total int64, field string) error {
	if total > MaxTaskSolutionImagesBytes {
		return invalidImage(field, fmt.Sprintf(
			"суммарный размер изображений превышает %d МиБ", MaxTaskSolutionImagesBytes>>20,
		))
	}

	return nil
}

func replaceTaskSolutionImages(
	text, placement, field string, images *[]TaskSolutionImage,
) (string, error) {
	var out strings.Builder
	out.Grow(len(text))
	cursor := 0
	for offset := 0; offset+1 < len(text); {
		rel := strings.Index(text[offset:], "![")
		if rel < 0 {
			break
		}
		start := offset + rel
		altEnd := start + 2
		foundAlt := false
		for altEnd < len(text) {
			if text[altEnd] == '\\' {
				altEnd += 2
				continue
			}
			if text[altEnd] == '\n' || text[altEnd] == '\r' {
				break
			}
			if text[altEnd] == ']' {
				foundAlt = true
				break
			}
			altEnd++
		}
		if !foundAlt || altEnd+1 >= len(text) || text[altEnd+1] != '(' {
			offset = start + 2
			continue
		}
		urlStart := altEnd + 2
		urlEnd := urlStart
		for urlEnd < len(text) && text[urlEnd] != ')' && text[urlEnd] != '\n' && text[urlEnd] != '\r' {
			urlEnd++
		}
		if urlEnd >= len(text) || text[urlEnd] != ')' {
			offset = start + 2
			continue
		}
		if len(*images) >= MaxTaskSolutionImages {
			return "", invalidImage(field, fmt.Sprintf(
				"в условии и вариантах слишком много изображений: допустимо не более %d", MaxTaskSolutionImages,
			))
		}

		rawURL := strings.TrimSpace(text[urlStart:urlEnd])
		image, err := parseTaskSolutionImage(rawURL, field)
		if err != nil {
			return "", err
		}
		image.Number = len(*images) + 1
		image.Caption = unescapeImageAlt(text[start+2 : altEnd])
		image.Placement = placement
		image.Field = field
		*images = append(*images, image)

		out.WriteString(text[cursor:start])
		fmt.Fprintf(&out, "[рисунок %d]", image.Number)
		cursor = urlEnd + 1
		offset = urlEnd + 1
	}
	out.WriteString(text[cursor:])

	return out.String(), nil
}

func parseTaskSolutionImage(rawURL, field string) (TaskSolutionImage, error) {
	if rawURL == "" {
		return TaskSolutionImage{}, invalidImage(field, "пустой адрес изображения")
	}
	if key, ok := strings.CutPrefix(rawURL, "/media/"); ok {
		if !storage.ValidImageKey(key) {
			return TaskSolutionImage{}, invalidImage(field, fmt.Sprintf(
				"недопустимый адрес изображения %q: ожидается /media/tasks/<uuid>/<uuid>.<png|jpg|gif|webp>", shortenURL(rawURL),
			))
		}
		return TaskSolutionImage{
			Kind:       TaskSolutionImageMedia,
			URL:        rawURL,
			StorageKey: key,
		}, nil
	}
	if validDrawingURL(rawURL) {
		name := strings.TrimSuffix(strings.TrimPrefix(rawURL, "/drawings/"), ".svg")
		id, err := uuid.Parse(name)
		if err != nil {
			return TaskSolutionImage{}, invalidImage(field, "некорректный идентификатор рисунка")
		}
		return TaskSolutionImage{
			Kind:      TaskSolutionImageDrawing,
			URL:       rawURL,
			DrawingID: id,
		}, nil
	}

	return TaskSolutionImage{}, invalidImage(field, fmt.Sprintf(
		"адрес изображения %q не поддерживается: допустимы только /media/tasks/... и /drawings/<uuid>.svg", shortenURL(rawURL),
	))
}

func invalidImage(field, message string) error {
	return invalid(field, message)
}

func unescapeImageAlt(alt string) string {
	alt = strings.ReplaceAll(alt, `\[`, "[")
	alt = strings.ReplaceAll(alt, `\]`, "]")

	return strings.TrimSpace(alt)
}

func shortenURL(url string) string {
	const limit = 200
	if len(url) <= limit {
		return url
	}

	return url[:limit] + "…"
}
