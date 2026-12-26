BEGIN;

DELETE FROM ai.prompt_templates
WHERE id = '01900000-0000-7000-8000-000000000021';

UPDATE ai.prompt_templates
SET status = 'active', updated_at = now()
WHERE id = (
    SELECT id
    FROM ai.prompt_templates
    WHERE code = 'generate_task_solution'
    ORDER BY version DESC
    LIMIT 1
);

COMMIT;
