-- Rollback for in-app notifications.

BEGIN;

DROP TABLE IF EXISTS notify.inapp;

COMMIT;
