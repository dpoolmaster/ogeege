CREATE TABLE content.task_changes (
    id         uuid PRIMARY KEY,
    task_id    uuid NOT NULL REFERENCES content.tasks (id) ON DELETE CASCADE,
    actor_id   uuid NOT NULL,
    actor_role text NOT NULL,
    action     text NOT NULL,
    changes    jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX task_changes_task_idx
    ON content.task_changes (task_id, created_at DESC, id DESC);
