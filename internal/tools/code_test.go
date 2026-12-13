package tools

import (
	"errors"
	"strings"
	"testing"
)

func TestCleanMetaPostSource(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		want     string
		wantErr  bool
		contains []string
	}{
		{
			name: "ответ без ограждения",
			raw:  "beginfig(1); draw (0,0)--(1,1); endfig;\nend;",
			want: "beginfig(1); draw (0,0)--(1,1); endfig;\nend;",
		},
		{
			name: "ограждение с языком",
			raw:  "```mp\nbeginfig(1); endfig;\nend;\n```",
			want: "beginfig(1); endfig;\nend;",
		},
		{
			name: "ограждение без языка",
			raw:  "```\nbeginfig(1); endfig;\n```",
			want: "beginfig(1); endfig;",
		},
		{
			name: "пояснение до ограждения",
			raw:  "```mp\ninput plain;\nbeginfig(1); endfig;\nend;\n```",
			want: "beginfig(1); endfig;\nend;",
		},
		{
			name: "пояснение вокруг ограждения",
			raw:  "Код MetaPost создаёт рисунок:\n\n```metapost\nbeginfig(1); endfig;\n```\n\nЗапуск: `mpost file.mp`.",
			want: "beginfig(1); endfig;",
		},
		{
			name: "строка input plain удаляется",
			raw:  "input plain;\nbeginfig(1); endfig;\nend;",
			want: "beginfig(1); endfig;\nend;",
		},
		{
			name: "input plain с комментарием и отступом",
			raw:  "  input plain ; % уже предзагружен\nbeginfig(1); endfig;\nend;",
			want: "beginfig(1); endfig;\nend;",
		},
		{
			name:    "пустой ответ",
			raw:     "   \n  ",
			wantErr: true,
		},
		{
			name:    "только ограждение",
			raw:     "```mp\n```",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CleanMetaPostSource(tt.raw)
			if tt.wantErr {
				if err == nil {
					t.Fatal("ожидалась ошибка")
				}
				if !errors.Is(err, ErrInvalid) {
					t.Fatalf("ожидалась ошибка ErrInvalid, получено %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if got != tt.want {
				t.Fatalf("получено %q, ожидалось %q", got, tt.want)
			}
		})
	}
}

// TestCleanMetaPostSourceKeepsStringLiteral проверяет, что строка внутри
// литерала рисунка не принимается за служебную команду.
func TestCleanMetaPostSourceKeepsStringLiteral(t *testing.T) {
	raw := "beginfig(1); label(\"input plain\", origin); endfig; end;"
	got, err := CleanMetaPostSource(raw)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if !strings.Contains(got, "input plain") {
		t.Fatalf("строка рисунка потеряна: %q", got)
	}
}
