package tools

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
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
			name: "прелюдии вывода удаляются",
			raw:  "```mp\nprologues := 3;\noutputformat := \"svg\";\noutputtemplate := \"%j.svg\";\nbeginfig(1); endfig;\nend.\n```",
			want: "beginfig(1); endfig;\nend.",
		},
		{
			name: "присваивание без двоеточия удаляется",
			raw:  "outputformat = \"svg\";\nbeginfig(1); endfig;",
			want: "beginfig(1); endfig;",
		},
		{
			name: "присваивание координат сохраняется",
			raw:  "beginfig(1);\nz.A = (4u, 3u);\nendfig;\nend.",
			want: "beginfig(1);\nz.A = (4u, 3u);\nendfig;\nend.",
		},
		{
			name: "оператор := заменяется на =",
			raw:  "beginfig(1);\n u := 1cm;\n z.A := (4u, 3u);\nendfig;\nend.",
			want: "beginfig(1);\n u = 1cm;\n z.A = (4u, 3u);\nendfig;\nend.",
		},
		{
			name: "служебный defaultscale удаляется",
			raw:  "defaultscale := 1;\nbeginfig(1); endfig;",
			want: "beginfig(1); endfig;",
		},
		{
			name: "строка с := не меняется",
			raw:  "beginfig(1);\nlabel(\"a := b\", origin);\nendfig;",
			want: "beginfig(1);\nlabel(\"a := b\", origin);\nendfig;",
		},
		{
			name: "повторное присваивание оставляет последнее",
			raw:  "beginfig(1);\nz.A = (3u, 4u);\n% передумал\nz.A = (1u, 3u);\nendfig;",
			want: "beginfig(1);\n% передумал\nz.A = (1u, 3u);\nendfig;",
		},
		{
			name: "система whatever сохраняется",
			raw:  "beginfig(1);\nz.X = whatever[z.A, z.M];\nz.X = whatever[z.B, z.D];\nendfig;",
			want: "beginfig(1);\nz.X = whatever[z.A, z.M];\nz.X = whatever[z.B, z.D];\nendfig;",
		},
		{
			name: "setbounds сохраняется",
			raw:  "beginfig(1);\nsetbounds currentpicture to (boundingbox currentpicture) enlarged (0.4u);\nendfig;",
			want: "beginfig(1);\nsetbounds currentpicture to (boundingbox currentpicture) enlarged (0.4u);\nendfig;",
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

func TestNormalizeMetaPost(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "btex с формулой",
			in:   `label.top(btex $30%$ etex, z.A);`,
			want: `label.top(btex $30\%$ etex, z.A);`,
		},
		{
			name: "btex без долларов",
			in:   `label.bot(btex 50% etex, z.B);`,
			want: `label.bot(btex 50\% etex, z.B);`,
		},
		{
			name: "уже экранированный процент",
			in:   `label.top(btex $50\%$ etex, z.A);`,
			want: `label.top(btex $50\%$ etex, z.A);`,
		},
		{
			name: "чётное число слэшей",
			in:   `label.top(btex $\\%$ etex, z.A);`,
			want: `label.top(btex $\\\%$ etex, z.A);`,
		},
		{
			name: "комментарий не меняется",
			in:   "% скидка 50% и btex $30%$ etex\nbeginfig(1); endfig;",
			want: "% скидка 50% и btex $30%$ etex\nbeginfig(1); endfig;",
		},
		{
			name: "комментарий в строке кода",
			in:   "z.A = (0,0); % 50% рисунка\nbeginfig(1); endfig;",
			want: "z.A = (0,0); % 50% рисунка\nbeginfig(1); endfig;",
		},
		{
			name: "формула вне btex",
			in:   `$x%$ и $$y%$$`,
			want: `$x\%$ и $$y\%$$`,
		},
		{
			name: "строка не меняется",
			in:   `label("100% $x%$", z.A);`,
			want: `label("100% $x%$", z.A);`,
		},
		{
			name: "несколько btex",
			in:   `label(btex $a%$ etex, z.A); label(btex b% etex, z.B);`,
			want: `label(btex $a\%$ etex, z.A); label(btex b\% etex, z.B);`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NormalizeMetaPost(tt.in)
			if got != tt.want {
				t.Fatalf("NormalizeMetaPost(%q) = %q, ожидалось %q", tt.in, got, tt.want)
			}
			if again := NormalizeMetaPost(got); again != got {
				t.Fatalf("повторный вызов изменил результат: %q -> %q", got, again)
			}
		})
	}
}

