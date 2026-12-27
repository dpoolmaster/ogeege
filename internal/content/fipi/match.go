package fipi

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"

	"oge-ege/internal/content"
)

// Catalog описывает справочники трека, нужные для сопоставления.
type Catalog interface {
	GetExamYear(ctx context.Context, id uuid.UUID) (*content.ExamYear, error)
	GetKesElementByYearCode(ctx context.Context, examYearID uuid.UUID, code string) (*content.KesElement, error)
	ListKimTopicsByExamYear(ctx context.Context, examYearID uuid.UUID) ([]content.KimTopic, error)
	ListKimNumbers(ctx context.Context, filter content.KimNumberFilter) ([]content.KimNumber, error)
	GetKimNumberByNumber(ctx context.Context, examYearID uuid.UUID, number int) (*content.KimNumber, error)
	GetTopic(ctx context.Context, id uuid.UUID) (*content.Topic, error)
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

// Match находит единственную тему и совместимый с типом ответа номер КИМ для
// набора КЭС.
func (m *Matcher) Match(ctx context.Context, examYearID uuid.UUID, kesCodes []string, difficultyHint content.Difficulty, answerType string) (MatchResult, error) {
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
	topic, err := m.catalog.GetTopic(ctx, *topicID)
	if err != nil {
		return MatchResult{}, fmt.Errorf("прочитать тему: %w", err)
	}
	if topic.NodeType == content.NodeSection {
		return MatchResult{Reason: "элемент КЭС привязан к разделу — выберите тему или подтему в разделе «Кодификатор КЭС»"}, nil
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

	numbers, err := m.catalog.ListKimNumbers(ctx, content.KimNumberFilter{ExamYearID: &examYearID, Limit: 200})
	if err != nil {
		return MatchResult{}, fmt.Errorf("прочитать номера КИМ учебного года: %w", err)
	}
	byID := make(map[uuid.UUID]content.KimNumber, len(numbers))
	for _, number := range numbers {
		byID[number.ID] = number
	}

	linked := make([]content.KimNumber, 0, len(kimIDs))
	for _, kimID := range kimIDs {
		if kim, ok := byID[kimID]; ok {
			linked = append(linked, kim)
		}
	}
	compatible := make([]content.KimNumber, 0, len(linked))
	for _, kim := range linked {
		if content.AnswerTypeCompatible(answerType, kim.AnswerType) {
			compatible = append(compatible, kim)
		}
	}

	sort.Slice(compatible, func(i, j int) bool {
		if compatible[i].Number != compatible[j].Number {
			return compatible[i].Number < compatible[j].Number
		}
		return compatible[i].ID.String() < compatible[j].ID.String()
	})

	if len(compatible) == 0 {
		return MatchResult{Reason: noCompatibleKimReason(topic, answerType, linked)}, nil
	}
	if len(compatible) > 1 {
		return MatchResult{Reason: multipleCompatibleKimReason(topic, answerType, compatible)}, nil
	}

	kim := compatible[0]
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
func (m *Matcher) MatchWithNumber(ctx context.Context, examYearID uuid.UUID, kesCodes []string, difficultyHint content.Difficulty, number int, answerType string) (MatchResult, error) {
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
	topic, err := m.catalog.GetTopic(ctx, *topicID)
	if err != nil {
		return MatchResult{}, fmt.Errorf("прочитать тему: %w", err)
	}
	if topic.NodeType == content.NodeSection {
		return MatchResult{Reason: "элемент КЭС привязан к разделу — выберите тему или подтему в разделе «Кодификатор КЭС»"}, nil
	}

	kim, err := m.catalog.GetKimNumberByNumber(ctx, examYearID, number)
	if err != nil {
		if errors.Is(err, content.ErrNotFound) {
			return MatchResult{Reason: fmt.Sprintf("задание №%d не найдено среди номеров КИМ года", number)}, nil
		}
		return MatchResult{}, fmt.Errorf("прочитать номер КИМ: %w", err)
	}
	if !content.AnswerTypeCompatible(answerType, kim.AnswerType) {
		return MatchResult{Reason: incompatibleKimReason(kim, answerType)}, nil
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

func topicLabel(topic *content.Topic) string {
	if title := strings.TrimSpace(topic.Title); title != "" {
		return title
	}
	if code := strings.TrimSpace(topic.Code); code != "" {
		return code
	}

	return topic.ID.String()
}

func kimAnswerTypeLabel(answerType content.AnswerType) content.AnswerType {
	if answerType == "" {
		return content.AnswerTypeShort
	}

	return answerType
}

func noCompatibleKimReason(topic *content.Topic, answerType string, linked []content.KimNumber) string {
	required := content.RequiredKimAnswerType(answerType)
	actualSet := make(map[content.AnswerType]struct{}, len(linked))
	actual := make([]string, 0, len(linked))
	for _, kim := range linked {
		label := kimAnswerTypeLabel(kim.AnswerType)
		if _, ok := actualSet[label]; ok {
			continue
		}
		actualSet[label] = struct{}{}
		actual = append(actual, string(label))
	}
	sort.Strings(actual)
	quoted := make([]string, 0, len(actual))
	for _, label := range actual {
		quoted = append(quoted, fmt.Sprintf("«%s»", label))
	}
	actualText := "типы не указаны"
	if len(quoted) > 0 {
		actualText = strings.Join(quoted, ", ")
	}

	return fmt.Sprintf(
		"тема «%s»: нет совместимого по типу ответа номера КИМ (требуется «%s», у связанных номеров КИМ тип ответа %s)",
		topicLabel(topic), required, actualText,
	)
}

func multipleCompatibleKimReason(topic *content.Topic, answerType string, compatible []content.KimNumber) string {
	required := content.RequiredKimAnswerType(answerType)
	numbers := make([]int, 0, len(compatible))
	for _, kim := range compatible {
		numbers = append(numbers, kim.Number)
	}
	sort.Ints(numbers)
	parts := make([]string, 0, len(numbers))
	for _, number := range numbers {
		parts = append(parts, fmt.Sprintf("№%d", number))
	}

	return fmt.Sprintf(
		"тема «%s»: несколько совместимых по типу ответа номеров КИМ (тип ответа «%s»): %s — неоднозначный выбор номера КИМ",
		topicLabel(topic), required, strings.Join(parts, ", "),
	)
}

func incompatibleKimReason(kim *content.KimNumber, answerType string) string {
	required := content.RequiredKimAnswerType(answerType)
	actual := kimAnswerTypeLabel(kim.AnswerType)

	return fmt.Sprintf(
		"номер КИМ №%d несовместим с типом ответа задания «%s»: у номера КИМ тип ответа «%s», требуется «%s»",
		kim.Number, answerType, actual, required,
	)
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
