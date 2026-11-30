package content

import (
	"strings"

	"github.com/google/uuid"
)

// KesTopicCreation описывает тему, которую создаст генерация из снимка КЭС.
type KesTopicCreation struct {
	Code       string
	Title      string
	ParentCode string
	OrderIndex int
}

// KesTopicBinding описывает элемент снимка, который будет привязан к теме по коду.
type KesTopicBinding struct {
	ElementID uuid.UUID
	Code      string
}

// KesTopicGenerationPlan — план создания тем и привязки элементов снимка.
type KesTopicGenerationPlan struct {
	Create   []KesTopicCreation
	Skipped  []string
	Bindings []KesTopicBinding
}

// KesTopicGenerationPreview — предпросмотр генерации тем без записи в базу.
type KesTopicGenerationPreview struct {
	Create       []KesTopicCreation
	Skipped      []string
	BindingCount int
}

// KesTopicGenerationResult — результат применения генерации тем.
type KesTopicGenerationResult struct {
	Created int
	Bound   int
	Skipped int
}

const (
	topicEmitUnvisited = iota
	topicEmitVisiting
	topicEmitDone
)

// PlanKesTopicGeneration строит план генерации тем по элементам снимка и темам трека.
func PlanKesTopicGeneration(elements []KesElement, topics []Topic) KesTopicGenerationPlan {
	existing := make(map[string]struct{}, len(topics))
	for _, topic := range topics {
		code := strings.TrimSpace(topic.Code)
		if code != "" {
			existing[code] = struct{}{}
		}
	}

	byID := make(map[uuid.UUID]KesElement, len(elements))
	byCode := make(map[string]KesElement, len(elements))
	included := make([]KesElement, 0, len(elements))
	for _, element := range elements {
		if element.RemovedAt != nil || !element.Included {
			continue
		}
		code := strings.TrimSpace(element.Code)
		if code == "" {
			continue
		}
		element.Code = code
		byID[element.ID] = element
		if _, ok := byCode[code]; ok {
			continue
		}
		byCode[code] = element
		included = append(included, element)
	}

	parentCodeOf := make(map[string]string, len(byCode))
	for code, element := range byCode {
		if element.ParentID == nil {
			continue
		}
		parent, ok := byID[*element.ParentID]
		if !ok {
			continue
		}
		parentCode := strings.TrimSpace(parent.Code)
		if parentCode == "" || parentCode == code {
			continue
		}
		parentCodeOf[code] = parentCode
	}

	states := make(map[string]int, len(byCode))
	var plan KesTopicGenerationPlan
	var emit func(code string)
	emit = func(code string) {
		if states[code] == topicEmitDone || states[code] == topicEmitVisiting {
			return
		}
		states[code] = topicEmitVisiting
		parentCode := parentCodeOf[code]
		if parentCode != "" {
			if states[parentCode] == topicEmitVisiting {
				parentCode = ""
			} else {
				emit(parentCode)
			}
		}
		states[code] = topicEmitDone
		if _, ok := existing[code]; ok {
			return
		}
		element := byCode[code]
		plan.Create = append(plan.Create, KesTopicCreation{
			Code:       code,
			Title:      element.Title,
			ParentCode: parentCode,
			OrderIndex: element.OrderIndex,
		})
	}

	for _, element := range included {
		emit(element.Code)
	}

	for _, element := range included {
		if _, ok := existing[element.Code]; ok {
			plan.Skipped = append(plan.Skipped, element.Code)
		}
		if element.TopicID != nil {
			continue
		}
		plan.Bindings = append(plan.Bindings, KesTopicBinding{ElementID: element.ID, Code: element.Code})
	}

	return plan
}
