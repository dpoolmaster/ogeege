package learning

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/clock"
)

func TestFilterExistingPlanItems(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	missingTopic := uuid.Must(uuid.NewV7())
	missingKim := uuid.Must(uuid.NewV7())

	structure := &examStructure{
		Topics: []content.Topic{{ID: topicID, Title: "Тема"}},
		Units:  map[uuid.UUID]bool{topicID: true},
		Kims:   []content.KimNumber{{ID: kimID, Number: 1}},
	}

	items := []PlanItem{
		{ID: uuid.Must(uuid.NewV7()), TopicID: &topicID},
		{ID: uuid.Must(uuid.NewV7()), KimNumberID: &kimID},
		{ID: uuid.Must(uuid.NewV7()), TopicID: &missingTopic},
		{ID: uuid.Must(uuid.NewV7()), KimNumberID: &missingKim},
	}

	filtered := filterExistingPlanItems(items, structure)
	if len(filtered) != 2 {
		t.Fatalf("осталось пунктов = %d, ожидалось 2: %+v", len(filtered), filtered)
	}
	for _, item := range filtered {
		if item.TopicID != nil && *item.TopicID == missingTopic {
			t.Fatal("пункт с отсутствующей темой не отфильтрован")
		}
		if item.KimNumberID != nil && *item.KimNumberID == missingKim {
			t.Fatal("пункт с отсутствующим номером КИМ не отфильтрован")
		}
	}
}

func TestBuildGapMapIgnoresMissingContent(t *testing.T) {
	topicID := uuid.Must(uuid.NewV7())
	kimID := uuid.Must(uuid.NewV7())
	missingTopic := uuid.Must(uuid.NewV7())
	missingKim := uuid.Must(uuid.NewV7())

	topics := []content.Topic{{ID: topicID, Title: "Тема"}}
	kims := []content.KimNumber{{ID: kimID, Number: 1}}
	links := []content.KimTopic{{KimNumberID: kimID, TopicID: topicID, Weight: 1}}

	topicMastery := map[uuid.UUID]TopicMastery{
		topicID:      {TopicID: topicID, Mastery: 0.5, Attempts: 3},
		missingTopic: {TopicID: missingTopic, Mastery: 0.9, Attempts: 5},
	}
	kimMastery := map[uuid.UUID]KimMastery{
		kimID:      {KimNumberID: kimID, Mastery: 0.5, Attempts: 3},
		missingKim: {KimNumberID: missingKim, Mastery: 0.9, Attempts: 5},
	}

	view := BuildGapMap(topics, map[uuid.UUID]bool{topicID: true}, kims, links, topicMastery, kimMastery, time.Now())
	if !view.HasData {
		t.Fatal("данные по существующему контенту не учтены")
	}
	if len(view.Topics) != 1 || len(view.KimNumbers) != 1 {
		t.Fatalf("карта содержит отсутствующий контент: %+v", view)
	}
}

func TestMaterializePlanDropsMissingContentOnReplan(t *testing.T) {
	now := time.Date(2026, time.November, 26, 12, 0, 0, 0, time.UTC)
	service := NewService(nil, nil, nil, clock.New(), nil, nil, nil, testLogger())

	missingTopic := uuid.Must(uuid.NewV7())
	oldWeek := Week{ID: uuid.Must(uuid.NewV7()), WeekStart: WeekStart(now), Phase: PhaseBase}
	oldItems := []PlanItem{{
		ID: uuid.Must(uuid.NewV7()), WeekID: oldWeek.ID, DayOfWeek: 1,
		Kind: KindTheory, TopicID: &missingTopic, TaskCount: 1, Status: ItemDone,
	}}
	blueprints := []WeekBlueprint{{
		WeekStart: WeekStart(now), Phase: PhaseBase,
		Items: []ItemBlueprint{{DayOfWeek: 1, Kind: KindTheory, TaskCount: 1}},
	}}
	plan := Plan{ID: uuid.Must(uuid.NewV7()), CreatedAt: now}

	_, items, err := service.materializePlan(plan, []Week{oldWeek}, oldItems, blueprints, &examStructure{})
	if err != nil {
		t.Fatalf("пересчёт плана: %v", err)
	}
	for _, item := range items {
		if item.TopicID != nil && *item.TopicID == missingTopic {
			t.Fatal("пункт по отсутствующей теме сохранён при пересчёте")
		}
	}
}
