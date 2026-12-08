package auth

import (
	"net/url"
	"strings"
)

// SafeNext принимает только локальный путь этого приложения. Абсолютные
// адреса, другой хост, схема и обратные слэши отбрасываются.
func SafeNext(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.ContainsAny(raw, "\r\n\\") {
		return ""
	}
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return ""
	}

	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" {
		return ""
	}

	return parsed.String()
}

// SafeNextForRole проверяет, что адрес возврата ведёт в раздел роли.
func SafeNextForRole(raw string, role Role) string {
	next := SafeNext(raw)
	if next == "" {
		return ""
	}
	if next == "/" || next == "/account" {
		return next
	}

	switch role {
	case RoleStudent:
		if next == "/app" || strings.HasPrefix(next, "/app/") {
			return next
		}
	case RoleParent:
		if next == "/parent" || strings.HasPrefix(next, "/parent/") {
			return next
		}
	case RoleMethodist, RoleAdmin:
		if next == "/admin" || strings.HasPrefix(next, "/admin/") {
			return next
		}
	}

	return ""
}

// DefaultPath возвращает раздел по умолчанию после входа.
func DefaultPath(Role) string {
	return "/account"
}

// redirectAfterAuth выбирает безопасный адрес возврата или раздел роли.
func redirectAfterAuth(raw string, role Role) string {
	if next := SafeNextForRole(raw, role); next != "" {
		return next
	}

	return DefaultPath(role)
}
