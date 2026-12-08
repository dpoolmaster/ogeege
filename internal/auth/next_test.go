package auth

import "testing"

func TestSafeNext(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "обычный локальный путь", raw: "/app/progress", want: "/app/progress"},
		{name: "локальный путь с параметрами", raw: "/parent/invites/abc?x=1", want: "/parent/invites/abc?x=1"},
		{name: "пусто", raw: "", want: ""},
		{name: "двойной слэш", raw: "//evil.example", want: ""},
		{name: "http", raw: "http://evil.example", want: ""},
		{name: "https", raw: "https://evil.example/path", want: ""},
		{name: "javascript", raw: "javascript:alert(1)", want: ""},
		{name: "относительный путь", raw: "app/progress", want: ""},
		{name: "обратный слэш", raw: "/\\evil", want: ""},
		{name: "перевод строки", raw: "/app\nSet-Cookie: x", want: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := SafeNext(test.raw); got != test.want {
				t.Fatalf("SafeNext(%q) = %q, ожидалось %q", test.raw, got, test.want)
			}
		})
	}
}

func TestSafeNextForRole(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		role Role
		want string
	}{
		{name: "ученик в свой раздел", raw: "/app/progress", role: RoleStudent, want: "/app/progress"},
		{name: "ученик в кабинет родителя", raw: "/parent", role: RoleStudent, want: ""},
		{name: "родитель в свой раздел", raw: "/parent/children/x", role: RoleParent, want: "/parent/children/x"},
		{name: "родитель в учебный маршрут", raw: "/app/practice", role: RoleParent, want: ""},
		{name: "методист в админку", raw: "/admin", role: RoleMethodist, want: "/admin"},
		{name: "методист в учебный маршрут", raw: "/app", role: RoleMethodist, want: ""},
		{name: "аккаунт доступен всем", raw: "/account", role: RoleParent, want: "/account"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := SafeNextForRole(test.raw, test.role); got != test.want {
				t.Fatalf("SafeNextForRole(%q, %s) = %q, ожидалось %q", test.raw, test.role, got, test.want)
			}
		})
	}
}

func TestRedirectAfterAuth(t *testing.T) {
	if got := redirectAfterAuth("/parent/children/x", RoleParent); got != "/parent/children/x" {
		t.Fatalf("редирект = %q", got)
	}
	if got := redirectAfterAuth("https://evil.example", RoleStudent); got != "/account" {
		t.Fatalf("редирект = %q, ожидался безопасный адрес", got)
	}
	if got := redirectAfterAuth("/app", RoleParent); got != "/account" {
		t.Fatalf("редирект = %q, ожидался безопасный адрес", got)
	}
}
