package fipi

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/content"
)

type fakeCatalog struct {
	year      *content.ExamYear
	elements  map[string]*content.KesElement
	links     []content.KimTopic
	kims      map[uuid.UUID]*content.KimNumber
	topics    map[uuid.UUID]content.Topic
	listCalls int
}

func (c *fakeCatalog) GetTopic(_ context.Context, id uuid.UUID) (*content.Topic, error) {
	if c.topics != nil {
		if topic, ok := c.topics[id]; ok {
			return &topic, nil
		}
	}

	return &content.Topic{ID: id, NodeType: content.NodeTopic}, nil
}

func (c *fakeCatalog) GetExamYear(context.Context, uuid.UUID) (*content.ExamYear, error) {
	if c.year == nil {
		return nil, content.ErrNotFound
	}

	return c.year, nil
}

func (c *fakeCatalog) GetKesElementByYearCode(_ context.Context, _ uuid.UUID, code string) (*content.KesElement, error) {
	element, ok := c.elements[code]
	if !ok {
		return nil, content.ErrNotFound
	}

	return element, nil
}

func (c *fakeCatalog) ListKimTopicsByExamYear(context.Context, uuid.UUID) ([]content.KimTopic, error) {
	return c.links, nil
}

func (c *fakeCatalog) ListKimNumbers(_ context.Context, filter content.KimNumberFilter) ([]content.KimNumber, error) {
	c.listCalls++
	result := make([]content.KimNumber, 0, len(c.kims))
	for _, kim := range c.kims {
		if filter.ExamYearID != nil && kim.ExamYearID != *filter.ExamYearID {
			continue
		}
		result = append(result, *kim)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Number != result[j].Number {
			return result[i].Number < result[j].Number
		}
		return result[i].ID.String() < result[j].ID.String()
	})

	return result, nil
}

func (c *fakeCatalog) GetKimNumberByNumber(_ context.Context, _ uuid.UUID, number int) (*content.KimNumber, error) {
	for _, kim := range c.kims {
		if kim.Number == number {
			return kim, nil
		}
	}

	return nil, content.ErrNotFound
}

