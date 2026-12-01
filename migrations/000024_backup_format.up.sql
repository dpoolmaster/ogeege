ALTER TABLE maintenance.backup_settings
    ADD COLUMN format text NOT NULL DEFAULT 'custom';

ALTER TABLE maintenance.backup_settings
    ADD CONSTRAINT backup_settings_format_check CHECK (format IN ('custom', 'plain'));
