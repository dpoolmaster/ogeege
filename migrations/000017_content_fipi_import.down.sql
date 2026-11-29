DROP TABLE IF EXISTS content.external_task_matches;
DROP TABLE IF EXISTS content.external_tasks;
DROP TABLE IF EXISTS content.import_items;
DROP TABLE IF EXISTS content.import_jobs;

ALTER TABLE content.task_versions
    DROP COLUMN IF EXISTS statement_raw;

ALTER TABLE content.tasks
    DROP COLUMN IF EXISTS statement_raw;
