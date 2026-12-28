package publicsite

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/storage"
)

func TestAnswerHint(t *testing.T) {
	tests := []struct {
		name string
		spec string
		want string
	}{
		{name: "последовательность цифр", spec: `{"kind":"digits"}`, want: "Введите цифры по порядку"},
		{name: "число", spec: `{"kind":"number"}`, want: ""},
		{name: "текст", spec: `{"kind":"text"}`, want: ""},
		{name: "пустые правила", spec: ``, want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := answerHint(json.RawMessage(tt.spec)); got != tt.want {
				t.Fatalf("answerHint = %q, ожидалось %q", got, tt.want)
			}
		})
	}
}

func TestHomePageViewUsesConfiguredBrand(t *testing.T) {
	page := &HomePage{
		Brand: "Экзамен",
		SEO:   SEOMetadata{Title: "Главная"},
	}

	var buf bytes.Buffer
	if err := HomePageView(page).Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить главную: %v", err)
	}

	html := buf.String()
	for _, part := range []string{"<title>Главная — Экзамен</title>", `class="v-brand"`, `class="v-site-footer__brand">Экзамен`} {
		if !strings.Contains(html, part) {
			t.Fatalf("страница не содержит %q: %s", part, html)
		}
	}
	if strings.Contains(html, "ОГЭ и ЕГЭ</a>") {
		t.Fatalf("в шапке остался литерал бренда: %s", html)
	}
}

func TestHomePageViewHasNoH3BeforeFirstH2(t *testing.T) {
	page := &HomePage{SEO: SEOMetadata{Title: "Главная"}}

	var buf bytes.Buffer
	if err := HomePageView(page).Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить главную: %v", err)
	}

	html := strings.ToLower(buf.String())
	firstH2 := strings.Index(html, "<h2")
	firstH3 := strings.Index(html, "<h3")
	if firstH2 == -1 {
		t.Fatalf("на главной нет H2: %s", html)
	}
	if firstH3 != -1 && firstH3 < firstH2 {
		t.Fatalf("на главной H3 встречается до первого H2: %s", html)
	}
	if !strings.Contains(buf.String(), "<h2>С чего начать</h2>") {
		t.Fatalf("карточка «С чего начать» должна рендерить H2: %s", buf.String())
	}
}

func TestLandingViewHasNoH3BeforeFirstH2(t *testing.T) {
	page := &LandingPage{
		SEO:  SEOMetadata{Title: "Трек"},
		Exam: content.Exam{Code: "oge_math", Title: "ОГЭ математика"},
		Year: &content.ExamYear{Year: 2027},
	}

	var buf bytes.Buffer
	if err := LandingView(page).Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить лендинг: %v", err)
	}

	html := strings.ToLower(buf.String())
	firstH2 := strings.Index(html, "<h2")
	firstH3 := strings.Index(html, "<h3")
	if firstH2 == -1 {
		t.Fatalf("на лендинге нет H2: %s", html)
	}
	if firstH3 != -1 && firstH3 < firstH2 {
		t.Fatalf("на лендинге H3 встречается до первого H2: %s", html)
	}
	if !strings.Contains(buf.String(), "<h2>Факты экзамена</h2>") {
		t.Fatalf("карточка «Факты экзамена» должна рендерить H2: %s", buf.String())
	}
}

func TestPageLayoutHeaderForAnonymous(t *testing.T) {
	page := &HomePage{SEO: SEOMetadata{Title: "Главная"}}

	var buf bytes.Buffer
	if err := HomePageView(page).Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить главную: %v", err)
	}

	html := buf.String()
	for _, part := range []string{`href="/login"`, `href="/register"`} {
		if !strings.Contains(html, part) {
			t.Fatalf("шапка анонима не содержит %q: %s", part, html)
		}
	}
	if strings.Contains(html, `href="/account"`) {
		t.Fatalf("шапка анонима содержит ссылку на кабинет: %s", html)
	}
}

