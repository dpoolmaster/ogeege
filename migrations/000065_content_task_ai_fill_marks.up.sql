CREATE TABLE content.task_ai_fill_marks (
    task_id               uuid PRIMARY KEY REFERENCES content.tasks (id) ON DELETE CASCADE,
    error_step            text NOT NULL DEFAULT '',
    error_message         text NOT NULL DEFAULT '',
    failed_at             timestamptz,
    kim_changed_at        timestamptz,
    previous_kim_number   integer,
    updated_at            timestamptz NOT NULL
);
