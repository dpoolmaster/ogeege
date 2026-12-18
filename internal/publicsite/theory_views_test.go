package publicsite

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"oge-ege/internal/content"
)

func renderPublicComponent(t *testing.T, component templ.Component) string {
	t.Helper()

	var buf bytes.Buffer
	if err := component.Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить компонент: %v", err)
	}

	return buf.String()
}

func TestTheoryCatalogView(t *testing.T) {
	exam := content.Exam{ID: uuid.Must(uuid.NewV7()), Code: "oge_math", Title: "ОГЭ математика"}
	topicID := uuid.Must(uuid.NewV7())

	page := &TheoryCatalogPage{
		Brand: "Верно",
		Exam:  exam,
		Year:  &content.ExamYear{Year: 2027},
		Exams: []TheoryExamOption{
			{Code: "oge_math", Title: "ОГЭ математика"},
			{Code: "ege_math_profile", Title: "ЕГЭ профиль"},
		},
		Groups: []TheoryCatalogGroupView{{
			Title: "Номер КИМ 3",
			Items: []TheoryCatalogItemView{{
				TopicID: topicID, TopicCode: "fractions", Title: "Дроби",
				Hierarchy: []string{"Алгебра", "Числа"},
			}},
		}},
		SEO: SEOMetadata{
			Title: "Теория: ОГЭ математика", Description: "Опубликованная теория.",
			Canonical: "/theory/oge_math",
		},
		Breadcrumbs: []Breadcrumb{
			{Title: "Главная", Path: "/"},
			{Title: "ОГЭ математика", Path: "/tracks/oge_math"},
			{Title: "Теория", Path: "/theory/oge_math"},
		},
	}

	html := renderPublicComponent(t, TheoryCatalogView(page))
	for _, part := range []string{
		"<title>Теория: ОГЭ математика — Верно</title>",
		`name="description" content="Опубликованная теория."`,
		`rel="canonical" href="/theory/oge_math"`,
		`name="robots" content="index, follow"`,
		`class="v-crumbs"`,
		`class="v-tabs"`, `aria-label="Вкладки"`,
		`href="/theory/ege_math_profile"`,
		"Номер КИМ 3",
		`href="/theory/oge_math/fractions"`,
		"Дроби",
		"Алгебра / Числа",
		"2026/2027",
	} {
		if !strings.Contains(html, part) {
			t.Fatalf("каталог не содержит %q: %s", part, html)
		}
	}
}

func TestTheoryCatalogViewEmpty(t *testing.T) {
	page := &TheoryCatalogPage{
		Brand:    "Верно",
		Exam:     content.Exam{Code: "oge_math", Title: "ОГЭ математика"},
		Empty:    true,
		BankHref: "/bank?exam=oge_math",
		SEO:      SEOMetadata{Title: "Теория", NoIndex: true, Canonical: "/theory/oge_math"},
	}

	html := renderPublicComponent(t, TheoryCatalogView(page))
	for _, part := range []string{
		"Опубликованной теории пока нет",
		`href="/bank?exam=oge_math"`,
		`name="robots" content="noindex, nofollow"`,
	} {
		if !strings.Contains(html, part) {
			t.Fatalf("пустой каталог не содержит %q: %s", part, html)
		}
	}
	if strings.Contains(html, `class="v-theory-catalog"`) {
		t.Fatalf("в пустом каталоге не должно быть списка групп: %s", html)
	}
}

