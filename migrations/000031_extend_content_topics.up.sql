-- Migration: extend content.topics with educational metadata
-- PostgreSQL
--
-- Assumption:
--   The existing content.topics hierarchy uses exactly three levels:
--     depth 0 = section
--     depth 1 = topic
--     depth 2 = subtopic
--
-- The migration derives node_type from the existing parent_id hierarchy.
-- It intentionally does not assign a DEFAULT to node_type: a default of
-- 'topic' would silently misclassify existing sections and subtopics.

BEGIN;

ALTER TABLE content.topics
    ADD COLUMN node_type text,
    ADD COLUMN description text,
    ADD COLUMN target_grade smallint,
    ADD COLUMN introduced_in_grade smallint,
    ADD COLUMN recommended_grades smallint[],
    ADD COLUMN content jsonb,
    ADD COLUMN learning_outcomes jsonb,
    ADD COLUMN oge_significance jsonb,
    ADD COLUMN oge_relevance jsonb,
    ADD COLUMN methodological_recommendations jsonb;

-- Validate that every row belongs to the expected three-level tree.
-- If the table contains deeper hierarchies or disconnected records,
-- stop rather than assigning incorrect node types.
DO $$
DECLARE
    total_rows bigint;
    classified_rows bigint;
    too_deep_rows bigint;
BEGIN
    SELECT count(*)
      INTO total_rows
      FROM content.topics;

    WITH RECURSIVE topic_tree AS (
        SELECT id, 0 AS depth
        FROM content.topics
        WHERE parent_id IS NULL

        UNION ALL

        SELECT child.id, parent.depth + 1
        FROM content.topics AS child
        JOIN topic_tree AS parent
          ON child.parent_id = parent.id
    )
    SELECT
        count(*) FILTER (WHERE depth <= 2),
        count(*) FILTER (WHERE depth > 2)
    INTO classified_rows, too_deep_rows
    FROM topic_tree;

    IF classified_rows <> total_rows THEN
        RAISE EXCEPTION
            'Cannot classify all content.topics rows: total %, reachable at depths 0..2 or deeper %',
            total_rows, classified_rows;
    END IF;

    IF too_deep_rows > 0 THEN
        RAISE EXCEPTION
            'Expected a three-level hierarchy, but found % row(s) deeper than level 2',
            too_deep_rows;
    END IF;
END
$$;

-- Backfill node_type using the hierarchy:
-- root -> section, child -> topic, grandchild -> subtopic.
WITH RECURSIVE topic_tree AS (
    SELECT id, 0 AS depth
    FROM content.topics
    WHERE parent_id IS NULL

    UNION ALL

    SELECT child.id, parent.depth + 1
    FROM content.topics AS child
    JOIN topic_tree AS parent
      ON child.parent_id = parent.id
)
UPDATE content.topics AS topic
SET node_type = CASE topic_tree.depth
    WHEN 0 THEN 'section'
    WHEN 1 THEN 'topic'
    WHEN 2 THEN 'subtopic'
END
FROM topic_tree
WHERE topic.id = topic_tree.id;

ALTER TABLE content.topics
    ALTER COLUMN node_type SET NOT NULL;

ALTER TABLE content.topics
    ADD CONSTRAINT topics_node_type_check
        CHECK (node_type IN ('section', 'topic', 'subtopic')),
    ADD CONSTRAINT topics_target_grade_check
        CHECK (target_grade IS NULL OR target_grade BETWEEN 1 AND 11),
    ADD CONSTRAINT topics_introduced_in_grade_check
        CHECK (
            introduced_in_grade IS NULL
            OR introduced_in_grade BETWEEN 1 AND 11
        ),
    ADD CONSTRAINT topics_recommended_grades_check
        CHECK (
            recommended_grades IS NULL
            OR (
                array_position(recommended_grades, NULL) IS NULL
                AND recommended_grades <@ ARRAY[1,2,3,4,5,6,7,8,9,10,11]::smallint[]
            )
        );

COMMENT ON COLUMN content.topics.node_type IS
    'Rubricator node type: section, topic or subtopic.';
COMMENT ON COLUMN content.topics.description IS
    'Short description of the topic and the scope of its content.';
COMMENT ON COLUMN content.topics.target_grade IS
    'Grade for which the educational material is intended.';
COMMENT ON COLUMN content.topics.introduced_in_grade IS
    'Grade in which the subtopic is first systematically introduced.';
COMMENT ON COLUMN content.topics.recommended_grades IS
    'Grades in which the subtopic is recommended for study, practice or revision.';
COMMENT ON COLUMN content.topics.content IS
    'Structured metadata describing the concepts, skills, knowledge and scope of a subtopic; not a full lesson text.';
COMMENT ON COLUMN content.topics.learning_outcomes IS
    'Structured expected learning outcomes for a subtopic.';
COMMENT ON COLUMN content.topics.oge_significance IS
    'Structured description of the subtopic significance and use in OGE preparation.';
COMMENT ON COLUMN content.topics.oge_relevance IS
    'Structured description of the relevance of a topic to the OGE examination.';
COMMENT ON COLUMN content.topics.methodological_recommendations IS
    'Structured methodological recommendations for teaching and revising a topic.';

COMMIT;
