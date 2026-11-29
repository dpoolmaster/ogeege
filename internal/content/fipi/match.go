package fipi

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"

	"oge-ege/internal/content"
)

// Catalog описывает справочники трека, нужные для сопоставления.
type Catalog interface {
	GetExamYear(ctx context.Context, id uuid.UUID) (*content.ExamYear, error)
	ListTopics(ctx context.Context, filter content.TopicFilter) ([]content.Topic, error)
	ListKimTopicsByExamYear(ctx context.Context, examYearID uuid.UUID) ([]content.KimTopic, error)
	GetKimNumber(ctx context.Context, id uuid.UUID) (*content.KimNumber, error)
}

// MatchResult — результат сопоставления задания с треком.
type MatchResult struct {
	TopicID         *uuid.UUID
	KimNumberID     *uuid.UUID
	Difficulty      content.Difficulty
	MaxPrimaryScore float64
	Reason          string
}

// Matched сообщает, найдено ли однозначное соответствие.
func (r MatchResult) Matched() bool {
	return r.TopicID != nil && r.KimNumberID != nil
}

// Matcher сопоставляет КЭС с темой и номером КИМ по данным учебного года.
type Matcher struct {
	catalog Catalog
}

// NewMatcher создаёт сопоставитель.
func NewMatcher(catalog Catalog) *Matcher {
	return &Matcher{catalog: catalog}
}

// Match находит единственную тему и номер КИМ для набора КЭС.
func (m *Matcher) Match(ctx context.Context, examYearID uuid.UUID, kesCodes []string, difficultyHint content.Difficulty) (MatchResult, error) {
	year, err := m.catalog.GetExamYear(ctx, examYearID)
	if err != nil {
		return MatchResult{}, fmt.Errorf("прочитать учебный год: %w", err)
	}
	if len(kesCodes) == 0 {
		return MatchResult{Reason: "у задания не указан раздел кодификатора"}, nil
	}

	topics, err := m.listAllTopics(ctx, year.ExamID)
	if err != nil {
		return MatchResult{}, err
	}
	if len(topics) == 0 {
		return MatchResult{Reason: "в треке не заполнены темы"}, nil
	}

	matched := matchTopics(topics, kesCodes)
	if len(matched) == 0 {
		return MatchResult{Reason: fmt.Sprintf("нет темы для КЭС %s", strings.Join(kesCodes, ", "))}, nil
	}
	if len(matched) > 1 {
		return MatchResult{Reason: fmt.Sprintf("КЭС %s соответствует нескольким темам", strings.Join(kesCodes, ", "))}, nil
	}
	topic := matched[0]

	links, err := m.catalog.ListKimTopicsByExamYear(ctx, examYearID)
	if err != nil {
		return MatchResult{}, fmt.Errorf("прочитать связи тем и номеров КИМ: %w", err)
	}
	kimIDs := make([]uuid.UUID, 0, len(links))
	seen := make(map[uuid.UUID]struct{})
	for _, link := range links {
		if link.TopicID != topic.ID {
			continue
		}
		if _, ok := seen[link.KimNumberID]; ok {
			continue
		}
		seen[link.KimNumberID] = struct{}{}
		kimIDs = append(kimIDs, link.KimNumberID)
	}
	sort.Slice(kimIDs, func(i, j int) bool {
		return kimIDs[i].String() < kimIDs[j].String()
	})

	if len(kimIDs) == 0 {
		return MatchResult{Reason: fmt.Sprintf("тема %q не связана с номером КИМ", topic.Title)}, nil
	}
	if len(kimIDs) > 1 {
		return MatchResult{Reason: fmt.Sprintf("тема %q связана с несколькими номерами КИМ", topic.Title)}, nil
	}

	kim, err := m.catalog.GetKimNumber(ctx, kimIDs[0])
	if err != nil {
		return MatchResult{}, fmt.Errorf("прочитать номер КИМ: %w", err)
	}

	topicID := topic.ID
	kimID := kim.ID
	difficulty := difficultyHint
	if !difficulty.Valid() {
		difficulty = content.DifficultyMedium
	}

	return MatchResult{
		TopicID:         &topicID,
		KimNumberID:     &kimID,
		Difficulty:      difficulty,
		MaxPrimaryScore: float64(kim.MaxPrimaryScore),
	}, nil
}

func (m *Matcher) listAllTopics(ctx context.Context, examID uuid.UUID) ([]content.Topic, error) {
	var (
		result []content.Topic
		cursor uuid.UUID
	)
	for {
		page, err := m.catalog.ListTopics(ctx, content.TopicFilter{ExamID: &examID, Cursor: cursor, Limit: 200})
		if err != nil {
			return nil, fmt.Errorf("прочитать темы трека: %w", err)
		}
		result = append(result, page...)
		if len(page) < 200 {
			break
		}
		cursor = page[len(page)-1].ID
	}

	return result, nil
}

func matchTopics(topics []content.Topic, kesCodes []string) []content.Topic {
	exact := make(map[uuid.UUID]content.Topic)
	for _, code := range kesCodes {
		for _, topic := range topics {
			if strings.EqualFold(strings.TrimSpace(topic.Code), code) {
				exact[topic.ID] = topic
			}
		}
	}
	if len(exact) > 0 {
		return sortedTopics(exact)
	}

	prefix := make(map[uuid.UUID]content.Topic)
	for _, code := range kesCodes {
		for _, topic := range topics {
			topicCode := strings.TrimSpace(topic.Code)
			if topicCode == "" {
				continue
			}
			if strings.HasPrefix(topicCode, code+".") || strings.HasPrefix(code, topicCode+".") {
				prefix[topic.ID] = topic
			}
		}
	}

	return sortedTopics(prefix)
}

func sortedTopics(values map[uuid.UUID]content.Topic) []content.Topic {
	result := make([]content.Topic, 0, len(values))
	for _, topic := range values {
		result = append(result, topic)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Code != result[j].Code {
			return result[i].Code < result[j].Code
		}
		return result[i].ID.String() < result[j].ID.String()
	})

	return result
}
