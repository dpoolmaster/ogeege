package content

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"oge-ege/prompts"
)

// ErrTheoryGenerationUnavailable сообщает, что у трека не задан файл промпта
// и генерация теории недоступна.
var ErrTheoryGenerationUnavailable = errors.New("генерация теории не настроена для трека")

// TheoryPrompt — собранный промпт генерации теории для узла рубрикатора.
type TheoryPrompt struct {
	TopicID    uuid.UUID
	ExamID     uuid.UUID
	PromptFile string
	Text       string
}

// BuildTheoryPrompt собирает промпт генерации теории по узлу рубрикатора без
// обращения к модели.
func (s *Service) BuildTheoryPrompt(ctx context.Context, topicID uuid.UUID) (*TheoryPrompt, error) {
	topic, err := s.repo.GetTopic(ctx, s.db, topicID)
	if err != nil {
		return nil, err
	}
	if topic.NodeType != NodeTopic && topic.NodeType != NodeSubtopic {
		return nil, invalid("topic_id", "промпт теории доступен только для крупной темы или подтемы")
	}

	exam, err := s.repo.GetExam(ctx, s.db, topic.ExamID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(exam.TheoryPromptFile) == "" {
		return nil, ErrTheoryGenerationUnavailable
	}

	raw, err := prompts.Resolve(exam.TheoryPromptFile)
	if err != nil {
		return nil, invalid("theory_prompt_file", fmt.Sprintf("файл промпта трека недоступен: %v", err))
	}

	chain, err := s.topicChain(ctx, topic)
	if err != nil {
		return nil, err
	}
	grade := resolveTheoryGrade(chain, exam)
	if grade == nil {
		return nil, invalid("target_grade", "не задан целевой класс: заполните целевой класс темы или трека")
	}

	contextText, err := formatTopicContext(topic)
	if err != nil {
		return nil, err
	}

	text := buildTheoryPromptText(string(raw), exam.Title, *grade, topicPath(chain), topic.Code, contextText)

	return &TheoryPrompt{
		TopicID:    topic.ID,
		ExamID:     topic.ExamID,
		PromptFile: exam.TheoryPromptFile,
		Text:       text,
	}, nil
}

// topicChain возвращает выбранный узел и его предков в порядке от узла к корню.
func (s *Service) topicChain(ctx context.Context, topic *Topic) ([]Topic, error) {
	chain := []Topic{*topic}
	seen := map[uuid.UUID]struct{}{topic.ID: struct{}{}}
	current := topic
	for current.ParentID != nil {
		if _, ok := seen[*current.ParentID]; ok {
			break
		}
		parent, err := s.repo.GetTopic(ctx, s.db, *current.ParentID)
		if err != nil {
			return nil, err
		}
		seen[parent.ID] = struct{}{}
		chain = append(chain, *parent)
		current = parent
	}

	return chain, nil
}

// resolveTheoryGrade ищет целевой класс от узла вверх по предкам, затем в треке.
func resolveTheoryGrade(chain []Topic, exam *Exam) *int {
	for i := range chain {
		if chain[i].TargetGrade != nil {
			return chain[i].TargetGrade
		}
	}
	if exam != nil {
		return exam.TargetGrade
	}

	return nil
}

// topicPath строит путь по названиям от корня до выбранного узла.
func topicPath(chain []Topic) string {
	titles := make([]string, 0, len(chain))
	for i := len(chain) - 1; i >= 0; i-- {
		titles = append(titles, chain[i].Title)
	}

	return strings.Join(titles, " > ")
}

func buildTheoryPromptText(source, examTitle string, grade int, topicPathValue, topicCode, topicContext string) string {
	text := strings.NewReplacer(
		"{{exam_title}}", examTitle,
		"{{grade}}", strconv.Itoa(grade),
		"{{topic_path}}", topicPathValue,
		"{{topic_code}}", topicCode,
		"{{topic_context}}", strings.TrimSpace(topicContext),
	).Replace(source)

	return strings.TrimSpace(text)
}

type contextValueKind int

const (
	contextString contextValueKind = iota
	contextList
	contextEnum
	contextBool
	contextRaw
)

type contextFieldSpec struct {
	key    string
	label  string
	kind   contextValueKind
	values map[string]string
}

var (
	contextEnumLabels = map[string]string{
		"high":   "высокая",
		"medium": "средняя",
		"low":    "вспомогательная",
	}

	contentContextSpecs = []contextFieldSpec{
		{key: "concepts", label: "Понятия", kind: contextList},
		{key: "skills", label: "Навыки", kind: contextList},
		{key: "knowledge", label: "Знания", kind: contextList},
		{key: "boundaries", label: "Границы содержания", kind: contextList},
	}

	learningOutcomesContextSpecs = []contextFieldSpec{
		{key: "knowledge", label: "Знания", kind: contextList},
		{key: "skills", label: "Умения", kind: contextList},
		{key: "competencies", label: "Компетенции", kind: contextList},
	}

	ogeSignificanceContextSpecs = []contextFieldSpec{
		{key: "importance", label: "Значимость", kind: contextEnum, values: contextEnumLabels},
		{key: "description", label: "Обоснование", kind: contextString},
		{key: "exam_usage", label: "Применение на экзамене", kind: contextList},
		{key: "prerequisite", label: "Необходимая предпосылка", kind: contextBool},
	}

	ogeRelevanceContextSpecs = []contextFieldSpec{
		{key: "relevance", label: "Релевантность", kind: contextEnum, values: contextEnumLabels},
		{key: "description", label: "Обоснование", kind: contextString},
		{key: "related_content", label: "Связанное содержание", kind: contextList},
		{key: "application", label: "Области применения", kind: contextList},
	}

	methodologicalContextSpecs = []contextFieldSpec{
		{key: "recommended_sequence", label: "Рекомендуемая последовательность", kind: contextList},
		{key: "teaching_approach", label: "Методические подходы", kind: contextList},
		{key: "common_difficulties", label: "Типичные трудности", kind: contextList},
		{key: "revision_focus", label: "Фокус повторения", kind: contextList},
	}
)

// formatTopicContext представляет дополнительные поля темы в человекочитаемом виде.
func formatTopicContext(topic *Topic) (string, error) {
	sections := make([]string, 0, 8)
	if description := strings.TrimSpace(topic.Description); description != "" {
		sections = append(sections, "Описание:\n"+description)
	}

	structured := []struct {
		field string
		title string
		raw   json.RawMessage
		specs []contextFieldSpec
	}{
		{field: "content", title: "Содержание", raw: topic.Content, specs: contentContextSpecs},
		{field: "learning_outcomes", title: "Ожидаемые результаты", raw: topic.LearningOutcomes, specs: learningOutcomesContextSpecs},
		{field: "oge_significance", title: "Значимость для экзамена", raw: topic.OgeSignificance, specs: ogeSignificanceContextSpecs},
		{field: "oge_relevance", title: "Связь с экзаменом", raw: topic.OgeRelevance, specs: ogeRelevanceContextSpecs},
		{field: "methodological_recommendations", title: "Методические рекомендации", raw: topic.MethodologicalRecommendations, specs: methodologicalContextSpecs},
	}
	for _, item := range structured {
		block, err := formatStructuredContext(item.field, item.title, item.raw, item.specs)
		if err != nil {
			return "", err
		}
		if block != "" {
			sections = append(sections, block)
		}
	}

	if topic.IntroducedInGrade != nil {
		sections = append(sections, fmt.Sprintf("Класс введения: %d", *topic.IntroducedInGrade))
	}
	if len(topic.RecommendedGrades) > 0 {
		grades := make([]string, 0, len(topic.RecommendedGrades))
		for _, grade := range topic.RecommendedGrades {
			grades = append(grades, strconv.Itoa(grade))
		}
		sections = append(sections, "Рекомендуемые классы: "+strings.Join(grades, ", "))
	}

	if len(sections) == 0 {
		return "Дополнительные сведения о теме не заполнены.", nil
	}

	return strings.Join(sections, "\n\n"), nil
}

func formatStructuredContext(field, title string, raw json.RawMessage, specs []contextFieldSpec) (string, error) {
	if isEmptyContextJSON(raw) {
		return "", nil
	}

	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		return "", invalid(field, fmt.Sprintf("некорректный JSON: %v", err))
	}
	if len(object) == 0 {
		return "", nil
	}

	lines := make([]string, 0)
	known := make(map[string]struct{}, len(specs))
	for _, spec := range specs {
		known[spec.key] = struct{}{}
		valueRaw, ok := object[spec.key]
		if !ok || isEmptyContextJSON(valueRaw) {
			continue
		}
		valueLines := formatContextValue(spec, valueRaw)
		if len(valueLines) == 0 {
			continue
		}
		if spec.kind == contextList && len(valueLines) > 0 && strings.HasPrefix(valueLines[0], "- ") {
			lines = append(lines, "**"+spec.label+":**")
			lines = append(lines, valueLines...)
			continue
		}
		lines = append(lines, "**"+spec.label+":** "+strings.Join(valueLines, "\n"))
	}

	keys := make([]string, 0, len(object))
	for key := range object {
		if _, ok := known[key]; ok {
			continue
		}
		if isEmptyContextJSON(object[key]) {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := strings.TrimSpace(string(object[key]))
		if value == "" {
			continue
		}
		lines = append(lines, "**"+key+":** "+value)
	}

	if len(lines) == 0 {
		return "", nil
	}

	return title + ":\n" + strings.Join(lines, "\n"), nil
}

func formatContextValue(spec contextFieldSpec, raw json.RawMessage) []string {
	switch spec.kind {
	case contextList:
		var items []string
		if err := json.Unmarshal(raw, &items); err != nil {
			if value := strings.TrimSpace(string(raw)); value != "" {
				return []string{value}
			}
			return nil
		}
		lines := make([]string, 0, len(items))
		for _, item := range items {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			lines = append(lines, "- "+item)
		}
		return lines
	case contextEnum:
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			if rawValue := strings.TrimSpace(string(raw)); rawValue != "" {
				return []string{rawValue}
			}
			return nil
		}
		if label, ok := spec.values[value]; ok {
			value = label
		}
		if strings.TrimSpace(value) == "" {
			return nil
		}
		return []string{value}
	case contextBool:
		var value bool
		if err := json.Unmarshal(raw, &value); err != nil {
			if rawValue := strings.TrimSpace(string(raw)); rawValue != "" {
				return []string{rawValue}
			}
			return nil
		}
		if value {
			return []string{"да"}
		}
		return []string{"нет"}
	default:
		if spec.kind == contextString {
			var value string
			if err := json.Unmarshal(raw, &value); err == nil {
				value = strings.TrimSpace(value)
				if value == "" {
					return nil
				}
				return []string{value}
			}
		}
		value := strings.TrimSpace(string(raw))
		if value == "" {
			return nil
		}
		return []string{value}
	}
}

func isEmptyContextJSON(raw json.RawMessage) bool {
	value := strings.TrimSpace(string(raw))
	if value == "" || value == "null" {
		return true
	}
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err == nil && len(list) == 0 {
		return true
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err == nil && len(object) == 0 {
		return true
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil && strings.TrimSpace(text) == "" {
		return true
	}

	return false
}
