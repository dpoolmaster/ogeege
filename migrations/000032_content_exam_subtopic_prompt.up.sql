-- Migration: add an optional subtopic generation prompt file to content.exams
-- PostgreSQL
--
-- An empty value means the "Create subtopics" action is unavailable for the track.
-- The path is data, not a branch on the track code.

BEGIN;

ALTER TABLE content.exams
    ADD COLUMN subtopic_prompt_file text;

COMMENT ON COLUMN content.exams.subtopic_prompt_file IS
    'Path to the subtopic generation prompt file inside the embedded prompts set; empty means the action is unavailable.';

COMMIT;
