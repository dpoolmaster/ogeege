ALTER TABLE learning.answers
    ADD COLUMN status text NOT NULL DEFAULT 'checked',
    ALTER COLUMN is_correct DROP NOT NULL,
    ALTER COLUMN checked_at DROP NOT NULL;

ALTER TABLE learning.answers
    ADD CONSTRAINT answers_status_check
    CHECK (status IN ('submitted', 'checked', 'pending'));

ALTER TABLE learning.session_results
    ADD COLUMN status text NOT NULL DEFAULT 'final',
    ADD COLUMN scale_snapshot jsonb NOT NULL DEFAULT '{}'::jsonb;

ALTER TABLE learning.session_results
    ADD CONSTRAINT session_results_status_check
    CHECK (status IN ('final', 'pending_review'));

CREATE INDEX sessions_deadline_idx
    ON learning.sessions (deadline_at)
    WHERE status = 'in_progress' AND deadline_at IS NOT NULL;