func TestMatcherMatch(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	otherTopicID := uuid.Must(uuid.NewV7())
	shortKimID := uuid.Must(uuid.NewV7())
	extendedKimID := uuid.Must(uuid.NewV7())
	otherShortKimID := uuid.Must(uuid.NewV7())
	elementID := uuid.Must(uuid.NewV7())

	newCatalog := func() *fakeCatalog {
		return &fakeCatalog{
			year: &content.ExamYear{ID: yearID, ExamID: examID},
			elements: map[string]*content.KesElement{
				"1.1": {ID: elementID, Code: "1.1", Title: "Тема 1", TopicID: &topicID},
				"1.2": {ID: uuid.Must(uuid.NewV7()), Code: "1.2", Title: "Тема 2", TopicID: &otherTopicID},
			},
			links: []content.KimTopic{
				{KimNumberID: shortKimID, TopicID: topicID},
				{KimNumberID: extendedKimID, TopicID: otherTopicID},
			},
			kims: map[uuid.UUID]*content.KimNumber{
				shortKimID:      {ID: shortKimID, ExamYearID: yearID, Number: 1, Part: 1, AnswerType: content.AnswerTypeShort, MaxPrimaryScore: 2},
				extendedKimID:   {ID: extendedKimID, ExamYearID: yearID, Number: 2, Part: 2, AnswerType: content.AnswerTypeExtended, MaxPrimaryScore: 3},
				otherShortKimID: {ID: otherShortKimID, ExamYearID: yearID, Number: 3, Part: 1, AnswerType: content.AnswerTypeShort, MaxPrimaryScore: 4},
			},
		}
	}
	catalogWithLinks := func(kimIDs ...uuid.UUID) *fakeCatalog {
		catalog := newCatalog()
		links := make([]content.KimTopic, 0, len(kimIDs))
		for _, kimID := range kimIDs {
			links = append(links, content.KimTopic{KimNumberID: kimID, TopicID: topicID})
		}
		catalog.links = links

		return catalog
	}

	tests := []struct {
		name       string
		catalog    *fakeCatalog
		kes        []string
		answerType string
		wantMatch  bool
		wantKimID  *uuid.UUID
		wantScore  float64
		wantReason []string
	}{
		{
			name:       "однозначное сопоставление",
			catalog:    newCatalog(),
			kes:        []string{"1.1"},
			answerType: "short",
			wantMatch:  true,
			wantKimID:  &shortKimID,
			wantScore:  2,
		},
		{
			name:       "несколько кодов одной темы",
			catalog:    newCatalog(),
			kes:        []string{"1.1", "1.1"},
			answerType: "short",
			wantMatch:  true,
			wantKimID:  &shortKimID,
			wantScore:  2,
		},
		{
			name:       "из нескольких КИМ выбирается совместимый краткий",
			catalog:    catalogWithLinks(shortKimID, extendedKimID),
			kes:        []string{"1.1"},
			answerType: "short",
			wantMatch:  true,
			wantKimID:  &shortKimID,
			wantScore:  2,
		},
		{
			name:       "из нескольких КИМ выбирается совместимый развёрнутый",
			catalog:    catalogWithLinks(shortKimID, extendedKimID),
			kes:        []string{"1.1"},
			answerType: "extended",
			wantMatch:  true,
			wantKimID:  &extendedKimID,
			wantScore:  3,
		},
		{
			name:       "тип выбора совместим с кратким КИМ",
			catalog:    catalogWithLinks(shortKimID, extendedKimID),
			kes:        []string{"1.1"},
			answerType: "choice",
			wantMatch:  true,
			wantKimID:  &shortKimID,
			wantScore:  2,
		},
		{
			name:       "пустой тип ответа совместим с кратким КИМ",
			catalog:    catalogWithLinks(shortKimID, extendedKimID),
			kes:        []string{"1.1"},
			answerType: "",
			wantMatch:  true,
			wantKimID:  &shortKimID,
			wantScore:  2,
		},
		{
			name:       "несколько совместимых КИМ",
			catalog:    catalogWithLinks(shortKimID, otherShortKimID),
			kes:        []string{"1.1"},
			answerType: "short",
			wantReason: []string{"несколько совместимых", "неоднозначный"},
		},
		{
			name:       "нет совместимого КИМ по типу ответа",
			catalog:    catalogWithLinks(shortKimID),
			kes:        []string{"1.1"},
			answerType: "extended",
			wantReason: []string{"нет совместимого", "extended", "short"},
		},
		{
			name:       "элементы с разными темами",
			catalog:    newCatalog(),
			kes:        []string{"1.1", "1.2"},
			answerType: "short",
			wantReason: []string{"нескольким элементам"},
		},
		{
			name:       "КЭС отсутствует в снимке",
			catalog:    newCatalog(),
			kes:        []string{"9.9"},
			answerType: "short",
			wantReason: []string{"отсутствует в кодификаторе года"},
		},
		{
			name:       "пустой снимок",
			catalog:    &fakeCatalog{year: &content.ExamYear{ID: yearID, ExamID: examID}},
			kes:        []string{"1.1"},
			answerType: "short",
			wantReason: []string{"отсутствует в кодификаторе года"},
		},
		{
			name: "элемент без темы",
			catalog: &fakeCatalog{
				year:     &content.ExamYear{ID: yearID, ExamID: examID},
				elements: map[string]*content.KesElement{"1.1": {ID: elementID, Code: "1.1", Title: "Тема 1"}},
			},
			kes:        []string{"1.1"},
			answerType: "short",
			wantReason: []string{"не привязан к теме"},
		},
		{
			name: "нет связи с номером КИМ",
			catalog: &fakeCatalog{
				year:     &content.ExamYear{ID: yearID, ExamID: examID},
				elements: map[string]*content.KesElement{"1.1": {ID: elementID, Code: "1.1", Title: "Тема 1", TopicID: &topicID}},
			},
			kes:        []string{"1.1"},
			answerType: "short",
			wantReason: []string{"не связана с номером КИМ"},
		},
		{
			name:       "нет кода КЭС",
			catalog:    newCatalog(),
			kes:        nil,
			answerType: "short",
			wantReason: []string{"не указан раздел кодификатора"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			matcher := NewMatcher(tt.catalog)
			result, err := matcher.Match(context.Background(), yearID, tt.kes, content.DifficultyEasy, tt.answerType)
			if err != nil {
				t.Fatalf("сопоставить: %v", err)
			}
			if result.Matched() != tt.wantMatch {
				t.Fatalf("matched = %v, ожидалось %v (причина %q)", result.Matched(), tt.wantMatch, result.Reason)
			}
			for _, part := range tt.wantReason {
				if !strings.Contains(result.Reason, part) {
					t.Fatalf("причина %q не содержит %q", result.Reason, part)
				}
			}
			if tt.wantMatch {
				if result.TopicID == nil || *result.TopicID != topicID {
					t.Fatalf("тема = %v", result.TopicID)
				}
				if tt.wantKimID != nil && (result.KimNumberID == nil || *result.KimNumberID != *tt.wantKimID) {
					t.Fatalf("номер КИМ = %v, ожидался %s", result.KimNumberID, *tt.wantKimID)
				}
				if result.KesElementID == nil || *result.KesElementID != elementID {
					t.Fatalf("элемент КЭС = %v", result.KesElementID)
				}
				if result.MaxPrimaryScore != tt.wantScore {
					t.Fatalf("максимальный балл = %v, ожидался %v", result.MaxPrimaryScore, tt.wantScore)
				}
				if result.Difficulty != content.DifficultyEasy {
					t.Fatalf("сложность = %s", result.Difficulty)
				}
			}
		})
	}

	t.Run("номера КИМ года загружаются одним запросом", func(t *testing.T) {
		catalog := catalogWithLinks(shortKimID, extendedKimID)
		if _, err := NewMatcher(catalog).Match(context.Background(), yearID, []string{"1.1"}, content.DifficultyEasy, "short"); err != nil {
			t.Fatalf("сопоставить: %v", err)
		}
		if catalog.listCalls != 1 {
			t.Fatalf("вызовов загрузки номеров КИМ = %d, ожидался 1", catalog.listCalls)
		}
	})
}

