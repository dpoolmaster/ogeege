-- Migration: виды, подпись и источник рисунков инструмента.
-- PostgreSQL
--
-- Старые рисунки получают значения по умолчанию: геометрический рисунок
-- с подписью «Рисунок к задаче», созданный вручную (source = task).

BEGIN;

ALTER TABLE tools.drawings
    ADD COLUMN kind text NOT NULL DEFAULT 'geometry',
    ADD COLUMN caption text NOT NULL DEFAULT 'Рисунок к задаче',
    ADD COLUMN source text NOT NULL DEFAULT 'task',
    ADD CONSTRAINT drawings_kind_check CHECK (kind IN ('geometry', 'chart', 'graph', 'scheme')),
    ADD CONSTRAINT drawings_source_check CHECK (source IN ('task', 'theory'));

COMMIT;
