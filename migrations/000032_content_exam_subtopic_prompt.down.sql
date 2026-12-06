-- Rollback for the subtopic generation prompt file column.

BEGIN;

ALTER TABLE content.exams
    DROP COLUMN IF EXISTS subtopic_prompt_file;

COMMIT;
