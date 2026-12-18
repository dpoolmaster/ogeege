package publicsite

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
)

func theoryFixture() (content.Exam, content.ExamYear, content.Topic, content.PublishedTheory) {
	exam := content.Exam{
		ID: uuid.Must(uuid.NewV7()), Code: "oge_math", Title: "ОГЭ математика",
		Subject: "math", Status: content.StatusPublished, UpdatedAt: time.Now(),
	}
	year := content.ExamYear{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027, Status: content.StatusPublished,
	}
	topic := content.Topic{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: "fractions", Title: "Дроби",
		NodeType: content.NodeTopic,
	}
	published := content.PublishedTheory{
		Topic: topic,
		Theory: content.Theory{
			ID: uuid.Must(uuid.NewV7()), TopicID: topic.ID, Version: 1, Status: content.StatusPublished,
			ContentMD: "## Формула\n\nТекст с формулой $x^2$.\n\n![График](/drawings/chart.svg)\n\n<script>alert(1)</script>",
		},
		Ancestors: []content.TheoryAncestor{{ID: uuid.Must(uuid.NewV7()), Title: "Алгебра", NodeType: content.NodeSection}},
	}

	return exam, year, topic, published
}

func TestTheoryCatalog(t *testing.T) {
	exam, year, topic, _ := theoryFixture()
	sectionID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	otherTopicID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name           string
		exam           *content.Exam
		exams          []content.Exam
		year           *content.ExamYear
		groups         []content.TheoryCatalogGroup
		examCode       string
		wantErr        bool
		wantEmpty      bool
		wantYearID     uuid.UUID
		wantGroups     int
		wantNoIndex    bool
		wantExamOption int
	}{
		{
			name: "опубликованный трек с группами по КИМ и без КИМ",
			exam: &exam, exams: []content.Exam{exam}, year: &year,
			groups: []content.TheoryCatalogGroup{
				{
					KimNumberID: &kimID, KimNumber: 3,
					Entries: []content.TheoryCatalogEntry{{
						TopicID: topic.ID, TopicCode: topic.Code, TopicTitle: topic.Title,
						Ancestors: []content.TheoryAncestor{{ID: sectionID, Title: "Алгебра", NodeType: content.NodeSection}},
					}},
				},
				{
					Entries: []content.TheoryCatalogEntry{{
						TopicID: otherTopicID, TopicCode: "other", TopicTitle: "Без КИМ",
					}},
				},
			},
			examCode:       "oge_math",
			wantYearID:     year.ID,
			wantGroups:     2,
			wantExamOption: 1,
		},
		{
			name: "пустой каталог получает noindex",
			exam: &exam, exams: []content.Exam{exam}, year: &year,
			examCode:       "oge_math",
			wantYearID:     year.ID,
			wantEmpty:      true,
			wantNoIndex:    true,
			wantExamOption: 1,
		},
		{
			name: "без опубликованного года темы без КИМ",
			exam: &exam, exams: []content.Exam{exam}, year: nil,
			groups:         []content.TheoryCatalogGroup{{Entries: []content.TheoryCatalogEntry{{TopicID: topic.ID, TopicCode: topic.Code, TopicTitle: topic.Title}}}},
			examCode:       "oge_math",
			wantYearID:     uuid.Nil,
			wantGroups:     1,
			wantExamOption: 1,
		},
		{
			name: "неопубликованный трек",
			exam: &content.Exam{
				ID: uuid.Must(uuid.NewV7()), Code: "draft_track", Title: "Черновик",
				Status: content.StatusDraft,
			},
			examCode: "draft_track",
			wantErr:  true,
		},
		{
			name:     "неизвестный трек",
			examCode: "unknown",
			wantErr:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider := &fakeContent{
				exam:         tt.exam,
				exams:        tt.exams,
				year:         tt.year,
				theoryGroups: tt.groups,
				examsByCode:  map[string]*content.Exam{},
				theoryTopics: nil,
			}
			if tt.exam != nil {
				provider.examsByCode[tt.exam.Code] = tt.exam
			}
			service := newTestService(&fakeRepo{}, provider, fakeRecipients{}, &fakeNotifier{})

			page, err := service.TheoryCatalog(context.Background(), tt.examCode)
			if tt.wantErr {
				if !errors.Is(err, ErrNotFound) {
					t.Fatalf("ошибка = %v, ожидалась ErrNotFound", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if page.Empty != tt.wantEmpty {
				t.Fatalf("Empty = %v, ожидалось %v", page.Empty, tt.wantEmpty)
			}
			if page.SEO.NoIndex != tt.wantNoIndex {
				t.Fatalf("NoIndex = %v, ожидалось %v", page.SEO.NoIndex, tt.wantNoIndex)
			}
			if provider.lastTheoryYear != tt.wantYearID {
				t.Fatalf("учебный год = %s, ожидался %s", provider.lastTheoryYear, tt.wantYearID)
			}
			if len(page.Groups) != tt.wantGroups {
				t.Fatalf("групп = %d, ожидалось %d: %+v", len(page.Groups), tt.wantGroups, page.Groups)
			}
			if len(page.Exams) != tt.wantExamOption {
				t.Fatalf("треков в переключателе = %d, ожидалось %d", len(page.Exams), tt.wantExamOption)
			}
			if !strings.Contains(page.SEO.Title, exam.Title) && tt.exam != nil {
				t.Fatalf("заголовок каталога %q не содержит название трека", page.SEO.Title)
			}
			if page.SEO.Canonical != "/theory/"+tt.examCode {
				t.Fatalf("канонический адрес = %q", page.SEO.Canonical)
			}
			if tt.wantGroups == 2 {
				if page.Groups[0].Title != "Номер КИМ 3" || page.Groups[1].Title != "Другие темы" {
					t.Fatalf("группы = %+v", page.Groups)
				}
				item := page.Groups[0].Items[0]
				if item.TopicID != topic.ID || item.TopicCode != topic.Code || item.Title != topic.Title {
					t.Fatalf("элемент каталога = %+v", item)
				}
				if len(item.Hierarchy) != 1 || item.Hierarchy[0] != "Алгебра" {
					t.Fatalf("иерархия = %+v", item.Hierarchy)
				}
			}
			if tt.wantEmpty && page.BankHref != "/bank?exam=oge_math" {
				t.Fatalf("ссылка на банк = %q", page.BankHref)
			}
		})
	}
}

func TestTheoryReader(t *testing.T) {
	exam, year, topic, published := theoryFixture()
	otherTopic := content.Topic{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: "equations", Title: "Уравнения"}
	nextTopic := content.Topic{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: "tasks", Title: "Задачи"}

	groups := []content.TheoryCatalogGroup{{
		KimNumberID: nil,
		Entries: []content.TheoryCatalogEntry{
			{TopicID: topic.ID, TopicCode: topic.Code, TopicTitle: topic.Title},
			{TopicID: otherTopic.ID, TopicCode: otherTopic.Code, TopicTitle: otherTopic.Title},
			{TopicID: nextTopic.ID, TopicCode: nextTopic.Code, TopicTitle: nextTopic.Title},
		},
	}}

	tests := []struct {
		name            string
		examCode        string
		topicCode       string
		material        *content.PublishedTheory
		wantErr         bool
		wantDescription string
		wantPrev        string
		wantNext        string
	}{
		{
			name: "опубликованная теория", examCode: exam.Code, topicCode: topic.Code, material: &published,
			wantDescription: "Текст с формулой",
			wantPrev:        "",
			wantNext:        otherTopic.Code,
		},
		{
			name: "соседние темы с двух сторон", examCode: exam.Code, topicCode: otherTopic.Code,
			material: &content.PublishedTheory{
				Topic:     otherTopic,
				Theory:    content.Theory{ID: uuid.Must(uuid.NewV7()), TopicID: otherTopic.ID, Status: content.StatusPublished, ContentMD: "## Формула\n\nТекст."},
				Ancestors: published.Ancestors,
			},
			wantPrev: topic.Code,
			wantNext: nextTopic.Code,
		},
		{
			name: "описание берётся из темы", examCode: exam.Code, topicCode: topic.Code,
			material: &content.PublishedTheory{
				Topic: func() content.Topic {
					item := topic
					item.Description = "Краткое описание темы"
					return item
				}(),
				Theory:    published.Theory,
				Ancestors: published.Ancestors,
			},
			wantDescription: "Краткое описание темы",
			wantNext:        otherTopic.Code,
		},
		{
			name: "черновик недоступен", examCode: exam.Code, topicCode: topic.Code,
			material: &content.PublishedTheory{
				Topic: topic,
				Theory: content.Theory{
					ID: uuid.Must(uuid.NewV7()), TopicID: topic.ID, Status: content.StatusDraft, ContentMD: "## Черновик",
				},
			},
			wantErr: true,
		},
		{
			name: "архив недоступен", examCode: exam.Code, topicCode: topic.Code,
			material: &content.PublishedTheory{
				Topic: topic,
				Theory: content.Theory{
					ID: uuid.Must(uuid.NewV7()), TopicID: topic.ID, Status: content.StatusArchived, ContentMD: "## Архив",
				},
			},
			wantErr: true,
		},
		{
			name: "тема другого трека недоступна", examCode: exam.Code, topicCode: "foreign",
			material: &content.PublishedTheory{
				Topic:  content.Topic{ID: uuid.Must(uuid.NewV7()), ExamID: uuid.Must(uuid.NewV7()), Code: "foreign", Title: "Чужая"},
				Theory: content.Theory{ID: uuid.Must(uuid.NewV7()), Status: content.StatusPublished, ContentMD: "## Чужая"},
			},
			wantErr: true,
		},
		{
			name: "неизвестный код темы", examCode: exam.Code, topicCode: "unknown", material: &published,
			wantErr: true,
		},
		{
			name: "неизвестный трек", examCode: "unknown", topicCode: topic.Code, material: &published,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider := &fakeContent{
				exam:           &exam,
				exams:          []content.Exam{exam},
				examsByCode:    map[string]*content.Exam{exam.Code: &exam},
				year:           &year,
				theoryGroups:   groups,
				theoryMaterial: tt.material,
			}
			repo := &fakeRepo{}
			service := newTestService(repo, provider, fakeRecipients{}, &fakeNotifier{})

			page, err := service.TheoryReader(context.Background(), tt.examCode, tt.topicCode)
			if tt.wantErr {
				if !errors.Is(err, ErrNotFound) {
					t.Fatalf("ошибка = %v, ожидалась ErrNotFound", err)
				}
				if page != nil {
					t.Fatalf("страница не должна возвращаться: %+v", page)
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}

			canonical := "/theory/" + exam.Code + "/" + tt.material.Topic.Code
			if page.SEO.Canonical != canonical {
				t.Fatalf("канонический адрес = %q, ожидался %q", page.SEO.Canonical, canonical)
			}
			if !strings.Contains(page.SEO.Title, tt.material.Topic.Title) || !strings.Contains(page.SEO.Title, exam.Title) {
				t.Fatalf("заголовок SEO = %q", page.SEO.Title)
			}
			if !strings.Contains(page.SEO.Description, tt.wantDescription) {
				t.Fatalf("описание SEO = %q, ожидалось вхождение %q", page.SEO.Description, tt.wantDescription)
			}
			if !strings.Contains(page.ContentHTML, `id="formula"`) {
				t.Fatalf("Markdown не отрендерен с id заголовка: %s", page.ContentHTML)
			}
			if strings.Contains(page.ContentHTML, "<script>") {
				t.Fatalf("небезопасный HTML не удалён: %s", page.ContentHTML)
			}
			if len(page.TOC) == 0 || page.TOC[0].Title != "Формула" {
				t.Fatalf("оглавление = %+v", page.TOC)
			}
			if len(page.Breadcrumbs) < 4 {
				t.Fatalf("хлебные крошки неполные: %+v", page.Breadcrumbs)
			}
			lastCrumb := page.Breadcrumbs[len(page.Breadcrumbs)-1]
			if lastCrumb.Title != tt.material.Topic.Title || lastCrumb.Path != canonical {
				t.Fatalf("последняя крошка = %+v", lastCrumb)
			}
			foundAncestor := false
			for _, crumb := range page.Breadcrumbs {
				if crumb.Title == "Алгебра" {
					foundAncestor = true
				}
			}
			if !foundAncestor {
				t.Fatalf("нет предка в крошках: %+v", page.Breadcrumbs)
			}
			if page.PracticeHref != "/bank?exam="+exam.Code+"&topic="+tt.material.Topic.ID.String() {
				t.Fatalf("ссылка на практику = %q", page.PracticeHref)
			}
			if tt.wantPrev == "" {
				if page.Prev != nil {
					t.Fatalf("предыдущая тема не должна быть: %+v", page.Prev)
				}
			} else if page.Prev == nil || page.Prev.TopicCode != tt.wantPrev || page.Prev.Href != "/theory/"+exam.Code+"/"+tt.wantPrev {
				t.Fatalf("предыдущая тема = %+v", page.Prev)
			}
			if tt.wantNext == "" {
				if page.Next != nil {
					t.Fatalf("следующая тема не должна быть: %+v", page.Next)
				}
			} else if page.Next == nil || page.Next.TopicCode != tt.wantNext || page.Next.Href != "/theory/"+exam.Code+"/"+tt.wantNext {
				t.Fatalf("следующая тема = %+v", page.Next)
			}
		})
	}
}

func TestTheoryReaderAppliesSEOPageButKeepsPublicCanonical(t *testing.T) {
	exam, year, topic, published := theoryFixture()
	path := "/theory/" + exam.Code + "/" + topic.Code
	provider := &fakeContent{
		exam:           &exam,
		year:           &year,
		theoryGroups:   []content.TheoryCatalogGroup{{Entries: []content.TheoryCatalogEntry{{TopicID: topic.ID, TopicCode: topic.Code, TopicTitle: topic.Title}}}},
		theoryMaterial: &published,
	}
	repo := &fakeRepo{seo: map[string]*SEOPage{path: {
		ID: uuid.Must(uuid.NewV7()), Path: path, Title: "Ручной заголовок", Description: "Ручное описание",
		CanonicalPath: "/other",
	}}}
	service := newTestService(repo, provider, fakeRecipients{}, &fakeNotifier{})

	page, err := service.TheoryReader(context.Background(), exam.Code, topic.Code)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if page.SEO.Title != "Ручной заголовок" || page.SEO.Description != "Ручное описание" {
		t.Fatalf("SEO-страница не применена: %+v", page.SEO)
	}
	if page.SEO.Canonical != path {
		t.Fatalf("канонический адрес = %q, ожидался публичный %q", page.SEO.Canonical, path)
	}
}

func TestSitemapIncludesPublishedTheory(t *testing.T) {
	exam := content.Exam{
		ID: uuid.Must(uuid.NewV7()), Code: "oge_math", Title: "ОГЭ математика",
		Status: content.StatusPublished, UpdatedAt: time.Now(),
	}
	emptyExam := content.Exam{
		ID: uuid.Must(uuid.NewV7()), Code: "ege_math_base", Title: "ЕГЭ база",
		Status: content.StatusPublished, UpdatedAt: time.Now(),
	}
	firstUpdated := time.Date(2026, time.November, 10, 9, 0, 0, 0, time.UTC)
	secondUpdated := time.Date(2026, time.November, 20, 9, 0, 0, 0, time.UTC)
	provider := &fakeContent{
		exams: []content.Exam{exam, emptyExam},
		examsByCode: map[string]*content.Exam{
			exam.Code: &exam, emptyExam.Code: &emptyExam,
		},
		theoryByExam: map[uuid.UUID][]content.TheoryCatalogGroup{
			exam.ID: {{
				Entries: []content.TheoryCatalogEntry{
					{TopicID: uuid.Must(uuid.NewV7()), TopicCode: "fractions", TopicTitle: "Дроби", UpdatedAt: firstUpdated},
					{TopicID: uuid.Must(uuid.NewV7()), TopicCode: "equations", TopicTitle: "Уравнения", UpdatedAt: secondUpdated},
				},
			}},
			emptyExam.ID: nil,
		},
	}
	service := newTestService(&fakeRepo{}, provider, fakeRecipients{}, &fakeNotifier{})

	entries, err := service.Sitemap(context.Background())
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	byLoc := make(map[string]SitemapEntry)
	for _, entry := range entries {
		byLoc[entry.Loc] = entry
	}
	catalog, ok := byLoc["/theory/oge_math"]
	if !ok {
		t.Fatalf("в sitemap нет каталога теории: %+v", entries)
	}
	if !catalog.LastMod.Equal(secondUpdated) {
		t.Fatalf("lastmod каталога = %v, ожидался %v", catalog.LastMod, secondUpdated)
	}
	first, ok := byLoc["/theory/oge_math/fractions"]
	if !ok || !first.LastMod.Equal(firstUpdated) {
		t.Fatalf("страница theory/fractions: %+v, %v", first, ok)
	}
	second, ok := byLoc["/theory/oge_math/equations"]
	if !ok || !second.LastMod.Equal(secondUpdated) {
		t.Fatalf("страница theory/equations: %+v, %v", second, ok)
	}
	if _, ok := byLoc["/theory/ege_math_base"]; ok {
		t.Fatal("пустой каталог попал в sitemap")
	}
	if _, ok := byLoc["/theory/oge_math/draft"]; ok {
		t.Fatal("черновик попал в sitemap")
	}
}

func TestLandingShowsTheoryLinkOnlyWithPublishedTheory(t *testing.T) {
	exam := content.Exam{ID: uuid.Must(uuid.NewV7()), Code: "oge_math", Title: "ОГЭ математика", Status: content.StatusPublished}
	topicID := uuid.Must(uuid.NewV7())

	withTheory := &fakeContent{exam: &exam, theoryTopics: map[uuid.UUID]bool{topicID: true}}
	service := newTestService(&fakeRepo{}, withTheory, fakeRecipients{}, &fakeNotifier{})
	page, err := service.Landing(context.Background(), exam.Code)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if !page.HasPublishedTheory || page.TheoryCatalogPath != "/theory/oge_math" {
		t.Fatalf("ссылка на теорию = %v, %q", page.HasPublishedTheory, page.TheoryCatalogPath)
	}

	withoutTheory := &fakeContent{exam: &exam}
	service = newTestService(&fakeRepo{}, withoutTheory, fakeRecipients{}, &fakeNotifier{})
	page, err = service.Landing(context.Background(), exam.Code)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if page.HasPublishedTheory || page.TheoryCatalogPath != "" {
		t.Fatalf("ссылка на теорию не должна показываться: %v, %q", page.HasPublishedTheory, page.TheoryCatalogPath)
	}
}
