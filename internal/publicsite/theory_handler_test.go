package publicsite

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/auth"
	"oge-ege/internal/content"
	"oge-ege/internal/shared/httpserver"
)

func theoryHandlerFixture() (*handlerFixture, *fakeContent, content.Exam, content.Topic) {
	exam, year, topic, published := theoryFixture()
	otherExam := content.Exam{
		ID: uuid.Must(uuid.NewV7()), Code: "ege_math_profile", Title: "ЕГЭ математика (профиль)",
		Subject: "math", Status: content.StatusPublished,
	}
	kimID := uuid.Must(uuid.NewV7())
	nextTopic := content.Topic{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: "equations", Title: "Уравнения"}

	provider := &fakeContent{
		exam:        &exam,
		exams:       []content.Exam{exam, otherExam},
		examsByCode: map[string]*content.Exam{exam.Code: &exam, otherExam.Code: &otherExam},
		year:        &year,
		theoryGroups: []content.TheoryCatalogGroup{{
			KimNumberID: &kimID, KimNumber: 1,
			Entries: []content.TheoryCatalogEntry{
				{TopicID: topic.ID, TopicCode: topic.Code, TopicTitle: topic.Title, Ancestors: published.Ancestors},
				{TopicID: nextTopic.ID, TopicCode: nextTopic.Code, TopicTitle: nextTopic.Title},
			},
		}},
		theoryMaterial: &published,
		theoryTopics:   map[uuid.UUID]bool{topic.ID: true},
	}
	fixture := newFixture(&fakeRepo{}, provider, fakeRecipients{}, &fakeNotifier{})

	return fixture, provider, exam, topic
}

func TestHandlerTheoryCatalogAnonymous(t *testing.T) {
	fixture, _, exam, topic := theoryHandlerFixture()

	rec := perform(fixture.router, http.MethodGet, "/theory/"+exam.Code, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("каталог теории: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, part := range []string{
		exam.Title,
		"Номер КИМ 1",
		topic.Title,
		`href="/theory/` + exam.Code + `/` + topic.Code + `"`,
		`href="/theory/ege_math_profile"`,
		"ЕГЭ математика (профиль)",
		`name="robots" content="index, follow"`,
	} {
		if !strings.Contains(body, part) {
			t.Fatalf("каталог не содержит %q: %s", part, body)
		}
	}
	if rec.Header().Get("Cache-Control") != "public, max-age=60" {
		t.Fatalf("Cache-Control анонимного каталога = %q", rec.Header().Get("Cache-Control"))
	}
}

func TestHandlerTheoryCatalogEmptyNoIndex(t *testing.T) {
	exam := publishedExam()
	provider := &fakeContent{
		exam:        &exam,
		exams:       []content.Exam{exam},
		examsByCode: map[string]*content.Exam{exam.Code: &exam},
	}
	fixture := newFixture(&fakeRepo{}, provider, fakeRecipients{}, &fakeNotifier{})

	rec := perform(fixture.router, http.MethodGet, "/theory/"+exam.Code, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("пустой каталог: %d", rec.Code)
	}
	body := rec.Body.String()
	for _, part := range []string{
		"Опубликованной теории пока нет",
		`href="/bank?exam=` + exam.Code + `"`,
		`name="robots" content="noindex, nofollow"`,
	} {
		if !strings.Contains(body, part) {
			t.Fatalf("пустой каталог не содержит %q: %s", part, body)
		}
	}
}

func TestHandlerTheoryReader(t *testing.T) {
	fixture, _, exam, topic := theoryHandlerFixture()

	rec := perform(fixture.router, http.MethodGet, "/theory/"+exam.Code+"/"+topic.Code, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("читалка теории: %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, part := range []string{
		topic.Title,
		`class="v-crumbs"`,
		"Алгебра",
		`id="formula"`,
		`href="#formula"`,
		`class="v-toc"`,
		`href="/bank?exam=` + exam.Code + `&amp;topic=` + topic.ID.String() + `"`,
		"Закрепить практикой",
		"Зарегистрироваться",
		`href="/register"`,
		"Следующая тема: Уравнения",
		`href="/theory/` + exam.Code + `/equations"`,
		`aria-label="Переходы между темами"`,
		"katex.min.js",
		"auto-render.min.js",
	} {
		if !strings.Contains(body, part) {
			t.Fatalf("читалка не содержит %q: %s", part, body)
		}
	}
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Fatalf("небезопасный HTML попал в читалку: %s", body)
	}
	if rec.Header().Get("Cache-Control") != "public, max-age=60" {
		t.Fatalf("Cache-Control анонимной читалки = %q", rec.Header().Get("Cache-Control"))
	}
}

func TestHandlerTheoryNotFound(t *testing.T) {
	exam, year, topic, published := theoryFixture()
	otherExam := content.Exam{
		ID: uuid.Must(uuid.NewV7()), Code: "ege_math_profile", Title: "ЕГЭ профиль", Status: content.StatusPublished,
	}
	draftExam := content.Exam{
		ID: uuid.Must(uuid.NewV7()), Code: "draft_track", Title: "Черновик", Status: content.StatusDraft,
	}

	tests := []struct {
		name     string
		path     string
		provider *fakeContent
	}{
		{
			name: "неизвестный трек",
			path: "/theory/unknown",
			provider: &fakeContent{
				exam:        &exam,
				examsByCode: map[string]*content.Exam{exam.Code: &exam},
			},
		},
		{
			name: "неопубликованный трек",
			path: "/theory/" + draftExam.Code,
			provider: &fakeContent{
				exam:        &draftExam,
				examsByCode: map[string]*content.Exam{draftExam.Code: &draftExam},
			},
		},
		{
			name: "тема другого трека",
			path: "/theory/" + otherExam.Code + "/" + topic.Code,
			provider: &fakeContent{
				exam:           &otherExam,
				examsByCode:    map[string]*content.Exam{otherExam.Code: &otherExam},
				year:           &year,
				theoryMaterial: &published,
			},
		},
		{
			name: "черновик теории",
			path: "/theory/" + exam.Code + "/" + topic.Code,
			provider: &fakeContent{
				exam:        &exam,
				examsByCode: map[string]*content.Exam{exam.Code: &exam},
				year:        &year,
				theoryMaterial: &content.PublishedTheory{
					Topic: topic,
					Theory: content.Theory{
						ID: uuid.Must(uuid.NewV7()), TopicID: topic.ID, Status: content.StatusDraft,
						ContentMD: "## Секретный черновик",
					},
				},
			},
		},
		{
			name: "архив теории",
			path: "/theory/" + exam.Code + "/" + topic.Code,
			provider: &fakeContent{
				exam:        &exam,
				examsByCode: map[string]*content.Exam{exam.Code: &exam},
				year:        &year,
				theoryMaterial: &content.PublishedTheory{
					Topic: topic,
					Theory: content.Theory{
						ID: uuid.Must(uuid.NewV7()), TopicID: topic.ID, Status: content.StatusArchived,
						ContentMD: "## Секретный архив",
					},
				},
			},
		},
		{
			name: "неизвестный код темы",
			path: "/theory/" + exam.Code + "/unknown",
			provider: &fakeContent{
				exam:           &exam,
				examsByCode:    map[string]*content.Exam{exam.Code: &exam},
				year:           &year,
				theoryMaterial: &published,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := newFixture(&fakeRepo{}, tt.provider, fakeRecipients{}, &fakeNotifier{})
			rec := perform(fixture.router, http.MethodGet, tt.path, nil, nil)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("статус = %d, ожидался 404", rec.Code)
			}
			if !strings.Contains(rec.Body.String(), "Страница не найдена") {
				t.Fatalf("нет страницы 404: %s", rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), `name="robots" content="noindex, nofollow"`) {
				t.Fatalf("страница отсутствия должна иметь noindex: %s", rec.Body.String())
			}
			for _, secret := range []string{"Секретный черновик", "Секретный архив", "Текст с формулой"} {
				if strings.Contains(rec.Body.String(), secret) {
					t.Fatalf("содержимое недоступной теории раскрыто: %s", rec.Body.String())
				}
			}
		})
	}
}

