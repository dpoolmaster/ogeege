-- Откат требует отсутствия одинаковых условий в разных годах:
-- перед применением убедитесь, что дубликатов по content_hash нет.
DROP INDEX content.tasks_hash_year_unique;

CREATE UNIQUE INDEX tasks_hash_unique ON content.tasks (content_hash);

ALTER TABLE content.task_attachments
    DROP CONSTRAINT task_attachments_task_key_unique;

ALTER TABLE content.task_attachments
    ADD CONSTRAINT task_attachments_key_unique UNIQUE (storage_key);

-- Схлопываем элементы импорта, оставляя самый ранний по каждому источнику.
DELETE FROM content.import_items AS older
USING content.import_items AS newer
WHERE older.source = newer.source
  AND older.external_id = newer.external_id
  AND older.id > newer.id;

DROP INDEX content.import_items_year_idx;

ALTER TABLE content.import_items
    DROP CONSTRAINT import_items_year_source_external_unique;

ALTER TABLE content.import_items
    ADD CONSTRAINT import_items_source_external_unique UNIQUE (source, external_id);

ALTER TABLE content.import_items
    DROP COLUMN IF EXISTS exam_year_id;
