package content

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const fopValidChapterJSON = `{
  "meta": {
    "schema": "fop_chapter_tree",
    "schema_version": "1.0",
    "generated_at": "2026-12-19",
    "source_document": {
      "file": "fop.pdf",
      "title": "Приказ Минпросвещения",
      "order_number": "370",
      "order_date": "2023-05-18",
      "revision_date": "2026-08-19",
      "total_pages": 100
    },
    "chapter": {"code": "19", "title": "Глава 19"}
  },
  "chapter": {
    "id": "19",
    "parent_id": null,
    "code": "19",
    "node_type": "chapter",
    "order": 1,
    "heading": "19. Глава",
    "title": "Глава 19",
    "page_start": 1,
    "page_end": 10,
    "children": [
      {
        "id": "19.1",
        "parent_id": "19",
        "code": "19.1",
        "node_type": "section",
        "order": 1,
        "heading": "19.1. Раздел",
        "title": "Раздел",
        "page_start": 2,
        "page_end": 4,
        "children": [
          {
            "id": "19.1.p1",
            "parent_id": "19.1",
            "node_type": "paragraph",
            "kind": "body",
            "order": 1,
            "text": "Обычный текст",
            "page_start": 2,
            "page_end": 2
          },
          {
            "id": "19.1.note",
            "parent_id": "19.1",
            "node_type": "paragraph",
            "kind": "amendment_note",
            "order": 2,
            "text": "(в ред. Приказа)",
            "page_start": 2,
            "page_end": 2
          },
          {
            "id": "19.1.table.1",
            "parent_id": "19.1",
            "node_type": "table",
            "order": 3,
            "caption": "Таблица 1",
            "title": "Требования",
            "page_start": 3,
            "page_end": 4,
            "columns": {"code": "Код", "content": "Содержание", "practice_hours": "Часы"},
            "rows": [
              {
                "id": "r1",
                "code": "1",
                "row_type": "group",
                "order": 1,
                "text": "Группа",
                "items": [
                  {"id": "r1.1", "code": "1.1", "row_type": "item", "order": 1, "text": "Элемент", "practice_hours": 2}
                ]
              },
              {
                "id": "r2",
                "code": "2",
                "row_type": "item",
                "order": 2,
                "text": "Отдельная строка"
              }
            ]
          }
        ]
      }
    ]
  }
}`

func TestParseFopChapterFileValid(t *testing.T) {
	parsed, err := ParseFopChapterFile([]byte(fopValidChapterJSON))
	if err != nil {
		t.Fatalf("разобрать валидный файл: %v", err)
	}
	if parsed.Meta.OrderNumber != "370" || parsed.Meta.ChapterCode != "19" || parsed.Meta.TotalPages != 100 {
		t.Fatalf("метаданные = %+v", parsed.Meta)
	}
	if len(parsed.Nodes) != 5 {
		t.Fatalf("узлов = %d, ожидалось 5", len(parsed.Nodes))
	}
	if len(parsed.Rows) != 3 {
		t.Fatalf("строк = %d, ожидалось 3", len(parsed.Rows))
	}
	table := parsed.Nodes[4]
	if table.NodeType != FopNodeTable {
		t.Fatalf("последний узел типа %q", table.NodeType)
	}
	wantColumns := []FopColumn{
		{Key: "code", Label: "Код"},
		{Key: "content", Label: "Содержание"},
		{Key: "practice_hours", Label: "Часы"},
	}
	if !reflect.DeepEqual(table.Columns, wantColumns) {
		t.Fatalf("колонки = %+v, ожидалось %+v", table.Columns, wantColumns)
	}
	if parsed.Nodes[3].Kind != FopParagraphAmendmentNote {
		t.Fatalf("вид абзаца = %q", parsed.Nodes[3].Kind)
	}
	if parsed.Rows[1].ParentRowSourceID != "r1" || string(parsed.Rows[1].Extra) != `{"practice_hours":2}` {
		t.Fatalf("вложенная строка = %+v, extra = %s", parsed.Rows[1], parsed.Rows[1].Extra)
	}
	if len(parsed.Hash) == 0 {
		t.Fatal("хеш не посчитан")
	}
}

