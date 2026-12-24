package content

import (
	"context"
	"errors"
	"math"
	"math/rand"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

func TestKimFopTopicsIntegration(t *testing.T) {
	databaseURL, _ := os.LookupEnv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL, 0, 2)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(pool.Close)

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("начать транзакцию: %v", err)
	}
	defer func() {
		_ = tx.Rollback(context.Background())
	}()

	service := NewService(NewPgRepository(), tx, txOnly{tx: tx}, clock.New(), rand.New(rand.NewSource(1)), discardLogger())
	prefix := "it_kim_fop_topics_" + uuid.Must(uuid.NewV7()).String()
	exam := createExam(t, ctx, service, prefix)
	year := createYear(t, ctx, service, exam.ID)
	kim1 := createKim(t, ctx, service, year.ID, 1, 1, AnswerTypeShort, 1)
	kim2 := createKim(t, ctx, service, year.ID, 2, 1, AnswerTypeShort, 1)
	kim3 := createKim(t, ctx, service, year.ID, 3, 1, AnswerTypeShort, 1)

	sectionTopic := createTopic(t, ctx, service, exam.ID, nil, prefix+"-section", "Раздел")
	topic := createTopic(t, ctx, service, exam.ID, &sectionTopic.ID, prefix+"-topic", "Крупная тема")
	subtopicA := createTopic(t, ctx, service, exam.ID, &topic.ID, prefix+"-sub-a", "Подтема A")
	subtopicB := createTopic(t, ctx, service, exam.ID, &topic.ID, prefix+"-sub-b", "Подтема B")
	subtopicC := createTopic(t, ctx, service, exam.ID, &topic.ID, prefix+"-sub-c", "Подтема C")
	subtopicOutside := createTopic(t, ctx, service, exam.ID, &topic.ID, prefix+"-sub-outside", "Вне поддерева")
	manualTopic := createTopic(t, ctx, service, exam.ID, &topic.ID, prefix+"-manual", "Ручная связь")

	otherExam := createExam(t, ctx, service, prefix+"_other")
	otherYear := createYear(t, ctx, service, otherExam.ID)
	_ = otherYear
	foreignTopic := createTopic(t, ctx, service, otherExam.ID, nil, prefix+"-foreign-section", "Чужой раздел")
	foreignTopic = createTopic(t, ctx, service, otherExam.ID, &foreignTopic.ID, prefix+"-foreign", "Чужая тема")

	if _, err := service.SetKimTopics(ctx, kim1.ID, []KimTopicInput{
		{TopicID: subtopicA.ID, Weight: 0.35},
		{TopicID: manualTopic.ID, Weight: 0.2},
	}); err != nil {
		t.Fatalf("задать существующие связи: %v", err)
	}

	now := time.Now().UTC()
	documentID := uuid.Must(uuid.NewV7())
	chapterID := uuid.Must(uuid.NewV7())
	targetID := uuid.Must(uuid.NewV7())
	paragraph1ID := uuid.Must(uuid.NewV7())
	paragraph2ID := uuid.Must(uuid.NewV7())
	siblingID := uuid.Must(uuid.NewV7())
	siblingChildID := uuid.Must(uuid.NewV7())
	emptyNodeID := uuid.Must(uuid.NewV7())

	if _, err := tx.Exec(ctx, `
INSERT INTO content.fop_documents (
    id, order_number, order_date, revision_date, source_file, source_title, total_pages, created_at, updated_at
) VALUES ($1, $2, $3, $4, 'fop.pdf', 'Приказ', 10, $5, $5)
`, documentID, prefix, time.Date(2023, 5, 18, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC), now); err != nil {
		t.Fatalf("создать документ ФОП: %v", err)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO content.fop_nodes (
    id, document_id, parent_id, node_type, source_id, code, order_index, heading, title, text, page_start, page_end, created_at, updated_at
) VALUES
    ($1, $8, NULL, 'chapter', $9, '19', 1, '19. Глава', '', '', 1, 10, $15, $15),
    ($2, $8, $1, 'section', $10, '19.1', 1, '19.1. Раздел', '', '', 1, 2, $15, $15),
    ($3, $8, $2, 'paragraph', $11, '19.1.p1', 1, '', '', 'Абзац 1', 1, 1, $15, $15),
    ($4, $8, $3, 'paragraph', $12, '19.1.p1.1', 1, '', '', 'Абзац 1.1', 1, 1, $15, $15),
    ($5, $8, $1, 'section', $13, '19.2', 2, '19.2. Раздел', '', '', 3, 4, $15, $15),
    ($6, $8, $5, 'paragraph', $14, '19.2.p1', 1, '', '', 'Абзац 2', 3, 3, $15, $15),
    ($7, $8, $1, 'section', $16, '19.3', 3, '19.3. Раздел', '', '', 5, 5, $15, $15)
`, chapterID, targetID, paragraph1ID, paragraph2ID, siblingID, siblingChildID, emptyNodeID,
		documentID, prefix+"-chapter", prefix+"-target", prefix+"-p1", prefix+"-p2",
		prefix+"-sibling", prefix+"-sibling-p1", now, prefix+"-empty"); err != nil {
		t.Fatalf("создать узлы ФОП: %v", err)
	}

	insertLink := func(nodeID uuid.UUID, sourceID string, topicID uuid.UUID, topicCode, weight string) {
		t.Helper()
		if _, err := tx.Exec(ctx, `
INSERT INTO content.fop_node_topics (
    id, fop_document_id, fop_node_id, fop_node_source_id, parent_source_id, topic_id, topic_code, coverage_weight, reason
) VALUES ($1, $2, $3, $4, '', $5, $6, $7::numeric, 'обоснование')
`, uuid.Must(uuid.NewV7()), documentID, nodeID, sourceID, topicID, topicCode, weight); err != nil {
			t.Fatalf("вставить связь разметки ФОП: %v", err)
		}
	}

	insertLink(targetID, prefix+"-target", subtopicC.ID, subtopicC.Code, "1.00")
	insertLink(paragraph1ID, prefix+"-p1", subtopicA.ID, subtopicA.Code, "0.75")
	insertLink(paragraph2ID, prefix+"-p2", subtopicB.ID, subtopicB.Code, "0.50")
	insertLink(paragraph2ID, prefix+"-p2", subtopicA.ID, subtopicA.Code, "0.25")
	insertLink(paragraph1ID, prefix+"-p1", sectionTopic.ID, sectionTopic.Code, "0.50")
	insertLink(paragraph1ID, prefix+"-p1", foreignTopic.ID, foreignTopic.Code, "1.00")
	insertLink(siblingChildID, prefix+"-sibling-p1", subtopicOutside.ID, subtopicOutside.Code, "1.00")

	insertElement := func(kimNumber int, contentCode string) {
		t.Helper()
		if _, err := tx.Exec(ctx, `
INSERT INTO content.kim_content_elements (id, exam_year_id, kim_number, fop_document_id, content_code)
VALUES ($1, $2, $3, $4, $5)
`, uuid.Must(uuid.NewV7()), year.ID, kimNumber, documentID, contentCode); err != nil {
			t.Fatalf("вставить связь КИМ и ФОП: %v", err)
		}
	}
	insertElement(1, "19.1")
	insertElement(3, "19.3")

	result, err := service.AttachKimTopicsFromFop(ctx, kim1.ID)
	if err != nil {
		t.Fatalf("привязать темы по ФОП: %v", err)
	}
	if result.Added != 2 || result.Existing != 1 {
		t.Fatalf("результат = %+v, ожидалось added=2 existing=1", result)
	}

	links, err := service.ListKimTopics(ctx, kim1.ID)
	if err != nil {
		t.Fatalf("прочитать связи тем: %v", err)
	}
	assertKimTopicWeights(t, links, map[uuid.UUID]float64{
		subtopicA.ID:   0.35,
		manualTopic.ID: 0.2,
		subtopicB.ID:   1,
		subtopicC.ID:   1,
	})

	repeated, err := service.AttachKimTopicsFromFop(ctx, kim1.ID)
	if err != nil {
		t.Fatalf("повторно привязать темы по ФОП: %v", err)
	}
	if repeated.Added != 0 || repeated.Existing != 3 {
		t.Fatalf("повторный результат = %+v, ожидалось added=0 existing=3", repeated)
	}
	links, err = service.ListKimTopics(ctx, kim1.ID)
	if err != nil {
		t.Fatalf("прочитать связи тем после повтора: %v", err)
	}
	assertKimTopicWeights(t, links, map[uuid.UUID]float64{
		subtopicA.ID:   0.35,
		manualTopic.ID: 0.2,
		subtopicB.ID:   1,
		subtopicC.ID:   1,
	})

	noCodes, err := service.AttachKimTopicsFromFop(ctx, kim2.ID)
	if err != nil {
		t.Fatalf("привязать темы без кодов ФОП: %v", err)
	}
	if noCodes.Added != 0 || noCodes.Existing != 0 {
		t.Fatalf("результат без кодов ФОП = %+v", noCodes)
	}

	noParagraphs, err := service.AttachKimTopicsFromFop(ctx, kim3.ID)
	if err != nil {
		t.Fatalf("привязать темы без размеченных абзацев: %v", err)
	}
	if noParagraphs.Added != 0 || noParagraphs.Existing != 0 {
		t.Fatalf("результат без размеченных абзацев = %+v", noParagraphs)
	}

	_, err = service.AttachKimTopicsFromFop(ctx, uuid.Must(uuid.NewV7()))
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("неизвестный номер КИМ: ошибка = %v, ожидалась ErrNotFound", err)
	}
}

func assertKimTopicWeights(t *testing.T, links []KimTopic, want map[uuid.UUID]float64) {
	t.Helper()
	if len(links) != len(want) {
		t.Fatalf("связей = %d, ожидалось %d: %+v", len(links), len(want), links)
	}
	for _, link := range links {
		weight, ok := want[link.TopicID]
		if !ok {
			t.Fatalf("лишняя связь темы %s", link.TopicID)
		}
		if math.Abs(link.Weight-weight) > 1e-9 {
			t.Fatalf("вес темы %s = %v, ожидался %v", link.TopicID, link.Weight, weight)
		}
	}
}
