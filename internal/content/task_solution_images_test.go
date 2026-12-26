package content

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestExtractTaskSolutionImages(t *testing.T) {
	mediaURL := "/media/tasks/" + uuid.Must(uuid.NewV7()).String() + "/" + uuid.Must(uuid.NewV7()).String() + ".png"
	secondMediaURL := "/media/tasks/" + uuid.Must(uuid.NewV7()).String() + "/" + uuid.Must(uuid.NewV7()).String() + ".webp"
	drawingID := uuid.Must(uuid.NewV7())
	drawingURL := "/drawings/" + drawingID.String() + ".svg"
	optionOneID := uuid.Must(uuid.NewV7())
	optionTwoID := uuid.Must(uuid.NewV7())

	t.Run("порядок и нумерация из условия и вариантов", func(t *testing.T) {
		statement := "Дан рисунок ![Чертёж](" + drawingURL + "). И ещё ![Фото](" + mediaURL + ")."
		options := []TaskOptionInput{
			{ID: optionTwoID, Position: 2, ContentMD: "Второй ![В](" + secondMediaURL + ")"},
			{ID: optionOneID, Position: 1, ContentMD: "Первый вариант"},
		}

		gotStatement, gotOptions, images, err := ExtractTaskSolutionImages(statement, options)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if gotStatement != "Дан рисунок [рисунок 1]. И ещё [рисунок 2]." {
			t.Fatalf("условие = %q", gotStatement)
		}
		if gotOptions[0].ContentMD != "Второй [рисунок 3]" || gotOptions[1].ContentMD != "Первый вариант" {
			t.Fatalf("варианты = %+v", gotOptions)
		}
		if len(images) != 3 {
			t.Fatalf("изображений = %d", len(images))
		}
		if images[0].Number != 1 || images[0].Kind != TaskSolutionImageDrawing || images[0].DrawingID != drawingID ||
			images[0].Placement != "условие" || images[0].Field != "statement_md" || images[0].Caption != "Чертёж" {
			t.Fatalf("рисунок 1 = %+v", images[0])
		}
		if images[1].Number != 2 || images[1].Kind != TaskSolutionImageMedia ||
			images[1].StorageKey != strings.TrimPrefix(mediaURL, "/media/") || images[1].URL != mediaURL {
			t.Fatalf("рисунок 2 = %+v", images[1])
		}
		if images[2].Number != 3 || images[2].Kind != TaskSolutionImageMedia ||
			images[2].Placement != "вариант ответа 2" || images[2].Field != "options" ||
			images[2].StorageKey != strings.TrimPrefix(secondMediaURL, "/media/") {
			t.Fatalf("рисунок 3 = %+v", images[2])
		}
	})

	t.Run("отсутствие изображений", func(t *testing.T) {
		statement := "Условие без рисунков."
		options := []TaskOptionInput{{ID: optionOneID, Position: 1, ContentMD: "Вариант"}}
		gotStatement, gotOptions, images, err := ExtractTaskSolutionImages(statement, options)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if gotStatement != statement || gotOptions[0].ContentMD != "Вариант" || len(images) != 0 {
			t.Fatalf("результат = %q, %+v, %+v", gotStatement, gotOptions, images)
		}
	})

	t.Run("экранированная подпись", func(t *testing.T) {
		statement := `![Высота \[CH\]](/media/tasks/` + uuid.Must(uuid.NewV7()).String() + `/` + uuid.Must(uuid.NewV7()).String() + `.jpg)`
		_, _, images, err := ExtractTaskSolutionImages(statement, nil)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(images) != 1 || images[0].Caption != "Высота [CH]" {
			t.Fatalf("изображения = %+v", images)
		}
	})
}

