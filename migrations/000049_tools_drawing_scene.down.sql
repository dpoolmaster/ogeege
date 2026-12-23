-- Rollback for drawing scene.
--
-- Сцена — необязательное дополнение к публичному SVG, поэтому удаление
-- колонки не меняет сами рисунки.

BEGIN;

ALTER TABLE tools.drawings
    DROP COLUMN IF EXISTS scene;

COMMIT;
