package content

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"
)

// nodeTypeForDepth выводит тип узла из глубины дерева.
func nodeTypeForDepth(depth int) (NodeType, error) {
	switch depth {
	case 0:
		return NodeSection, nil
	case 1:
		return NodeTopic, nil
	case 2:
		return NodeSubtopic, nil
	default:
		return "", invalid("parent_id", "иерархия тем ограничена тремя уровнями")
	}
}

// childNodeType вычисляет тип узла-потомка по типу родителя.
func childNodeType(parent *Topic) (NodeType, error) {
	if parent == nil {
		return NodeSection, nil
	}

	return nodeTypeForDepth(nodeDepth(parent.NodeType) + 1)
}

// nodeDepth возвращает глубину узла по типу.
func nodeDepth(nodeType NodeType) int {
	switch nodeType {
	case NodeSection:
		return 0
	case NodeTopic:
		return 1
	case NodeSubtopic:
		return 2
	default:
		return 0
	}
}

type topicMetadata struct {
	Description                   string
	TargetGrade                   *int
	IntroducedInGrade             *int
	RecommendedGrades             []int
	Content                       json.RawMessage
	LearningOutcomes              json.RawMessage
	OgeSignificance               json.RawMessage
	OgeRelevance                  json.RawMessage
	MethodologicalRecommendations json.RawMessage
}

func metadataFromTopicInput(in TopicInput) topicMetadata {
	return topicMetadata{
		Description:                   in.Description,
		TargetGrade:                   in.TargetGrade,
		IntroducedInGrade:             in.IntroducedInGrade,
		RecommendedGrades:             in.RecommendedGrades,
		Content:                       in.Content,
		LearningOutcomes:              in.LearningOutcomes,
		OgeSignificance:               in.OgeSignificance,
		OgeRelevance:                  in.OgeRelevance,
		MethodologicalRecommendations: in.MethodologicalRecommendations,
	}
}

func metadataFromSubtopicInput(in SubtopicInput) topicMetadata {
	return topicMetadata{
		Description:                   in.Description,
		TargetGrade:                   in.TargetGrade,
		IntroducedInGrade:             in.IntroducedInGrade,
		RecommendedGrades:             in.RecommendedGrades,
		Content:                       in.Content,
		LearningOutcomes:              in.LearningOutcomes,
		OgeSignificance:               in.OgeSignificance,
		OgeRelevance:                  in.OgeRelevance,
		MethodologicalRecommendations: in.MethodologicalRecommendations,
	}
}

// validate проверяет расширенные поля рубрикатора. prefix используется
// для указания элемента набора при массовой замене подтем.
func (m topicMetadata) validate(prefix string) error {
	if err := validateGrade(prefix, "target_grade", m.TargetGrade); err != nil {
		return err
	}
	if err := validateGrade(prefix, "introduced_in_grade", m.IntroducedInGrade); err != nil {
		return err
	}
	if err := validateRecommendedGrades(prefix, m.RecommendedGrades); err != nil {
		return err
	}

	fields := []struct {
		name   string
		raw    json.RawMessage
		schema map[string]jsonValueKind
	}{
		{"content", m.Content, contentSchema},
		{"learning_outcomes", m.LearningOutcomes, learningOutcomesSchema},
		{"oge_significance", m.OgeSignificance, ogeSignificanceSchema},
		{"oge_relevance", m.OgeRelevance, ogeRelevanceSchema},
		{"methodological_recommendations", m.MethodologicalRecommendations, methodologicalRecommendationsSchema},
	}
	for _, field := range fields {
		if err := validateStructuredJSON(prefix, field.name, field.raw, field.schema); err != nil {
			return err
		}
	}

	return nil
}

func validateGrade(prefix, field string, value *int) error {
	if value == nil {
		return nil
	}
	if *value < 1 || *value > 11 {
		return invalid(joinField(prefix, field), "класс должен быть целым числом от 1 до 11")
	}

	return nil
}

func validateRecommendedGrades(prefix string, values []int) error {
	for index, value := range values {
		if value < 1 || value > 11 {
			return invalid(joinField(prefix, "recommended_grades"), "классы должны быть целыми числами от 1 до 11")
		}
		if index > 0 && value <= values[index-1] {
			return invalid(joinField(prefix, "recommended_grades"), "классы должны быть уникальными и идти по возрастанию")
		}
	}

	return nil
}

