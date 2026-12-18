package learning

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/clock"
)

type pagedContentProvider struct {
	fakeContentProvider
	allTopics []content.Topic
	unitIDs   []uuid.UUID
}

func (f *pagedContentProvider) ListTopics(_ context.Context, filter content.TopicFilter) ([]content.Topic, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = contentPageLimit
	}
	start := 0
	if filter.Cursor != uuid.Nil {
		for index, topic := range f.allTopics {
			if topic.ID == filter.Cursor {
				start = index + 1
				break
			}
		}
	}
	end := start + limit
	if end > len(f.allTopics) {
		end = len(f.allTopics)
	}

	return f.allTopics[start:end], nil
}

func (f *pagedContentProvider) ListLearningUnits(context.Context, uuid.UUID, []string) ([]uuid.UUID, error) {
	return f.unitIDs, nil
}

func TestLoadStructureLoadsAllTopics(t *testing.T) {
	exam := content.Exam{ID: uuid.Must(uuid.NewV7()), Code: "math", Status: content.StatusPublished}
	year := content.ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027, Status: content.StatusPublished}

	topics := make([]content.Topic, 0, contentPageLimit+5)
	unitIDs := make([]uuid.UUID, 0, contentPageLimit+5)
	for index := 0; index < contentPageLimit+5; index++ {
		topic := content.Topic{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: uuid.Must(uuid.NewV7()).String(), Title: "Тема"}
		topics = append(topics, topic)
		unitIDs = append(unitIDs, topic.ID)
	}

	provider := &pagedContentProvider{
		fakeContentProvider: fakeContentProvider{exam: exam, year: year},
		allTopics:           topics,
		unitIDs:             unitIDs,
	}
	service := NewService(nil, nil, nil, clock.New(), nil, provider, nil, testLogger())

	structure, err := service.loadStructure(context.Background(), exam.ID, &year)
	if err != nil {
		t.Fatalf("загрузить структуру: %v", err)
	}
	if len(structure.Topics) != len(topics) {
		t.Fatalf("тем = %d, ожидалось %d", len(structure.Topics), len(topics))
	}
	if len(structure.Units) != len(unitIDs) {
		t.Fatalf("единиц = %d, ожидалось %d", len(structure.Units), len(unitIDs))
	}
}

func TestBuildPrioritiesSkipsNonUnits(t *testing.T) {
	now := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	unit := content.Topic{ID: uuid.Must(uuid.NewV7()), Title: "Единица", OrderIndex: 1}
	empty := content.Topic{ID: uuid.Must(uuid.NewV7()), Title: "Пустая тема", OrderIndex: 2}
	section := content.Topic{ID: uuid.Must(uuid.NewV7()), Title: "Раздел", OrderIndex: 3}

	units := map[uuid.UUID]bool{unit.ID: true}
	weights := map[uuid.UUID]float64{unit.ID: 1, empty.ID: 1, section.ID: 1}

	priorities := BuildPriorities([]content.Topic{section, unit, empty}, units, weights, nil, now)
	if len(priorities) != 1 || priorities[0].TopicID != unit.ID {
		t.Fatalf("приоритеты = %+v, ожидалась только учебная единица", priorities)
	}
}

func TestBuildGapMapSkipsNonUnits(t *testing.T) {
	unit := content.Topic{ID: uuid.Must(uuid.NewV7()), Title: "Единица", OrderIndex: 1}
	parent := content.Topic{ID: uuid.Must(uuid.NewV7()), Title: "Родитель без заданий", OrderIndex: 2}
	section := content.Topic{ID: uuid.Must(uuid.NewV7()), Title: "Раздел", OrderIndex: 3}
	kim := content.KimNumber{ID: uuid.Must(uuid.NewV7()), Number: 1}

	view := BuildGapMap(
		[]content.Topic{parent, unit, section},
		map[uuid.UUID]bool{unit.ID: true},
		[]content.KimNumber{kim},
		nil, nil, nil, time.Now(),
	)
	if len(view.Topics) != 1 || view.Topics[0] != unit.Title {
		t.Fatalf("строки карты = %v, ожидалась только учебная единица", view.Topics)
	}
}

func TestFilterExistingPlanItemsDropsNonUnits(t *testing.T) {
	unitID := uuid.Must(uuid.NewV7())
	emptyID := uuid.Must(uuid.NewV7())

	structure := &examStructure{
		Topics: []content.Topic{{ID: unitID}, {ID: emptyID}},
		Units:  map[uuid.UUID]bool{unitID: true},
	}
	items := []PlanItem{
		{ID: uuid.Must(uuid.NewV7()), TopicID: &unitID},
		{ID: uuid.Must(uuid.NewV7()), TopicID: &emptyID},
	}

	filtered := filterExistingPlanItems(items, structure)
	if len(filtered) != 1 || filtered[0].TopicID == nil || *filtered[0].TopicID != unitID {
		t.Fatalf("пункты = %+v, ожидался только пункт учебной единицы", filtered)
	}
}

