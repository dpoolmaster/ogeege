-- Кодификатор элементов содержания хранится снимком учебного года.
-- Архивные годы добавляются отдельными снимками и не меняют существующие.
CREATE TABLE content.kes_codifiers (
    id           uuid PRIMARY KEY,
    exam_year_id uuid NOT NULL REFERENCES content.exam_years (id) ON DELETE CASCADE,
    source       text NOT NULL,
    source_url   text NOT NULL,
    source_hash  bytea NOT NULL,
    fetched_at   timestamptz NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT kes_codifiers_exam_year_unique UNIQUE (exam_year_id)
);

CREATE TABLE content.kes_elements (
    id                uuid PRIMARY KEY,
    codifier_id       uuid NOT NULL REFERENCES content.kes_codifiers (id) ON DELETE CASCADE,
    parent_id         uuid REFERENCES content.kes_elements (id) ON DELETE RESTRICT,
    code              text NOT NULL,
    title             text NOT NULL,
    order_index       integer NOT NULL DEFAULT 0,
    level             text NOT NULL DEFAULT '',
    study_class       text NOT NULL DEFAULT '',
    in_previous_years boolean,
    included          boolean NOT NULL DEFAULT true,
    removed_at        timestamptz,
    topic_id          uuid REFERENCES content.topics (id) ON DELETE SET NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT kes_elements_order_check CHECK (order_index >= 0),
    CONSTRAINT kes_elements_codifier_code_unique UNIQUE (codifier_id, code)
);

CREATE INDEX kes_elements_tree_idx ON content.kes_elements (codifier_id, parent_id, order_index);
CREATE INDEX kes_elements_topic_idx ON content.kes_elements (topic_id);

ALTER TABLE content.tasks
    ADD COLUMN kes_element_id uuid REFERENCES content.kes_elements (id) ON DELETE SET NULL;

CREATE INDEX tasks_kes_element_idx ON content.tasks (kes_element_id);
