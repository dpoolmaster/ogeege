package content

import (
	"context"
	"fmt"

	"oge-ege/internal/shared/db"
)

// drawingReferencesQuery ищет адрес рисунка во всех таблицах content, где
// могут храниться ссылки на него. Снимки сессий лежат в learning и проверяются
// через интерфейс DrawingUsageChecker, без JOIN между схемами.
const drawingReferencesQuery = `
SELECT 'theory', 'content_md', count(*)::int
FROM content.theory
WHERE position($1 in content_md) > 0
HAVING count(*) > 0
UNION ALL
SELECT 'tasks', 'statement_md', count(*)::int
FROM content.tasks
WHERE position($1 in statement_md) > 0
HAVING count(*) > 0
UNION ALL
SELECT 'tasks', 'reference_solution_md', count(*)::int
FROM content.tasks
WHERE position($1 in coalesce(reference_solution_md, '')) > 0
HAVING count(*) > 0
UNION ALL
SELECT 'task_options', 'content_md', count(*)::int
FROM content.task_options
WHERE position($1 in content_md) > 0
HAVING count(*) > 0
UNION ALL
SELECT 'task_versions', 'statement_md', count(*)::int
FROM content.task_versions
WHERE position($1 in statement_md) > 0
HAVING count(*) > 0
UNION ALL
SELECT 'task_versions', 'reference_solution_md', count(*)::int
FROM content.task_versions
WHERE position($1 in coalesce(reference_solution_md, '')) > 0
HAVING count(*) > 0
`

// ListDrawingReferences возвращает места в таблицах content, где ещё
// используется рисунок с указанным адресом.
func (r *PgRepository) ListDrawingReferences(ctx context.Context, q db.Querier, url string) ([]ImageReference, error) {
	rows, err := q.Query(ctx, drawingReferencesQuery, url)
	if err != nil {
		return nil, fmt.Errorf("выбрать ссылки на рисунок: %w", err)
	}
	defer rows.Close()

	var references []ImageReference
	for rows.Next() {
		var item ImageReference
		if err := rows.Scan(&item.Kind, &item.Field, &item.Count); err != nil {
			return nil, fmt.Errorf("прочитать ссылку на рисунок: %w", err)
		}
		references = append(references, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать ссылки на рисунок: %w", err)
	}

	return references, nil
}
