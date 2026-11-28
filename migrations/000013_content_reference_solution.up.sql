ALTER TABLE content.tasks
    ADD COLUMN reference_solution_md text;

ALTER TABLE content.task_versions
    ADD COLUMN reference_solution_md text;
