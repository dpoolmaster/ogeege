UPDATE notify.templates
SET status = 'inactive'
WHERE code = 'backup_failure' AND status = 'active';

INSERT INTO notify.templates (id, code, subject, body_md, channel, version, status)
VALUES (
    '01900000-0000-7000-8000-000000000014',
    'backup_failure',
    'Резервное копирование завершилось ошибкой',
    E'Резервное копирование ({{.kind_title}}) завершилось ошибкой.\n\nЗапуск: {{.run_id}}\nТип: {{.kind_title}}\nНачало: {{.started_at}}\nПричина: {{.reason}}\n\nПроверьте раздел «Служебные действия» в админке.',
    'email',
    2,
    'active'
)
ON CONFLICT (code, version) DO NOTHING;
