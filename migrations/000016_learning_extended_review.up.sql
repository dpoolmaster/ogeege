ALTER TABLE learning.answers
    ADD COLUMN criteria_json   jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN review_comment  text NOT NULL DEFAULT '',
    ADD COLUMN recommendations text NOT NULL DEFAULT '',
    ADD COLUMN reviewed_at     timestamptz;

ALTER TABLE learning.answers
    DROP CONSTRAINT answers_status_check;

ALTER TABLE learning.answers
    ADD CONSTRAINT answers_status_check
    CHECK (status IN ('submitted', 'checked', 'pending', 'in_review', 'ai_checked', 'reviewed'));

CREATE INDEX answers_pending_review_idx
    ON learning.answers (status)
    WHERE status = 'pending';

CREATE INDEX answers_review_state_idx
    ON learning.answers (status)
    WHERE status IN ('ai_checked', 'reviewed');
