-- Rollback for the parent schema.

BEGIN;

DROP SCHEMA IF EXISTS parent CASCADE;

COMMIT;
