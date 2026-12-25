INSERT INTO ai.operation_routes (operation, role)
VALUES ('determine_task_kim', 'standard')
ON CONFLICT (operation) DO NOTHING;
