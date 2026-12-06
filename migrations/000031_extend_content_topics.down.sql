-- Rollback for the migration that added educational metadata to content.topics.
-- WARNING: this permanently deletes all values stored in these columns.

BEGIN;

ALTER TABLE content.topics
    DROP CONSTRAINT IF EXISTS topics_node_type_check,
    DROP CONSTRAINT IF EXISTS topics_target_grade_check,
    DROP CONSTRAINT IF EXISTS topics_introduced_in_grade_check,
    DROP CONSTRAINT IF EXISTS topics_recommended_grades_check;

ALTER TABLE content.topics
    DROP COLUMN IF EXISTS node_type,
    DROP COLUMN IF EXISTS description,
    DROP COLUMN IF EXISTS target_grade,
    DROP COLUMN IF EXISTS introduced_in_grade,
    DROP COLUMN IF EXISTS recommended_grades,
    DROP COLUMN IF EXISTS content,
    DROP COLUMN IF EXISTS learning_outcomes,
    DROP COLUMN IF EXISTS oge_significance,
    DROP COLUMN IF EXISTS oge_relevance,
    DROP COLUMN IF EXISTS methodological_recommendations;

COMMIT;
