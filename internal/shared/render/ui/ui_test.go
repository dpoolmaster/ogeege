package ui

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

func renderComponent(t *testing.T, component templ.Component) string {
	t.Helper()

	var buf bytes.Buffer
	if err := component.Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить компонент: %v", err)
	}

	return buf.String()
}

func TestSubjectTone(t *testing.T) {
	tests := []struct {
		name string
		code string
		want Tone
	}{
		{name: "пустой код нейтрален", code: "", want: ToneNeutral},
		{name: "пробелы нейтральны", code: "   ", want: ToneNeutral},
		{name: "oge_math стабилен", code: "oge_math", want: SubjectTone("oge_math")},
		{name: "ege_math_profile стабилен", code: "ege_math_profile", want: SubjectTone("ege_math_profile")},
		{name: "физика стабильна", code: "ege_physics", want: SubjectTone("ege_physics")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SubjectTone(tt.code); got != tt.want {
				t.Fatalf("SubjectTone(%q) = %q, want %q", tt.code, got, tt.want)
			}
		})
	}

	first := SubjectTone("oge_math")
	second := SubjectTone("oge_math")
	if first != second {
		t.Fatal("цвет трека должен быть детерминированным")
	}
}

func TestSubjectToneUsesIdentityPalette(t *testing.T) {
	identity := map[Tone]bool{
		ToneTeal:  true,
		ToneOlive: true,
		ToneBrown: true,
		ToneOchre: true,
	}
	forbidden := map[Tone]bool{
		ToneAccent: true,
		ToneOK:     true,
		ToneErr:    true,
		ToneWarn:   true,
	}

	codes := []string{"oge_math", "ege_math_profile", "ege_math_base", "ege_physics", "oge_physics"}
	for _, code := range codes {
		tone := SubjectTone(code)
		if forbidden[tone] {
			t.Fatalf("SubjectTone(%q) = %q: оттенок трека не должен совпадать с акцентом или семантикой", code, tone)
		}
		if !identity[tone] {
			t.Fatalf("SubjectTone(%q) = %q: ожидался оттенок палитры идентичности", code, tone)
		}
	}
}

func TestSubjectToneDistinguishesMathTracks(t *testing.T) {
	codes := []string{"oge_math", "ege_math_profile", "ege_math_base"}
	seen := make(map[Tone]bool, len(codes))
	for _, code := range codes {
		seen[SubjectTone(code)] = true
	}

	if len(seen) != len(codes) {
		t.Fatalf("треки %v должны получать разные оттенки, получено %v", codes, seen)
	}
}

func TestButtonRendersStates(t *testing.T) {
	html := renderComponent(t, Button(ButtonProps{
		Label:    "Проверить",
		Type:     "submit",
		Variant:  ButtonPrimary,
		Disabled: true,
	}))

	for _, part := range []string{"Проверить", `type="submit"`, "v-btn--primary", "disabled"} {
		if !strings.Contains(html, part) {
			t.Fatalf("кнопка не содержит %q: %s", part, html)
		}
	}
}

func TestCardTitleLevel(t *testing.T) {
	tests := []struct {
		name   string
		level  int
		want   string
		forbid string
	}{
		{name: "по умолчанию H3", level: 0, want: "<h3>Заголовок</h3>", forbid: "<h2>Заголовок</h2>"},
		{name: "явный H2", level: 2, want: "<h2>Заголовок</h2>", forbid: "<h3>Заголовок</h3>"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			html := renderComponent(t, Card(CardProps{Title: "Заголовок", TitleLevel: tt.level}))
			if !strings.Contains(html, tt.want) {
				t.Fatalf("карточка не содержит %q: %s", tt.want, html)
			}
			if strings.Contains(html, tt.forbid) {
				t.Fatalf("карточка не должна содержать %q: %s", tt.forbid, html)
			}
		})
	}
}

