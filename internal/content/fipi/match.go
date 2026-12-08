package fipi

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/grading"
)

// Catalog описывает справочники трека, нужные для сопоставления.
type Catalog interface {
	GetExamYear(ctx context.Context, id uuid.UUID) (*content.ExamYear, error)
	GetKesElementByYearCode(ctx context.Context, examYearID uuid.UUID, code string) (*content.KesElement, error)
	ListKimTopicsByExamYear(ctx context.Context, examYearID uuid.UUID) ([]content.KimTopic, error)
	GetKimNumber(ctx context.Context, id uuid.UUID) (*content.KimNumber, error)
	GetKimNumberByNumber(ctx context.Context, examYearID uuid.UUID, number int) (*content.KimNumber, error)
	TopicHasSubtopicUnits(ctx context.Context, topicID, examYearID uuid.UUID, kinds []string) (bool, error)
}

// MatchResult — результат сопоставления задания с треком.
type MatchResult struct {
	TopicID         *uuid.UUID
	KimNumberID     *uuid.UUID
	KesElementID    *uuid.UUID
	Difficulty      content.Difficulty
	MaxPrimaryScore float64
	Reason          string
}

// Matched сообщает, найдено ли однозначное соответствие.
func (r MatchResult) Matched() bool {
	return r.TopicID != nil && r.KimNumberID != nil
}

// Matcher сопоставляет КЭС с темой и номером КИМ по снимку учебного года.
type Matcher struct {
	catalog Catalog
}

// NewMatcher создаёт сопоставитель.
func NewMatcher(catalog Catalog) *Matcher {
	return &Matcher{catalog: catalog}
}