func TestPageLayoutHeaderForSignedIn(t *testing.T) {
	page := &HomePage{
		SEO:    SEOMetadata{Title: "Главная"},
		Viewer: Viewer{SignedIn: true, Label: "student@example.com"},
	}

	var buf bytes.Buffer
	if err := HomePageView(page).Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить главную: %v", err)
	}

	html := buf.String()
	for _, part := range []string{`href="/account"`, "student@example.com"} {
		if !strings.Contains(html, part) {
			t.Fatalf("шапка пользователя не содержит %q: %s", part, html)
		}
	}
	for _, part := range []string{`href="/login"`, `href="/register"`} {
		if strings.Contains(html, part) {
			t.Fatalf("шапка пользователя содержит %q: %s", part, html)
		}
	}
}

func TestHomePageViewFallsBackToDefaultBrand(t *testing.T) {
	page := &HomePage{SEO: SEOMetadata{Title: "Главная"}}

	var buf bytes.Buffer
	if err := HomePageView(page).Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить главную: %v", err)
	}

	if !strings.Contains(buf.String(), "<title>Главная — Верно</title>") {
		t.Fatalf("нет бренда по умолчанию: %s", buf.String())
	}
}

func TestLandingViewWithoutTaskHidesCheckBlock(t *testing.T) {
	page := &LandingPage{
		SEO:  SEOMetadata{Title: "Трек"},
		Exam: content.Exam{Code: "oge_math", Title: "ОГЭ математика"},
	}

	var buf bytes.Buffer
	if err := LandingView(page).Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить лендинг: %v", err)
	}
	if strings.Contains(buf.String(), "Попробуйте задание") {
		t.Fatal("блок проверки показан без задания")
	}
}

func TestLandingViewShowsExamYearAndAcademicYear(t *testing.T) {
	page := &LandingPage{
		SEO:  SEOMetadata{Title: "Трек"},
		Exam: content.Exam{Code: "oge_math", Title: "ОГЭ математика"},
		Year: &content.ExamYear{Year: 2027},
	}

	var buf bytes.Buffer
	if err := LandingView(page).Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить лендинг: %v", err)
	}
	html := buf.String()
	for _, part := range []string{"2027", "2026/2027", "Год экзамена"} {
		if !strings.Contains(html, part) {
			t.Fatalf("лендинг не содержит %q: %s", part, html)
		}
	}
}

func TestBankPageFilterURL(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	cursor := uuid.Must(uuid.NewV7())
	page := &BankPage{
		Filter:     BankFilter{ExamCode: "oge_math", KimNumber: 12, TopicID: &topicID},
		NextCursor: cursor,
	}

	canonical := page.filterURL()
	for _, part := range []string{"exam=oge_math", "kim=12", "topic=" + topicID.String()} {
		if !strings.Contains(canonical, part) {
			t.Fatalf("канонический URL не содержит %q: %q", part, canonical)
		}
	}
	if strings.Contains(canonical, "cursor") {
		t.Fatalf("канонический URL не должен содержать курсор: %q", canonical)
	}

	next := page.nextURL()
	for _, part := range []string{"exam=oge_math", "kim=12", "topic=" + topicID.String(), "cursor=" + cursor.String()} {
		if !strings.Contains(next, part) {
			t.Fatalf("URL следующей страницы не содержит %q: %q", part, next)
		}
	}

	if got := (&BankPage{}).filterURL(); got != "/bank" {
		t.Fatalf("без фильтров канонический URL = %q, ожидалось /bank", got)
	}
}

func TestBankViewFormSyncsRequests(t *testing.T) {
	page := &BankPage{SEO: SEOMetadata{Title: "Банк"}}

	var buf bytes.Buffer
	if err := BankView(page).Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить банк: %v", err)
	}
	if !strings.Contains(buf.String(), `hx-sync="this:replace"`) {
		t.Fatalf("форма фильтра не синхронизирует запросы: %s", buf.String())
	}
}

