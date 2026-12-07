package content

import (
	"context"
	"fmt"

	"oge-ege/internal/shared/db"
)

// imageReferencesQuery ищет ключ изображения во всех таблицах content, где
// могут храниться ссылки на него. Снимки сессий лежат в learning и проверяются
// через интерфейс ImageUsageChecker, без JOIN между схемами.
const imageReferencesQuery = `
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
UNION ALL
SELECT 'task_attachments', 'storage_key', count(*)::int
FROM content.task_attachments
WHERE storage_key = $1
HAVING count(*) > 0
UNION ALL
SELECT 'import_items', 'images', count(*)::int
FROM content.import_items
WHERE jsonb_typeof(images) = 'array'
  AND EXISTS (
    SELECT 1
    FROM jsonb_array_elements(images) AS image
    WHERE image->>'url' = '/media/' || $1
)
HAVING count(*) > 0
`

// ListImageReferences возвращает места в таблицах content, где ещё используется
// изображение с указанным ключом.
func (r *PgRepository) ListImageReferences(ctx context.Context, q db.Querier, key string) ([]ImageReference, error) {
	rows, err := q.Query(ctx, imageReferencesQuery, key)
	if err != nil {
		return nil, fmt.Errorf("выбрать ссылки на изображение: %w", err)
	}
	defer rows.Close()

	var references []ImageReference
	for rows.Next() {
		var item ImageReference
		if err := rows.Scan(&item.Kind, &item.Field, &item.Count); err != nil {
			return nil, fmt.Errorf("прочитать ссылку на изображение: %w", err)
		}
		references = append(references, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать ссылки на изображение: %w", err)
	}

	return references, nil
}
