package content

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

const attachKimTopicsFromFopQuery = `
WITH RECURSIVE kim AS (
    SELECT
        kn.id AS kim_number_id,
        kn.exam_year_id,
        kn.number,
        ey.exam_id
    FROM content.kim_numbers AS kn
    JOIN content.exam_years AS ey ON ey.id = kn.exam_year_id
    WHERE kn.id = $1
),
linked AS (
    SELECT
        e.fop_document_id,
        (
            SELECT n.id
            FROM content.fop_nodes AS n
            WHERE n.document_id = e.fop_document_id
              AND n.code = e.content_code
            ORDER BY n.order_index, n.id
            LIMIT 1
        ) AS node_id
    FROM content.kim_content_elements AS e
    JOIN kim
      ON kim.exam_year_id = e.exam_year_id
     AND kim.number = e.kim_number
),
subtree AS (
    SELECT
        l.fop_document_id,
        l.node_id AS id
    FROM linked AS l
    WHERE l.node_id IS NOT NULL
    UNION
    SELECT
        s.fop_document_id,
        c.id
    FROM subtree AS s
    JOIN content.fop_nodes AS c
      ON c.parent_id = s.id
     AND c.document_id = s.fop_document_id
),
candidate_topics AS (
    SELECT DISTINCT fnt.topic_id
    FROM subtree AS s
    JOIN content.fop_node_topics AS fnt
      ON fnt.fop_node_id = s.id
     AND fnt.fop_document_id = s.fop_document_id
    JOIN content.topics AS t ON t.id = fnt.topic_id
    JOIN kim ON t.exam_id = kim.exam_id
    WHERE t.node_type <> 'section'
),
inserted AS (
    INSERT INTO content.kim_topics (kim_number_id, topic_id, weight)
    SELECT $1, ct.topic_id, 1
    FROM candidate_topics AS ct
    ON CONFLICT (kim_number_id, topic_id) DO NOTHING
    RETURNING 1
)
SELECT
    (SELECT count(*) FROM inserted)::int,
    (SELECT count(*) FROM candidate_topics)::int
`

// AttachKimTopicsFromFop добавляет номеру КИМ отсутствующие темы, выведенные
// из связей с ФОП и разметки абзацев. Новые связи получают вес 1, существующие
// связи и их веса не меняются.
func (r *PgRepository) AttachKimTopicsFromFop(ctx context.Context, q db.Querier, kimNumberID uuid.UUID) (KimFopTopicsResult, error) {
	var (
		added int
		total int
	)
	if err := q.QueryRow(ctx, attachKimTopicsFromFopQuery, kimNumberID).Scan(&added, &total); err != nil {
		return KimFopTopicsResult{}, fmt.Errorf("привязать темы номера КИМ по ФОП: %w", err)
	}

	return KimFopTopicsResult{Added: added, Existing: total - added}, nil
}
