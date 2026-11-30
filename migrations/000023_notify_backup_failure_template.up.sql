INSERT INTO notify.templates (id, code, subject, body_md, channel, version, status)
VALUES (
    '01900000-0000-7000-8000-000000000004',
    'backup_failure',
    'Резервное копирование завершилось ошибкой',
    E'Резервное копирование базы данных завершилось ошибкой.\n\nЗапуск: {{.run_id}}\nНачало: {{.started_at}}\nПричина: {{.reason}}\n\nПроверьте раздел «Служебные действия» в админке.',
    'email',
    1,
    'active'
)
ON CONFLICT (code, version) DO NOTHING;
