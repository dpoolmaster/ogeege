BEGIN;

DELETE FROM ai.prompt_templates
WHERE id IN (
    '01900000-0000-7000-8000-000000000018',
    '01900000-0000-7000-8000-000000000019'
);

UPDATE ai.prompt_templates
SET status = 'active', updated_at = now()
WHERE id IN (
    SELECT DISTINCT ON (code) id
    FROM ai.prompt_templates
    WHERE code IN ('determine_task_topic_branch', 'determine_task_topic_subtopic')
    ORDER BY code, version DESC
);

COMMIT;
