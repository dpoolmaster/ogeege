package content

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

const (
	kimFopFieldTaskNumber  = "task_number"
	kimFopFieldContentCode = "content_code"
)

type kimFopPairKey struct {
	taskNumber  int
	contentCode string
}

// ParseKimFopLinksFile разбирает JSON-массив пар task_number/content_code.
// Ошибки записей собираются с индексами, чтобы предпросмотр показал их все.
func ParseKimFopLinksFile(data []byte) KimFopParsedFile {
	result := KimFopParsedFile{Hash: hashBytes(data)}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		result.Errors = append(result.Errors, KimFopImportError{
			Field: "file", Message: "ожидается JSON-массив объектов",
		})
		return result
	}

	var items []json.RawMessage
	if err := json.Unmarshal(trimmed, &items); err != nil {
		result.Errors = append(result.Errors, KimFopImportError{
			Field: "file", Message: "некорректный JSON: " + err.Error(),
		})
		return result
	}
	if len(items) == 0 {
		result.Errors = append(result.Errors, KimFopImportError{
			Field: "file", Message: "файл не должен содержать пустой список связей",
		})
		return result
	}

	seen := make(map[kimFopPairKey]struct{}, len(items))
	for index, rawItem := range items {
		pair, ok := parseKimFopPair(rawItem, index, seen, &result.Errors)
		if !ok {
			continue
		}
		seen[kimFopPairKey{taskNumber: pair.TaskNumber, contentCode: pair.ContentCode}] = struct{}{}
		result.Pairs = append(result.Pairs, pair)
	}

	return result
}

func parseKimFopPair(raw json.RawMessage, index int, seen map[kimFopPairKey]struct{}, errorsOut *[]KimFopImportError) (KimFopLinkPair, bool) {
	itemIndex := index
	addError := func(field, message string) {
		*errorsOut = append(*errorsOut, KimFopImportError{Index: &itemIndex, Field: field, Message: message})
	}

	var fields map[string]json.RawMessage
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		addError("record", "ожидается объект с полями task_number и content_code")
		return KimFopLinkPair{}, false
	}
	if err := json.Unmarshal(trimmed, &fields); err != nil || fields == nil {
		addError("record", "не удалось прочитать объект записи")
		return KimFopLinkPair{}, false
	}

	unknown := make([]string, 0)
	for name := range fields {
		if name != kimFopFieldTaskNumber && name != kimFopFieldContentCode {
			unknown = append(unknown, name)
		}
	}
	sort.Strings(unknown)
	for _, name := range unknown {
		addError(name, fmt.Sprintf("неизвестное поле %q", name))
	}

	valid := len(unknown) == 0

	taskNumber, taskOK := parseKimFopTaskNumber(fields[kimFopFieldTaskNumber], kimFopFieldTaskNumber, fields, addError)
	if !taskOK {
		valid = false
	}
	contentCode, codeOK := parseKimFopContentCode(fields[kimFopFieldContentCode], fields, addError)
	if !codeOK {
		valid = false
	}
	if !valid {
		return KimFopLinkPair{}, false
	}

	pair := KimFopLinkPair{Index: index, TaskNumber: taskNumber, ContentCode: contentCode}
	if _, ok := seen[kimFopPairKey{taskNumber: taskNumber, contentCode: contentCode}]; ok {
		addError("record", fmt.Sprintf("пара task_number=%d и content_code=%q уже встречается", taskNumber, contentCode))
		return KimFopLinkPair{}, false
	}

	return pair, true
}

func parseKimFopTaskNumber(raw json.RawMessage, field string, fields map[string]json.RawMessage, addError func(string, string)) (int, bool) {
	if _, ok := fields[field]; !ok {
		addError(field, "обязательное поле")
		return 0, false
	}
	if len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		addError(field, "обязательное поле")
		return 0, false
	}
	var value int
	if err := json.Unmarshal(raw, &value); err != nil {
		addError(field, "ожидается целое число")
		return 0, false
	}
	if value <= 0 {
		addError(field, "номер задания должен быть положительным")
		return 0, false
	}

	return value, true
}

func parseKimFopContentCode(raw json.RawMessage, fields map[string]json.RawMessage, addError func(string, string)) (string, bool) {
	const field = kimFopFieldContentCode
	if _, ok := fields[field]; !ok {
		addError(field, "обязательное поле")
		return "", false
	}
	if len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		addError(field, "обязательное поле")
		return "", false
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		addError(field, "ожидается строка")
		return "", false
	}
	value = strings.TrimSpace(value)
	if value == "" {
		addError(field, "код элемента содержания не должен быть пустым")
		return "", false
	}

	return value, true
}

func hashBytes(data []byte) []byte {
	sum := sha256.Sum256(data)
	return sum[:]
}