func TestFieldRendersValidation(t *testing.T) {
	html := renderComponent(t, Field(FieldProps{
		Label: "Email",
		Name:  "email",
		Type:  "email",
		Error: "Введите корректный email",
	}))

	for _, part := range []string{`id="field-email"`, `for="field-email"`, `aria-invalid="true"`, `id="field-email-error"`, "Введите корректный email"} {
		if !strings.Contains(html, part) {
			t.Fatalf("поле не содержит %q: %s", part, html)
		}
	}
}

func TestEmptyStateHasAction(t *testing.T) {
	html := renderComponent(t, EmptyState(EmptyStateProps{
		Title:       "Ничего нет",
		Text:        "Попробуйте позже.",
		ActionLabel: "Повторить",
		ActionHref:  "/bank",
	}))

	for _, part := range []string{"Ничего нет", "Попробуйте позже", "Повторить", `href="/bank"`} {
		if !strings.Contains(html, part) {
			t.Fatalf("пустое состояние не содержит %q: %s", part, html)
		}
	}
}

func TestProgressClampsValues(t *testing.T) {
	html := renderComponent(t, Progress(ProgressProps{Value: 9, Max: 5, Label: "Заполнено"}))

	if !strings.Contains(html, `value="5"`) || !strings.Contains(html, `max="5"`) {
		t.Fatalf("прогресс не ограничен: %s", html)
	}
	if !strings.Contains(html, "5 из 5") {
		t.Fatalf("прогресс не содержит подпись: %s", html)
	}
}

func TestResultPanelBranches(t *testing.T) {
	tests := []struct {
		name    string
		correct bool
		role    string
		title   string
	}{
		{name: "верно", correct: true, role: `role="status"`, title: "Верно"},
		{name: "неверно", correct: false, role: `role="alert"`, title: "Неверно"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			html := renderComponent(t, ResultPanel(ResultPanelProps{
				Correct: tt.correct,
				Text:    "Объяснение",
			}))
			for _, part := range []string{tt.role, tt.title, "Объяснение"} {
				if !strings.Contains(html, part) {
					t.Fatalf("панель результата не содержит %q: %s", part, html)
				}
			}
		})
	}
}

func TestGapHeatmapHasTextState(t *testing.T) {
	html := renderComponent(t, GapHeatmap(GapHeatmapProps{
		Topics:     []string{"Алгебра"},
		KimNumbers: []int{1, 2},
		Cells:      [][]GapCell{{{State: GapCorrect}, {State: GapWrong}}},
	}))

	for _, part := range []string{"Алгебра", "КИМ 1: верно", "КИМ 2: ошибка", "✓", "✕"} {
		if !strings.Contains(html, part) {
			t.Fatalf("хитмап не содержит %q: %s", part, html)
		}
	}
}

func TestCabinetPageHasSingleH1(t *testing.T) {
	html := renderComponent(t, AppShell(AppShellProps{
		PageTitle: "Уведомления",
		Nav:       CabinetNav("notifications"),
	}))

	if count := strings.Count(html, "<h1"); count != 1 {
		t.Fatalf("на экране %d заголовков h1, ожидался один", count)
	}
}

func TestAppShellUsesGroups(t *testing.T) {
	html := renderComponent(t, AppShell(AppShellProps{
		PageTitle: "Сегодня",
		Nav: []NavGroup{
			{Title: "Учёба", Items: []NavItem{{Label: "Сегодня", Href: "/app", Active: true}}},
			{Title: "Аккаунт", Items: []NavItem{{Label: "Профиль", Href: "/account"}}},
		},
	}))

	for _, part := range []string{"Сегодня", "Учёба", "Аккаунт", `aria-current="page"`} {
		if !strings.Contains(html, part) {
			t.Fatalf("каркас не содержит %q: %s", part, html)
		}
	}
}

func TestTodayScreenUsesComponents(t *testing.T) {
	html := renderComponent(t, TodayScreen(TodayScreenProps{
		NextStep:    "Повторить алгебру",
		NextHref:    "/app/practice",
		Gaps:        []GapSummary{{Title: "Алгебра", Count: 3, Tone: ToneWarn}},
		Goal:        "Набрать 18 баллов",
		GoalCurrent: 7,
		GoalMax:     18,
	}))

	for _, part := range []string{"Ближайший шаг", "Пробелы", "Цель", "v-badge", "v-progress", "7 из 18"} {
		if !strings.Contains(html, part) {
			t.Fatalf("экран «Сегодня» не содержит %q: %s", part, html)
		}
	}
}

