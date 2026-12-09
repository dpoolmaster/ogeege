-- Migration: in-app лента уведомлений.
-- PostgreSQL
--
-- notify.inapp хранит заголовок, простой текст и необязательную локальную
-- ссылку. user_id — логическая ссылка без Foreign Key: целостность
-- обеспечивает notify.ErasePII при удалении аккаунта.
-- Курсорный индекс упорядочивает ленту по (created_at DESC, id DESC).
-- dedup_key уникален в пределах непустых значений, чтобы повторная
-- обработка события не создавала дубль.

BEGIN;

CREATE TABLE notify.inapp (
    id         uuid PRIMARY KEY,
    user_id    uuid NOT NULL,
    code       text NOT NULL,
    title      text NOT NULL,
    body       text NOT NULL,
    link       text NOT NULL DEFAULT '',
    dedup_key  text,
    read_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT inapp_code_check CHECK (btrim(code) <> ''),
    CONSTRAINT inapp_title_check CHECK (btrim(title) <> ''),
    CONSTRAINT inapp_body_check CHECK (btrim(body) <> ''),
    CONSTRAINT inapp_link_local_check CHECK (link = '' OR (link LIKE '/%' AND link NOT LIKE '//%'))
);

CREATE INDEX inapp_user_cursor_idx ON notify.inapp (user_id, created_at DESC, id DESC);
CREATE INDEX inapp_user_unread_idx ON notify.inapp (user_id) WHERE read_at IS NULL;
CREATE UNIQUE INDEX inapp_dedup_unique ON notify.inapp (dedup_key) WHERE dedup_key IS NOT NULL;

COMMIT;
