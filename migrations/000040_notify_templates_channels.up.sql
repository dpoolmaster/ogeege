-- Migration: канал inapp в notify.templates и шаблоны напоминаний и результата.
-- PostgreSQL
--
-- Активная версия шаблона определяется парой «код + канал», поэтому прежние
-- уникальные индексы по коду заменяются индексами с channel.
-- После UP у каждой пары (code, channel) ровно одна активная версия.

BEGIN;

ALTER TABLE notify.templates DROP CONSTRAINT templates_channel_check;
ALTER TABLE notify.templates ADD CONSTRAINT templates_channel_check
    CHECK (channel IN ('email', 'inapp'));

DROP INDEX notify.templates_code_version_unique;
DROP INDEX notify.templates_active_code_unique;

CREATE UNIQUE INDEX templates_code_channel_version_unique
    ON notify.templates (code, channel, version);
CREATE UNIQUE INDEX templates_active_code_channel_unique
    ON notify.templates (code, channel) WHERE status = 'active';

INSERT INTO notify.templates (id, code, subject, body_md, channel, version, status)
VALUES
    (
        '01900000-0000-7000-8000-000000000019',
        'session_reminder',
        'Напоминание о занятии',
        E'Здравствуйте!\n\nПо плану подготовки на сегодня есть невыполненные пункты ({{.count}}).\n\nОткрыть план: {{.link}}',
        'email',
        1,
        'active'
    ),
    (
        '01900000-0000-7000-8000-000000000020',
        'session_reminder',
        'Напоминание о занятии',
        E'По плану подготовки на сегодня есть невыполненные пункты ({{.count}}). Откройте план, чтобы продолжить.',
        'inapp',
        1,
        'active'
    ),
    (
        '01900000-0000-7000-8000-000000000021',
        'review_result',
        'Результат проверки развёрнутых ответов готов',
        E'Здравствуйте!\n\nРезультат проверки развёрнутых ответов готов.\n\nПосмотреть результат: {{.link}}',
        'email',
        1,
        'active'
    ),
    (
        '01900000-0000-7000-8000-000000000022',
        'review_result',
        'Результат проверки развёрнутых ответов готов',
        E'Результат проверки развёрнутых ответов готов. Посмотреть результат: {{.link}}',
        'inapp',
        1,
        'active'
    ),
    (
        '01900000-0000-7000-8000-000000000023',
        'weekly_report',
        'Недельный отчёт готов',
        E'Недельный отчёт о подготовке готов. Заданий решено: {{.tasks}}, правильных ответов: {{.correct}}. Открыть отчёт: {{.link}}',
        'inapp',
        1,
        'active'
    )
ON CONFLICT (code, channel, version) DO NOTHING;

COMMIT;
