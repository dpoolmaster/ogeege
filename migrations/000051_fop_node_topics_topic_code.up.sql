-- Человекочитаемый код подтемы из content.topics.code для просмотра связей
-- без join с рубрикатором.
ALTER TABLE content.fop_node_topics
    ADD COLUMN topic_code text;

UPDATE content.fop_node_topics AS fnt
SET topic_code = t.code
FROM content.topics AS t
WHERE t.id = fnt.topic_id;

ALTER TABLE content.fop_node_topics
    ALTER COLUMN topic_code SET NOT NULL,
    ADD CONSTRAINT fop_node_topics_topic_code_check
        CHECK (btrim(topic_code) <> '');
