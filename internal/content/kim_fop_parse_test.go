package content

import (
	"bytes"
	"crypto/sha256"
	"testing"
)

func TestParseKimFopLinksFileValid(t *testing.T) {
	data := []byte(`[
		{"task_number": 1, "content_code": "146.4.2.1"},
		{"task_number": 2, "content_code": " 146.5.2.1 "}
	]`)

	parsed := ParseKimFopLinksFile(data)
	if len(parsed.Errors) != 0 {
		t.Fatalf("неожиданные ошибки: %+v", parsed.Errors)
	}
	want := []KimFopLinkPair{
		{Index: 0, TaskNumber: 1, ContentCode: "146.4.2.1"},
		{Index: 1, TaskNumber: 2, ContentCode: "146.5.2.1"},
	}
	if len(parsed.Pairs) != len(want) || parsed.Pairs[0] != want[0] || parsed.Pairs[1] != want[1] {
		t.Fatalf("пары = %+v, ожидалось %+v", parsed.Pairs, want)
	}
	expectedHash := sha256.Sum256(data)
	if !bytes.Equal(parsed.Hash, expectedHash[:]) {
		t.Fatalf("хеш = %x, ожидался %x", parsed.Hash, expectedHash)
	}
}

func TestParseKimFopLinksFileErrors(t *testing.T) {
	tests := []struct {
		name      string
		data      string
		wantField string
		wantIndex int // -1 — ошибка уровня файла
	}{
		{name: "не массив", data: `{"task_number":1}`, wantField: "file", wantIndex: -1},
		{name: "null", data: `null`, wantField: "file", wantIndex: -1},
		{name: "некорректный JSON", data: `[`, wantField: "file", wantIndex: -1},
		{name: "пустой массив", data: `[]`, wantField: "file", wantIndex: -1},
		{name: "элемент не объект", data: `[1]`, wantField: "record", wantIndex: 0},
		{name: "неизвестное поле", data: `[{"task_number":1,"content_code":"1.1","extra":true}]`, wantField: "extra", wantIndex: 0},
		{name: "нет task_number", data: `[{"content_code":"1.1"}]`, wantField: "task_number", wantIndex: 0},
		{name: "task_number строкой", data: `[{"task_number":"1","content_code":"1.1"}]`, wantField: "task_number", wantIndex: 0},
		{name: "task_number дробный", data: `[{"task_number":1.5,"content_code":"1.1"}]`, wantField: "task_number", wantIndex: 0},
		{name: "task_number ноль", data: `[{"task_number":0,"content_code":"1.1"}]`, wantField: "task_number", wantIndex: 0},
		{name: "нет content_code", data: `[{"task_number":1}]`, wantField: "content_code", wantIndex: 0},
		{name: "content_code числом", data: `[{"task_number":1,"content_code":42}]`, wantField: "content_code", wantIndex: 0},
		{name: "content_code пустой", data: `[{"task_number":1,"content_code":"   "}]`, wantField: "content_code", wantIndex: 0},
		{name: "дубль пары", data: `[{"task_number":1,"content_code":"1.1"},{"task_number":1,"content_code":"1.1"}]`, wantField: "record", wantIndex: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parsed := ParseKimFopLinksFile([]byte(tt.data))
			if len(parsed.Errors) == 0 {
				t.Fatalf("ожидалась ошибка, получено %+v", parsed)
			}
			found := false
			for _, issue := range parsed.Errors {
				if issue.Field != tt.wantField {
					continue
				}
				if tt.wantIndex == -1 && issue.Index != nil {
					continue
				}
				if tt.wantIndex >= 0 && (issue.Index == nil || *issue.Index != tt.wantIndex) {
					continue
				}
				found = true
			}
			if !found {
				t.Fatalf("ошибки = %+v, ожидалось поле %q с индексом %d", parsed.Errors, tt.wantField, tt.wantIndex)
			}
		})
	}
}

func TestParseKimFopLinksFileCollectsAllErrors(t *testing.T) {
	data := []byte(`[
		{"task_number": -1, "content_code": ""},
		{"task_number": "2", "content_code": 3},
		{"task_number": 3, "content_code": "1.1"}
	]`)

	parsed := ParseKimFopLinksFile(data)
	if len(parsed.Errors) < 4 {
		t.Fatalf("ожидалось не менее четырёх ошибок, получено %+v", parsed.Errors)
	}
	if len(parsed.Pairs) != 1 || parsed.Pairs[0].TaskNumber != 3 {
		t.Fatalf("корректные пары = %+v", parsed.Pairs)
	}
	indices := map[int]bool{}
	for _, issue := range parsed.Errors {
		if issue.Index != nil {
			indices[*issue.Index] = true
		}
	}
	if !indices[0] || !indices[1] {
		t.Fatalf("ошибки не содержат индексы записей: %+v", parsed.Errors)
	}
}
