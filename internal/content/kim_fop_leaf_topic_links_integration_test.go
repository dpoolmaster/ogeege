package content

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

func TestKimFopLeafTopicLinksIntegration(t *testing.T) {
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL, 0, 2)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(pool.Close)

	repo := NewPgRepository()
	now := time.Now().UTC()
	prefix := "kim-fop-leaf-" + uuid.Must(uuid.NewV7()).String()
	exam := &Exam{
		ID: uuid.Must(uuid.NewV7()), Code: "kim_fop_leaf_" + uuid.Must(uuid.NewV7()).String(),
		Title: "Листья ФОП и связи тем", Subject: "math", Status: StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	year := &ExamYear{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027, DurationMinutes: 235,
		Status: StatusDraft, CreatedAt: now, UpdatedAt: now,
	}
	kim := &KimNumber{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Number: 1, Part: 1,
		AnswerType: AnswerTypeShort, MaxPrimaryScore: 1, CreatedAt: now, UpdatedAt: now,
	}
	doc := &FopDocument{
		ID: uuid.Must(uuid.NewV7()), OrderNumber: prefix, OrderDate: time.Date(2023, 5, 18, 0, 0, 0, 0, time.UTC),
		RevisionDate: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC), SourceFile: "fop.pdf",
		SourceTitle: "Приказ", TotalPages: 10, CreatedAt: now, UpdatedAt: now,
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.fop_documents WHERE id = $1`, doc.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.kim_content_elements WHERE exam_year_id = $1`, year.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exam_years WHERE exam_id = $1`, exam.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exams WHERE id = $1`, exam.ID)
	})

	if err := repo.CreateExam(ctx, pool, exam); err != nil {
		t.Fatalf("создать трек: %v", err)
	}
	if err := repo.CreateExamYear(ctx, pool, year); err != nil {
		t.Fatalf("создать учебный год: %v", err)
	}
	if err := repo.CreateKimNumber(ctx, pool, kim); err != nil {
		t.Fatalf("создать номер КИМ: %v", err)
	}

	publishedTopic := &Topic{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: prefix + ".1", Title: "Опубликованная",
		OrderIndex: 1, NodeType: NodeTopic, CreatedAt: now, UpdatedAt: now,
	}
	publishedWithDraftTopic := &Topic{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: prefix + ".2", Title: "Опубликованная с черновиком",
		OrderIndex: 2, NodeType: NodeTopic, CreatedAt: now, UpdatedAt: now,
	}
	olderDraftTopic := &Topic{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: prefix + ".3", Title: "Черновик старше опубликованной",
		OrderIndex: 3, NodeType: NodeTopic, CreatedAt: now, UpdatedAt: now,
	}
	emptyTopic := &Topic{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: prefix + ".4", Title: "Пустая",
		OrderIndex: 4, NodeType: NodeTopic, CreatedAt: now, UpdatedAt: now,
	}
	unpublishedTopic := &Topic{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: prefix + ".5", Title: "Черновик",
		OrderIndex: 5, NodeType: NodeTopic, CreatedAt: now, UpdatedAt: now,
	}
	missingTopic := &Topic{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: prefix + ".6", Title: "Без теории",
		OrderIndex: 6, NodeType: NodeTopic, CreatedAt: now, UpdatedAt: now,
	}
	for _, topic := range []*Topic{publishedTopic, publishedWithDraftTopic, olderDraftTopic, emptyTopic, unpublishedTopic, missingTopic} {
		if err := repo.CreateTopic(ctx, pool, topic); err != nil {
			t.Fatalf("создать тему: %v", err)
		}
	}

	createTheory := func(topicID uuid.UUID, content string, version int, status Status) {
		t.Helper()
		if err := repo.CreateTheory(ctx, pool, &Theory{
			ID: uuid.Must(uuid.NewV7()), TopicID: topicID, ContentMD: content,
			Version: version, Status: status, CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatalf("создать теорию: %v", err)
		}
	}
	createTheory(publishedTopic.ID, "Опубликованный текст", 1, StatusPublished)
	createTheory(publishedWithDraftTopic.ID, "Опубликованный текст", 1, StatusPublished)
	createTheory(publishedWithDraftTopic.ID, "Более новый черновик", 2, StatusDraft)
	createTheory(olderDraftTopic.ID, "Старый черновик", 1, StatusDraft)
	createTheory(olderDraftTopic.ID, "Опубликованный текст", 2, StatusPublished)
	createTheory(emptyTopic.ID, " \n\t ", 1, StatusPublished)
	createTheory(emptyTopic.ID, "Более новый черновик", 2, StatusDraft)
	createTheory(unpublishedTopic.ID, "Только черновик", 1, StatusDraft)

	if err := repo.CreateFopDocument(ctx, pool, doc); err != nil {
		t.Fatalf("создать документ ФОП: %v", err)
	}
	rootID := uuid.Must(uuid.NewV7())
	sectionID := uuid.Must(uuid.NewV7())
	leafLinkedID := uuid.Must(uuid.NewV7())
	leafEmptyID := uuid.Must(uuid.NewV7())
	rootCode := prefix + "-root"
	sectionCode := prefix + "-section"
	nodes := []FopNode{
		{ID: rootID, DocumentID: doc.ID, NodeType: FopNodeChapter, SourceID: prefix + "-root", Code: rootCode, Title: "Глава", OrderIndex: 0, PageStart: 1, PageEnd: 10, CreatedAt: now, UpdatedAt: now},
		{ID: sectionID, DocumentID: doc.ID, ParentID: &rootID, NodeType: FopNodeSection, SourceID: prefix + "-section", Code: sectionCode, Title: "Раздел", OrderIndex: 1, PageStart: 1, PageEnd: 2, CreatedAt: now, UpdatedAt: now},
		{ID: leafLinkedID, DocumentID: doc.ID, ParentID: &sectionID, NodeType: FopNodeParagraph, SourceID: prefix + "-p1", Code: sectionCode + ".p1", Text: "Абзац со связями", OrderIndex: 1, PageStart: 1, PageEnd: 1, CreatedAt: now, UpdatedAt: now},
		{ID: leafEmptyID, DocumentID: doc.ID, ParentID: &sectionID, NodeType: FopNodeParagraph, SourceID: prefix + "-p2", Code: sectionCode + ".p2", Text: "Абзац без связей", OrderIndex: 2, PageStart: 2, PageEnd: 2, CreatedAt: now, UpdatedAt: now},
	}
	if err := repo.CreateFopNodes(ctx, pool, nodes); err != nil {
		t.Fatalf("создать узлы ФОП: %v", err)
	}
	if err := repo.ReplaceKimContentElements(ctx, pool, year.ID, []KimContentElement{{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, KimNumber: kim.Number,
		FopDocumentID: doc.ID, ContentCode: sectionCode,
	}}); err != nil {
		t.Fatalf("сохранить связь КИМ и ФОП: %v", err)
	}

	insertLink := func(node FopNode, topic *Topic) {
		t.Helper()
		if _, err := pool.Exec(ctx, `
INSERT INTO content.fop_node_topics (
    id, fop_document_id, fop_node_id, fop_node_source_id, topic_id, topic_code, coverage_weight, reason
) VALUES ($1, $2, $3, $4, $5, $6, 1.00, '')
`, uuid.Must(uuid.NewV7()), doc.ID, node.ID, node.SourceID, topic.ID, topic.Code); err != nil {
			t.Fatalf("вставить связь разметки ФОП: %v", err)
		}
	}
	leafLinked := nodes[2]
	insertLink(leafLinked, missingTopic)
	insertLink(leafLinked, unpublishedTopic)
	insertLink(leafLinked, publishedTopic)
	insertLink(leafLinked, publishedWithDraftTopic)
	insertLink(leafLinked, olderDraftTopic)
	insertLink(leafLinked, emptyTopic)
	// У нелистового узла связь есть, но в список она попадать не должна.
	insertLink(nodes[1], publishedTopic)

	codes, err := repo.ListKimFopCodes(ctx, pool, &year.ID)
	if err != nil {
		t.Fatalf("получить коды ФОП: %v", err)
	}
	if len(codes) != 1 || len(codes[0].Hierarchy) != 4 {
		t.Fatalf("коды ФОП = %+v", codes)
	}

	hierarchy := codes[0].Hierarchy
	byID := make(map[uuid.UUID]KimFopHierarchyNode, len(hierarchy))
	for _, node := range hierarchy {
		byID[node.ID] = node
	}
	if byID[rootID].IsLeaf || byID[sectionID].IsLeaf {
		t.Fatalf("нелистовые узлы помечены листьями: %+v", hierarchy)
	}
	if byID[sectionID].TopicLinks == nil || len(byID[sectionID].TopicLinks) != 0 {
		t.Fatalf("связи нелистового узла = %+v, ожидался пустой список", byID[sectionID].TopicLinks)
	}
	if !byID[leafLinkedID].IsLeaf || !byID[leafEmptyID].IsLeaf {
		t.Fatalf("листовые узлы не помечены: %+v", hierarchy)
	}
	wantLinks := []KimTopicLink{
		{TopicID: publishedTopic.ID, Code: publishedTopic.Code, TheoryState: TheoryStatePublished},
		{TopicID: publishedWithDraftTopic.ID, Code: publishedWithDraftTopic.Code, TheoryState: TheoryStatePublishedWithDraft},
		{TopicID: olderDraftTopic.ID, Code: olderDraftTopic.Code, TheoryState: TheoryStatePublished},
		{TopicID: emptyTopic.ID, Code: emptyTopic.Code, TheoryState: TheoryStateEmpty},
		{TopicID: unpublishedTopic.ID, Code: unpublishedTopic.Code, TheoryState: TheoryStateUnpublished},
		{TopicID: missingTopic.ID, Code: missingTopic.Code, TheoryState: TheoryStateMissing},
	}
	links := byID[leafLinkedID].TopicLinks
	if len(links) != len(wantLinks) {
		t.Fatalf("связи листового узла = %+v", links)
	}
	for i, want := range wantLinks {
		if links[i] != want {
			t.Fatalf("связь листа %d = %+v, ожидалось %+v", i, links[i], want)
		}
	}
	if byID[leafEmptyID].TopicLinks == nil || len(byID[leafEmptyID].TopicLinks) != 0 {
		t.Fatalf("связи листа без разметки = %+v, ожидался пустой список", byID[leafEmptyID].TopicLinks)
	}
}
