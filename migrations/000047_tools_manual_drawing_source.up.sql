-- Migration: источник ручных рисунков в редакторе.
-- PostgreSQL
--
-- Ручной рисунок от руки сохраняется в общую библиотеку рисунков с
-- источником manual; остальные источники не меняются.

BEGIN;

ALTER TABLE tools.drawings
    DROP CONSTRAINT IF EXISTS drawings_source_check,
    ADD CONSTRAINT drawings_source_check CHECK (source IN ('task', 'theory', 'manual'));

COMMIT;