func TestMaterializePlanKeepsHistoricalNonUnit(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	service := NewService(nil, nil, nil, clock.New(), nil, nil, nil, testLogger())

	oldTopic := content.Topic{ID: uuid.Must(uuid.NewV7()), Title: "Переставшая быть единицей"}
	unitTopic := content.Topic{ID: uuid.Must(uuid.NewV7()), Title: "Единица"}
	pastWeek := Week{ID: uuid.Must(uuid.NewV7()), WeekStart: WeekStart(now.AddDate(0, 0, -7)), Phase: PhaseBase}
	doneID := uuid.Must(uuid.NewV7())
	pendingID := uuid.Must(uuid.NewV7())
	oldItems := []PlanItem{
		{ID: doneID, WeekID: pastWeek.ID, DayOfWeek: 1, Kind: KindTheory, TopicID: &oldTopic.ID, TaskCount: 1, Status: ItemDone},
		{ID: pendingID, WeekID: pastWeek.ID, DayOfWeek: 2, Kind: KindPractice, TopicID: &oldTopic.ID, TaskCount: 1, Status: ItemPending},
	}
	blueprints := []WeekBlueprint{{
		WeekStart: WeekStart(now),
		Phase:     PhaseBase,
		Items:     []ItemBlueprint{{DayOfWeek: 1, Kind: KindPractice, TopicID: &unitTopic.ID, TaskCount: 1}},
	}}
	structure := &examStructure{
		Topics: []content.Topic{oldTopic, unitTopic},
		Units:  map[uuid.UUID]bool{unitTopic.ID: true},
	}

	_, items, err := service.materializePlan(Plan{ID: uuid.Must(uuid.NewV7()), CreatedAt: now}, []Week{pastWeek}, oldItems, blueprints, structure)
	if err != nil {
		t.Fatalf("пересчитать план: %v", err)
	}

	seenDone := false
	for _, item := range items {
		if item.TopicID == nil || *item.TopicID != oldTopic.ID {
			continue
		}
		if item.Status != ItemDone {
			t.Fatal("будущий пункт на переставшей быть единицей теме не должен сохраняться")
		}
		seenDone = true
	}
	if !seenDone {
		t.Fatal("прошедший выполненный пункт должен сохраняться в истории")
	}
}

func TestPlanDoesNotReferenceEmptyUnit(t *testing.T) {
	now := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	empty := content.Topic{ID: uuid.Must(uuid.NewV7()), Title: "Пустая тема", OrderIndex: 1}
	priorities := BuildPriorities([]content.Topic{empty}, map[uuid.UUID]bool{}, map[uuid.UUID]float64{empty.ID: 1}, nil, now)

	weeks := BuildWeekBlueprints(now, now.AddDate(0, 0, 14), 600, priorities, true, nil)
	for _, week := range weeks {
		for _, item := range week.Items {
			if item.TopicID != nil && *item.TopicID == empty.ID {
				t.Fatal("план ссылается на узел без опубликованных заданий")
			}
		}
	}
}

type extendedOnlyContentProvider struct {
	fakeContentProvider
	extendedTopicID uuid.UUID
	lastKinds       []string
}

func (f *extendedOnlyContentProvider) ListLearningUnits(_ context.Context, _ uuid.UUID, kinds []string) ([]uuid.UUID, error) {
	f.lastKinds = kinds
	for _, kind := range kinds {
		if kind == "extended" {
			return []uuid.UUID{f.extendedTopicID}, nil
		}
	}

	return nil, nil
}

func TestLoadStructureTreatsExtendedOnlyTopicAsUnit(t *testing.T) {
	exam := content.Exam{ID: uuid.Must(uuid.NewV7()), Code: "math", Status: content.StatusPublished}
	year := content.ExamYear{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027, Status: content.StatusPublished}
	topic := content.Topic{ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Title: "Тема только с частью 2"}
	provider := &extendedOnlyContentProvider{
		fakeContentProvider: fakeContentProvider{exam: exam, year: year, topics: []content.Topic{topic}},
		extendedTopicID:     topic.ID,
	}
	service := NewService(nil, nil, nil, clock.New(), nil, provider, nil, testLogger())

	structure, err := service.loadStructure(context.Background(), exam.ID, &year)
	if err != nil {
		t.Fatalf("загрузить структуру: %v", err)
	}
	if !structure.Units[topic.ID] {
		t.Fatal("тема только с развёрнутыми заданиями должна быть учебной единицей")
	}
	found := false
	for _, kind := range provider.lastKinds {
		if kind == "extended" {
			found = true
		}
	}
	if !found {
		t.Fatalf("загрузка единиц должна учитывать тип extended, kinds = %v", provider.lastKinds)
	}
}
