-- Rollback for inapp channel and new templates.

BEGIN;

DELETE FROM notify.templates WHERE channel = 'inapp';
DELETE FROM notify.templates WHERE code IN ('session_reminder', 'review_result');

DROP INDEX notify.templates_code_channel_version_unique;
DROP INDEX notify.templates_active_code_channel_unique;

ALTER TABLE notify.templates DROP CONSTRAINT templates_channel_check;
ALTER TABLE notify.templates ADD CONSTRAINT templates_channel_check
    CHECK (channel IN ('email'));

CREATE UNIQUE INDEX templates_code_version_unique ON notify.templates (code, version);
CREATE UNIQUE INDEX templates_active_code_unique ON notify.templates (code) WHERE status = 'active';

COMMIT;
