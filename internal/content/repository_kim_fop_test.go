package content

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestListFopCodeOccurrencesEmptyCodes(t *testing.T) {
	repo := NewPgRepository()
	result, err := repo.ListFopCodeOccurrences(context.Background(), nil, nil)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if len(result) != 0 {
		t.Fatalf("результат = %+v, ожидался пустой список", result)
	}
}

func TestApplyKimFopTopicLinks(t *testing.T) {
	leafOne := uuid.Must(uuid.NewV7())
	leafWithoutLinks := uuid.Must(uuid.NewV7())
	nonLeaf := uuid.Must(uuid.NewV7())
	topicA := uuid.Must(uuid.NewV7())
	topicB := uuid.Must(uuid.NewV7())
	topicC := uuid.Must(uuid.NewV7())
	topicD := uuid.Must(uuid.NewV7())

	key := kimFopHierarchyKey{kimNumberID: uuid.Must(uuid.NewV7()), code: "1.1"}
	hierarchies := map[kimFopHierarchyKey][]KimFopHierarchyNode{
		key: {
			{ID: nonLeaf, Code: "1", IsLeaf: false},
			{ID: leafOne, Code: "1.1", IsLeaf: true},
			{ID: leafWithoutLinks, Code: "1.2", IsLeaf: true},
		},
	}
	rows := []kimFopNodeTopicRow{
		{nodeID: leafOne, topicID: topicB, code: "2.2", theoryState: TheoryStateEmpty},
		{nodeID: leafOne, topicID: topicA, code: "1.1", theoryState: TheoryStatePublished},
		{nodeID: leafOne, topicID: topicB, code: "2.2", theoryState: TheoryStateEmpty},
		{nodeID: leafOne, topicID: topicC, code: "1.2", theoryState: TheoryStateMissing},
		{nodeID: leafOne, topicID: topicD, code: "1.3", theoryState: TheoryStatePublishedWithDraft},
		{nodeID: nonLeaf, topicID: topicA, code: "1.1", theoryState: TheoryStatePublished},
	}

	applyKimFopTopicLinks(hierarchies, groupKimFopTopicLinks(rows))

	nodes := hierarchies[key]
	if nodes[0].TopicLinks == nil || len(nodes[0].TopicLinks) != 0 {
		t.Fatalf("связи нелистового узла = %+v, ожидался пустой список", nodes[0].TopicLinks)
	}
	wantLeaf := []KimTopicLink{
		{TopicID: topicA, Code: "1.1", TheoryState: TheoryStatePublished},
		{TopicID: topicC, Code: "1.2", TheoryState: TheoryStateMissing},
		{TopicID: topicD, Code: "1.3", TheoryState: TheoryStatePublishedWithDraft},
		{TopicID: topicB, Code: "2.2", TheoryState: TheoryStateEmpty},
	}
	if len(nodes[1].TopicLinks) != len(wantLeaf) {
		t.Fatalf("связи листа = %+v", nodes[1].TopicLinks)
	}
	for i, want := range wantLeaf {
		if nodes[1].TopicLinks[i] != want {
			t.Fatalf("связь листа %d = %+v, ожидалось %+v", i, nodes[1].TopicLinks[i], want)
		}
	}
	if nodes[2].TopicLinks == nil || len(nodes[2].TopicLinks) != 0 {
		t.Fatalf("связи листа без разметки = %+v, ожидался пустой список", nodes[2].TopicLinks)
	}
}
