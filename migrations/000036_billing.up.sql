-- Migration: схема billing — тарифы, подписки, заказы, платежи,
-- события провайдера, суточные счётчики и возвраты.
-- PostgreSQL
--
-- Межсхемные Foreign Key и JOIN запрещены: связи с auth, content и profile
-- обеспечивает сервис модуля billing.

BEGIN;

CREATE SCHEMA IF NOT EXISTS billing;

CREATE TABLE billing.plans (
    id              uuid NOT NULL,
    code            text NOT NULL,
    title           text NOT NULL,
    exam_id         uuid,
    period          text NOT NULL,
    price_kopecks   bigint NOT NULL DEFAULT 0,
    features_json   jsonb NOT NULL DEFAULT '{}'::jsonb,
    status          text NOT NULL DEFAULT 'draft',
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT plans_pkey PRIMARY KEY (id),
    CONSTRAINT plans_price_check CHECK (price_kopecks >= 0),
    CONSTRAINT plans_period_check CHECK (period IN ('none', 'month', 'year')),
    CONSTRAINT plans_status_check CHECK (status IN ('draft', 'published', 'archived')),
    CONSTRAINT plans_free_check CHECK (
        (code = 'free' AND exam_id IS NULL) OR
        (code <> 'free' AND exam_id IS NOT NULL)
    )
);

CREATE UNIQUE INDEX plans_exam_code_unique ON billing.plans (exam_id, code);
CREATE UNIQUE INDEX plans_free_unique ON billing.plans (code) WHERE exam_id IS NULL;
CREATE INDEX plans_exam_status_idx ON billing.plans (exam_id, status);

CREATE TABLE billing.subscriptions (
    id                 uuid NOT NULL,
    user_id            uuid,
    plan_id            uuid NOT NULL REFERENCES billing.plans (id),
    exam_id            uuid NOT NULL,
    status             text NOT NULL DEFAULT 'active',
    started_at         timestamptz NOT NULL,
    current_period_end timestamptz NOT NULL,
    auto_renew         boolean NOT NULL DEFAULT false,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT subscriptions_pkey PRIMARY KEY (id),
    CONSTRAINT subscriptions_status_check CHECK (status IN ('active', 'canceled'))
);

CREATE INDEX subscriptions_user_idx ON billing.subscriptions (user_id, status);
CREATE INDEX subscriptions_exam_idx ON billing.subscriptions (exam_id, status);
CREATE INDEX subscriptions_period_idx ON billing.subscriptions (current_period_end);

CREATE TABLE billing.orders (
    id              uuid NOT NULL,
    user_id         uuid,
    plan_id         uuid NOT NULL REFERENCES billing.plans (id),
    amount_kopecks  bigint NOT NULL,
    status          text NOT NULL DEFAULT 'pending',
    idempotency_key text NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT orders_pkey PRIMARY KEY (id),
    CONSTRAINT orders_amount_check CHECK (amount_kopecks >= 0),
    CONSTRAINT orders_status_check CHECK (status IN ('pending', 'paid', 'canceled'))
);

CREATE UNIQUE INDEX orders_user_key_unique ON billing.orders (user_id, idempotency_key);
CREATE INDEX orders_user_created_idx ON billing.orders (user_id, created_at DESC);

CREATE TABLE billing.payments (
    id                   uuid NOT NULL,
    order_id             uuid NOT NULL REFERENCES billing.orders (id),
    provider             text NOT NULL,
    provider_payment_id  text NOT NULL,
    status               text NOT NULL DEFAULT 'pending',
    amount_kopecks       bigint NOT NULL,
    currency             text NOT NULL DEFAULT 'RUB',
    idempotency_key      text NOT NULL,
    paid_at              timestamptz,
    raw_json             jsonb NOT NULL DEFAULT '{}'::jsonb,
    receipt_registration text NOT NULL DEFAULT '',
    receipt_email        text NOT NULL DEFAULT '',
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT payments_pkey PRIMARY KEY (id),
    CONSTRAINT payments_amount_check CHECK (amount_kopecks >= 0),
    CONSTRAINT payments_status_check CHECK (status IN ('pending', 'succeeded', 'canceled'))
);

CREATE UNIQUE INDEX payments_provider_id_unique ON billing.payments (provider, provider_payment_id);
CREATE UNIQUE INDEX payments_order_key_unique ON billing.payments (order_id, idempotency_key);
CREATE INDEX payments_order_idx ON billing.payments (order_id);

CREATE TABLE billing.webhook_events (
    id           uuid NOT NULL,
    provider     text NOT NULL,
    event_id     text NOT NULL,
    payload_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    status       text NOT NULL DEFAULT 'received',
    processed_at timestamptz,
    error        text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT webhook_events_pkey PRIMARY KEY (id),
    CONSTRAINT webhook_events_status_check CHECK (status IN ('received', 'processed', 'failed'))
);

CREATE UNIQUE INDEX webhook_events_provider_event_unique ON billing.webhook_events (provider, event_id);
CREATE INDEX webhook_events_created_idx ON billing.webhook_events (created_at DESC);

CREATE TABLE billing.usage_daily (
    user_id    uuid NOT NULL,
    date       date NOT NULL,
    feature    text NOT NULL,
    count      integer NOT NULL DEFAULT 0,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT usage_daily_pkey PRIMARY KEY (user_id, date, feature),
    CONSTRAINT usage_daily_count_check CHECK (count >= 0)
);

CREATE INDEX usage_daily_user_date_idx ON billing.usage_daily (user_id, date);

CREATE TABLE billing.refunds (
    id             uuid NOT NULL,
    payment_id     uuid NOT NULL REFERENCES billing.payments (id),
    amount_kopecks bigint NOT NULL,
    reason         text NOT NULL DEFAULT '',
    author_id      uuid,
    created_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT refunds_pkey PRIMARY KEY (id),
    CONSTRAINT refunds_amount_check CHECK (amount_kopecks > 0)
);

CREATE INDEX refunds_payment_idx ON billing.refunds (payment_id);

COMMIT;
