-- Откат: удаляем поля трека для генерации теории.

BEGIN;

ALTER TABLE content.exams
    DROP COLUMN IF EXISTS target_grade,
    DROP COLUMN IF EXISTS theory_prompt_file;

COMMIT;
