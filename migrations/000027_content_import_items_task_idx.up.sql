CREATE INDEX import_items_task_idx ON content.import_items (task_id) WHERE task_id IS NOT NULL;
