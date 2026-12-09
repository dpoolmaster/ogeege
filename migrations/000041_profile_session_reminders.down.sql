-- Rollback for session reminders setting.

BEGIN;

ALTER TABLE profile.settings DROP COLUMN IF EXISTS session_reminders;

COMMIT;
