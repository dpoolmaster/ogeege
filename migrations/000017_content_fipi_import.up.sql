-- Архив исходной разметки условия: MathML/HTML источника хранится отдельно
-- от канонического Markdown с LaTeX, чтобы конвертацию можно было повторить.
ALTER TABLE content.tasks
    ADD COLUMN statement_raw text NOT NULL DEFAULT '';

ALTER TABLE content.task_versions
    ADD COLUMN statement_raw text NOT NULL DEFAULT '';

CREATE TABLE content.import_jobs (
    id              uuid PRIMARY KEY,
    kind            text NOT NULL,
    exam_year_id    uuid NOT NULL REFERENCES content.exam_years (id) ON DELETE RESTRICT,
    status          text NOT NULL,
    settings        jsonb NOT NULL DEFAULT '{}'::jsonb,
    cursor          jsonb NOT NULL DEFAULT '{}'::jsonb,
    total           integer NOT NULL DEFAULT 0,
    processed       integer NOT NULL DEFAULT 0,
    verified        integer NOT NULL DEFAULT 0,
    needs_review    integer NOT NULL DEFAULT 0,
    failed          integer NOT NULL DEFAULT 0,
    daily_processed integer NOT NULL DEFAULT 0,
    daily_date      date,
    limit_reached   boolean NOT NULL DEFAULT false,
    last_error      text NOT NULL DEFAULT '',
    created_by      uuid,
    started_at      timestamptz,
    finished_at     timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT import_jobs_kind_check CHECK (kind IN ('fipi_scan', 'sdamgia_sync')),
    CONSTRAINT import_jobs_status_check CHECK (status IN ('pending', 'running', 'paused', 'completed', 'failed', 'cancelled')),
    CONSTRAINT import_jobs_counters_check CHECK (
        total >= 0 AND processed >= 0 AND verified >= 0 AND
        needs_review >= 0 AND failed >= 0 AND daily_processed >= 0
    )
);

-- Одновременно допускается не более одной активной (возобновляемой) работы.
CREATE UNIQUE INDEX import_jobs_single_active
    ON content.import_jobs ((true))
    WHERE status IN ('pending', 'running', 'paused');

CREATE INDEX import_jobs_status_idx ON content.import_jobs (status, updated_at DESC);

CREATE TABLE content.import_items (
    id               uuid PRIMARY KEY,
    job_id           uuid NOT NULL REFERENCES content.import_jobs (id) ON DELETE CASCADE,
    source           text NOT NULL,
    external_id      text NOT NULL,
    external_guid    text,
    source_url       text,
    status           text NOT NULL,
    answer_type      text,
    kes_codes        text[] NOT NULL DEFAULT '{}',
    kim_number_id    uuid REFERENCES content.kim_numbers (id) ON DELETE SET NULL,
    topic_id         uuid REFERENCES content.topics (id) ON DELETE SET NULL,
    difficulty       text,
    max_primary_score numeric(6, 2),
    statement_md     text NOT NULL DEFAULT '',
    statement_raw    text NOT NULL DEFAULT '',
    images           jsonb NOT NULL DEFAULT '[]'::jsonb,
    options          jsonb NOT NULL DEFAULT '[]'::jsonb,
    answer_candidate text,
    answer_display   text,
    answer_verified  boolean NOT NULL DEFAULT false,
    ai_attempts      integer NOT NULL DEFAULT 0,
    solve_attempts   integer NOT NULL DEFAULT 0,
    content_hash     bytea,
    image_phash      text NOT NULL DEFAULT '',
    task_id          uuid,
    error            text NOT NULL DEFAULT '',
    review_reason    text NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT import_items_status_check CHECK (status IN (
        'pending', 'fetched', 'parsed', 'mapped', 'awaiting_answer',
        'verified', 'needs_review', 'imported', 'duplicate', 'failed'
    )),
    CONSTRAINT import_items_attempts_check CHECK (ai_attempts >= 0 AND solve_attempts >= 0),
    CONSTRAINT import_items_source_external_unique UNIQUE (source, external_id)
);

CREATE INDEX import_items_job_status_idx ON content.import_items (job_id, status, id);
CREATE INDEX import_items_job_cursor_idx ON content.import_items (job_id, id);
CREATE INDEX import_items_hash_idx ON content.import_items (content_hash);

CREATE TABLE content.external_tasks (
    id            uuid PRIMARY KEY,
    source        text NOT NULL,
    external_id   text NOT NULL,
    url           text,
    statement_md  text NOT NULL DEFAULT '',
    answer_text   text NOT NULL DEFAULT '',
    solution_md   text NOT NULL DEFAULT '',
    content_hash  bytea,
    image_phash   text NOT NULL DEFAULT '',
    fetched_at    timestamptz NOT NULL,
    CONSTRAINT external_tasks_source_external_unique UNIQUE (source, external_id)
);

CREATE INDEX external_tasks_hash_idx ON content.external_tasks (content_hash);

CREATE TABLE content.external_task_matches (
    id               uuid PRIMARY KEY,
    external_task_id uuid NOT NULL REFERENCES content.external_tasks (id) ON DELETE CASCADE,
    import_item_id   uuid NOT NULL REFERENCES content.import_items (id) ON DELETE CASCADE,
    score            numeric(4, 3) NOT NULL,
    method           text NOT NULL,
    status           text NOT NULL,
    decided_by       uuid,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT external_task_matches_score_check CHECK (score >= 0 AND score <= 1),
    CONSTRAINT external_task_matches_method_check CHECK (method IN ('text_shingle', 'image_phash', 'manual')),
    CONSTRAINT external_task_matches_status_check CHECK (status IN ('proposed', 'accepted', 'rejected')),
    CONSTRAINT external_task_matches_unique UNIQUE (external_task_id, import_item_id)
);

CREATE INDEX external_task_matches_item_idx ON content.external_task_matches (import_item_id, status);
