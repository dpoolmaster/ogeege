INSERT INTO ai.operation_routes (operation, role)
VALUES
    ('determine_task_topic_branch', 'standard'),
    ('determine_task_topic_subtopic', 'standard')
ON CONFLICT (operation) DO NOTHING;
