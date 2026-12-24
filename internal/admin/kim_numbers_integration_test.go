package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"oge-ege/internal/auth"
	"oge-ege/internal/content"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/db"
)

type queryCounter struct {
	count atomic.Int64
}

func (c *queryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.count.Add(1)
	return ctx
}

func (c *queryCounter) TraceQueryEnd(_ context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {}

func openTestPoolWithTracer(t *testing.T, databaseURL string, tracer pgx.QueryTracer) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatalf("разобрать TEST_DATABASE_URL: %v", err)
	}
	cfg.MinConns = 0
	cfg.MaxConns = 2
	cfg.ConnConfig.Tracer = tracer
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatalf("открыть пул: %v", err)
	}
	t.Cleanup(pool.Close)

	return pool
}

func TestKimNumbersFopLeafQueryCountIntegration(t *testing.T) {
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}

	ctx := context.Background()
	counter := &queryCounter{}
	pool := openTestPoolWithTracer(t, databaseURL, counter)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	clk := clock.New()
	tx := db.NewTxManager(pool)
	contentRepo := content.NewPgRepository()
	contentService := content.NewService(contentRepo, pool, tx, clk, nil, logger)
	adminService := NewService(contentService, nil, NewPgRepository(), pool, tx, clk, logger)

	now := time.Now().UTC()
	prefix := "kim-fop-leaf-it-" + uuid.Must(uuid.NewV7()).String()
	exam := &content.Exam{
		ID: uuid.Must(uuid.NewV7()), Code: prefix, Title: "Листья ФОП",
		Subject: "math", Status: content.StatusPublished, CreatedAt: now, UpdatedAt: now,
	}
	year := &content.ExamYear{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027, DurationMinutes: 235,
		Status: content.StatusPublished, CreatedAt: now, UpdatedAt: now,
	}
	kim := &content.KimNumber{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Number: 1, Part: 1,
		AnswerType: content.AnswerTypeShort, MaxPrimaryScore: 2, CreatedAt: now, UpdatedAt: now,
	}
	doc := &content.FopDocument{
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

	if err := contentRepo.CreateExam(ctx, pool, exam); err != nil {
		t.Fatalf("создать трек: %v", err)
	}
	if err := contentRepo.CreateExamYear(ctx, pool, year); err != nil {
		t.Fatalf("создать учебный год: %v", err)
	}
	if err := contentRepo.CreateKimNumber(ctx, pool, kim); err != nil {
		t.Fatalf("создать номер КИМ: %v", err)
	}
	topics := make([]*content.Topic, 0, 3)
	for i := 1; i <= 3; i++ {
		topic := &content.Topic{
			ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: fmt.Sprintf("%s.t%d", prefix, i),
			Title: "Тема", OrderIndex: i, NodeType: content.NodeTopic, CreatedAt: now, UpdatedAt: now,
		}
		if err := contentRepo.CreateTopic(ctx, pool, topic); err != nil {
			t.Fatalf("создать тему: %v", err)
		}
		topics = append(topics, topic)
	}
	if err := contentRepo.CreateTheory(ctx, pool, &content.Theory{
		ID: uuid.Must(uuid.NewV7()), TopicID: topics[0].ID, ContentMD: "Текст теории",
		Version: 1, Status: content.StatusPublished, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("создать теорию: %v", err)
	}
	if err := contentRepo.CreateFopDocument(ctx, pool, doc); err != nil {
		t.Fatalf("создать документ ФОП: %v", err)
	}
	rootID := uuid.Must(uuid.NewV7())
	sectionID := uuid.Must(uuid.NewV7())
	sectionCode := prefix + "-section"
	nodes := []content.FopNode{
		{ID: rootID, DocumentID: doc.ID, NodeType: content.FopNodeChapter, SourceID: prefix + "-root", Code: prefix + "-root", Title: "Глава", OrderIndex: 0, PageStart: 1, PageEnd: 10, CreatedAt: now, UpdatedAt: now},
		{ID: sectionID, DocumentID: doc.ID, ParentID: &rootID, NodeType: content.FopNodeSection, SourceID: prefix + "-section", Code: sectionCode, Title: "Раздел", OrderIndex: 1, PageStart: 1, PageEnd: 3, CreatedAt: now, UpdatedAt: now},
	}
	if err := contentRepo.CreateFopNodes(ctx, pool, nodes); err != nil {
		t.Fatalf("создать узлы ФОП: %v", err)
	}
	if err := contentRepo.ReplaceKimContentElements(ctx, pool, year.ID, []content.KimContentElement{{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, KimNumber: kim.Number,
		FopDocumentID: doc.ID, ContentCode: sectionCode,
	}}); err != nil {
		t.Fatalf("сохранить связь КИМ и ФОП: %v", err)
	}

	insertLink := func(node content.FopNode, topic *content.Topic) {
		t.Helper()
		if _, err := pool.Exec(ctx, `
INSERT INTO content.fop_node_topics (
    id, fop_document_id, fop_node_id, fop_node_source_id, topic_id, topic_code, coverage_weight, reason
) VALUES ($1, $2, $3, $4, $5, $6, 1.00, '')
`, uuid.Must(uuid.NewV7()), doc.ID, node.ID, node.SourceID, topic.ID, topic.Code); err != nil {
			t.Fatalf("вставить связь разметки ФОП: %v", err)
		}
	}
	addLeaf := func(index int) content.FopNode {
		node := content.FopNode{
			ID: uuid.Must(uuid.NewV7()), DocumentID: doc.ID, ParentID: &sectionID,
			NodeType: content.FopNodeParagraph, SourceID: fmt.Sprintf("%s-p%d", prefix, index),
			Code: fmt.Sprintf("%s.p%d", sectionCode, index), Text: "Абзац",
			OrderIndex: index, PageStart: 1, PageEnd: 1, CreatedAt: now, UpdatedAt: now,
		}
		if err := contentRepo.CreateFopNodes(ctx, pool, []content.FopNode{node}); err != nil {
			t.Fatalf("создать листовой узел ФОП: %v", err)
		}
		return node
	}

	firstLeaf := addLeaf(1)
	insertLink(firstLeaf, topics[0])

	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		auth.WithUser(c, methodist)
		c.Next()
	})
	handler := NewHandler(contentService, adminService, nil, logger)
	handler.Register(router.Group("/api/admin"))

	measure := func() int64 {
		t.Helper()
		counter.count.Store(0)
		rec := perform(t, router, http.MethodGet, "/api/admin/kim-numbers?exam_year_id="+year.ID.String(), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
		}
		return counter.count.Load()
	}
	first := measure()

	for index := 2; index <= 6; index++ {
		leaf := addLeaf(index)
		for _, topic := range topics {
			insertLink(leaf, topic)
		}
	}
	second := measure()

	if first != second || first != 6 {
		t.Fatalf("SQL-запросов = %d и %d, ожидалось по 6 на список с кодами и иерархией ФОП", first, second)
	}
}