// TestNormalizeMetaPostRendersBtex проверяет, что после нормализации MetaPost
// успешно рисует подписи с процентами в формулах и без обёртки $...$.
func TestNormalizeMetaPostRendersBtex(t *testing.T) {
	path := requireMPost(t)

	source := NormalizeMetaPost(`u := 1cm;
beginfig(1);
  draw (0,0)--(2u,0);
  % комментарий 50% остаётся
  label.top(btex $30%$ etex, (u,0));
  label.bot(btex 50% etex, (u,0));
  setbounds currentpicture to (boundingbox currentpicture) enlarged (0.5cm);
endfig;
end;`)

	svg, err := NewMPost(MPostOptions{Path: path, Timeout: 30 * time.Second}).Render(context.Background(), source)
	if err != nil {
		t.Fatalf("mpost: %v", err)
	}
	if !strings.Contains(string(svg), "<svg") {
		t.Fatal("mpost вернул не SVG")
	}
}

// realModelAnswer — сокращённый реальный ответ модели, который ломал mpost:
// прелюдии вывода, `:=`, повторные присваивания одной вершины и пояснения
// вокруг ограждения.
const realModelAnswer = "Код рисунка:\n\n```mp\n% --- Определяем dot ---\ndef dot(expr p) =\n  fill fullcircle scaled 3pt shifted p;\nenddef;\n\nprologues := 3;\noutputformat := \"svg\";\noutputtemplate := \"%j.svg\";\n\nbeginfig(1);\n  u := 1cm;\n  z.B = (0,0);\n  z.C = (5u,0);\n  z.M = 0.5[z.B, z.C];\n  z.A := (3u, 4u);\n  % передумал\n  z.A := (1u, 3u);\n  z.D = 0.375[z.A, z.C];\n  z.X = whatever[z.A, z.M];\n  z.X = whatever[z.B, z.D];\n  draw z.A--z.B--z.C--cycle;\nendfig;\nend.\n```\n\nЗапуск: `mpost fig.mp`.\n"

// TestCleanMetaPostSourceRealModelAnswer проверяет, что реальный ответ модели
// после очистки запускается mpost и даёт SVG.
func TestCleanMetaPostSourceRealModelAnswer(t *testing.T) {
	path := requireMPost(t)

	source, err := CleanMetaPostSource(realModelAnswer)
	if err != nil {
		t.Fatalf("очистка: %v", err)
	}
	for _, unwanted := range []string{":=", "prologues", "outputformat", "outputtemplate", "```"} {
		if strings.Contains(source, unwanted) {
			t.Fatalf("в коде осталось %q:\n%s", unwanted, source)
		}
	}

	svg, err := NewMPost(MPostOptions{Path: path, Timeout: 30 * time.Second}).Render(context.Background(), source)
	if err != nil {
		t.Fatalf("mpost: %v", err)
	}
	if !strings.Contains(string(svg), "<svg") {
		t.Fatalf("mpost вернул не SVG")
	}
}

