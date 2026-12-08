-- Migration: откат состояний блокировки проверки части 2.
-- PostgreSQL

BEGIN;

UPDATE learning.answers
SET status = 'pending'
WHERE status = 'locked';

UPDATE learning.session_results
SET status = 'pending_review'
WHERE status = 'partial';

ALTER TABLE learning.answers
    DROP CONSTRAINT answers_status_check;

ALTER TABLE learning.answers
    ADD CONSTRAINT answers_status_check
    CHECK (status IN ('submitted', 'checked', 'pending', 'in_review', 'ai_checked', 'reviewed'));

ALTER TABLE learning.session_results
    DROP CONSTRAINT session_results_status_check;

ALTER TABLE learning.session_results
    ADD CONSTRAINT session_results_status_check
    CHECK (status IN ('final', 'pending_review'));

COMMIT;
