INSERT INTO ai.operation_routes (operation, role)
VALUES ('generate_task_solution', 'standard')
ON CONFLICT (operation) DO NOTHING;