func TestUpsellExplainsReasonAndLinksToPlans(t *testing.T) {
	html := renderComponent(t, Upsell(UpsellProps{
		Title:       "Прогноз входит в подписку",
		Text:        "Оформите подписку на трек, чтобы видеть прогноз балла.",
		ActionLabel: "Перейти к тарифам",
		ActionHref:  "/app/billing",
	}))

	for _, part := range []string{"Прогноз входит в подписку", "Оформите подписку", "Перейти к тарифам", `href="/app/billing"`, "v-upsell"} {
		if !strings.Contains(html, part) {
			t.Fatalf("компонент предложения подписки не содержит %q: %s", part, html)
		}
	}
}

// TestCabinetNavIncludesBilling проверяет, что пункты тарифов и платежей есть
// в общем меню кабинета на всех экранах, а не только на страницах billing.
func TestCabinetNavIncludesBilling(t *testing.T) {
	want := map[string]string{
		"Тарифы":             "/app/billing",
		"Подписка и платежи": "/app/billing/history",
	}

	for _, active := range []string{"today", "progress", "billing", "history", "plan"} {
		got := make(map[string]string)
		for _, group := range CabinetNav(active) {
			for _, item := range group.Items {
				got[item.Label] = item.Href
			}
		}
		for label, href := range want {
			if got[label] != href {
				t.Fatalf("активный раздел %q: пункт %q = %q, ожидалось %q", active, label, got[label], href)
			}
		}
	}
}

// TestCabinetNavIncludesNotificationsAndSettings проверяет пункты уведомлений и настроек.
func TestCabinetNavIncludesNotificationsAndSettings(t *testing.T) {
	want := map[string]string{
		"Уведомления": "/app/notifications",
		"Настройки":   "/app/settings",
	}

	for _, active := range []string{"today", "notifications", "settings"} {
		got := make(map[string]string)
		var activeHref string
		for _, group := range CabinetNav(active) {
			for _, item := range group.Items {
				got[item.Label] = item.Href
				if item.Active {
					activeHref = item.Href
				}
			}
		}
		for label, href := range want {
			if got[label] != href {
				t.Fatalf("активный раздел %q: пункт %q = %q, ожидалось %q", active, label, got[label], href)
			}
		}
		if active == "notifications" && activeHref != "/app/notifications" {
			t.Fatalf("пункт уведомлений не подсвечен: %q", activeHref)
		}
		if active == "settings" && activeHref != "/app/settings" {
			t.Fatalf("пункт настроек не подсвечен: %q", activeHref)
		}
	}
}

func TestCabinetNavIncludesTheory(t *testing.T) {
	got := make(map[string]string)
	var activeHref string
	for _, group := range CabinetNav("theory") {
		for _, item := range group.Items {
			got[item.Label] = item.Href
			if item.Active {
				activeHref = item.Href
			}
		}
	}
	if got["Теория"] != "/app/theory" {
		t.Fatalf("пункт теории = %q", got["Теория"])
	}
	if activeHref != "/app/theory" {
		t.Fatalf("пункт теории не подсвечен: %q", activeHref)
	}
}

func TestTOCUsesAnchorLinks(t *testing.T) {
	html := renderComponent(t, TOC(TOCProps{
		Title: "Содержание темы",
		Items: []TOCItem{
			{ID: "formula", Title: "Формула", Level: 2},
			{ID: "example", Title: "Пример", Level: 3},
		},
	}))

	for _, part := range []string{
		`class="v-toc"`, `aria-label="Содержание темы"`,
		`href="#formula"`, `>Формула<`, `href="#example"`, `v-toc__item--3`,
	} {
		if !strings.Contains(html, part) {
			t.Fatalf("оглавление не содержит %q: %s", part, html)
		}
	}
}
