CREATE SCHEMA IF NOT EXISTS maintenance;

CREATE TABLE maintenance.backup_settings (
    id             smallint PRIMARY KEY CHECK (id = 1),
    enabled        boolean NOT NULL,
    time_of_day    time NOT NULL,
    timezone       text NOT NULL,
    retention_days integer NOT NULL CHECK (retention_days > 0),
    next_run_at    timestamptz,
    updated_at     timestamptz NOT NULL,
    updated_by     uuid
);

CREATE TABLE maintenance.backup_runs (
    id              uuid PRIMARY KEY,
    trigger         text NOT NULL,
    status          text NOT NULL,
    created_at      timestamptz NOT NULL,
    started_at      timestamptz,
    finished_at     timestamptz,
    size_bytes      bigint,
    file_name       text,
    error           text,
    created_by      uuid,
    file_deleted_at timestamptz,
    CONSTRAINT backup_runs_trigger_check CHECK (trigger IN ('manual', 'scheduled')),
    CONSTRAINT backup_runs_status_check CHECK (status IN ('pending', 'running', 'succeeded', 'failed', 'interrupted')),
    CONSTRAINT backup_runs_size_check CHECK (size_bytes IS NULL OR size_bytes >= 0)
);

CREATE UNIQUE INDEX backup_runs_active_unique
    ON maintenance.backup_runs ((1))
    WHERE status IN ('pending', 'running');

CREATE INDEX backup_runs_created_idx ON maintenance.backup_runs (created_at DESC, id DESC);
CREATE INDEX backup_runs_succeeded_idx ON maintenance.backup_runs (finished_at DESC) WHERE status = 'succeeded';

INSERT INTO maintenance.backup_settings (
    id,
    enabled,
    time_of_day,
    timezone,
    retention_days,
    next_run_at,
    updated_at,
    updated_by
) VALUES (1, true, '03:00', 'Europe/Moscow', 30, NULL, now(), NULL);
