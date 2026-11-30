package content

import (
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPlanKesTopicGeneration(t *testing.T) {
	removedAt := time.Now().UTC()

	genSection, genChild1, genChild2 := mustUUID(t), mustUUID(t), mustUUID(t)

	repeatSection, repeatChild := mustUUID(t), mustUUID(t)
	repeatSectionTopic, repeatChildTopic := mustUUID(t), mustUUID(t)

	yearSection, yearChild, yearNewChild := mustUUID(t), mustUUID(t), mustUUID(t)
	yearSectionTopic, yearChildTopic := mustUUID(t), mustUUID(t)

	occupiedSection, occupiedChild := mustUUID(t), mustUUID(t)
	occupiedChildTopic := mustUUID(t)

	removedSection, removedElement := mustUUID(t), mustUUID(t)

	excludedParent, includedChild := mustUUID(t), mustUUID(t)

	manualSection, manualChild := mustUUID(t), mustUUID(t)
	manualTopic := mustUUID(t)

	orderChild, orderParent := mustUUID(t), mustUUID(t)

	deepSection, deepChild, deepGrandchild := mustUUID(t), mustUUID(t), mustUUID(t)

	tests := []struct {
		name     string
		elements []KesElement
		topics   []Topic
		want     KesTopicGenerationPlan
	}{
		{
			name: "генерация дерева тем",
			elements: []KesElement{
				{ID: genSection, Code: "1", Title: "Числа", Included: true, OrderIndex: 0},
				{ID: genChild1, ParentID: &genSection, Code: "1.1", Title: "Натуральные", Included: true, OrderIndex: 1},
				{ID: genChild2, ParentID: &genSection, Code: "1.2", Title: "Дроби", Included: true, OrderIndex: 2},
			},
			want: KesTopicGenerationPlan{
				Create: []KesTopicCreation{
					{Code: "1", Title: "Числа", ParentCode: "", OrderIndex: 0},
					{Code: "1.1", Title: "Натуральные", ParentCode: "1", OrderIndex: 1},
					{Code: "1.2", Title: "Дроби", ParentCode: "1", OrderIndex: 2},
				},
				Bindings: []KesTopicBinding{
					{ElementID: genSection, Code: "1"},
					{ElementID: genChild1, Code: "1.1"},
					{ElementID: genChild2, Code: "1.2"},
				},
			},
		},
		{
			name: "повторная генерация без изменений",
			elements: []KesElement{
				{ID: repeatSection, Code: "1", Title: "Числа", Included: true, OrderIndex: 0, TopicID: &repeatSectionTopic},
				{ID: repeatChild, ParentID: &repeatSection, Code: "1.1", Title: "Натуральные", Included: true, OrderIndex: 1, TopicID: &repeatChildTopic},
			},
			topics: []Topic{
				{ID: repeatSectionTopic, Code: "1"},
				{ID: repeatChildTopic, Code: "1.1"},
			},
			want: KesTopicGenerationPlan{
				Skipped: []string{"1", "1.1"},
			},
		},
		{
			name: "снимок другого года добавляет только новые коды",
			elements: []KesElement{
				{ID: yearSection, Code: "1", Title: "Числа", Included: true, OrderIndex: 0},
				{ID: yearChild, ParentID: &yearSection, Code: "1.1", Title: "Натуральные", Included: true, OrderIndex: 1},
				{ID: yearNewChild, ParentID: &yearSection, Code: "1.3", Title: "Проценты", Included: true, OrderIndex: 2},
			},
			topics: []Topic{
				{ID: yearSectionTopic, Code: "1"},
				{ID: yearChildTopic, Code: "1.1"},
			},
			want: KesTopicGenerationPlan{
				Create: []KesTopicCreation{
					{Code: "1.3", Title: "Проценты", ParentCode: "1", OrderIndex: 2},
				},
				Skipped: []string{"1", "1.1"},
				Bindings: []KesTopicBinding{
					{ElementID: yearSection, Code: "1"},
					{ElementID: yearChild, Code: "1.1"},
					{ElementID: yearNewChild, Code: "1.3"},
				},
			},
		},
		{
			name: "занятый код пропускает тему, но привязывает элемент",
			elements: []KesElement{
				{ID: occupiedSection, Code: "1", Title: "Числа", Included: true, OrderIndex: 0},
				{ID: occupiedChild, ParentID: &occupiedSection, Code: "1.1", Title: "Натуральные", Included: true, OrderIndex: 1},
			},
			topics: []Topic{
				{ID: occupiedChildTopic, Code: "1.1"},
			},
			want: KesTopicGenerationPlan{
				Create: []KesTopicCreation{
					{Code: "1", Title: "Числа", ParentCode: "", OrderIndex: 0},
				},
				Skipped: []string{"1.1"},
				Bindings: []KesTopicBinding{
					{ElementID: occupiedSection, Code: "1"},
					{ElementID: occupiedChild, Code: "1.1"},
				},
			},
		},
		{
			name: "удалённый и исключённый элементы не создают темы",
			elements: []KesElement{
				{ID: removedSection, Code: "1", Title: "Числа", Included: true, OrderIndex: 0},
				{ID: removedElement, Code: "2", Title: "Удалено", Included: true, OrderIndex: 1, RemovedAt: &removedAt},
				{ID: mustUUID(t), Code: "3", Title: "Исключено", Included: false, OrderIndex: 2},
			},
			want: KesTopicGenerationPlan{
				Create: []KesTopicCreation{
					{Code: "1", Title: "Числа", ParentCode: "", OrderIndex: 0},
				},
				Bindings: []KesTopicBinding{
					{ElementID: removedSection, Code: "1"},
				},
			},
		},
		{
			name: "исключённый родитель делает тему корневой",
			elements: []KesElement{
				{ID: excludedParent, Code: "1", Title: "Числа", Included: false, OrderIndex: 0},
				{ID: includedChild, ParentID: &excludedParent, Code: "1.1", Title: "Натуральные", Included: true, OrderIndex: 1},
			},
			want: KesTopicGenerationPlan{
				Create: []KesTopicCreation{
					{Code: "1.1", Title: "Натуральные", ParentCode: "", OrderIndex: 1},
				},
				Bindings: []KesTopicBinding{
					{ElementID: includedChild, Code: "1.1"},
				},
			},
		},
		{
			name: "ручная привязка не переопределяется",
			elements: []KesElement{
				{ID: manualSection, Code: "1", Title: "Числа", Included: true, OrderIndex: 0},
				{ID: manualChild, ParentID: &manualSection, Code: "1.1", Title: "Натуральные", Included: true, OrderIndex: 1, TopicID: &manualTopic},
			},
			want: KesTopicGenerationPlan{
				Create: []KesTopicCreation{
					{Code: "1", Title: "Числа", ParentCode: "", OrderIndex: 0},
					{Code: "1.1", Title: "Натуральные", ParentCode: "1", OrderIndex: 1},
				},
				Bindings: []KesTopicBinding{
					{ElementID: manualSection, Code: "1"},
				},
			},
		},
		{
			name: "родитель создаётся раньше ребёнка при обратном порядке",
			elements: []KesElement{
				{ID: orderChild, ParentID: &orderParent, Code: "1.1", Title: "Натуральные", Included: true, OrderIndex: 1},
				{ID: orderParent, Code: "1", Title: "Числа", Included: true, OrderIndex: 0},
			},
			want: KesTopicGenerationPlan{
				Create: []KesTopicCreation{
					{Code: "1", Title: "Числа", ParentCode: "", OrderIndex: 0},
					{Code: "1.1", Title: "Натуральные", ParentCode: "1", OrderIndex: 1},
				},
				Bindings: []KesTopicBinding{
					{ElementID: orderChild, Code: "1.1"},
					{ElementID: orderParent, Code: "1"},
				},
			},
		},
		{
			name: "любая глубина дерева",
			elements: []KesElement{
				{ID: deepSection, Code: "1", Title: "Числа", Included: true, OrderIndex: 0},
				{ID: deepChild, ParentID: &deepSection, Code: "1.1", Title: "Натуральные", Included: true, OrderIndex: 1},
				{ID: deepGrandchild, ParentID: &deepChild, Code: "1.1.1", Title: "Простые", Included: true, OrderIndex: 2},
			},
			want: KesTopicGenerationPlan{
				Create: []KesTopicCreation{
					{Code: "1", Title: "Числа", ParentCode: "", OrderIndex: 0},
					{Code: "1.1", Title: "Натуральные", ParentCode: "1", OrderIndex: 1},
					{Code: "1.1.1", Title: "Простые", ParentCode: "1.1", OrderIndex: 2},
				},
				Bindings: []KesTopicBinding{
					{ElementID: deepSection, Code: "1"},
					{ElementID: deepChild, Code: "1.1"},
					{ElementID: deepGrandchild, Code: "1.1.1"},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := PlanKesTopicGeneration(tt.elements, tt.topics)
			assertGenerationPlan(t, got, tt.want)
		})
	}
}

func assertGenerationPlan(t *testing.T, got, want KesTopicGenerationPlan) {
	t.Helper()
	if !reflect.DeepEqual(got.Create, want.Create) {
		t.Fatalf("создаваемые темы = %+v, ожидалось %+v", got.Create, want.Create)
	}
	if !reflect.DeepEqual(got.Skipped, want.Skipped) {
		t.Fatalf("пропущенные коды = %+v, ожидалось %+v", got.Skipped, want.Skipped)
	}
	if !reflect.DeepEqual(got.Bindings, want.Bindings) {
		t.Fatalf("привязки = %+v, ожидалось %+v", got.Bindings, want.Bindings)
	}
}

func mustUUID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("сгенерировать UUID: %v", err)
	}

	return id
}
