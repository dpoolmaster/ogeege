-- Migration: активные шаблоны приглашения родителя и недельного отчёта,
-- активация промпта комментария к прогнозу.
-- PostgreSQL
--
-- DOWN возвращает прежние статусы и удаляет добавленные версии.
-- После UP у каждого кода notify.templates ровно одна активная версия,
-- у ai.prompt_templates (forecast_comment) — ровно одна активная версия.

BEGIN;

INSERT INTO notify.templates (id, code, subject, body_md, channel, version, status)
VALUES
    (
        '01900000-0000-7000-8000-000000000015',
        'parent_invite',
        'Приглашение в кабинет родителя',
        E'Здравствуйте!\n\n{{.student_name}} приглашает вас привязаться к его учебному профилю, чтобы видеть прогресс подготовки.\n\nПодтвердите привязку по ссылке:\n{{.link}}\n\nСсылка действует 7 дней и может быть использована один раз.',
        'email',
        1,
        'active'
    ),
    (
        '01900000-0000-7000-8000-000000000016',
        'weekly_report',
        'Недельный отчёт о подготовке',
        E'Итоги недели подготовки.\n\nЗаданий решено: {{.tasks}}\nПравильных ответов: {{.correct}}\nВремя занятий: {{.minutes}} мин\nСессий: {{.sessions}}\n\n{{.summary}}\n\nПодробнее: {{.link}}',
        'email',
        1,
        'active'
    )
ON CONFLICT (code, version) DO NOTHING;

-- Комментарий к прогнозу: делаем единственную активную версию.
UPDATE ai.prompt_templates
SET status = 'draft', updated_at = now()
WHERE code = 'forecast_comment' AND status = 'active';

INSERT INTO ai.prompt_templates (
    id, code, subject, answer_kind, version, system_prompt, user_prompt,
    response_schema, status, created_at, updated_at
)
VALUES (
    '01900000-0000-7000-8000-000000000017',
    'forecast_comment',
    NULL,
    NULL,
    1,
    'Ты методист. Прокомментируй прогноз балла, не меняя числа.',
    'Прогноз: {{forecast}}',
    '{}'::jsonb,
    'active',
    now(),
    now()
)
ON CONFLICT (code, version) DO NOTHING;

UPDATE ai.prompt_templates
SET status = 'active', updated_at = now()
WHERE id = (
    SELECT id
    FROM ai.prompt_templates
    WHERE code = 'forecast_comment'
    ORDER BY version DESC
    LIMIT 1
);

COMMIT;
