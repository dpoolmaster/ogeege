-- Rollback for manual drawing source.
--
-- Ручные рисунки не могут существовать при прежнем ограничении, поэтому
-- строки с source = 'manual' удаляются до возврата CHECK.

BEGIN;

DELETE FROM tools.drawings WHERE source = 'manual';

ALTER TABLE tools.drawings
    DROP CONSTRAINT IF EXISTS drawings_source_check,
    ADD CONSTRAINT drawings_source_check CHECK (source IN ('task', 'theory'));

COMMIT;