func TestBankViewShowsExamYearAndAcademicYear(t *testing.T) {
	page := &BankPage{
		SEO:  SEOMetadata{Title: "Банк"},
		Year: &content.ExamYear{Year: 2027},
	}

	var buf bytes.Buffer
	if err := BankView(page).Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить банк: %v", err)
	}
	html := buf.String()
	for _, part := range []string{"2027", "2026/2027", "Год экзамена"} {
		if !strings.Contains(html, part) {
			t.Fatalf("банк не содержит %q: %s", part, html)
		}
	}
}

func TestDemoStepPageViewShowsExamYearAndAcademicYear(t *testing.T) {
	step := &DemoStep{
		Step:  1,
		Total: 5,
		Year:  &content.ExamYear{Year: 2027},
		Task:  content.Task{ID: uuid.Must(uuid.NewV7()), StatementMD: "Задание"},
	}

	var buf bytes.Buffer
	if err := DemoStepPageView(step, "token", "", Viewer{}).Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить шаг демо: %v", err)
	}
	html := buf.String()
	for _, part := range []string{"2027", "2026/2027", "Год экзамена"} {
		if !strings.Contains(html, part) {
			t.Fatalf("шаг демо не содержит %q: %s", part, html)
		}
	}
}

func TestLandingViewWithTaskHasCSRFAndFragmentTarget(t *testing.T) {
	task := content.Task{ID: uuid.Must(uuid.NewV7()), StatementMD: "Вычислите 1 + 1"}
	page := &LandingPage{
		SEO:      SEOMetadata{Title: "Трек"},
		Exam:     content.Exam{Code: "oge_math", Title: "ОГЭ математика"},
		Task:     &task,
		TaskHTML: "<p>Вычислите 1 + 1</p>",
	}

	var buf bytes.Buffer
	if err := LandingView(page).Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить лендинг: %v", err)
	}
	html := buf.String()
	for _, part := range []string{
		"Попробуйте задание",
		`hx-post="/hx/tasks/` + task.ID.String() + `/check"`,
		`hx-target="#landing-check-result"`,
		`name="csrf_token" value="__CSRF__"`,
		"Вычислите 1 + 1",
	} {
		if !strings.Contains(html, part) {
			t.Fatalf("лендинг не содержит %q", part)
		}
	}
}

func TestDemoStepViewHasProgressAndAutofocus(t *testing.T) {
	taskID := uuid.Must(uuid.NewV7())
	step := &DemoStep{
		Step:     2,
		Total:    5,
		Task:     content.Task{ID: taskID, StatementMD: "Задание"},
		TaskHTML: "<p>Задание</p>",
		TaskIDs:  []uuid.UUID{taskID, uuid.Must(uuid.NewV7())},
		Answers:  map[uuid.UUID]string{taskID: "2"},
		Filled:   1,
	}

	var buf bytes.Buffer
	if err := DemoStepFormView(step, "token").Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить шаг: %v", err)
	}
	html := buf.String()
	for _, part := range []string{
		"<progress",
		"Шаг",
		"2 из 5",
		"Заполнено: 1 из 5",
		`data-autofocus`,
		`tabindex="-1"`,
		`hx-post="/hx/demo/step"`,
		`hx-target="#demo-step"`,
	} {
		if !strings.Contains(html, part) {
			t.Fatalf("шаг не содержит %q: %s", part, html)
		}
	}
}

func TestDemoResultViewAnonymousShowsRegister(t *testing.T) {
	result := &DemoResult{Total: 5, Correct: 3}

	var buf bytes.Buffer
	if err := DemoResultView(result, "Верно", Viewer{}).Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить результат демо: %v", err)
	}

	html := buf.String()
	if !strings.Contains(html, "Зарегистрироваться") || !strings.Contains(html, `href="/register"`) {
		t.Fatalf("анониму нужен призыв зарегистрироваться: %s", html)
	}
}

