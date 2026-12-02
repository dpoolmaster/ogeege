-- Ключ дедупликации задания теперь включает варианты ответа: задания
-- с одинаковым условием, но разными вариантами выбора — это разные задания.
-- Пересчитываем хеш для существующих заданий, чтобы повторный импорт
-- находил их как дубликаты.
WITH normalized AS (
    SELECT
        task.id,
        btrim(regexp_replace(task.statement_md, '\s+', ' ', 'g')) AS statement_text,
        (
            SELECT string_agg(
                btrim(regexp_replace(option.content_md, '\s+', ' ', 'g')),
                E'\n' ORDER BY option.position
            )
            FROM content.task_options AS option
            WHERE option.task_id = task.id
        ) AS options_text
    FROM content.tasks AS task
)
UPDATE content.tasks AS task
SET content_hash = sha256(convert_to(
    normalized.statement_text ||
    CASE WHEN normalized.options_text IS NULL THEN '' ELSE E'\n' || normalized.options_text END,
    'UTF8'
))
FROM normalized
WHERE normalized.id = task.id;
