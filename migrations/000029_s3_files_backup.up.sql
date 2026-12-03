ALTER TABLE maintenance.backup_runs
    ADD COLUMN kind text NOT NULL DEFAULT 'database';

ALTER TABLE maintenance.backup_runs
    ADD CONSTRAINT backup_runs_kind_check CHECK (kind IN ('database', 'files'));

ALTER TABLE maintenance.backup_runs
    ADD COLUMN object_count integer;

ALTER TABLE maintenance.backup_runs
    ADD CONSTRAINT backup_runs_object_count_check CHECK (object_count IS NULL OR object_count >= 0);

DROP INDEX maintenance.backup_runs_active_unique;

CREATE UNIQUE INDEX backup_runs_active_unique
    ON maintenance.backup_runs (kind)
    WHERE status IN ('pending', 'running');

ALTER TABLE maintenance.backup_settings
    ADD COLUMN kind text NOT NULL DEFAULT 'database';

ALTER TABLE maintenance.backup_settings
    ADD CONSTRAINT backup_settings_kind_check CHECK (kind IN ('database', 'files'));

ALTER TABLE maintenance.backup_settings
    DROP CONSTRAINT backup_settings_pkey;

ALTER TABLE maintenance.backup_settings
    ADD PRIMARY KEY (kind);

INSERT INTO maintenance.backup_settings (
    id,
    kind,
    enabled,
    time_of_day,
    timezone,
    retention_days,
    format,
    next_run_at,
    updated_at,
    updated_by
) VALUES (1, 'files', true, '03:30', 'Europe/Moscow', 30, 'custom', NULL, now(), NULL);
