-- Задание с одинаковым условием может существовать в разных учебных годах:
-- год — это самостоятельная структура экзамена, а не метка импорта.
DROP INDEX content.tasks_hash_unique;

CREATE UNIQUE INDEX tasks_hash_year_unique ON content.tasks (exam_year_id, content_hash);

-- Один и тот же файл вложения может использоваться заданиями разных лет.
ALTER TABLE content.task_attachments
    DROP CONSTRAINT task_attachments_key_unique;

ALTER TABLE content.task_attachments
    ADD CONSTRAINT task_attachments_task_key_unique UNIQUE (task_id, storage_key);

-- Элемент импорта принадлежит учебному году, поэтому повторный обход банка
-- для нового года не блокируется элементом прошлого года.
ALTER TABLE content.import_items
    ADD COLUMN exam_year_id uuid REFERENCES content.exam_years (id) ON DELETE CASCADE;

UPDATE content.import_items AS item
SET exam_year_id = job.exam_year_id
FROM content.import_jobs AS job
WHERE job.id = item.job_id;

ALTER TABLE content.import_items
    ALTER COLUMN exam_year_id SET NOT NULL;

ALTER TABLE content.import_items
    DROP CONSTRAINT import_items_source_external_unique;

ALTER TABLE content.import_items
    ADD CONSTRAINT import_items_year_source_external_unique
        UNIQUE (exam_year_id, source, external_id);

CREATE INDEX import_items_year_idx ON content.import_items (exam_year_id);
