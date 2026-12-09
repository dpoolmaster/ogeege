-- Migration: настройка напоминаний о запланированных сессиях.
-- PostgreSQL
--
-- По умолчанию напоминания включены, как и остальные необязательные
-- уведомления. Колонка NOT NULL, чтобы чтение настроек не давало NULL.

BEGIN;

ALTER TABLE profile.settings
    ADD COLUMN session_reminders boolean NOT NULL DEFAULT true;

COMMIT;