func TestParseFopChapterFileInvalid(t *testing.T) {
	tests := []struct {
		name       string
		mutate     func(string) string
		field      string
		errContain string
	}{
		{
			name:       "неверная схема",
			mutate:     func(raw string) string { return strings.Replace(raw, `"fop_chapter_tree"`, `"other"`, 1) },
			field:      "meta.schema",
			errContain: "fop_chapter_tree",
		},
		{
			name: "неверная версия",
			mutate: func(raw string) string {
				return strings.Replace(raw, `"schema_version": "1.0"`, `"schema_version": "2.0"`, 1)
			},
			field:      "meta.schema_version",
			errContain: "1.0",
		},
		{
			name:       "повтор source_id",
			mutate:     func(raw string) string { return strings.Replace(raw, `"id": "19.1.p1"`, `"id": "19.1"`, 1) },
			field:      "chapter.children[0].children[0].id",
			errContain: "уже встречается",
		},
		{
			name: "неверный родитель",
			mutate: func(raw string) string {
				return strings.Replace(raw, `"parent_id": "19.1",`, `"parent_id": "19",`, 1)
			},
			field:      "chapter.children[0].children[0].parent_id",
			errContain: "родитель",
		},
		{
			name:       "неизвестный вид абзаца",
			mutate:     func(raw string) string { return strings.Replace(raw, `"kind": "body"`, `"kind": "unknown"`, 1) },
			field:      "chapter.children[0].children[0].kind",
			errContain: "body",
		},
		{
			name: "тип строки таблицы",
			mutate: func(raw string) string {
				return strings.Replace(raw, `"row_type": "group"`, `"row_type": "unknown"`, 1)
			},
			field:      "chapter.children[0].children[2].rows[0].row_type",
			errContain: "group",
		},
		{
			name:       "страница вне документа",
			mutate:     func(raw string) string { return strings.Replace(raw, `"page_end": 4,`, `"page_end": 101,`, 1) },
			field:      "chapter.children[0].page_end",
			errContain: "пределы документа",
		},
		{
			name: "пустые колонки таблицы",
			mutate: func(raw string) string {
				return strings.Replace(raw, `"columns": {"code": "Код", "content": "Содержание", "practice_hours": "Часы"}`, `"columns": {}`, 1)
			},
			field:      "chapter.children[0].children[2].columns",
			errContain: "колонки",
		},
		{
			name: "неизвестный тип узла",
			mutate: func(raw string) string {
				return strings.Replace(raw, `"node_type": "paragraph"`, `"node_type": "unknown"`, 1)
			},
			field:      "chapter.children[0].children[0].node_type",
			errContain: "тип узла",
		},
		{
			name:       "отрицательный порядок",
			mutate:     func(raw string) string { return strings.Replace(raw, `"order": 3`, `"order": 0`, 1) },
			field:      "chapter.children[0].children[2].order",
			errContain: "положительным",
		},
		{
			name:       "повтор порядка у соседей",
			mutate:     func(raw string) string { return strings.Replace(raw, `"order": 2,`, `"order": 1,`, 1) },
			field:      "chapter.children[0].children[1].order",
			errContain: "уже занят",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := tt.mutate(fopValidChapterJSON)
			_, err := ParseFopChapterFile([]byte(raw))
			if err == nil {
				t.Fatal("ожидалась ошибка валидации")
			}
			validationErr, ok := err.(*ValidationError)
			if !ok {
				t.Fatalf("ожидалась ValidationError, получено %T: %v", err, err)
			}
			if validationErr.Field != tt.field {
				t.Fatalf("поле = %q, ожидалось %q (ошибка: %v)", validationErr.Field, tt.field, err)
			}
			if !strings.Contains(err.Error(), tt.errContain) {
				t.Fatalf("ошибка %q не содержит %q", err.Error(), tt.errContain)
			}
		})
	}
}

func TestParseFopDuplicateCodesWithOccurrence(t *testing.T) {
	raw := strings.Replace(fopValidChapterJSON,
		`"children": [
          {
            "id": "19.1.p1",`,
		`"children": [
          {
            "id": "19.1.dup",
            "parent_id": "19.1",
            "code": "19.1",
            "code_occurrence": 2,
            "node_type": "section",
            "order": 4,
            "heading": "19.1. Повтор",
            "title": "Повтор",
            "page_start": 4,
            "page_end": 4,
            "children": []
          },
          {
            "id": "19.1.p1",`, 1)
	// У исходного раздела тоже должен быть признак повторения.
	raw = strings.Replace(raw, `"code": "19.1",
        "node_type": "section",`, `"code": "19.1",
        "code_occurrence": 1,
        "node_type": "section",`, 1)
	parsed, err := ParseFopChapterFile([]byte(raw))
	if err != nil {
		t.Fatalf("разобрать файл с повторяющимся кодом: %v", err)
	}
	var occurrences []int
	for _, node := range parsed.Nodes {
		if node.Code == "19.1" && node.CodeOccurrence != nil {
			occurrences = append(occurrences, *node.CodeOccurrence)
		}
	}
	if !reflect.DeepEqual(occurrences, []int{1, 2}) {
		t.Fatalf("повторения кода = %v", occurrences)
	}

	withoutOccurrence := strings.Replace(raw, `"code_occurrence": 2,`, ``, 1)
	if _, err := ParseFopChapterFile([]byte(withoutOccurrence)); err == nil {
		t.Fatal("ожидалась ошибка для повторяющегося кода без code_occurrence")
	}
}

func TestParseFopChapterFilesFromDocs(t *testing.T) {
	files, err := filepath.Glob("../../docs/fop/chapter_*.json")
	if err != nil {
		t.Fatalf("найти файлы глав: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("файлы глав ФОП не найдены")
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			data, err := readFile(file)
			if err != nil {
				t.Fatalf("прочитать файл: %v", err)
			}
			parsed, err := ParseFopChapterFile(data)
			if err != nil {
				t.Fatalf("разобрать файл: %v", err)
			}
			if len(parsed.Nodes) == 0 || len(parsed.Hash) == 0 {
				t.Fatalf("дерево пустое: узлов %d", len(parsed.Nodes))
			}
			repeated, err := ParseFopChapterFile(append([]byte("  "), data...))
			if err != nil {
				t.Fatalf("повторный разбор: %v", err)
			}
			if !reflect.DeepEqual(parsed.Hash, repeated.Hash) {
				t.Fatal("хеш одинакового файла отличается")
			}
		})
	}
}
