-- Migration: откат шаблона письма об успешной оплате.
-- PostgreSQL

BEGIN;

DELETE FROM notify.templates WHERE code = 'payment_succeeded';

COMMIT;
