DELETE FROM notify.templates WHERE code = 'backup_failure' AND version = 2;

UPDATE notify.templates
SET status = 'active'
WHERE code = 'backup_failure' AND version = 1;
