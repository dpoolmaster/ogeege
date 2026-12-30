-- Элементы импорта, загруженные до автоподстановки описания изображений,
-- хранят Markdown с пустым alt: ![](...). При подтверждении такого элемента
-- валидация вложений отклоняет пустой alt. Заполняем общее описание, чтобы
-- старые элементы можно было превратить в задания без повторного импорта.

UPDATE content.import_items
SET statement_md = replace(statement_md, '![](', '![Изображение к заданию](')
WHERE position('![](' in statement_md) > 0;

UPDATE content.import_items AS item
SET options = normalized.options
FROM (
    SELECT
        ii.id,
        jsonb_agg(
            CASE
                WHEN jsonb_typeof(entry.value) = 'object'
                     AND position('![](' in COALESCE(entry.value->>'content_md', '')) > 0
                THEN jsonb_set(
                    entry.value,
                    '{content_md}',
                    to_jsonb(replace(entry.value->>'content_md', '![](', '![Изображение к заданию]('))
                )
                ELSE entry.value
            END
            ORDER BY entry.ordinality
        ) AS options
    FROM content.import_items AS ii
    CROSS JOIN LATERAL jsonb_array_elements(ii.options) WITH ORDINALITY AS entry(value, ordinality)
    WHERE jsonb_typeof(ii.options) = 'array'
      AND position('![](' in ii.options::text) > 0
    GROUP BY ii.id
) AS normalized
WHERE item.id = normalized.id;

UPDATE content.import_items AS item
SET images = normalized.images
FROM (
    SELECT
        ii.id,
        jsonb_agg(
            CASE
                WHEN jsonb_typeof(entry.value) = 'object'
                     AND btrim(COALESCE(entry.value->>'alt', '')) = ''
                THEN jsonb_set(
                    entry.value,
                    '{alt}',
                    to_jsonb('Изображение к заданию'::text)
                )
                ELSE entry.value
            END
            ORDER BY entry.ordinality
        ) AS images
    FROM content.import_items AS ii
    CROSS JOIN LATERAL jsonb_array_elements(ii.images) WITH ORDINALITY AS entry(value, ordinality)
    WHERE jsonb_typeof(ii.images) = 'array'
      AND EXISTS (
          SELECT 1
          FROM jsonb_array_elements(ii.images) AS image
          WHERE jsonb_typeof(image) = 'object'
            AND btrim(COALESCE(image->>'alt', '')) = ''
      )
    GROUP BY ii.id
) AS normalized
WHERE item.id = normalized.id;
