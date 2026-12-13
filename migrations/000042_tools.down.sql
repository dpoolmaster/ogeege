-- Rollback for tools schema.

BEGIN;

DROP TABLE IF EXISTS tools.drawings;
DROP SCHEMA IF EXISTS tools;

COMMIT;
