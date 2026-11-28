-- Откат удаляет эталонные решения. Это допустимая потеря для этапа:
-- задания и история версий сохраняются, но автопроверка части 2 без эталона
-- становится недоступной.
ALTER TABLE content.task_versions
    DROP COLUMN IF EXISTS reference_solution_md;

ALTER TABLE content.tasks
    DROP COLUMN IF EXISTS reference_solution_md;
