ALTER TABLE maintenance.backup_settings
    DROP CONSTRAINT IF EXISTS backup_settings_format_check;

ALTER TABLE maintenance.backup_settings
    DROP COLUMN IF EXISTS format;
