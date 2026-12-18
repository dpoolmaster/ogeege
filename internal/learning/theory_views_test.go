package learning

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"oge-ege/internal/shared/render/ui"
)

func renderLearningComponent(t *testing.T, component templ.Component) string {
	t.Helper()

	var buf bytes.Buffer
	if err := component.Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить компонент: %v", err)
	}

	return buf.String()
}

func TestTheoryCatalogPageStates(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())

	t.Run("загрузка", func(t *testing.T) {
		html := renderLearningComponent(t, TheoryCatalogPage("Верно", TheoryCatalogView{Loading: true}))
		if !strings.Contains(html, "v-skeleton") {
			t.Fatalf("состояние загрузки не отрисовано: %s", html)
		}
	})

	t.Run("ошибка", func(t *testing.T) {
		html := renderLearningComponent(t, TheoryCatalogPage("Верно", TheoryCatalogView{Error: "Сервис недоступен"}))
		for _, part := range []string{"Не удалось загрузить теорию", "Сервис недоступен", "/app/theory"} {
			if !strings.Contains(html, part) {
				t.Fatalf("состояние ошибки не содержит %q: %s", part, html)
			}
		}
	})

	t.Run("пустой каталог", func(t *testing.T) {
		html := renderLearningComponent(t, TheoryCatalogPage("Верно", TheoryCatalogView{
			Empty: true, EmptyReason: "В треке пока нет опубликованной теории.",
		}))
		for _, part := range []string{"Опубликованной теории пока нет", "В треке пока нет опубликованной теории.", "/app/practice"} {
			if !strings.Contains(html, part) {
				t.Fatalf("пустое состояние не содержит %q: %s", part, html)
			}
		}
	})

	t.Run("успех", func(t *testing.T) {
		html := renderLearningComponent(t, TheoryCatalogPage("Верно", TheoryCatalogView{
			Exams: []TheoryExamOption{
				{Code: "oge", Title: "ОГЭ математика"},
				{Code: "ege", Title: "ЕГЭ математика"},
			},
			SelectedExamCode:  "oge",
			SelectedExamTitle: "ОГЭ математика",
			Groups: []TheoryCatalogGroupView{{
				Title: "Номер КИМ 2",
				Items: []TheoryCatalogItemView{{
					TopicID: topicID, Title: "Дроби", Hierarchy: []string{"Алгебра", "Числа"},
				}},
			}},
		}))
		for _, part := range []string{
			"ОГЭ математика", "ЕГЭ математика", "/app/theory?exam=ege",
			"Номер КИМ 2", "Дроби", "/app/theory/" + topicID.String(), "Алгебра / Числа",
		} {
			if !strings.Contains(html, part) {
				t.Fatalf("каталог не содержит %q: %s", part, html)
			}
		}
	})
}

func TestTheoryReaderPageAvailable(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	planItemID := uuid.Must(uuid.NewV7())
	prevID := uuid.Must(uuid.NewV7())
	nextID := uuid.Must(uuid.NewV7())

	html := renderLearningComponent(t, TheoryReaderPage("Верно", TheoryReaderView{
		Available:    true,
		TopicID:      topicID,
		TopicTitle:   "Квадратные уравнения",
		ContentMD:    "## Формула корня\n\nКорень $x^2$.\n\n![График параболы](/drawings/01930000-0000-7000-8000-000000000001.svg)\n\n<script>alert(1)</script>",
		Version:      2,
		Breadcrumbs:  []ui.Crumb{{Title: "Кабинет", Path: "/app"}, {Title: "Теория", Path: "/app/theory"}, {Title: "Алгебра", Path: "/app/theory"}},
		Prev:         &TheoryNeighborView{TopicID: prevID, Title: "Линейные уравнения"},
		Next:         &TheoryNeighborView{TopicID: nextID, Title: "Системы уравнений"},
		PracticeHref: "/app/practice?topic=" + topicID.String(),
		PlanItemID:   &planItemID,
	}, "csrf-token"))

	for _, part := range []string{
		`class="v-crumbs"`, "Алгебра", "Квадратные уравнения",
		`id="formula-kornya"`, `href="#formula-kornya"`,
		"$x^2$", `<figure class="v-theory__figure">`, `<figcaption>График параболы</figcaption>`,
		`class="v-theory__layout"`, `class="v-toc"`,
		"Закрепить практикой", "/app/practice?topic=" + topicID.String(),
		"Отметить и перейти к практике", "/app/theory/" + topicID.String() + "/complete",
		`name="csrf_token" value="csrf-token"`,
		`name="plan_item_id" value="` + planItemID.String() + `"`,
		"Линейные уравнения", "/app/theory/" + prevID.String(),
		"Системы уравнений", "/app/theory/" + nextID.String(),
		`aria-label="Переходы между темами"`, `aria-label="Оглавление"`,
	} {
		if !strings.Contains(html, part) {
			t.Fatalf("читалка не содержит %q: %s", part, html)
		}
	}
	if strings.Contains(html, "<script>alert(1)</script>") {
		t.Fatalf("небезопасный HTML не удалён: %s", html)
	}
	if !strings.Contains(html, "katex.min.js") || !strings.Contains(html, "auto-render.min.js") {
		t.Fatalf("KaTeX не подключён на странице читалки: %s", html)
	}
}

func TestTheoryReaderPageUnavailableKeepsPlanAction(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	planItemID := uuid.Must(uuid.NewV7())

	html := renderLearningComponent(t, TheoryReaderPage("Верно", TheoryReaderView{
		TopicID:      topicID,
		PracticeHref: "/app/practice?topic=" + topicID.String(),
		PlanItemID:   &planItemID,
	}, "csrf-token"))

	for _, part := range []string{
		"Теория недоступна", "/app/practice?topic=" + topicID.String(),
		"Отметить и перейти к практике", `name="plan_item_id" value="` + planItemID.String() + `"`,
	} {
		if !strings.Contains(html, part) {
			t.Fatalf("состояние отсутствия не содержит %q: %s", part, html)
		}
	}
}

func TestPlanPageTheoryItem(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	theoryItemID := uuid.Must(uuid.NewV7())
	practiceItemID := uuid.Must(uuid.NewV7())
	topicTitle := "Дроби"

	html := renderLearningComponent(t, PlanPage("Верно", PlanView{
		HasGoal: true,
		Plan:    &Plan{Version: 1, TargetScore: 60},
		Weeks: []WeekView{{
			Week: Week{ID: uuid.Must(uuid.NewV7())},
			Items: []PlanItemView{
				{
					Item:       PlanItem{ID: theoryItemID, DayOfWeek: 1, Kind: KindTheory, TopicID: &topicID, TaskCount: 2},
					TopicTitle: topicTitle,
				},
				{
					Item:       PlanItem{ID: practiceItemID, DayOfWeek: 2, Kind: KindPractice, TopicID: &topicID, TaskCount: 3},
					TopicTitle: topicTitle,
				},
			},
		}},
	}, "csrf-token"))

	for _, part := range []string{
		"Открыть теорию", "/app/theory/" + topicID.String() + "?plan=" + theoryItemID.String(),
		"10 мин", "заданий 3",
	} {
		if !strings.Contains(html, part) {
			t.Fatalf("план не содержит %q: %s", part, html)
		}
	}
	if strings.Contains(html, "заданий 2") {
		t.Fatalf("для теории не должно выводиться «заданий N»: %s", html)
	}
}
