-- Откат: возвращаем practice_check в features бесплатного тарифа.

BEGIN;

UPDATE billing.plans
SET features_json = jsonb_set(
    features_json,
    '{features}',
    COALESCE(features_json->'features', '[]'::jsonb) || '["practice_check"]'::jsonb
)
WHERE code = 'free'
  AND exam_id IS NULL
  AND NOT (COALESCE(features_json->'features', '[]'::jsonb) ? 'practice_check');

COMMIT;
