package fipi

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/content"
)

type fakeCatalog struct {
	year     *content.ExamYear
	elements map[string]*content.KesElement
	links    []content.KimTopic
	kims     map[uuid.UUID]*content.KimNumber
	topics   map[uuid.UUID]content.Topic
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

func (c *fakeCatalog) GetKimNumber(_ context.Context, id uuid.UUID) (*content.KimNumber, error) {
	kim, ok := c.kims[id]
	if !ok {
		return nil, content.ErrNotFound
	}

	return kim, nil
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
	kimID := uuid.Must(uuid.NewV7())
	otherKimID := uuid.Must(uuid.NewV7())
	elementID := uuid.Must(uuid.NewV7())

	newCatalog := func() *fakeCatalog {
		return &fakeCatalog{
			year: &content.ExamYear{ID: yearID, ExamID: examID},
			elements: map[string]*content.KesElement{
				"1.1": {ID: elementID, Code: "1.1", Title: "Тема 1", TopicID: &topicID},
				"1.2": {ID: uuid.Must(uuid.NewV7()), Code: "1.2", Title: "Тема 2", TopicID: &otherTopicID},
			},
			links: []content.KimTopic{
				{KimNumberID: kimID, TopicID: topicID},
				{KimNumberID: otherKimID, TopicID: otherTopicID},
			},
			kims: map[uuid.UUID]*content.KimNumber{
				kimID:      {ID: kimID, ExamYearID: yearID, Number: 1, Part: 1, MaxPrimaryScore: 2},
				otherKimID: {ID: otherKimID, ExamYearID: yearID, Number: 2, Part: 2, MaxPrimaryScore: 3},
			},
		}
	}

	tests := []struct {
		name       string
		catalog    *fakeCatalog
		kes        []string
		wantMatch  bool
		wantReason string
	}{
		{
			name:      "однозначное сопоставление",
			catalog:   newCatalog(),
			kes:       []string{"1.1"},
			wantMatch: true,
		},
		{
			name:      "несколько кодов одной темы",
			catalog:   newCatalog(),
			kes:       []string{"1.1", "1.1"},
			wantMatch: true,
		},
		{
			name:       "элементы с разными темами",
			catalog:    newCatalog(),
			kes:        []string{"1.1", "1.2"},
			wantReason: "нескольким элементам",
		},
		{
			name:       "КЭС отсутствует в снимке",
			catalog:    newCatalog(),
			kes:        []string{"9.9"},
			wantReason: "отсутствует в кодификаторе года",
		},
		{
			name:       "пустой снимок",
			catalog:    &fakeCatalog{year: &content.ExamYear{ID: yearID, ExamID: examID}},
			kes:        []string{"1.1"},
			wantReason: "отсутствует в кодификаторе года",
		},
		{
			name: "элемент без темы",
			catalog: &fakeCatalog{
				year:     &content.ExamYear{ID: yearID, ExamID: examID},
				elements: map[string]*content.KesElement{"1.1": {ID: elementID, Code: "1.1", Title: "Тема 1"}},
			},
			kes:        []string{"1.1"},
			wantReason: "не привязан к теме",
		},
		{
			name: "нет связи с номером КИМ",
			catalog: &fakeCatalog{
				year:     &content.ExamYear{ID: yearID, ExamID: examID},
				elements: map[string]*content.KesElement{"1.1": {ID: elementID, Code: "1.1", Title: "Тема 1", TopicID: &topicID}},
			},
			kes:        []string{"1.1"},
			wantReason: "не связана с номером КИМ",
		},
		{
			name: "несколько номеров КИМ",
			catalog: &fakeCatalog{
				year:     &content.ExamYear{ID: yearID, ExamID: examID},
				elements: map[string]*content.KesElement{"1.1": {ID: elementID, Code: "1.1", Title: "Тема 1", TopicID: &topicID}},
				links: []content.KimTopic{
					{KimNumberID: kimID, TopicID: topicID},
					{KimNumberID: otherKimID, TopicID: topicID},
				},
				kims: map[uuid.UUID]*content.KimNumber{kimID: {}, otherKimID: {}},
			},
			kes:        []string{"1.1"},
			wantReason: "несколькими номерами КИМ",
		},
		{
			name:       "нет кода КЭС",
			catalog:    newCatalog(),
			kes:        nil,
			wantReason: "не указан раздел кодификатора",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			matcher := NewMatcher(tt.catalog)
			result, err := matcher.Match(context.Background(), yearID, tt.kes, content.DifficultyEasy)
			if err != nil {
				t.Fatalf("сопоставить: %v", err)
			}
			if result.Matched() != tt.wantMatch {
				t.Fatalf("matched = %v, ожидалось %v (причина %q)", result.Matched(), tt.wantMatch, result.Reason)
			}
			if tt.wantReason != "" && !strings.Contains(result.Reason, tt.wantReason) {
				t.Fatalf("причина %q не содержит %q", result.Reason, tt.wantReason)
			}
			if tt.wantMatch {
				if result.TopicID == nil || *result.TopicID != topicID {
					t.Fatalf("тема = %v", result.TopicID)
				}
				if result.KimNumberID == nil || *result.KimNumberID != kimID {
					t.Fatalf("номер КИМ = %v", result.KimNumberID)
				}
				if result.KesElementID == nil || *result.KesElementID != elementID {
					t.Fatalf("элемент КЭС = %v", result.KesElementID)
				}
				if result.MaxPrimaryScore != 2 {
					t.Fatalf("максимальный балл = %v, ожидался 2", result.MaxPrimaryScore)
				}
				if result.Difficulty != content.DifficultyEasy {
					t.Fatalf("сложность = %s", result.Difficulty)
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
			kims:  map[uuid.UUID]*content.KimNumber{kimID: {ID: kimID, ExamYearID: yearID, Number: 1, MaxPrimaryScore: 1}},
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
			result, err := NewMatcher(newCatalog(tt.topicID)).Match(context.Background(), yearID, []string{"1.1"}, content.DifficultyEasy)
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
		result, err := NewMatcher(catalog).Match(context.Background(), yearID, []string{"1.1"}, content.DifficultyEasy)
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
	_, err := matcher.Match(context.Background(), uuid.Must(uuid.NewV7()), []string{"1.1"}, content.DifficultyEasy)
	if !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("ожидалась ошибка отсутствия учебного года, получено %v", err)
	}
}
