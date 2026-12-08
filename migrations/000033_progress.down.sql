-- Rollback for the progress schema.

BEGIN;

DROP SCHEMA IF EXISTS progress CASCADE;

COMMIT;
