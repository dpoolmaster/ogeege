CREATE SCHEMA IF NOT EXISTS ai;

CREATE TABLE ai.prompt_templates (
    id              uuid PRIMARY KEY,
    code            text NOT NULL,
    subject         text,
    answer_kind     text,
    version         integer NOT NULL,
    system_prompt   text NOT NULL,
    user_prompt     text NOT NULL,
    response_schema jsonb NOT NULL DEFAULT '{}'::jsonb,
    status          text NOT NULL,
    created_by      uuid,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT prompt_templates_status_check CHECK (status IN ('active', 'draft', 'archived')),
    CONSTRAINT prompt_templates_version_check CHECK (version > 0),
    CONSTRAINT prompt_templates_code_version_unique UNIQUE (code, version)
);

CREATE UNIQUE INDEX prompt_templates_active_unique
    ON ai.prompt_templates (code)
    WHERE status = 'active';

CREATE INDEX prompt_templates_code_idx ON ai.prompt_templates (code, version DESC);

CREATE TABLE ai.requests (
    id               uuid PRIMARY KEY,
    kind             text NOT NULL,
    user_id          uuid,
    template_id      uuid,
    template_version integer NOT NULL DEFAULT 0,
    model            text NOT NULL,
    payload          jsonb NOT NULL DEFAULT '{}'::jsonb,
    response         text NOT NULL DEFAULT '',
    status           text NOT NULL,
    error_text       text NOT NULL DEFAULT '',
    tokens_in        integer NOT NULL DEFAULT 0,
    tokens_out       integer NOT NULL DEFAULT 0,
    cost             numeric(12, 6) NOT NULL DEFAULT 0,
    latency_ms       integer NOT NULL DEFAULT 0,
    created_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT requests_status_check CHECK (status IN ('success', 'error')),
    CONSTRAINT requests_tokens_check CHECK (tokens_in >= 0 AND tokens_out >= 0),
    CONSTRAINT requests_cost_check CHECK (cost >= 0),
    CONSTRAINT requests_latency_check CHECK (latency_ms >= 0)
);

CREATE INDEX requests_created_idx ON ai.requests (created_at DESC);
CREATE INDEX requests_kind_idx ON ai.requests (kind, created_at DESC);

CREATE TABLE ai.reviews (
    id              uuid PRIMARY KEY,
    answer_id       uuid NOT NULL,
    request_id      uuid,
    template_id     uuid,
    template_version integer NOT NULL DEFAULT 0,
    model           text NOT NULL,
    verdict         text NOT NULL,
    awarded_points  numeric(6, 2) NOT NULL,
    max_points      numeric(6, 2) NOT NULL,
    confidence      numeric(4, 3) NOT NULL,
    needs_human     boolean NOT NULL,
    criteria_json   jsonb NOT NULL DEFAULT '[]'::jsonb,
    comment         text NOT NULL DEFAULT '',
    recommendations text NOT NULL DEFAULT '',
    raw_response    text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ai_reviews_verdict_check CHECK (verdict IN ('correct', 'partial', 'incorrect', 'unclear')),
    CONSTRAINT ai_reviews_points_check CHECK (awarded_points >= 0 AND awarded_points <= max_points),
    CONSTRAINT ai_reviews_confidence_check CHECK (confidence >= 0 AND confidence <= 1),
    CONSTRAINT ai_reviews_answer_unique UNIQUE (answer_id)
);

CREATE INDEX ai_reviews_created_idx ON ai.reviews (created_at DESC);

CREATE TABLE ai.usage_daily (
    day        date PRIMARY KEY,
    requests   integer NOT NULL DEFAULT 0,
    tokens_in  integer NOT NULL DEFAULT 0,
    tokens_out integer NOT NULL DEFAULT 0,
    cost       numeric(12, 6) NOT NULL DEFAULT 0,
    errors     integer NOT NULL DEFAULT 0,
    CONSTRAINT usage_daily_requests_check CHECK (requests >= 0),
    CONSTRAINT usage_daily_tokens_check CHECK (tokens_in >= 0 AND tokens_out >= 0),
    CONSTRAINT usage_daily_cost_check CHECK (cost >= 0),
    CONSTRAINT usage_daily_errors_check CHECK (errors >= 0)
);
