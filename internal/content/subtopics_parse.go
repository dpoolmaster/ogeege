package content

import (
	"encoding/json"
	"fmt"
	"strings"
)

// subtopicPayload описывает один элемент ответа модели. Поля id, exam_id,
// parent_id и node_type намеренно не читаются: их выставляет сервер, а
// неожиданные ключи игнорируются, чтобы ответ модели не ломал разбор.
type subtopicPayload struct {
	Code                          string          `json:"code"`
	Title                         string          `json:"title"`
	OrderIndex                    int             `json:"order_index"`
	Description                   string          `json:"description"`
	TargetGrade                   *int            `json:"target_grade"`
	IntroducedInGrade             *int            `json:"introduced_in_grade"`
	RecommendedGrades             []int           `json:"recommended_grades"`
	Content                       json.RawMessage `json:"content"`
	LearningOutcomes              json.RawMessage `json:"learning_outcomes"`
	OgeSignificance               json.RawMessage `json:"oge_significance"`
	OgeRelevance                  json.RawMessage `json:"oge_relevance"`
	MethodologicalRecommendations json.RawMessage `json:"methodological_recommendations"`
}

// ParseSubtopics разбирает ответ модели как JSON-массив подтем.
//
// Разбор не проверяет бизнес-правила набора: это делает ReplaceSubtopics
// до удаления существующих подтем, чтобы код ошибки указывал на элемент.
// Элементы разбираются по одному, поэтому ошибка формы ответа называет
// конкретный индекс, а не только весь набор.
func ParseSubtopics(raw string) ([]SubtopicInput, error) {
	cleaned := stripJSONFence(raw)
	if cleaned == "" {
		return nil, invalid("items", "ответ модели пуст")
	}

	var rawItems []json.RawMessage
	if err := json.Unmarshal([]byte(cleaned), &rawItems); err != nil {
		return nil, invalid("items", "ответ должен быть JSON-массивом подтем")
	}
	if len(rawItems) == 0 {
		return nil, invalid("items", "набор подтем не может быть пустым")
	}

	items := make([]SubtopicInput, 0, len(rawItems))
	for index, rawItem := range rawItems {
		var payload subtopicPayload
		if err := json.Unmarshal(rawItem, &payload); err != nil {
			field := fmt.Sprintf("items[%d]", index)
			return nil, invalid(field, fmt.Sprintf("элемент %d не соответствует структуре подтемы", index+1))
		}
		items = append(items, SubtopicInput(payload))
	}

	return items, nil
}

// stripJSONFence убирает markdown-обёртку вокруг JSON, если модель её добавила.
func stripJSONFence(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "```") {
		return trimmed
	}
	trimmed = strings.TrimPrefix(trimmed, "```")
	if newline := strings.IndexByte(trimmed, '\n'); newline >= 0 {
		trimmed = trimmed[newline+1:]
	}

	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(trimmed), "```"))
}
