-- Справочные главы ФОП: редакции документа, дерево узлов и строки таблиц.
-- Редакция документа определяется номером приказа, датой приказа и датой редакции.
CREATE TABLE content.fop_documents (
    id            uuid PRIMARY KEY,
    order_number  text NOT NULL,
    order_date    date NOT NULL,
    revision_date date NOT NULL,
    source_file   text NOT NULL DEFAULT '',
    source_title  text NOT NULL DEFAULT '',
    total_pages   integer NOT NULL DEFAULT 0,
    generated_at  date,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT fop_documents_order_number_check CHECK (btrim(order_number) <> ''),
    CONSTRAINT fop_documents_total_pages_check CHECK (total_pages >= 0),
    CONSTRAINT fop_documents_revision_unique UNIQUE (order_number, order_date, revision_date)
);

CREATE TABLE content.fop_nodes (
    id              uuid PRIMARY KEY,
    document_id     uuid NOT NULL REFERENCES content.fop_documents (id) ON DELETE CASCADE,
    parent_id       uuid REFERENCES content.fop_nodes (id) ON DELETE RESTRICT,
    node_type       text NOT NULL,
    source_id       text NOT NULL,
    code            text NOT NULL DEFAULT '',
    code_occurrence integer,
    order_index     integer NOT NULL DEFAULT 0,
    heading         text NOT NULL DEFAULT '',
    title           text NOT NULL DEFAULT '',
    text            text NOT NULL DEFAULT '',
    kind            text NOT NULL DEFAULT '',
    caption         text NOT NULL DEFAULT '',
    columns         jsonb,
    page_start      integer NOT NULL,
    page_end        integer NOT NULL,
    source_hash     bytea,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT fop_nodes_type_check CHECK (node_type IN ('chapter', 'section', 'paragraph', 'table')),
    CONSTRAINT fop_nodes_kind_check CHECK (kind IN ('', 'body', 'amendment_note')),
    CONSTRAINT fop_nodes_order_check CHECK (order_index >= 0),
    CONSTRAINT fop_nodes_pages_check CHECK (page_start >= 1 AND page_end >= page_start),
    CONSTRAINT fop_nodes_code_occurrence_check CHECK (code_occurrence IS NULL OR code_occurrence >= 1),
    CONSTRAINT fop_nodes_columns_check CHECK (columns IS NULL OR jsonb_typeof(columns) = 'array'),
    CONSTRAINT fop_nodes_document_source_unique UNIQUE (document_id, source_id)
);

-- Код главы уникален в пределах документа: глава ищется по коду при повторном импорте.
CREATE UNIQUE INDEX fop_nodes_chapter_code_unique
    ON content.fop_nodes (document_id, code)
    WHERE node_type = 'chapter';

CREATE INDEX fop_nodes_tree_idx ON content.fop_nodes (document_id, parent_id, order_index);

CREATE TABLE content.fop_table_rows (
    id            uuid PRIMARY KEY,
    table_node_id uuid NOT NULL REFERENCES content.fop_nodes (id) ON DELETE CASCADE,
    parent_row_id uuid REFERENCES content.fop_table_rows (id) ON DELETE CASCADE,
    source_id     text NOT NULL,
    row_type      text NOT NULL,
    code          text NOT NULL DEFAULT '',
    text          text NOT NULL DEFAULT '',
    extra         jsonb,
    order_index   integer NOT NULL DEFAULT 0,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT fop_table_rows_type_check CHECK (row_type IN ('group', 'item')),
    CONSTRAINT fop_table_rows_order_check CHECK (order_index >= 0),
    CONSTRAINT fop_table_rows_extra_check CHECK (extra IS NULL OR jsonb_typeof(extra) = 'object'),
    CONSTRAINT fop_table_rows_source_unique UNIQUE (table_node_id, source_id)
);

CREATE INDEX fop_table_rows_tree_idx ON content.fop_table_rows (table_node_id, parent_row_id, order_index);
