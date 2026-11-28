-- Откат переводит новые статусы в старые. Баллы, выставленные AI или методистом,
-- сохраняются, но разбивка по критериям, комментарий и рекомендации удаляются.
DROP INDEX IF EXISTS learning.answers_review_state_idx;
DROP INDEX IF EXISTS learning.answers_pending_review_idx;

UPDATE learning.answers
SET status = 'checked'
WHERE status IN ('ai_checked', 'reviewed');

UPDATE learning.answers
SET status = 'pending'
WHERE status = 'in_review';

ALTER TABLE learning.answers
    DROP CONSTRAINT answers_status_check;

ALTER TABLE learning.answers
    ADD CONSTRAINT answers_status_check
    CHECK (status IN ('submitted', 'checked', 'pending'));

ALTER TABLE learning.answers
    DROP COLUMN IF EXISTS reviewed_at,
    DROP COLUMN IF EXISTS recommendations,
    DROP COLUMN IF EXISTS review_comment,
    DROP COLUMN IF EXISTS criteria_json;
