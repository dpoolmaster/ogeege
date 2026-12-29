BEGIN;

DELETE FROM ai.prompt_templates
WHERE id IN (
    '01900000-0000-7000-8000-000000000024',
    '01900000-0000-7000-8000-000000000025',
    '01900000-0000-7000-8000-000000000026',
    '01900000-0000-7000-8000-000000000027'
);

UPDATE ai.prompt_templates
SET status = 'active', updated_at = now()
WHERE id IN (
    SELECT DISTINCT ON (code) id
    FROM ai.prompt_templates
    WHERE code IN (
        'determine_task_topic',
        'determine_task_topic_branch',
        'determine_task_topic_subtopic',
        'generate_task_solution'
    )
    ORDER BY code, version DESC
);

COMMIT;
