package publicsite

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/httpserver"
)

func TestPublicTheoryFlowIntegration(t *testing.T) {
	ctx, tx, cleanup := openIntegrationTx(t)
	defer cleanup()

	logger := testLogger()
	clk := clock.New()
	contentService := content.NewService(content.NewPgRepository(), tx, integrationTx{tx: tx}, clk, nil, logger)

	suffix := uuid.Must(uuid.NewV7()).String()
	exam, err := contentService.CreateExam(ctx, content.ExamInput{
		Code: "it_theory_" + suffix, Title: "Интеграционная теория", Subject: "math",
	})
	if err != nil {
		t.Fatalf("создать трек: %v", err)
	}
	if _, err := contentService.PublishExam(ctx, exam.ID); err != nil {
		t.Fatalf("опубликовать трек: %v", err)
	}
	year, err := contentService.CreateExamYear(ctx, content.ExamYearInput{
		ExamID: exam.ID, Year: 2027, DurationMinutes: 235,
	})
	if err != nil {
		t.Fatalf("создать учебный год: %v", err)
	}
	if _, err := contentService.PublishExamYear(ctx, year.ID); err != nil {
		t.Fatalf("опубликовать учебный год: %v", err)
	}
	kim, err := contentService.CreateKimNumber(ctx, content.KimNumberInput{
		ExamYearID: year.ID, Number: 1, Part: 1, AnswerType: content.AnswerTypeShort, MaxPrimaryScore: 1,
	})
	if err != nil {
		t.Fatalf("создать номер КИМ: %v", err)
	}

	section, err := contentService.CreateTopic(ctx, content.TopicInput{
		ExamID: exam.ID, Code: "it_section", Title: "Алгебра", OrderIndex: 1,
	})
	if err != nil {
		t.Fatalf("создать раздел: %v", err)
	}
	topicOne, err := contentService.CreateTopic(ctx, content.TopicInput{
		ExamID: exam.ID, ParentID: &section.ID, Code: "it_fractions", Title: "Дроби",
		Description: "Краткое описание дробей", OrderIndex: 1,
	})
	if err != nil {
		t.Fatalf("создать первую тему: %v", err)
	}
	topicTwo, err := contentService.CreateTopic(ctx, content.TopicInput{
		ExamID: exam.ID, ParentID: &section.ID, Code: "it_equations", Title: "Уравнения", OrderIndex: 2,
	})
	if err != nil {
		t.Fatalf("создать вторую тему: %v", err)
	}
	if _, err := contentService.SetKimTopics(ctx, kim.ID, []content.KimTopicInput{
		{TopicID: topicOne.ID, Weight: 1},
		{TopicID: topicTwo.ID, Weight: 1},
	}); err != nil {
		t.Fatalf("связать темы с КИМ: %v", err)
	}

	theoryOne, err := contentService.CreateTheoryVersion(ctx, content.TheoryInput{
		TopicID: topicOne.ID,
		ContentMD: "## Формула\n\nТекст с формулой $x^2$.\n\n" +
			"![График](/drawings/chart.svg)\n\n<script>alert(1)</script>",
	})
	if err != nil {
		t.Fatalf("создать теорию первой темы: %v", err)
	}
	if _, err := contentService.PublishTheory(ctx, theoryOne.ID); err != nil {
		t.Fatalf("опубликовать первую теорию: %v", err)
	}
	theoryTwo, err := contentService.CreateTheoryVersion(ctx, content.TheoryInput{
		TopicID: topicTwo.ID, ContentMD: "## Уравнения\n\nКраткий материал по уравнениям.",
	})
	if err != nil {
		t.Fatalf("создать теорию второй темы: %v", err)
	}
	if _, err := contentService.PublishTheory(ctx, theoryTwo.ID); err != nil {
		t.Fatalf("опубликовать вторую теорию: %v", err)
	}

	service := NewService(NewPgRepository(), tx, integrationTx{tx: tx}, clk, contentService, integrationRecipients{}, &fakeNotifier{}, logger)
	cache := NewCache(time.Minute, 10)
	csrf := httpserver.NewCSRF("secret", false, nil)
	handler := NewHandler(service, csrf, NewDemoSigner("secret", DemoTTL, clk), cache, logger, false, "https://example.ru", "Верно")
	router := gin.New()
	router.Use(csrf.Middleware())
	handler.Register(router, httpserver.NewRateLimiter(100, time.Minute))

	catalog := perform(router, http.MethodGet, "/theory/"+exam.Code, nil, nil)
	if catalog.Code != http.StatusOK {
		t.Fatalf("каталог теории: %d %s", catalog.Code, catalog.Body.String())
	}
	for _, part := range []string{
		"Номер КИМ 1", "Дроби", "Уравнения",
		`href="/theory/` + exam.Code + `/it_fractions"`,
		`href="/theory/` + exam.Code + `/it_equations"`,
	} {
		if !strings.Contains(catalog.Body.String(), part) {
			t.Fatalf("каталог не содержит %q: %s", part, catalog.Body.String())
		}
	}

	reader := perform(router, http.MethodGet, "/theory/"+exam.Code+"/it_fractions", nil, nil)
	if reader.Code != http.StatusOK {
		t.Fatalf("читалка: %d %s", reader.Code, reader.Body.String())
	}
	readerBody := reader.Body.String()
	for _, part := range []string{
		"Хлебные крошки",
		"Алгебра",
		`id="formula"`,
		`href="#formula"`,
		`<figure class="v-theory__figure">`,
		"Следующая тема: Уравнения",
		`href="/theory/` + exam.Code + `/it_equations"`,
		`href="/bank?exam=` + exam.Code + `&amp;topic=` + topicOne.ID.String() + `"`,
		"Закрепить практикой",
		"Зарегистрироваться",
	} {
		if !strings.Contains(readerBody, part) {
			t.Fatalf("читалка не содержит %q: %s", part, readerBody)
		}
	}
	if strings.Contains(readerBody, "<script>alert(1)</script>") {
		t.Fatalf("небезопасный HTML попал в читалку: %s", readerBody)
	}

	bank := perform(router, http.MethodGet, "/bank?exam="+exam.Code+"&topic="+topicOne.ID.String(), nil, nil)
	if bank.Code != http.StatusOK || !strings.Contains(bank.Body.String(), exam.Title) {
		t.Fatalf("переход в банк по теме: %d %s", bank.Code, bank.Body.String())
	}

	sitemap := perform(router, http.MethodGet, "/sitemap.xml", nil, nil)
	if sitemap.Code != http.StatusOK {
		t.Fatalf("sitemap: %d", sitemap.Code)
	}
	for _, loc := range []string{
		"/theory/" + exam.Code,
		"/theory/" + exam.Code + "/it_fractions",
		"/theory/" + exam.Code + "/it_equations",
	} {
		if !strings.Contains(sitemap.Body.String(), "https://example.ru"+loc+"</loc>") {
			t.Fatalf("sitemap не содержит %s: %s", loc, sitemap.Body.String())
		}
	}

	repo := content.NewPgRepository()
	for _, theory := range []*content.Theory{theoryOne, theoryTwo} {
		if err := repo.SetTheoryStatus(ctx, tx, theory.ID, content.StatusArchived, clk.Now()); err != nil {
			t.Fatalf("снять теорию с публикации: %v", err)
		}
	}
	cache.Clear()

	emptyCatalog := perform(router, http.MethodGet, "/theory/"+exam.Code, nil, nil)
	if emptyCatalog.Code != http.StatusOK {
		t.Fatalf("пустой каталог: %d", emptyCatalog.Code)
	}
	if !strings.Contains(emptyCatalog.Body.String(), "Опубликованной теории пока нет") ||
		!strings.Contains(emptyCatalog.Body.String(), `content="noindex, nofollow"`) {
		t.Fatalf("после снятия с публикации каталог не пуст или индексируется: %s", emptyCatalog.Body.String())
	}
	if strings.Contains(emptyCatalog.Body.String(), "Дроби") || strings.Contains(emptyCatalog.Body.String(), "Уравнения") {
		t.Fatalf("снятая теория осталась в каталоге: %s", emptyCatalog.Body.String())
	}
	missing := perform(router, http.MethodGet, "/theory/"+exam.Code+"/it_fractions", nil, nil)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("снятая теория доступна в читалке: %d", missing.Code)
	}
	sitemap = perform(router, http.MethodGet, "/sitemap.xml", nil, nil)
	if sitemap.Code != http.StatusOK {
		t.Fatalf("sitemap после снятия: %d", sitemap.Code)
	}
	for _, loc := range []string{
		"/theory/" + exam.Code,
		"/theory/" + exam.Code + "/it_fractions",
		"/theory/" + exam.Code + "/it_equations",
	} {
		if strings.Contains(sitemap.Body.String(), "https://example.ru"+loc+"</loc>") {
			t.Fatalf("снятая теория осталась в sitemap: %s", sitemap.Body.String())
		}
	}
}