func TestMatcherMatchWithNumber(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	shortKimID := uuid.Must(uuid.NewV7())
	extendedKimID := uuid.Must(uuid.NewV7())
	elementID := uuid.Must(uuid.NewV7())

	catalog := &fakeCatalog{
		year: &content.ExamYear{ID: yearID, ExamID: examID},
		elements: map[string]*content.KesElement{
			"1.1": {ID: elementID, Code: "1.1", Title: "Тема 1", TopicID: &topicID},
		},
		kims: map[uuid.UUID]*content.KimNumber{
			shortKimID:    {ID: shortKimID, ExamYearID: yearID, Number: 1, Part: 1, AnswerType: content.AnswerTypeShort, MaxPrimaryScore: 1},
			extendedKimID: {ID: extendedKimID, ExamYearID: yearID, Number: 2, Part: 2, AnswerType: content.AnswerTypeExtended, MaxPrimaryScore: 2},
		},
	}

	tests := []struct {
		name       string
		number     int
		answerType string
		wantMatch  bool
		wantKimID  *uuid.UUID
		wantReason []string
	}{
		{
			name:       "совместимый краткий номер",
			number:     1,
			answerType: "short",
			wantMatch:  true,
			wantKimID:  &shortKimID,
		},
		{
			name:       "совместимый развёрнутый номер",
			number:     2,
			answerType: "extended",
			wantMatch:  true,
			wantKimID:  &extendedKimID,
		},
		{
			name:       "развёрнутое задание на коротком номере",
			number:     1,
			answerType: "extended",
			wantReason: []string{"несовместим", "№1", "short", "extended"},
		},
		{
			name:       "короткое задание на развёрнутом номере",
			number:     2,
			answerType: "short",
			wantReason: []string{"несовместим", "№2", "extended", "short"},
		},
		{
			name:       "номер не найден",
			number:     9,
			answerType: "short",
			wantReason: []string{"не найдено"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := NewMatcher(catalog).MatchWithNumber(context.Background(), yearID, []string{"1.1"}, content.DifficultyEasy, tt.number, tt.answerType)
			if err != nil {
				t.Fatalf("сопоставить: %v", err)
			}
			if result.Matched() != tt.wantMatch {
				t.Fatalf("matched = %v, ожидалось %v (причина %q)", result.Matched(), tt.wantMatch, result.Reason)
			}
			for _, part := range tt.wantReason {
				if !strings.Contains(result.Reason, part) {
					t.Fatalf("причина %q не содержит %q", result.Reason, part)
				}
			}
			if tt.wantMatch {
				if result.KimNumberID == nil || *result.KimNumberID != *tt.wantKimID {
					t.Fatalf("номер КИМ = %v, ожидался %s", result.KimNumberID, *tt.wantKimID)
				}
				if result.TopicID == nil || *result.TopicID != topicID {
					t.Fatalf("тема = %v", result.TopicID)
				}
			}
		})
	}
}

