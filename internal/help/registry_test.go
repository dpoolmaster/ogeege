package help

import (
	"io/fs"
	"strings"
	"testing"
)

func TestRegistryCompleteness(t *testing.T) {
	seen := make(map[string]struct{})

	for _, section := range Sections() {
		section := section
		t.Run(section.ID, func(t *testing.T) {
			if section.ID == "" {
				t.Fatal("пустой идентификатор раздела")
			}
			if _, ok := seen[section.ID]; ok {
				t.Fatalf("идентификатор %q повторяется", section.ID)
			}
			seen[section.ID] = struct{}{}

			if strings.TrimSpace(section.Title) == "" {
				t.Fatal("не задан заголовок раздела")
			}
			if section.File == "" {
				t.Fatal("не задан файл документа")
			}
			if len(section.Roles) == 0 {
				t.Fatal("не заданы роли раздела")
			}

			source, err := fs.ReadFile(Docs(), section.File)
			if err != nil {
				t.Fatalf("прочитать документ: %v", err)
			}
			if strings.TrimSpace(string(source)) == "" {
				t.Fatal("документ пуст")
			}
		})
	}

	if len(seen) != 27 {
		t.Fatalf("разделов в реестре = %d, ожидалось 27", len(seen))
	}
	if section, ok := Lookup("admin-kim-fop"); !ok {
		t.Fatal("раздел admin-kim-fop не зарегистрирован")
	} else if section.Title != "Связи КИМ и ФОП" || len(section.Roles) != 2 {
		t.Fatalf("раздел admin-kim-fop = %+v", section)
	}
	tasksDoc, err := fs.ReadFile(Docs(), "docs/admin-tasks.md")
	if err != nil {
		t.Fatalf("прочитать справку заданий: %v", err)
	}
	for _, fragment := range []string{
		"Описание изображения", "alt", "внешние URL", "История изменений", "Было", "Стало", "Показать ещё", "автор недоступен",
		"описание выбранного в форме номера КИМ", "описание номера КИМ", "не указано",
		"описания всех номеров-кандидатов",
	} {
		if !strings.Contains(string(tasksDoc), fragment) {
			t.Fatalf("справка заданий не описывает %q", fragment)
		}
	}
	kimNumbersDoc, err := fs.ReadFile(Docs(), "docs/admin-kim-numbers.md")
	if err != nil {
		t.Fatalf("прочитать справку номеров КИМ: %v", err)
	}
	for _, fragment := range []string{
		"**Описание**", "4000", "не показывается ученикам", "Сохранить", "ошибке валидации", "описание",
	} {
		if !strings.Contains(string(kimNumbersDoc), fragment) {
			t.Fatalf("справка номеров КИМ не описывает %q", fragment)
		}
	}
	if section, ok := Lookup("admin-ai-models"); !ok {
		t.Fatal("раздел admin-ai-models не зарегистрирован")
	} else if section.Title != "Модели AI" || len(section.Roles) != 1 || section.Roles[0] != "admin" {
		t.Fatalf("раздел admin-ai-models = %+v", section)
	}
}