func TestExtractTaskSolutionImagesRejectsInvalidAddresses(t *testing.T) {
	tests := []struct {
		name      string
		statement string
		wantField string
		wantText  string
	}{
		{
			name:      "внешний URL",
			statement: "![Схема](https://example.com/a.png)",
			wantField: "statement_md",
			wantText:  "не поддерживается",
		},
		{
			name:      "data-URI",
			statement: "![Схема](data:image/png;base64,AAAA)",
			wantField: "statement_md",
			wantText:  "не поддерживается",
		},
		{
			name:      "относительный путь",
			statement: "![Схема](images/a.png)",
			wantField: "statement_md",
			wantText:  "не поддерживается",
		},
		{
			name:      "чужой ключ хранилища",
			statement: "![Схема](/media/tasks/not-a-uuid/file.png)",
			wantField: "statement_md",
			wantText:  "недопустимый адрес",
		},
		{
			name:      "неподдерживаемое расширение",
			statement: "![Схема](/media/tasks/" + uuid.Must(uuid.NewV7()).String() + "/" + uuid.Must(uuid.NewV7()).String() + ".bmp)",
			wantField: "statement_md",
			wantText:  "недопустимый адрес",
		},
		{
			name:      "рисунок не SVG",
			statement: "![Схема](/drawings/" + uuid.Must(uuid.NewV7()).String() + ".png)",
			wantField: "statement_md",
			wantText:  "не поддерживается",
		},
		{
			name:      "пустой адрес",
			statement: "![Схема]()",
			wantField: "statement_md",
			wantText:  "пустой адрес",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, _, err := ExtractTaskSolutionImages(tt.statement, nil)
			var validation *ValidationError
			if !errors.As(err, &validation) || validation.Field != tt.wantField {
				t.Fatalf("ошибка = %v, ожидалось поле %s", err, tt.wantField)
			}
			if !strings.Contains(err.Error(), tt.wantText) {
				t.Fatalf("ошибка %q не содержит %q", err.Error(), tt.wantText)
			}
		})
	}

	t.Run("ошибка в варианте относитcя к options", func(t *testing.T) {
		_, _, _, err := ExtractTaskSolutionImages("Условие", []TaskOptionInput{
			{Position: 1, ContentMD: "![Схема](https://example.com/a.png)"},
		})
		var validation *ValidationError
		if !errors.As(err, &validation) || validation.Field != "options" {
			t.Fatalf("ошибка = %v, ожидалось поле options", err)
		}
	})
}

func TestExtractTaskSolutionImagesLimits(t *testing.T) {
	t.Run("превышен лимит числа изображений", func(t *testing.T) {
		var statement strings.Builder
		for index := 0; index <= MaxTaskSolutionImages; index++ {
			url := "/media/tasks/" + uuid.Must(uuid.NewV7()).String() + "/" + uuid.Must(uuid.NewV7()).String() + ".png"
			fmt.Fprintf(&statement, "![%d](%s) ", index+1, url)
		}
		_, _, _, err := ExtractTaskSolutionImages(statement.String(), nil)
		var validation *ValidationError
		if !errors.As(err, &validation) || validation.Field != "statement_md" {
			t.Fatalf("ошибка = %v, ожидалось поле statement_md", err)
		}
		if !strings.Contains(err.Error(), "не более 10") {
			t.Fatalf("ошибка = %v", err)
		}
	})

	t.Run("ровно лимит изображений допустим", func(t *testing.T) {
		var statement strings.Builder
		for index := 0; index < MaxTaskSolutionImages; index++ {
			url := "/media/tasks/" + uuid.Must(uuid.NewV7()).String() + "/" + uuid.Must(uuid.NewV7()).String() + ".png"
			fmt.Fprintf(&statement, "![%d](%s) ", index+1, url)
		}
		_, _, images, err := ExtractTaskSolutionImages(statement.String(), nil)
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if len(images) != MaxTaskSolutionImages {
			t.Fatalf("изображений = %d", len(images))
		}
	})

	t.Run("суммарный размер в пределах лимита", func(t *testing.T) {
		if err := ValidateTaskSolutionImagesTotalSize(MaxTaskSolutionImagesBytes, "statement_md"); err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
	})

	t.Run("превышен суммарный размер", func(t *testing.T) {
		err := ValidateTaskSolutionImagesTotalSize(MaxTaskSolutionImagesBytes+1, "statement_md")
		var validation *ValidationError
		if !errors.As(err, &validation) || validation.Field != "statement_md" {
			t.Fatalf("ошибка = %v, ожидалось поле statement_md", err)
		}
		if !strings.Contains(err.Error(), "10 МиБ") {
			t.Fatalf("ошибка = %v", err)
		}
	})
}
