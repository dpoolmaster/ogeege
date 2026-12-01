CREATE SCHEMA IF NOT EXISTS review;

CREATE TABLE review.queue (
    id          uuid PRIMARY KEY,
    kind        text NOT NULL,
    ref_id      uuid NOT NULL,
    priority    integer NOT NULL,
    status      text NOT NULL,
    assignee_id uuid,
    snapshot    jsonb NOT NULL DEFAULT '{}'::jsonb,
    ai_draft    jsonb NOT NULL DEFAULT '{}'::jsonb,
    max_points  numeric(6, 2) NOT NULL DEFAULT 0,
    sla_at      timestamptz,
    assigned_at timestamptz,
    decided_at  timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT queue_kind_check CHECK (kind IN (
        'low_confidence', 'unclear', 'budget', 'ai_unavailable', 'no_reference', 'audit', 'appeal'
    )),
    CONSTRAINT queue_status_check CHECK (status IN (
        'pending', 'assigned', 'in_review', 'decided', 'expired', 'returned'
    )),
    CONSTRAINT queue_ref_kind_unique UNIQUE (kind, ref_id),
    CONSTRAINT queue_priority_check CHECK (priority >= 0),
    CONSTRAINT queue_max_points_check CHECK (max_points >= 0)
);

CREATE INDEX queue_status_priority_idx
    ON review.queue (status, priority DESC, created_at);

CREATE INDEX queue_assignee_idx
    ON review.queue (assignee_id)
    WHERE assignee_id IS NOT NULL;

CREATE INDEX queue_sla_idx
    ON review.queue (sla_at)
    WHERE status IN ('pending', 'assigned', 'in_review', 'returned');

CREATE TABLE review.decisions (
    id              uuid PRIMARY KEY,
    queue_id        uuid NOT NULL UNIQUE REFERENCES review.queue (id) ON DELETE CASCADE,
    reviewer_id     uuid NOT NULL,
    awarded_points  numeric(6, 2) NOT NULL,
    comment         text NOT NULL DEFAULT '',
    changed_from_ai boolean NOT NULL,
    ai_points       numeric(6, 2),
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT decisions_points_check CHECK (awarded_points >= 0)
);

CREATE TABLE review.appeals (
    id         uuid PRIMARY KEY,
    answer_id  uuid NOT NULL,
    user_id    uuid NOT NULL,
    comment    text NOT NULL,
    status     text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    decided_at timestamptz,
    CONSTRAINT appeals_status_check CHECK (status IN ('pending', 'decided', 'rejected'))
);

CREATE UNIQUE INDEX appeals_active_unique
    ON review.appeals (answer_id)
    WHERE status = 'pending';