// Match находит единственную тему и номер КИМ для набора КЭС.
func (m *Matcher) Match(ctx context.Context, examYearID uuid.UUID, kesCodes []string, difficultyHint content.Difficulty) (MatchResult, error) {
	if _, err := m.catalog.GetExamYear(ctx, examYearID); err != nil {
		return MatchResult{}, fmt.Errorf("прочитать учебный год: %w", err)
	}
	if len(kesCodes) == 0 {
		return MatchResult{Reason: "у задания не указан раздел кодификатора"}, nil
	}

	elements, err := m.lookupElements(ctx, examYearID, kesCodes)
	if err != nil {
		return MatchResult{}, err
	}
	if len(elements) == 0 {
		return MatchResult{Reason: fmt.Sprintf("КЭС %s отсутствует в кодификаторе года: импортируйте или обновите снимок", strings.Join(kesCodes, ", "))}, nil
	}

	topicID, reason := singleKesTopic(elements)
	if topicID == nil {
		return MatchResult{Reason: reason}, nil
	}
	ambiguous, err := m.ambiguousSubtopics(ctx, examYearID, *topicID)
	if err != nil {
		return MatchResult{}, err
	}
	if ambiguous {
		return MatchResult{Reason: "тема элемента КЭС содержит подтемы с заданиями или связями КИМ — выберите подтему вручную"}, nil
	}

	links, err := m.catalog.ListKimTopicsByExamYear(ctx, examYearID)
	if err != nil {
		return MatchResult{}, fmt.Errorf("прочитать связи тем и номеров КИМ: %w", err)
	}
	kimIDs := make([]uuid.UUID, 0, len(links))
	seen := make(map[uuid.UUID]struct{})
	for _, link := range links {
		if link.TopicID != *topicID {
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
		return MatchResult{Reason: "тема элемента КЭС не связана с номером КИМ"}, nil
	}
	if len(kimIDs) > 1 {
		return MatchResult{Reason: "тема элемента КЭС связана с несколькими номерами КИМ"}, nil
	}

	kim, err := m.catalog.GetKimNumber(ctx, kimIDs[0])
	if err != nil {
		return MatchResult{}, fmt.Errorf("прочитать номер КИМ: %w", err)
	}

	elementID := elements[0].ID
	kimID := kim.ID

	return MatchResult{
		TopicID:         topicID,
		KimNumberID:     &kimID,
		KesElementID:    &elementID,
		Difficulty:      defaultDifficulty(difficultyHint),
		MaxPrimaryScore: float64(kim.MaxPrimaryScore),
	}, nil
}

// MatchWithNumber определяет тему по набору КЭС, когда номер КИМ уже известен
// (например, найден во внешнем банке решений). Связи тем и номеров не нужны.
func (m *Matcher) MatchWithNumber(ctx context.Context, examYearID uuid.UUID, kesCodes []string, difficultyHint content.Difficulty, number int) (MatchResult, error) {
	if _, err := m.catalog.GetExamYear(ctx, examYearID); err != nil {
		return MatchResult{}, fmt.Errorf("прочитать учебный год: %w", err)
	}
	if len(kesCodes) == 0 {
		return MatchResult{Reason: "у задания не указан раздел кодификатора"}, nil
	}

	elements, err := m.lookupElements(ctx, examYearID, kesCodes)
	if err != nil {
		return MatchResult{}, err
	}
	if len(elements) == 0 {
		return MatchResult{Reason: fmt.Sprintf("КЭС %s отсутствует в кодификаторе года: импортируйте или обновите снимок", strings.Join(kesCodes, ", "))}, nil
	}

	topicID, reason := singleKesTopic(elements)
	if topicID == nil {
		return MatchResult{Reason: reason}, nil
	}
	ambiguous, err := m.ambiguousSubtopics(ctx, examYearID, *topicID)
	if err != nil {
		return MatchResult{}, err
	}
	if ambiguous {
		return MatchResult{Reason: "тема элемента КЭС содержит подтемы с заданиями или связями КИМ — выберите подтему вручную"}, nil
	}

	kim, err := m.catalog.GetKimNumberByNumber(ctx, examYearID, number)
	if err != nil {
		if errors.Is(err, content.ErrNotFound) {
			return MatchResult{Reason: fmt.Sprintf("задание №%d не найдено среди номеров КИМ года", number)}, nil
		}
		return MatchResult{}, fmt.Errorf("прочитать номер КИМ: %w", err)
	}

	elementID := elements[0].ID
	kimID := kim.ID

	return MatchResult{
		TopicID:         topicID,
		KimNumberID:     &kimID,
		KesElementID:    &elementID,
		Difficulty:      defaultDifficulty(difficultyHint),
		MaxPrimaryScore: float64(kim.MaxPrimaryScore),
	}, nil
}

// ambiguousSubtopics сообщает, есть ли у темы подтемы с заданиями года или
// связями КИМ. В этом случае выбирать подтему угадыванием нельзя.
func (m *Matcher) ambiguousSubtopics(ctx context.Context, examYearID, topicID uuid.UUID) (bool, error) {
	result, err := m.catalog.TopicHasSubtopicUnits(ctx, topicID, examYearID, grading.CheckableKinds())
	if err != nil {
		return false, fmt.Errorf("проверить подтемы темы: %w", err)
	}

	return result, nil
}

func defaultDifficulty(hint content.Difficulty) content.Difficulty {
	if hint.Valid() {
		return hint
	}

	return content.DifficultyMedium
}

func (m *Matcher) lookupElements(ctx context.Context, examYearID uuid.UUID, kesCodes []string) ([]content.KesElement, error) {
	byID := make(map[uuid.UUID]content.KesElement)
	for _, code := range kesCodes {
		element, err := m.catalog.GetKesElementByYearCode(ctx, examYearID, strings.TrimSpace(code))
		if err != nil {
			if errors.Is(err, content.ErrNotFound) {
				continue
			}
			return nil, fmt.Errorf("прочитать элемент кодификатора: %w", err)
		}
		byID[element.ID] = *element
	}

	result := make([]content.KesElement, 0, len(byID))
	for _, element := range byID {
		result = append(result, element)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Code < result[j].Code
	})

	return result, nil
}

func singleKesTopic(elements []content.KesElement) (*uuid.UUID, string) {
	var topicID *uuid.UUID
	for index := range elements {
		if elements[index].TopicID == nil {
			return nil, "КЭС не привязан к теме"
		}
		if topicID == nil {
			topicID = elements[index].TopicID
			continue
		}
		if *topicID != *elements[index].TopicID {
			return nil, "КЭС соответствует нескольким элементам кодификатора с разными темами"
		}
	}

	return topicID, ""
}
