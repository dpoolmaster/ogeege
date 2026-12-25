package content

import (
	"context"
	"fmt"

	"github.com/google/uuid"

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

// drawingUsagesQuery ищет адреса рисунков во всех таблицах content за один
// проход и возвращает строки материалов вместе с полями, где найдено вхождение.
// Условия position(u.url in ...) совпадают с drawingReferencesQuery, чтобы
// список использования и проверка удаления не расходились.
const drawingUsagesQuery = `
WITH requested AS (
    SELECT url
    FROM unnest($1::text[]) AS u(url)
)
SELECT u.url AS url,
       'theory' AS kind,
       th.topic_id AS material_id,
       tp.title AS title,
       th.version AS version,
       th.status AS status,
       'content_md' AS field
FROM content.theory AS th
JOIN content.topics AS tp ON tp.id = th.topic_id
JOIN requested AS u ON position(u.url in th.content_md) > 0
UNION ALL
SELECT u.url,
       'tasks',
       t.id,
       left(btrim(regexp_replace(t.statement_md, '\s+', ' ', 'g')), 80),
       t.version,
       t.status,
       matched.field
FROM content.tasks AS t
JOIN requested AS u ON position(u.url in t.statement_md) > 0
                   OR position(u.url in coalesce(t.reference_solution_md, '')) > 0
CROSS JOIN LATERAL (
    SELECT 'statement_md' AS field
    WHERE position(u.url in t.statement_md) > 0
    UNION ALL
    SELECT 'reference_solution_md'
    WHERE position(u.url in coalesce(t.reference_solution_md, '')) > 0
) AS matched
UNION ALL
SELECT u.url,
       'tasks',
       t.id,
       left(btrim(regexp_replace(t.statement_md, '\s+', ' ', 'g')), 80),
       t.version,
       t.status,
       'option_content_md'
FROM content.task_options AS o
JOIN content.tasks AS t ON t.id = o.task_id
JOIN requested AS u ON position(u.url in o.content_md) > 0
UNION ALL
SELECT u.url,
       'task_versions',
       t.id,
       left(btrim(regexp_replace(t.statement_md, '\s+', ' ', 'g')), 80),
       tv.version,
       t.status,
       matched.field
FROM content.task_versions AS tv
JOIN content.tasks AS t ON t.id = tv.task_id
JOIN requested AS u ON position(u.url in tv.statement_md) > 0
                   OR position(u.url in coalesce(tv.reference_solution_md, '')) > 0
CROSS JOIN LATERAL (
    SELECT 'statement_md' AS field
    WHERE position(u.url in tv.statement_md) > 0
    UNION ALL
    SELECT 'reference_solution_md'
    WHERE position(u.url in coalesce(tv.reference_solution_md, '')) > 0
) AS matched
ORDER BY url, kind, material_id, version, field
`

type drawingUsageKey struct {
	kind    string
	id      uuid.UUID
	version int
}

// ListDrawingUsages возвращает детальные сведения об использовании рисунков
// по списку адресов, сгруппированные по материалу с дедупликацией полей.
func (r *PgRepository) ListDrawingUsages(ctx context.Context, q db.Querier, urls []string) (map[string][]DrawingUsage, error) {
	rows, err := q.Query(ctx, drawingUsagesQuery, urls)
	if err != nil {
		return nil, fmt.Errorf("выбрать использование рисунков: %w", err)
	}
	defer rows.Close()

	result := make(map[string][]DrawingUsage)
	index := make(map[string]map[drawingUsageKey]int)

	for rows.Next() {
		var (
			url    string
			item   DrawingUsage
			status string
			field  string
		)
		if err := rows.Scan(&url, &item.Kind, &item.ID, &item.Title, &item.Version, &status, &field); err != nil {
			return nil, fmt.Errorf("прочитать использование рисунка: %w", err)
		}
		item.Status = Status(status)

		key := drawingUsageKey{kind: item.Kind, id: item.ID, version: item.Version}
		positions := index[url]
		if positions == nil {
			positions = make(map[drawingUsageKey]int)
			index[url] = positions
		}
		if position, ok := positions[key]; ok {
			entry := &result[url][position]
			if !containsField(entry.Fields, field) {
				entry.Fields = append(entry.Fields, field)
			}
			continue
		}

		item.Fields = []string{field}
		positions[key] = len(result[url])
		result[url] = append(result[url], item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать использование рисунков: %w", err)
	}

	return result, nil
}

func containsField(fields []string, field string) bool {
	for _, item := range fields {
		if item == field {
			return true
		}
	}

	return false
}
