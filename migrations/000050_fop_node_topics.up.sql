-- Каноническое покрытие абзацев ФОП листовыми подтемами трека.
-- Связь не зависит от номера КИМ: один абзац хранит разметку один раз.
CREATE TABLE content.fop_node_topics (
    id                  uuid PRIMARY KEY,
    fop_document_id     uuid NOT NULL REFERENCES content.fop_documents (id) ON DELETE CASCADE,
    fop_node_id         uuid NOT NULL REFERENCES content.fop_nodes (id) ON DELETE CASCADE,
    fop_node_source_id  text NOT NULL,
    parent_source_id    text NOT NULL DEFAULT '',
    topic_id            uuid NOT NULL REFERENCES content.topics (id) ON DELETE CASCADE,
    coverage_weight     numeric(4,2) NOT NULL,
    reason              text NOT NULL DEFAULT '',
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT fop_node_topics_weight_check
        CHECK (coverage_weight IN (1.00, 0.75, 0.50, 0.25)),
    CONSTRAINT fop_node_topics_source_id_check
        CHECK (btrim(fop_node_source_id) <> ''),
    CONSTRAINT fop_node_topics_node_topic_unique UNIQUE (fop_node_id, topic_id)
);

CREATE INDEX fop_node_topics_topic_idx
    ON content.fop_node_topics (topic_id);
CREATE INDEX fop_node_topics_document_idx
    ON content.fop_node_topics (fop_document_id, fop_node_id);
