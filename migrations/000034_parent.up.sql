-- Migration: схема parent — привязки родителя к ученику, приглашения,
-- настройки отчётов и сохранённые недельные отчёты.
-- PostgreSQL
--
-- Межсхемные Foreign Key и JOIN запрещены: связи с auth/profile/progress
-- обеспечивает сервис модуля parent.

BEGIN;

CREATE SCHEMA IF NOT EXISTS parent;

CREATE TABLE parent.links (
    id              uuid NOT NULL,
    parent_user_id  uuid NOT NULL,
    student_user_id uuid NOT NULL,
    status          text NOT NULL DEFAULT 'active',
    confirmed_at    timestamptz,
    revoked_at      timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT links_pkey PRIMARY KEY (id),
    CONSTRAINT links_status_check CHECK (status IN ('active', 'revoked')),
    CONSTRAINT links_distinct_check CHECK (parent_user_id <> student_user_id),
    CONSTRAINT links_revoked_check CHECK (
        (status = 'active' AND revoked_at IS NULL) OR
        (status = 'revoked' AND revoked_at IS NOT NULL)
    )
);

-- Один родитель не может иметь две активные привязки к одному ученику.
CREATE UNIQUE INDEX links_active_pair_unique
    ON parent.links (parent_user_id, student_user_id)
    WHERE status = 'active';

CREATE INDEX links_parent_idx ON parent.links (parent_user_id, status);
CREATE INDEX links_student_idx ON parent.links (student_user_id, status);

CREATE TABLE parent.invites (
    id              uuid NOT NULL,
    student_user_id uuid NOT NULL,
    email           text NOT NULL,
    token_hash      bytea NOT NULL,
    status          text NOT NULL DEFAULT 'active',
    expires_at      timestamptz NOT NULL,
    consumed_at     timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT invites_pkey PRIMARY KEY (id),
    CONSTRAINT invites_status_check CHECK (status IN ('active', 'consumed', 'expired', 'replaced')),
    CONSTRAINT invites_email_check CHECK (email = lower(email))
);

-- Действующее приглашение на пару «ученик и email» одно: новое заменяет прежнее.
CREATE UNIQUE INDEX invites_active_pair_unique
    ON parent.invites (student_user_id, email)
    WHERE status = 'active';

CREATE UNIQUE INDEX invites_token_hash_unique ON parent.invites (token_hash);
CREATE INDEX invites_student_idx ON parent.invites (student_user_id, status);
CREATE INDEX invites_expiry_idx ON parent.invites (expires_at) WHERE status = 'active';

CREATE TABLE parent.report_settings (
    id             uuid NOT NULL,
    link_id        uuid NOT NULL REFERENCES parent.links (id) ON DELETE CASCADE,
    parent_user_id uuid NOT NULL,
    weekly_email   boolean NOT NULL DEFAULT true,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT report_settings_pkey PRIMARY KEY (id),
    CONSTRAINT report_settings_link_unique UNIQUE (link_id)
);

CREATE TABLE parent.weekly_reports (
    id              uuid NOT NULL,
    parent_user_id  uuid NOT NULL,
    student_user_id uuid NOT NULL,
    week_start      date NOT NULL,
    report_json     jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT weekly_reports_pkey PRIMARY KEY (id),
    CONSTRAINT weekly_reports_pair_week_unique UNIQUE (parent_user_id, student_user_id, week_start)
);

CREATE INDEX weekly_reports_week_idx ON parent.weekly_reports (week_start);

COMMIT;