func TestHandlerTheoryCacheAndSessionBypass(t *testing.T) {
	fixture, _, exam, topic := theoryHandlerFixture()
	path := "/theory/" + exam.Code + "/" + topic.Code

	// Отдельный роутер с имитацией вошедшего пользователя: кэш должен
	// использоваться анонимом и обходиться для запроса с сессией.
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(httpserver.NewCSRF("secret", false, nil).Middleware())
	router.Use(func(c *gin.Context) {
		if c.GetHeader("X-Test-User") != "" {
			auth.WithUser(c, &auth.User{
				ID: uuid.Must(uuid.NewV7()), Email: "student@example.com", Role: auth.RoleStudent, Status: auth.StatusActive,
			})
		}
		c.Next()
	})
	fixture.handler.Register(router, httpserver.NewRateLimiter(100, time.Minute))

	first := perform(router, http.MethodGet, path, nil, nil)
	if first.Code != http.StatusOK || !strings.Contains(first.Body.String(), "Текст с формулой") {
		t.Fatalf("первый анонимный запрос: %d", first.Code)
	}
	if first.Header().Get("Cache-Control") != "public, max-age=60" {
		t.Fatalf("Cache-Control анонимного ответа = %q", first.Header().Get("Cache-Control"))
	}
	if _, ok := fixture.handler.cache.Get(path); !ok {
		t.Fatal("анонимный ответ теории не попал в кэш")
	}

	request := httptest.NewRequest(http.MethodGet, path, nil)
	request.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "session-token"})
	request.Header.Set("X-Test-User", "1")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, request)
	if rec.Code != http.StatusOK {
		t.Fatalf("запрос с сессией: %d", rec.Code)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control с сессией = %q", rec.Header().Get("Cache-Control"))
	}
	if !strings.Contains(rec.Body.String(), `href="/app/theory"`) {
		t.Fatalf("запрос с сессией получил закэшированную анонимную страницу: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "Зарегистрироваться") {
		t.Fatalf("вошедшему показан призыв к регистрации: %s", rec.Body.String())
	}
}

func TestHandlerRobotsDisallowsApp(t *testing.T) {
	fixture := newFixture(&fakeRepo{}, &fakeContent{}, fakeRecipients{}, &fakeNotifier{})
	rec := perform(fixture.router, http.MethodGet, "/robots.txt", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("robots: %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Disallow: /app\n") {
		t.Fatalf("robots не запрещает /app: %s", body)
	}
	if !strings.Contains(body, "Sitemap: https://example.ru/sitemap.xml") {
		t.Fatalf("robots потерял ссылку на sitemap: %s", body)
	}
}
