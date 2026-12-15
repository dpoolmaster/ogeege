-- В бесплатном тарифе код practice_check в features означает безлимитную
-- проверку практики, поэтому суточный лимит должен задаваться только в limits.
-- Убираем practice_check из features ранее засеянного бесплатного тарифа.

BEGIN;

UPDATE billing.plans
SET features_json = jsonb_set(
    features_json,
    '{features}',
    COALESCE((
        SELECT jsonb_agg(value)
        FROM jsonb_array_elements_text(features_json->'features') AS value
        WHERE value <> 'practice_check'
    ), '[]'::jsonb)
)
WHERE code = 'free'
  AND exam_id IS NULL
  AND COALESCE(features_json->'features', '[]'::jsonb) ? 'practice_check';

COMMIT;