func TestDemoResultViewSignedInShowsCabinet(t *testing.T) {
	result := &DemoResult{Total: 5, Correct: 3}

	var buf bytes.Buffer
	if err := DemoResultView(result, "Верно", Viewer{SignedIn: true, Label: "student@example.com"}).Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить результат демо: %v", err)
	}

	html := buf.String()
	if strings.Contains(html, "Зарегистрироваться") {
		t.Fatalf("вошедшему не нужен призыв зарегистрироваться: %s", html)
	}
	if !strings.Contains(html, `href="/app"`) || !strings.Contains(html, "Перейти в кабинет") {
		t.Fatalf("вошедшему нужен переход в кабинет: %s", html)
	}
}

func TestTaskViewLongTopicBadgeWraps(t *testing.T) {
	longTopic := strings.Repeat("Наибольшее и наименьшее значение функции на промежутке ", 4)
	task := content.Task{ID: uuid.Must(uuid.NewV7()), StatementMD: "Условие"}
	page := &TaskPage{
		SEO:           SEOMetadata{Title: "Задание"},
		Task:          task,
		StatementHTML: "<p>Условие</p>",
		Topic:         &content.Topic{Title: longTopic},
	}

	var buf bytes.Buffer
	if err := TaskView(page).Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить карточку задания: %v", err)
	}
	html := buf.String()
	if !strings.Contains(html, longTopic) {
		t.Fatalf("карточка не содержит длинное название темы: %s", html)
	}
	if strings.Contains(html, "nowrap") {
		t.Fatalf("бейдж темы не должен задавать nowrap в разметке: %s", html)
	}

	css, err := os.ReadFile(filepath.Join("..", "shared", "render", "assets", "app.css"))
	if err != nil {
		t.Fatalf("прочитать общие стили: %v", err)
	}
	styles := string(css)
	rule := ".v-task-statement__meta .v-badge"
	index := strings.Index(styles, rule)
	if index < 0 {
		t.Fatalf("в app.css нет правила %q", rule)
	}
	blockEnd := strings.Index(styles[index:], "}")
	if blockEnd < 0 {
		t.Fatal("правило бейджа темы не закрыто")
	}
	block := styles[index : index+blockEnd]
	if !strings.Contains(block, "white-space: normal") || !strings.Contains(block, "overflow-wrap: anywhere") {
		t.Fatalf("правило %q должно разрешать перенос: %s", rule, block)
	}
}

func TestTaskViewHtmxFormAndFallback(t *testing.T) {
	task := content.Task{ID: uuid.Must(uuid.NewV7()), StatementMD: "Вычислите 1 + 1"}
	page := &TaskPage{
		SEO:           SEOMetadata{Title: "Задание"},
		Task:          task,
		StatementHTML: "<p>Вычислите 1 + 1</p>",
	}

	var buf bytes.Buffer
	if err := TaskView(page).Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить карточку задания: %v", err)
	}
	html := buf.String()
	for _, part := range []string{
		`method="post"`,
		`action="/bank/` + task.ID.String() + `/check"`,
		`hx-post="/hx/tasks/` + task.ID.String() + `/check"`,
		`hx-target="#task-check-result"`,
		`hx-swap="innerHTML"`,
		`hx-sync="this:drop"`,
		`hx-disabled-elt="find button[type='submit']"`,
		`id="task-check-result"`,
	} {
		if !strings.Contains(html, part) {
			t.Fatalf("карточка задания не содержит %q: %s", part, html)
		}
	}
	if strings.Contains(html, "v-result") {
		t.Fatalf("до проверки панель результата не должна выводиться: %s", html)
	}
}

