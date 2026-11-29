DROP INDEX learning.sessions_exam_year_idx;

ALTER TABLE learning.sessions
    DROP COLUMN IF EXISTS exam_year_id;
