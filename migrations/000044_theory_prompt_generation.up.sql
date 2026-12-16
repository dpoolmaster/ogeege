-- Поля трека для генерации теории: файл промпта и целевой класс.

BEGIN;

ALTER TABLE content.exams
    ADD COLUMN theory_prompt_file text,
    ADD COLUMN target_grade smallint CHECK (target_grade IS NULL OR target_grade BETWEEN 1 AND 11);

COMMIT;