func TestTaskViewAttachmentsOnlyLocalWithAlt(t *testing.T) {
	task := content.Task{ID: uuid.Must(uuid.NewV7()), StatementMD: "Условие"}
	key, err := storage.ImageKey(task.ID, "image/png")
	if err != nil {
		t.Fatalf("ключ изображения: %v", err)
	}
	page := &TaskPage{
		SEO:           SEOMetadata{Title: "Задание"},
		Task:          task,
		StatementHTML: "<p>Условие</p>",
		Attachments: []content.TaskAttachment{
			{ID: uuid.Must(uuid.NewV7()), Kind: "image", StorageKey: "tasks/x/y.png", URL: "https://oge.fipi.ru/docs/image.png", Alt: "Внешний рисунок"},
			{ID: uuid.Must(uuid.NewV7()), Kind: "image", StorageKey: key, URL: "/media/" + key, Alt: ""},
		},
	}

	var buf bytes.Buffer
	if err := TaskView(page).Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить карточку задания: %v", err)
	}
	html := buf.String()
	if strings.Contains(html, "https://oge.fipi.ru") || strings.Contains(html, `src="https://`) {
		t.Fatalf("во вложениях выведен внешний адрес: %s", html)
	}
	if !strings.Contains(html, `src="/media/`+key+`"`) {
		t.Fatalf("нет локального вложения: %s", html)
	}
	if strings.Contains(html, `alt=""`) {
		t.Fatalf("у вложения пустой alt: %s", html)
	}
	if !strings.Contains(html, `alt="Изображение к заданию"`) {
		t.Fatalf("нет безопасного fallback для alt: %s", html)
	}
}

func TestSanitizeTaskImagesHTML(t *testing.T) {
	html := sanitizeTaskImagesHTML(
		`<p><img src="https://oge.fipi.ru/a.png" alt="Внешний"><img src="/media/tasks/`+
			uuid.Must(uuid.NewV7()).String()+`/`+uuid.Must(uuid.NewV7()).String()+`.png" alt=""><img src="/drawings/`+
			uuid.Must(uuid.NewV7()).String()+`.svg" alt="Готовый"></p>`,
		"Рисунок к заданию",
	)
	if strings.Contains(html, "https://oge.fipi.ru") {
		t.Fatalf("внешнее изображение осталось: %s", html)
	}
	if strings.Contains(html, `alt=""`) {
		t.Fatalf("осталось пустое описание: %s", html)
	}
	if !strings.Contains(html, `alt="Рисунок к заданию"`) || !strings.Contains(html, `alt="Готовый"`) {
		t.Fatalf("описания изображений неверны: %s", html)
	}
}

func TestTaskViewShowsReferenceSolutionOnlyWithResult(t *testing.T) {
	task := content.Task{ID: uuid.Must(uuid.NewV7()), StatementMD: "Вычислите"}
	withoutResult := &TaskPage{SEO: SEOMetadata{Title: "Задание"}, Task: task, StatementHTML: "<p>Вычислите</p>"}
	var buf bytes.Buffer
	if err := TaskView(withoutResult).Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить карточку: %v", err)
	}
	if strings.Contains(buf.String(), "Разбор") || strings.Contains(buf.String(), "v-result__details") {
		t.Fatalf("эталон показан до проверки: %s", buf.String())
	}

	withResult := &TaskPage{
		SEO: SEOMetadata{Title: "Задание"}, Task: task, StatementHTML: "<p>Вычислите</p>",
		Result: &CheckResult{Correct: true, Explanation: "Правильный ответ: 2", ReferenceSolutionHTML: "<h2>Разбор</h2><p>Складываем</p>"},
	}
	buf.Reset()
	if err := TaskView(withResult).Render(context.Background(), &buf); err != nil {
		t.Fatalf("отрендерить карточку с результатом: %v", err)
	}
	for _, part := range []string{"v-result__details", "<h2>Разбор</h2>", "Складываем"} {
		if !strings.Contains(buf.String(), part) {
			t.Fatalf("результат не содержит %q: %s", part, buf.String())
		}
	}
}
