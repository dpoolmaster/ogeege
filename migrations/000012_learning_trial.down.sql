-- Откат не удаляет сессии и результаты. Непроверенные ответы становятся
-- неверными (is_correct = false, checked_at = now()), это допустимая потеря
-- при откате этапа.
DROP INDEX IF EXISTS learning.sessions_deadline_idx;

UPDATE learning.answers
SET is_correct = COALESCE(is_correct, false),
    checked_at = COALESCE(checked_at, now())
WHERE is_correct IS NULL OR checked_at IS NULL;

ALTER TABLE learning.answers
    ALTER COLUMN is_correct SET NOT NULL,
    ALTER COLUMN checked_at SET NOT NULL;

ALTER TABLE learning.answers DROP CONSTRAINT IF EXISTS answers_status_check;
ALTER TABLE learning.answers DROP COLUMN IF EXISTS status;

ALTER TABLE learning.session_results DROP CONSTRAINT IF EXISTS session_results_status_check;
ALTER TABLE learning.session_results DROP COLUMN IF EXISTS scale_snapshot;
ALTER TABLE learning.session_results DROP COLUMN IF EXISTS status;
