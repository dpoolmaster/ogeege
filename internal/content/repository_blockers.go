package content

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"oge-ege/internal/shared/db"
)

const examDeleteBlockersQuery = `
SELECT 'tasks', 'exam_year_id', t.exam_year_id, count(*)::int
FROM content.tasks t
JOIN content.exam_years ey ON ey.id = t.exam_year_id
WHERE ey.exam_id = $1
GROUP BY t.exam_year_id
UNION ALL
SELECT 'import_jobs', 'exam_year_id', j.exam_year_id, count(*)::int
FROM content.import_jobs j
JOIN content.exam_years ey ON ey.id = j.exam_year_id
WHERE ey.exam_id = $1
GROUP BY j.exam_year_id
`

const examYearDeleteBlockersQuery = `
SELECT 'tasks', 'exam_year_id', $1::uuid, count(*)::int
FROM content.tasks
WHERE exam_year_id = $1
HAVING count(*) > 0
UNION ALL
SELECT 'import_jobs', 'exam_year_id', $1::uuid, count(*)::int
FROM content.import_jobs
WHERE exam_year_id = $1
HAVING count(*) > 0
`

const kimNumberDeleteBlockersQuery = `
SELECT 'tasks', 'kim_number_id', $1::uuid, count(*)::int
FROM content.tasks
WHERE kim_number_id = $1
HAVING count(*) > 0
`

const topicDeleteBlockersQuery = `
SELECT 'topics', 'exam_id', exam_id, count(*)::int
FROM content.topics
WHERE parent_id = $1
GROUP BY exam_id
UNION ALL
SELECT 'tasks', 'topic_id', $1::uuid, count(*)::int
FROM content.tasks
WHERE topic_id = $1
HAVING count(*) > 0
UNION ALL
SELECT 'theory', 'topic_id', $1::uuid, count(*)::int
FROM content.theory
WHERE topic_id = $1
HAVING count(*) > 0
`

const taskDeleteBlockersQuery = `
SELECT 'variants', 'task_id', task_id, count(*)::int
FROM content.variant_tasks
WHERE task_id = $1
GROUP BY task_id
UNION ALL
SELECT 'import_items', 'task_id', $1::uuid, count(*)::int
FROM content.import_items
WHERE task_id = $1
HAVING count(*) > 0
`

// ListDeleteBlockers возвращает связанные данные, которые мешают удалению объекта.
func (r *PgRepository) ListDeleteBlockers(ctx context.Context, q db.Querier, target DeleteTarget, id uuid.UUID) ([]RelatedObject, error) {
	query, ok := deleteBlockersQueries[target]
	if !ok {
		return nil, fmt.Errorf("неизвестный тип объекта для удаления: %q", target)
	}

	rows, err := q.Query(ctx, query, id)
	if err != nil {
		return nil, fmt.Errorf("выбрать связанные данные: %w", err)
	}
	defer rows.Close()

	var blockers []RelatedObject
	for rows.Next() {
		var item RelatedObject
		if err := rows.Scan(&item.Kind, &item.Filter, &item.ID, &item.Count); err != nil {
			return nil, fmt.Errorf("прочитать связанные данные: %w", err)
		}
		blockers = append(blockers, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать связанные данные: %w", err)
	}

	return blockers, nil
}

var deleteBlockersQueries = map[DeleteTarget]string{
	DeleteTargetExam:      examDeleteBlockersQuery,
	DeleteTargetExamYear:  examYearDeleteBlockersQuery,
	DeleteTargetKimNumber: kimNumberDeleteBlockersQuery,
	DeleteTargetTopic:     topicDeleteBlockersQuery,
	DeleteTargetTask:      taskDeleteBlockersQuery,
}
