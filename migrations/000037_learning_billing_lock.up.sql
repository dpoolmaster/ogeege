-- Migration: состояния блокировки проверки части 2 при отсутствии подписки.
-- PostgreSQL
--
-- locked — развёрнутый ответ сохранён, но проверка заблокирована оплатой;
-- partial — результат посчитан без оценки части 2.
--
-- DOWN предварительно приводит новые значения к прежним, чтобы данные
-- не нарушали восстанавливаемое ограничение.

BEGIN;

ALTER TABLE learning.answers
    DROP CONSTRAINT answers_status_check;

ALTER TABLE learning.answers
    ADD CONSTRAINT answers_status_check
    CHECK (status IN ('submitted', 'checked', 'pending', 'in_review', 'ai_checked', 'reviewed', 'locked'));

ALTER TABLE learning.session_results
    DROP CONSTRAINT session_results_status_check;

ALTER TABLE learning.session_results
    ADD CONSTRAINT session_results_status_check
    CHECK (status IN ('final', 'pending_review', 'partial'));

COMMIT;