func TestMatcherSubtopicAndLargeTopic(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	largeTopicID := uuid.Must(uuid.NewV7())
	subtopicID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())

	newCatalog := func(topicID uuid.UUID) *fakeCatalog {
		return &fakeCatalog{
			year: &content.ExamYear{ID: yearID, ExamID: examID},
			elements: map[string]*content.KesElement{
				"1.1": {ID: uuid.Must(uuid.NewV7()), Code: "1.1", Title: "Элемент", TopicID: &topicID},
			},
			links: []content.KimTopic{{KimNumberID: kimID, TopicID: topicID}},
			kims:  map[uuid.UUID]*content.KimNumber{kimID: {ID: kimID, ExamYearID: yearID, Number: 1, AnswerType: content.AnswerTypeShort, MaxPrimaryScore: 1}},
		}
	}

	for _, tt := range []struct {
		name    string
		topicID uuid.UUID
	}{
		{name: "элемент КЭС на подтеме", topicID: subtopicID},
		{name: "элемент КЭС на крупной теме с подтемами", topicID: largeTopicID},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result, err := NewMatcher(newCatalog(tt.topicID)).Match(context.Background(), yearID, []string{"1.1"}, content.DifficultyEasy, "short")
			if err != nil {
				t.Fatalf("сопоставить: %v", err)
			}
			if !result.Matched() || result.TopicID == nil || *result.TopicID != tt.topicID {
				t.Fatalf("результат = %+v, ожидалось сопоставление с темой %s", result, tt.topicID)
			}
		})
	}

	t.Run("элемент КЭС привязан к разделу", func(t *testing.T) {
		catalog := newCatalog(largeTopicID)
		catalog.topics = map[uuid.UUID]content.Topic{
			largeTopicID: {ID: largeTopicID, NodeType: content.NodeSection},
		}
		result, err := NewMatcher(catalog).Match(context.Background(), yearID, []string{"1.1"}, content.DifficultyEasy, "short")
		if err != nil {
			t.Fatalf("сопоставить: %v", err)
		}
		if result.Matched() || !strings.Contains(result.Reason, "разделу") {
			t.Fatalf("результат = %+v, ожидался отказ сопоставления с разделом", result)
		}
	})
}

func TestMatcherMissingExamYear(t *testing.T) {
	matcher := NewMatcher(&fakeCatalog{})
	_, err := matcher.Match(context.Background(), uuid.Must(uuid.NewV7()), []string{"1.1"}, content.DifficultyEasy, "short")
	if !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("ожидалась ошибка отсутствия учебного года, получено %v", err)
	}
}
