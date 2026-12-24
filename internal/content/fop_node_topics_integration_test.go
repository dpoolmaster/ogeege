package content

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

func TestFopNodeTopicsSchemaIntegration(t *testing.T) {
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

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("начать транзакцию: %v", err)
	}
	t.Cleanup(func() {
		_ = tx.Rollback(context.Background())
	})

	now := time.Now().UTC()
	examID := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `
INSERT INTO content.exams (id, code, title, subject, status, created_at, updated_at)
VALUES ($1, $2, 'Схема покрытия ФОП', 'math', 'draft', $3, $3)
`, examID, "fop-node-topics-it-"+uuid.Must(uuid.NewV7()).String(), now); err != nil {
		t.Fatalf("создать трек: %v", err)
	}

	sectionTopicID := uuid.Must(uuid.NewV7())
	topicID := uuid.Must(uuid.NewV7())
	subtopic1ID := uuid.Must(uuid.NewV7())
	subtopic2ID := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `
INSERT INTO content.topics (id, exam_id, parent_id, code, title, order_index, node_type, created_at, updated_at)
VALUES
    ($1, $5, NULL, '1', 'Раздел', 1, 'section', $6, $6),
    ($2, $5, $1, '1.1', 'Тема', 1, 'topic', $6, $6),
    ($3, $5, $2, '1.1.1', 'Подтема 1', 1, 'subtopic', $6, $6),
    ($4, $5, $2, '1.1.2', 'Подтема 2', 2, 'subtopic', $6, $6)
`, sectionTopicID, topicID, subtopic1ID, subtopic2ID, examID, now); err != nil {
		t.Fatalf("создать рубрикатор: %v", err)
	}

	documentID := uuid.Must(uuid.NewV7())
	sectionNodeID := uuid.Must(uuid.NewV7())
	paragraph1ID := uuid.Must(uuid.NewV7())
	paragraph2ID := uuid.Must(uuid.NewV7())
	paragraph3ID := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `
INSERT INTO content.fop_documents (
    id, order_number, order_date, revision_date, source_file, source_title, total_pages, created_at, updated_at
) VALUES ($1, $2, $3, $4, 'fop.pdf', 'Приказ', 10, $5, $5)
`, documentID, "fop-node-topics-it-"+uuid.Must(uuid.NewV7()).String(),
		time.Date(2023, 5, 18, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC), now); err != nil {
		t.Fatalf("создать документ ФОП: %v", err)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO content.fop_nodes (
    id, document_id, parent_id, node_type, source_id, code, order_index, heading, title, text, page_start, page_end, created_at, updated_at
) VALUES
    ($1, $5, NULL, 'section', '19.1', '19.1', 1, '19.1. Раздел', '', '', 1, 1, $6, $6),
    ($2, $5, $1, 'paragraph', '19.1.p1', '19.1.p1', 1, '', '', 'Абзац 1', 1, 1, $6, $6),
    ($3, $5, $1, 'paragraph', '19.1.p2', '19.1.p2', 2, '', '', 'Абзац 2', 1, 1, $6, $6),
    ($4, $5, $1, 'paragraph', '19.1.p3', '19.1.p3', 3, '', '', 'Абзац 3', 1, 1, $6, $6)
`, sectionNodeID, paragraph1ID, paragraph2ID, paragraph3ID, documentID, now); err != nil {
		t.Fatalf("создать узлы ФОП: %v", err)
	}

	insertLink := func(nodeID uuid.UUID, sourceID, parentSourceID string, topicID uuid.UUID, topicCode, weight string) error {
		_, err := tx.Exec(ctx, `
INSERT INTO content.fop_node_topics (
    id, fop_document_id, fop_node_id, fop_node_source_id, parent_source_id, topic_id, topic_code, coverage_weight, reason
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, 'обоснование')
`, uuid.Must(uuid.NewV7()), documentID, nodeID, sourceID, parentSourceID, topicID, topicCode, weight)
		return err
	}

	validWeights := []struct {
		nodeID    uuid.UUID
		topicID   uuid.UUID
		topicCode string
		weight    string
	}{
		{paragraph1ID, subtopic1ID, "1.1.1", "1.00"},
		{paragraph1ID, subtopic2ID, "1.1.2", "0.75"},
		{paragraph2ID, subtopic1ID, "1.1.1", "0.50"},
		{paragraph2ID, subtopic2ID, "1.1.2", "0.25"},
	}
	for _, tt := range validWeights {
		sourceID := "19.1.p1"
		if tt.nodeID == paragraph2ID {
			sourceID = "19.1.p2"
		}
		if err := insertLink(tt.nodeID, sourceID, "19.1", tt.topicID, tt.topicCode, tt.weight); err != nil {
			t.Fatalf("вставить связь с допустимым весом %s: %v", tt.weight, err)
		}
	}

	for _, weight := range []string{"0.00", "0.33", "1.50", "-0.25"} {
		if _, err := tx.Exec(ctx, `SAVEPOINT invalid_weight`); err != nil {
			t.Fatalf("создать точку сохранения: %v", err)
		}
		if err := insertLink(paragraph3ID, "19.1.p3", "19.1", subtopic1ID, "1.1.1", weight); err == nil {
			t.Fatalf("связь с недопустимым весом %s не отклонена", weight)
		} else {
			assertPgErrorCode(t, err, "23514")
			if _, rollbackErr := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT invalid_weight`); rollbackErr != nil {
				t.Fatalf("откатить точку сохранения: %v", rollbackErr)
			}
		}
	}

	if _, err := tx.Exec(ctx, `SAVEPOINT empty_topic_code`); err != nil {
		t.Fatalf("создать точку сохранения: %v", err)
	}
	if err := insertLink(paragraph3ID, "19.1.p3", "19.1", subtopic1ID, "  ", "0.50"); err == nil {
		t.Fatal("связь с пустым кодом темы не отклонена")
	} else {
		assertPgErrorCode(t, err, "23514")
		if _, rollbackErr := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT empty_topic_code`); rollbackErr != nil {
			t.Fatalf("откатить точку сохранения: %v", rollbackErr)
		}
	}

	if _, err := tx.Exec(ctx, `SAVEPOINT duplicate_pair`); err != nil {
		t.Fatalf("создать точку сохранения: %v", err)
	}
	if err := insertLink(paragraph1ID, "19.1.p1", "19.1", subtopic1ID, "1.1.1", "0.50"); err == nil {
		t.Fatal("дубль пары «узел ФОП — подтема» не отклонён")
	} else {
		assertPgErrorCode(t, err, "23505")
		if _, rollbackErr := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT duplicate_pair`); rollbackErr != nil {
			t.Fatalf("откатить точку сохранения: %v", rollbackErr)
		}
	}

	var storedCodes int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM content.fop_node_topics WHERE topic_code IN ('1.1.1', '1.1.2')`).Scan(&storedCodes); err != nil {
		t.Fatalf("посчитать коды тем: %v", err)
	}
	if storedCodes != 4 {
		t.Fatalf("связей с сохранённым кодом темы = %d, ожидалось 4", storedCodes)
	}

	if _, err := tx.Exec(ctx, `DELETE FROM content.fop_nodes WHERE id = $1`, paragraph1ID); err != nil {
		t.Fatalf("удалить абзац: %v", err)
	}
	assertLinkCount(t, ctx, tx, documentID, 2)
	assertLinksAbsentForNode(t, ctx, tx, paragraph1ID)

	if _, err := tx.Exec(ctx, `DELETE FROM content.topics WHERE id = $1`, subtopic2ID); err != nil {
		t.Fatalf("удалить подтему: %v", err)
	}
	assertLinkCount(t, ctx, tx, documentID, 1)
	assertLinksAbsentForTopic(t, ctx, tx, subtopic2ID)
}

func assertLinkCount(t *testing.T, ctx context.Context, q db.Querier, documentID uuid.UUID, want int) {
	t.Helper()
	var got int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM content.fop_node_topics WHERE fop_document_id = $1`, documentID).Scan(&got); err != nil {
		t.Fatalf("посчитать связи: %v", err)
	}
	if got != want {
		t.Fatalf("связей = %d, ожидалось %d", got, want)
	}
}

func assertLinksAbsentForNode(t *testing.T, ctx context.Context, q db.Querier, nodeID uuid.UUID) {
	t.Helper()
	var got int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM content.fop_node_topics WHERE fop_node_id = $1`, nodeID).Scan(&got); err != nil {
		t.Fatalf("посчитать связи абзаца: %v", err)
	}
	if got != 0 {
		t.Fatalf("после удаления абзаца осталось связей: %d", got)
	}
}

func assertLinksAbsentForTopic(t *testing.T, ctx context.Context, q db.Querier, topicID uuid.UUID) {
	t.Helper()
	var got int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM content.fop_node_topics WHERE topic_id = $1`, topicID).Scan(&got); err != nil {
		t.Fatalf("посчитать связи подтемы: %v", err)
	}
	if got != 0 {
		t.Fatalf("после удаления подтемы осталось связей: %d", got)
	}
}
