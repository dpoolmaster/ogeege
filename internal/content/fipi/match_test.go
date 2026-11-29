package fipi

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"oge-ege/internal/content"
)

type fakeCatalog struct {
	year   *content.ExamYear
	topics []content.Topic
	links  []content.KimTopic
	kims   map[uuid.UUID]*content.KimNumber
}

func (c *fakeCatalog) GetExamYear(context.Context, uuid.UUID) (*content.ExamYear, error) {
	return c.year, nil
}

func (c *fakeCatalog) ListTopics(_ context.Context, filter content.TopicFilter) ([]content.Topic, error) {
	var result []content.Topic
	for _, topic := range c.topics {
		if filter.Cursor != uuid.Nil && topic.ID.String() <= filter.Cursor.String() {
			continue
		}
		result = append(result, topic)
	}

	return result, nil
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

func TestMatcherMatch(t *testing.T) {
	examID := uuid.Must(uuid.NewV7())
	yearID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	otherTopicID := uuid.Must(uuid.NewV7())
	otherKimID := uuid.Must(uuid.NewV7())

	newCatalog := func() *fakeCatalog {
		return &fakeCatalog{
			year: &content.ExamYear{ID: yearID, ExamID: examID},
			topics: []content.Topic{
				{ID: topicID, ExamID: examID, Code: "1.1", Title: "Тема 1"},
				{ID: otherTopicID, ExamID: examID, Code: "1.2", Title: "Тема 2"},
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
			name:       "несколько тем",
			catalog:    newCatalog(),
			kes:        []string{"1.1", "1.2"},
			wantReason: "нескольким темам",
		},
		{
			name:       "ни одной темы",
			catalog:    newCatalog(),
			kes:        []string{"9.9"},
			wantReason: "нет темы",
		},
		{
			name:       "нет тем в треке",
			catalog:    &fakeCatalog{year: &content.ExamYear{ID: yearID, ExamID: examID}},
			kes:        []string{"1.1"},
			wantReason: "не заполнены темы",
		},
		{
			name: "нет связи с номером КИМ",
			catalog: &fakeCatalog{
				year:   &content.ExamYear{ID: yearID, ExamID: examID},
				topics: []content.Topic{{ID: topicID, ExamID: examID, Code: "1.1", Title: "Тема 1"}},
			},
			kes:        []string{"1.1"},
			wantReason: "не связана с номером КИМ",
		},
		{
			name: "несколько номеров КИМ",
			catalog: &fakeCatalog{
				year:   &content.ExamYear{ID: yearID, ExamID: examID},
				topics: []content.Topic{{ID: topicID, ExamID: examID, Code: "1.1", Title: "Тема 1"}},
				links: []content.KimTopic{
					{KimNumberID: kimID, TopicID: topicID},
					{KimNumberID: otherKimID, TopicID: topicID},
				},
				kims: map[uuid.UUID]*content.KimNumber{kimID: {}, otherKimID: {}},
			},
			kes:        []string{"1.1"},
			wantReason: "несколькими номерами КИМ",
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