// realModelAnswerWithClip — сокращённый реальный ответ модели, который ломал
// mpost на `Improper ':='` и `Improper 'clip'`: прелюдии вывода, `:=`,
// объявления переменных и `setbounds` на несуществующем в plain.mp операторе.
const realModelAnswerWithClip = "```metapost\n% --- Определяем dot, т.к. в plain.mp её нет ---\ndef dot(expr p) =\n  fill fullcircle scaled 3pt shifted p;\nenddef;\n\nprologues := 3;\noutputformat := \"svg\";\noutputtemplate := \"%j.svg\";\n\nbeginfig(1);\n  numeric sc; sc := 3;\n  pair B, C, M, A, D, X;\n  B := (0,0) scaled sc;\n  C := (2,0) scaled sc;\n  M := (1,0) scaled sc;\n  A := (0.5,3) scaled sc;\n  D := (1,2) scaled sc;\n  X := (0.75,1.5) scaled sc;\n\n  draw A -- B -- C -- cycle;\n  draw A -- M dashed evenly;\n  draw B -- D dashed evenly;\n  draw D -- M dashed withdots;\n\n  dot(A); dot(B); dot(C); dot(M); dot(D); dot(X);\n\n  label.ulft(btex $A$ etex, A);\n  label.llft(btex $B$ etex, B);\n  label.lrt (btex $C$ etex, C);\n\n  setbounds currentpicture to (boundingbox currentpicture) enlarged (0.4*sc);\nendfig;\n\nend\n```\n"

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

func TestValidateMetaPostStrings(t *testing.T) {
	tests := []struct {
		name    string
		source  string
		wantErr bool
	}{
		{
			name:    "кириллица в строковой подписи",
			source:  `beginfig(1); label.bot("числитель — 3 доли", z.A); endfig; end;`,
			wantErr: true,
		},
		{
			name:   "кириллица внутри btex",
			source: `beginfig(1); label.bot(btex числитель — 3 доли etex, z.A); endfig; end;`,
		},
		{
			name:   "русский комментарий",
			source: "beginfig(1); % подпись доли\nlabel.bot(\"A\", z.A); endfig; end;",
		},
		{
			name:   "ASCII-строка",
			source: `beginfig(1); label.lft("A", z.A); label.bot("9", z.B); endfig; end;`,
		},
		{
			name:   "формула с греческой буквой в btex",
			source: `beginfig(1); label.top(btex $A_1 + \alpha$ etex, z.A); endfig; end;`,
		},
		{
			name:    "кириллица в строке рядом с btex",
			source:  `beginfig(1); label(btex $x$ etex, "ось"); endfig; end;`,
			wantErr: true,
		},
		{
			name:   "btex в комментарии не считается блоком",
			source: "beginfig(1); % btex\nlabel(\"A\", z.A); endfig; end;",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateMetaPostStrings(tt.source)
			if tt.wantErr {
				if !errors.Is(err, ErrInvalid) {
					t.Fatalf("ожидалась ошибка ErrInvalid, получено %v", err)
				}
				if !strings.Contains(err.Error(), "btex ... etex") {
					t.Fatalf("ошибка не подсказывает btex ... etex: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
		})
	}
}

// TestCleanMetaPostSourceRealModelAnswerWithSetbounds проверяет, что ответ модели с
// `setbounds` и `:=` после очистки рисуется mpost.
func TestCleanMetaPostSourceRealModelAnswerWithSetbounds(t *testing.T) {
	path := requireMPost(t)

	source, err := CleanMetaPostSource(realModelAnswerWithClip)
	if err != nil {
		t.Fatalf("очистка: %v", err)
	}
	for _, unwanted := range []string{":=", "prologues", "outputformat", "```"} {
		if strings.Contains(source, unwanted) {
			t.Fatalf("в коде осталось %q:\n%s", unwanted, source)
		}
	}

	svg, err := NewMPost(MPostOptions{Path: path, Timeout: 30 * time.Second}).Render(context.Background(), source)
	if err != nil {
		t.Fatalf("mpost: %v", err)
	}
	if !strings.Contains(string(svg), "<svg") {
		t.Fatalf("mpost вернул не SVG")
	}
}