func TestKimNumbersListIntegration(t *testing.T) {
	databaseURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}

	ctx := context.Background()
	counter := &queryCounter{}
	pool := openTestPoolWithTracer(t, databaseURL, counter)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	clk := clock.New()
	tx := db.NewTxManager(pool)
	contentRepo := content.NewPgRepository()
	contentService := content.NewService(contentRepo, pool, tx, clk, nil, logger)
	adminService := NewService(contentService, nil, NewPgRepository(), pool, tx, clk, logger)

	now := time.Now().UTC()
	prefix := "kim-list-it-" + uuid.Must(uuid.NewV7()).String()
	exam := &content.Exam{
		ID: uuid.Must(uuid.NewV7()), Code: prefix, Title: "Список номеров", Subject: "math",
		Status: content.StatusPublished, CreatedAt: now, UpdatedAt: now,
	}
	year := &content.ExamYear{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Year: 2027, DurationMinutes: 235,
		Status: content.StatusPublished, CreatedAt: now, UpdatedAt: now,
	}
	kim := &content.KimNumber{
		ID: uuid.Must(uuid.NewV7()), ExamYearID: year.ID, Number: 1, Part: 1,
		AnswerType: content.AnswerTypeShort, MaxPrimaryScore: 2, CreatedAt: now, UpdatedAt: now,
	}
	publishedTopic := &content.Topic{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: prefix + ".published", Title: "С теорией",
		OrderIndex: 1, NodeType: content.NodeTopic, CreatedAt: now, UpdatedAt: now,
	}
	publishedWithDraftTopic := &content.Topic{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: prefix + ".published-draft", Title: "С черновиком",
		OrderIndex: 2, NodeType: content.NodeTopic, CreatedAt: now, UpdatedAt: now,
	}
	missingTopic := &content.Topic{
		ID: uuid.Must(uuid.NewV7()), ExamID: exam.ID, Code: prefix + ".missing", Title: "Без теории",
		OrderIndex: 3, NodeType: content.NodeTopic, CreatedAt: now, UpdatedAt: now,
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM content.exams WHERE id = $1`, exam.ID)
	})

	if err := contentRepo.CreateExam(ctx, pool, exam); err != nil {
		t.Fatalf("создать трек: %v", err)
	}
	if err := contentRepo.CreateExamYear(ctx, pool, year); err != nil {
		t.Fatalf("создать учебный год: %v", err)
	}
	if err := contentRepo.CreateKimNumber(ctx, pool, kim); err != nil {
		t.Fatalf("создать номер КИМ: %v", err)
	}
	for _, topic := range []*content.Topic{publishedTopic, publishedWithDraftTopic, missingTopic} {
		if err := contentRepo.CreateTopic(ctx, pool, topic); err != nil {
			t.Fatalf("создать тему: %v", err)
		}
		if err := contentRepo.EnsureKimTopic(ctx, pool, kim.ID, topic.ID, 0); err != nil {
			t.Fatalf("связать тему: %v", err)
		}
	}
	if err := contentRepo.CreateTheory(ctx, pool, &content.Theory{
		ID: uuid.Must(uuid.NewV7()), TopicID: publishedTopic.ID, ContentMD: "Текст теории",
		Version: 1, Status: content.StatusPublished, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("создать теорию: %v", err)
	}
	if err := contentRepo.CreateTheory(ctx, pool, &content.Theory{
		ID: uuid.Must(uuid.NewV7()), TopicID: publishedWithDraftTopic.ID, ContentMD: "Текст теории",
		Version: 1, Status: content.StatusPublished, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("создать опубликованную теорию: %v", err)
	}
	if err := contentRepo.CreateTheory(ctx, pool, &content.Theory{
		ID: uuid.Must(uuid.NewV7()), TopicID: publishedWithDraftTopic.ID, ContentMD: "Новый черновик",
		Version: 2, Status: content.StatusDraft, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("создать черновик теории: %v", err)
	}

	methodist := &auth.User{ID: uuid.Must(uuid.NewV7()), Email: "methodist@example.ru", Role: auth.RoleMethodist, Status: auth.StatusActive}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		auth.WithUser(c, methodist)
		c.Next()
	})
	handler := NewHandler(contentService, adminService, nil, logger)
	handler.Register(router.Group("/api/admin"))

	counter.count.Store(0)
	rec := perform(t, router, http.MethodGet, "/api/admin/kim-numbers?exam_year_id="+year.ID.String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, тело = %s", rec.Code, rec.Body.String())
	}
	if got := counter.count.Load(); got != 3 {
		t.Fatalf("SQL-запросов = %d, ожидалось 3", got)
	}

	var body struct {
		Items []struct {
			ID         uuid.UUID              `json:"id"`
			TopicLinks []kimTopicLinkResponse `json:"topic_links"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("ответ не JSON: %v", err)
	}
	if len(body.Items) != 1 || body.Items[0].ID != kim.ID || len(body.Items[0].TopicLinks) != 3 {
		t.Fatalf("ответ списка = %+v", body)
	}
	links := make(map[uuid.UUID]kimTopicLinkResponse, len(body.Items[0].TopicLinks))
	for _, link := range body.Items[0].TopicLinks {
		links[link.TopicID] = link
	}
	if links[publishedTopic.ID] != (kimTopicLinkResponse{TopicID: publishedTopic.ID, Code: publishedTopic.Code, TheoryState: "published"}) {
		t.Fatalf("ссылка опубликованной темы = %+v", links[publishedTopic.ID])
	}
	if links[publishedWithDraftTopic.ID] != (kimTopicLinkResponse{TopicID: publishedWithDraftTopic.ID, Code: publishedWithDraftTopic.Code, TheoryState: "published_with_draft"}) {
		t.Fatalf("ссылка темы с черновиком = %+v", links[publishedWithDraftTopic.ID])
	}
	if links[missingTopic.ID] != (kimTopicLinkResponse{TopicID: missingTopic.ID, Code: missingTopic.Code, TheoryState: "missing"}) {
		t.Fatalf("ссылка темы без теории = %+v", links[missingTopic.ID])
	}
}
