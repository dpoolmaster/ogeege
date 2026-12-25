// Package help отдаёт справочные документы по разделам административного интерфейса.
package help

import (
	"embed"
	"io/fs"

	"oge-ege/internal/auth"
)

//go:embed docs
var docsFS embed.FS

// Section описывает раздел справки: заголовок, файл документа и допустимые роли.
type Section struct {
	ID    string
	Title string
	File  string
	Roles []auth.Role
}

var sections = []Section{
	{ID: "admin-exams", Title: "Треки", File: "docs/admin-exams.md", Roles: contentRoles()},
	{ID: "admin-exam-years", Title: "Учебные годы", File: "docs/admin-exam-years.md", Roles: contentRoles()},
	{ID: "admin-kim-numbers", Title: "Номера КИМ", File: "docs/admin-kim-numbers.md", Roles: contentRoles()},
	{ID: "admin-topics", Title: "Темы", File: "docs/admin-topics.md", Roles: contentRoles()},
	{ID: "admin-kes-codifier", Title: "Кодификатор КЭС", File: "docs/admin-kes-codifier.md", Roles: contentRoles()},
	{ID: "admin-theory", Title: "Теория", File: "docs/admin-theory.md", Roles: contentRoles()},
	{ID: "admin-tasks", Title: "Задания", File: "docs/admin-tasks.md", Roles: contentRoles()},
	{ID: "admin-variants", Title: "Варианты", File: "docs/admin-variants.md", Roles: contentRoles()},
	{ID: "admin-rubrics", Title: "Рубрики", File: "docs/admin-rubrics.md", Roles: contentRoles()},
	{ID: "admin-score-scales", Title: "Шкалы", File: "docs/admin-score-scales.md", Roles: contentRoles()},
	{ID: "admin-import", Title: "Импорт", File: "docs/admin-import.md", Roles: contentRoles()},
	{ID: "admin-year-transition", Title: "Переход на новый год", File: "docs/admin-year-transition.md", Roles: adminRoles()},
	{ID: "admin-prompts", Title: "Промпты", File: "docs/admin-prompts.md", Roles: contentRoles()},
	{ID: "admin-ai", Title: "Журнал AI", File: "docs/admin-ai.md", Roles: contentRoles()},
	{ID: "admin-ai-models", Title: "Модели AI", File: "docs/admin-ai-models.md", Roles: adminRoles()},
	{ID: "admin-reviews", Title: "Очередь проверки", File: "docs/admin-reviews.md", Roles: contentRoles()},
	{ID: "admin-sessions", Title: "Инспектор сессии", File: "docs/admin-sessions.md", Roles: contentRoles()},
	{ID: "admin-metrics", Title: "Метрики", File: "docs/admin-metrics.md", Roles: contentRoles()},
	{ID: "admin-users", Title: "Пользователи", File: "docs/admin-users.md", Roles: adminRoles()},
	{ID: "admin-plans", Title: "Тарифы", File: "docs/admin-plans.md", Roles: adminRoles()},
	{ID: "admin-subscriptions", Title: "Подписки", File: "docs/admin-subscriptions.md", Roles: adminRoles()},
	{ID: "admin-payments", Title: "Платежи", File: "docs/admin-payments.md", Roles: adminRoles()},
	{ID: "admin-audit", Title: "Аудит", File: "docs/admin-audit.md", Roles: adminRoles()},
	{ID: "admin-maintenance", Title: "Служебные действия", File: "docs/admin-maintenance.md", Roles: adminRoles()},
	{ID: "admin-tools-picturess", Title: "Инструменты: рисунки", File: "docs/admin-tools-picturess.md", Roles: contentRoles()},
	{ID: "admin-fop", Title: "ФОП", File: "docs/admin-fop.md", Roles: contentRoles()},
	{ID: "admin-kim-fop", Title: "Связи КИМ и ФОП", File: "docs/admin-kim-fop.md", Roles: contentRoles()},
}

// Sections возвращает копию реестра разделов в порядке объявления.
func Sections() []Section {
	result := make([]Section, len(sections))
	copy(result, sections)
	return result
}

// Lookup находит раздел по идентификатору.
func Lookup(id string) (Section, bool) {
	for _, section := range sections {
		if section.ID == id {
			return section, true
		}
	}

	return Section{}, false
}

// Docs возвращает встроенную файловую систему с документами.
func Docs() fs.FS {
	return docsFS
}

func contentRoles() []auth.Role {
	return []auth.Role{auth.RoleMethodist, auth.RoleAdmin}
}

func adminRoles() []auth.Role {
	return []auth.Role{auth.RoleAdmin}
}