func TestTheoryReaderView(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	page := &TheoryReaderPage{
		Brand: "Верно",
		Exam:  content.Exam{Code: "oge_math", Title: "ОГЭ математика"},
		Topic: content.Topic{
			ID: topicID, Code: "fractions", Title: "Дроби",
		},
		ContentHTML: `<h2 id="formula">Формула</h2><p>Текст с формулой $x^2$.</p>` +
			`<figure class="v-theory__figure"><img src="/drawings/chart.svg" alt="График"><figcaption>График</figcaption></figure>`,
		TOC: []TheoryTOCItem{
			{ID: "formula", Title: "Формула", Level: 2},
			{ID: "example", Title: "Пример", Level: 3},
		},
		Breadcrumbs: []Breadcrumb{
			{Title: "Главная", Path: "/"},
			{Title: "ОГЭ математика", Path: "/tracks/oge_math"},
			{Title: "Теория", Path: "/theory/oge_math"},
			{Title: "Алгебра", Path: "/theory/oge_math"},
			{Title: "Дроби", Path: "/theory/oge_math/fractions"},
		},
		Prev:         &TheoryNeighborView{TopicID: uuid.Must(uuid.NewV7()), TopicCode: "numbers", Title: "Числа", Href: "/theory/oge_math/numbers"},
		Next:         &TheoryNeighborView{TopicID: uuid.Must(uuid.NewV7()), TopicCode: "equations", Title: "Уравнения", Href: "/theory/oge_math/equations"},
		PracticeHref: "/bank?exam=oge_math&topic=" + topicID.String(),
		SEO: SEOMetadata{
			Title: "Дроби — ОГЭ математика", Description: "Тема про дроби.",
			Canonical: "/theory/oge_math/fractions",
		},
	}

	html := renderPublicComponent(t, TheoryReaderView(page))
	for _, part := range []string{
		"<title>Дроби — ОГЭ математика — Верно</title>",
		`rel="canonical" href="/theory/oge_math/fractions"`,
		`class="v-crumbs"`, `aria-label="Хлебные крошки"`,
		`<h1>Дроби</h1>`,
		`id="formula"`, `href="#formula"`,
		`class="v-toc"`, `aria-label="Оглавление"`,
		`<figure class="v-theory__figure">`, `<img src="/drawings/chart.svg" alt="График">`,
		"Закрепить практикой",
		`href="/bank?exam=oge_math&amp;topic=` + topicID.String() + `"`,
		"Зарегистрироваться", `href="/register"`,
		`href="/theory/oge_math/numbers"`, "Предыдущая тема: Числа",
		`href="/theory/oge_math/equations"`, "Следующая тема: Уравнения",
		`aria-label="Переходы между темами"`,
		"katex.min.js", "auto-render.min.js",
		`aria-labelledby="theory-practice-title"`,
		`aria-labelledby="theory-cta-title"`,
	} {
		if !strings.Contains(html, part) {
			t.Fatalf("читалка не содержит %q: %s", part, html)
		}
	}
}

func TestTheoryReaderViewSignedInShowsCabinet(t *testing.T) {
	page := &TheoryReaderPage{
		Brand:       "Верно",
		Viewer:      Viewer{SignedIn: true, Label: "student@example.com"},
		Exam:        content.Exam{Code: "oge_math", Title: "ОГЭ математика"},
		Topic:       content.Topic{ID: uuid.Must(uuid.NewV7()), Code: "fractions", Title: "Дроби"},
		ContentHTML: `<h2 id="formula">Формула</h2>`,
		SEO:         SEOMetadata{Title: "Дроби"},
	}

	html := renderPublicComponent(t, TheoryReaderView(page))
	if strings.Contains(html, "Зарегистрироваться") {
		t.Fatalf("вошедшему не нужен призыв к регистрации: %s", html)
	}
	if !strings.Contains(html, `href="/app/theory"`) || !strings.Contains(html, "Открыть кабинет") {
		t.Fatalf("вошедшему нужен переход в кабинет: %s", html)
	}
}

func TestLandingViewShowsTheoryLink(t *testing.T) {
	page := &LandingPage{
		Brand:              "Верно",
		Exam:               content.Exam{Code: "oge_math", Title: "ОГЭ математика"},
		HasPublishedTheory: true,
		TheoryCatalogPath:  "/theory/oge_math",
		SEO:                SEOMetadata{Title: "Трек"},
	}

	html := renderPublicComponent(t, LandingView(page))
	if !strings.Contains(html, `href="/theory/oge_math"`) || !strings.Contains(html, "Теория трека") {
		t.Fatalf("лендинг не содержит ссылку на теорию: %s", html)
	}

	page.HasPublishedTheory = false
	page.TheoryCatalogPath = ""
	html = renderPublicComponent(t, LandingView(page))
	if strings.Contains(html, `href="/theory/oge_math"`) {
		t.Fatalf("лендинг без теории не должен содержать ссылку: %s", html)
	}
}
