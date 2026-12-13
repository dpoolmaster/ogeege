-- Migration: схема tools — служебные инструменты администратора.
-- PostgreSQL
--
-- Первая таблица схемы — рисунки к геометрическим задачам. Межсхемные
-- Foreign Key запрещены: created_by — логическая ссылка на auth.users,
-- целостность обеспечивает сервис модуля tool.

BEGIN;

CREATE SCHEMA IF NOT EXISTS tools;

CREATE TABLE tools.drawings (
    id          uuid NOT NULL,
    storage_key text NOT NULL,
    task_text   text NOT NULL,
    source_mp   text NOT NULL,
    svg_size    bigint NOT NULL,
    created_by  uuid,
    created_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT drawings_pkey PRIMARY KEY (id),
    CONSTRAINT drawings_storage_key_unique UNIQUE (storage_key),
    CONSTRAINT drawings_svg_size_check CHECK (svg_size > 0)
);

CREATE INDEX drawings_created_at_idx ON tools.drawings (created_at DESC);

COMMIT;
