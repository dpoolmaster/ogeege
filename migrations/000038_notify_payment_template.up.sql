-- Migration: активный шаблон письма об успешной оплате.
-- PostgreSQL
--
-- После UP у кода payment_succeeded ровно одна активная версия.
-- DOWN удаляет версии шаблона.

BEGIN;

INSERT INTO notify.templates (id, code, subject, body_md, channel, version, status)
VALUES (
    '01900000-0000-7000-8000-000000000018',
    'payment_succeeded',
    'Подписка оплачена',
    E'Здравствуйте!\n\nОплата прошла успешно.\n\nТариф: {{.plan_title}}\nПериод: {{.period}}\nСумма: {{.amount}}\n\nСпасибо за подписку!',
    'email',
    1,
    'active'
)
ON CONFLICT (code, version) DO NOTHING;

UPDATE notify.templates
SET status = 'active'
WHERE code = 'payment_succeeded' AND version = (
    SELECT max(version) FROM notify.templates WHERE code = 'payment_succeeded'
);

COMMIT;
