DELETE FROM maintenance.backup_runs WHERE kind = 'files';

DROP INDEX maintenance.backup_runs_active_unique;

CREATE UNIQUE INDEX backup_runs_active_unique
    ON maintenance.backup_runs ((1))
    WHERE status IN ('pending', 'running');

ALTER TABLE maintenance.backup_runs
    DROP CONSTRAINT IF EXISTS backup_runs_object_count_check;

ALTER TABLE maintenance.backup_runs
    DROP CONSTRAINT IF EXISTS backup_runs_kind_check;

ALTER TABLE maintenance.backup_runs
    DROP COLUMN IF EXISTS object_count;

ALTER TABLE maintenance.backup_runs
    DROP COLUMN IF EXISTS kind;

DELETE FROM maintenance.backup_settings WHERE kind = 'files';

ALTER TABLE maintenance.backup_settings
    DROP CONSTRAINT backup_settings_pkey;

ALTER TABLE maintenance.backup_settings
    ADD PRIMARY KEY (id);

ALTER TABLE maintenance.backup_settings
    DROP CONSTRAINT IF EXISTS backup_settings_kind_check;

ALTER TABLE maintenance.backup_settings
    DROP COLUMN IF EXISTS kind;
