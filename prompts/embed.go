// Package prompts встраивает файлы промптов в бинарник, чтобы запуск сервера
// не зависел от рабочего каталога.
package prompts

import (
	"embed"
	"fmt"
	"io/fs"
	"strings"
)

// FS содержит файлы промптов.
//
//go:embed *.md
var FS embed.FS

// Resolve читает файл промпта по пути вида "prompts/<имя>.md".
func Resolve(path string) ([]byte, error) {
	name, ok := strings.CutPrefix(path, "prompts/")
	if !ok {
		return nil, fmt.Errorf("путь промпта должен начинаться с prompts/")
	}
	content, err := fs.ReadFile(FS, name)
	if err != nil {
		return nil, fmt.Errorf("прочитать промпт %q: %w", path, err)
	}

	return content, nil
}
