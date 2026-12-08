-- Migration: схема progress — ежедневная статистика, прогноз балла и недельные отчёты.
-- PostgreSQL
--
-- Агрегаты пересчитываются при чтении из фактов learning и перезаписываются по
-- ключу. Персональных данных здесь нет: только user_id и числа.
-- Межсхемные Foreign Key и JOIN запрещены.

BEGIN;

CREATE SCHEMA IF NOT EXISTS progress;

CREATE TABLE progress.daily_stats (
    user_id      uuid NOT NULL,
    exam_year_id uuid NOT NULL,
    date    date NOT NULL,
    tasks        integer NOT NULL DEFAULT 0,
    correct      integer NOT NULL DEFAULT 0,
    seconds      integer NOT NULL DEFAULT 0,
    sessions     integer NOT NULL DEFAULT 0,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT daily_stats_pkey PRIMARY KEY (user_id, exam_year_id, date),
    CONSTRAINT daily_stats_tasks_check CHECK (tasks >= 0),
    CONSTRAINT daily_stats_correct_check CHECK (correct >= 0 AND correct <= tasks),
    CONSTRAINT daily_stats_seconds_check CHECK (seconds >= 0),
    CONSTRAINT daily_stats_sessions_check CHECK (sessions >= 0)
);

CREATE INDEX daily_stats_user_year_idx
    ON progress.daily_stats (user_id, exam_year_id, date);

CREATE TABLE progress.score_forecasts (
    user_id          uuid NOT NULL,
    exam_year_id     uuid NOT NULL,
    exam_id          uuid NOT NULL,
    expected_primary numeric(8, 2) NOT NULL,
    interval_low     numeric(8, 2) NOT NULL,
    interval_high    numeric(8, 2) NOT NULL,
    coverage         numeric(4, 3) NOT NULL,
    confidence       numeric(4, 3) NOT NULL,
    low_confidence   boolean NOT NULL DEFAULT true,
    test_score       integer,
    grade            integer,
    basis_json       jsonb NOT NULL DEFAULT '{}'::jsonb,
    scale_snapshot   jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT score_forecasts_pkey PRIMARY KEY (user_id, exam_year_id),
    CONSTRAINT score_forecasts_expected_check CHECK (expected_primary >= 0),
    CONSTRAINT score_forecasts_interval_check CHECK (interval_low >= 0 AND interval_high >= interval_low),
    CONSTRAINT score_forecasts_coverage_check CHECK (coverage >= 0 AND coverage <= 1),
    CONSTRAINT score_forecasts_confidence_check CHECK (confidence >= 0 AND confidence <= 1),
    CONSTRAINT score_forecasts_grade_check CHECK (grade IS NULL OR (grade >= 1 AND grade <= 5))
);

CREATE INDEX score_forecasts_exam_idx ON progress.score_forecasts (exam_id);

CREATE TABLE progress.weekly_reports (
    user_id     uuid NOT NULL,
    week_start  date NOT NULL,
    report_json jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT weekly_reports_pkey PRIMARY KEY (user_id, week_start)
);

CREATE INDEX weekly_reports_week_idx
    ON progress.weekly_reports (week_start);

COMMIT;
