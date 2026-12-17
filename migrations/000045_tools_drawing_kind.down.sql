-- Rollback for drawing kind, caption and source columns.

BEGIN;

ALTER TABLE tools.drawings
    DROP CONSTRAINT IF EXISTS drawings_source_check,
    DROP CONSTRAINT IF EXISTS drawings_kind_check,
    DROP COLUMN IF EXISTS source,
    DROP COLUMN IF EXISTS caption,
    DROP COLUMN IF EXISTS kind;

COMMIT;
