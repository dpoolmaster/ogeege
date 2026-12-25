CREATE TABLE ai.providers (
    id         uuid PRIMARY KEY,
    name       text NOT NULL,
    base_url   text NOT NULL,
    api_key    text NOT NULL,
    status     text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT providers_status_check CHECK (status IN ('active', 'disabled'))
);

CREATE INDEX providers_status_idx ON ai.providers (status);

CREATE TABLE ai.models (
    id                uuid PRIMARY KEY,
    provider_id       uuid NOT NULL REFERENCES ai.providers(id),
    display_name      text NOT NULL,
    model_name        text NOT NULL,
    temperature       numeric(4, 2) NOT NULL DEFAULT 0,
    max_tokens        integer NOT NULL,
    cost_per_1k_tokens numeric(12, 6) NOT NULL DEFAULT 0,
    status            text NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT models_status_check CHECK (status IN ('active', 'disabled')),
    CONSTRAINT models_temperature_check CHECK (temperature >= 0 AND temperature <= 2),
    CONSTRAINT models_max_tokens_check CHECK (max_tokens > 0),
    CONSTRAINT models_cost_check CHECK (cost_per_1k_tokens >= 0)
);

CREATE INDEX models_provider_idx ON ai.models (provider_id);

CREATE TABLE ai.model_routes (
    role     text PRIMARY KEY,
    model_id uuid REFERENCES ai.models(id),
    CONSTRAINT model_routes_role_check CHECK (role IN ('standard', 'complex', 'image'))
);

CREATE TABLE ai.operation_routes (
    operation text PRIMARY KEY,
    role      text NOT NULL REFERENCES ai.model_routes(role)
);

INSERT INTO ai.model_routes (role, model_id) VALUES
    ('standard', NULL),
    ('complex', NULL),
    ('image', NULL);

INSERT INTO ai.operation_routes (operation, role) VALUES
    ('check_extended_answer', 'complex'),
    ('explain_error', 'standard'),
    ('session_summary', 'standard'),
    ('plan_comment', 'standard'),
    ('forecast_comment', 'standard'),
    ('suggest_short_answer', 'standard'),
    ('generate_theory', 'standard'),
    ('generate_subtopics', 'standard'),
    ('generate_illustration', 'image');
