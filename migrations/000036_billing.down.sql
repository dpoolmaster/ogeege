-- Migration: откат схемы billing.
-- PostgreSQL

BEGIN;

DROP SCHEMA IF EXISTS billing CASCADE;

COMMIT;