type jsonValueKind int

const (
	jsonStringValue jsonValueKind = iota
	jsonBoolValue
	jsonStringListValue
	jsonImportanceValue
	jsonRelevanceValue
)

var contentSchema = map[string]jsonValueKind{
	"concepts":   jsonStringListValue,
	"skills":     jsonStringListValue,
	"knowledge":  jsonStringListValue,
	"boundaries": jsonStringListValue,
}

var learningOutcomesSchema = map[string]jsonValueKind{
	"knowledge":    jsonStringListValue,
	"skills":       jsonStringListValue,
	"competencies": jsonStringListValue,
}

var ogeSignificanceSchema = map[string]jsonValueKind{
	"importance":   jsonImportanceValue,
	"description":  jsonStringValue,
	"exam_usage":   jsonStringListValue,
	"prerequisite": jsonBoolValue,
}

var ogeRelevanceSchema = map[string]jsonValueKind{
	"relevance":       jsonRelevanceValue,
	"description":     jsonStringValue,
	"related_content": jsonStringListValue,
	"application":     jsonStringListValue,
}

var methodologicalRecommendationsSchema = map[string]jsonValueKind{
	"recommended_sequence": jsonStringListValue,
	"teaching_approach":    jsonStringListValue,
	"common_difficulties":  jsonStringListValue,
	"revision_focus":       jsonStringListValue,
}

func validateStructuredJSON(prefix, field string, raw json.RawMessage, schema map[string]jsonValueKind) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}

	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		return invalid(joinField(prefix, field), "должно быть JSON-объектом")
	}

	for key, value := range object {
		kind, ok := schema[key]
		if !ok {
			return invalid(joinField(joinField(prefix, field), key), "неизвестный ключ")
		}
		if string(value) == "null" {
			continue
		}
		if err := validateJSONValue(kind, value); err != nil {
			return invalid(joinField(joinField(prefix, field), key), err.Error())
		}
	}

	return nil
}

func validateJSONValue(kind jsonValueKind, raw json.RawMessage) error {
	switch kind {
	case jsonStringValue:
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return fmt.Errorf("ожидалась строка")
		}
	case jsonBoolValue:
		var value bool
		if err := json.Unmarshal(raw, &value); err != nil {
			return fmt.Errorf("ожидалось логическое значение")
		}
	case jsonStringListValue:
		var values []string
		if err := json.Unmarshal(raw, &values); err != nil {
			return fmt.Errorf("ожидался массив строк")
		}
	case jsonImportanceValue:
		if err := validateEnum(raw, "high", "medium", "low"); err != nil {
			return err
		}
	case jsonRelevanceValue:
		if err := validateEnum(raw, "high", "medium", "low"); err != nil {
			return err
		}
	}

	return nil
}

func validateEnum(raw json.RawMessage, allowed ...string) error {
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return fmt.Errorf("ожидалась строка")
	}
	for _, item := range allowed {
		if value == item {
			return nil
		}
	}

	return fmt.Errorf("допустимые значения: %s", strings.Join(allowed, ", "))
}

// validateSubtopicPromptFile проверяет, что путь ведёт к файлу внутри встроенного
// набора промптов и не выходит за его пределы.
func validateSubtopicPromptFile(field, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if strings.HasPrefix(value, "/") || strings.Contains(value, "\\") {
		return "", invalid(field, "путь должен быть относительным и использовать прямой слэш")
	}
	cleaned := path.Clean(value)
	if cleaned != value || cleaned == "." {
		return "", invalid(field, "путь не должен содержать пустых сегментов, «.» или «..»")
	}
	if !strings.HasPrefix(cleaned, "prompts/") {
		return "", invalid(field, "путь должен находиться в каталоге prompts")
	}
	if !strings.HasSuffix(cleaned, ".md") {
		return "", invalid(field, "файл промпта должен иметь расширение .md")
	}

	return cleaned, nil
}

func joinField(prefix, field string) string {
	if prefix == "" {
		return field
	}

	return prefix + "." + field
}
