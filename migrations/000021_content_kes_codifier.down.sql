DROP INDEX content.tasks_kes_element_idx;

ALTER TABLE content.tasks
    DROP COLUMN IF EXISTS kes_element_id;

DROP TABLE content.kes_elements;
DROP TABLE content.kes_codifiers;
