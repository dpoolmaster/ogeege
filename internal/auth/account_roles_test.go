package auth

import (
	"context"
	"strings"
	"testing"
)

// TestAccountButtonsByRole проверяет, что кнопки на /account зависят от роли:
// ученик видит кабинет и цель, родитель — кабинет родителя, служебные роли — админку.
func TestAccountButtonsByRole(t *testing.T) {
	tests := []struct {
		name      string
		role      Role
		want      []string
		forbidden []string
	}{
		{
			name:      "ученик",
			role:      RoleStudent,
			want:      []string{`href="/app"`, `href="/app/goal"`},
			forbidden: []string{`href="/parent"`, `href="/admin"`},
		},
		{
			name:      "родитель",
			role:      RoleParent,
			want:      []string{`href="/parent"`},
			forbidden: []string{`href="/app"`, `href="/admin"`},
		},
		{
			name:      "методист",
			role:      RoleMethodist,
			want:      []string{`href="/admin"`},
			forbidden: []string{`href="/app"`, `href="/parent"`},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var buf strings.Builder
			if err := AccountPage(PageData{
				Brand: "Верно", Email: "user@example.ru", Role: test.role,
				RoleLabel: roleLabel(test.role), StatusLabel: statusLabel(StatusActive),
			}).Render(context.Background(), &buf); err != nil {
				t.Fatalf("рендер: %v", err)
			}
			body := buf.String()
			for _, part := range test.want {
				if !strings.Contains(body, part) {
					t.Fatalf("страница не содержит %q", part)
				}
			}
			for _, part := range test.forbidden {
				if strings.Contains(body, part) {
					t.Fatalf("страница содержит недоступную роли ссылку %q", part)
				}
			}
		})
	}
}
