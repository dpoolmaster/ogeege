-- Rollback for parent invitation and weekly report templates.

BEGIN;

DELETE FROM notify.templates
WHERE code IN ('parent_invite', 'weekly_report') AND version = 1;

UPDATE ai.prompt_templates
SET status = 'draft', updated_at = now()
WHERE code = 'forecast_comment';

COMMIT;
