-- Добавляет описания номеров-кандидатов в выбор номера КИМ по веткам ФОП.
-- Прежняя активная версия остаётся в истории. Для новых баз шаблон с
-- подстановкой создаёт seed.
BEGIN;

INSERT INTO ai.prompt_templates (
    id, code, subject, answer_kind, version, system_prompt, user_prompt,
    response_schema, status, created_at, updated_at
)
SELECT
    '01900000-0000-7000-8000-000000000028',
    'determine_task_kim',
    subject,
    answer_kind,
    (SELECT max(version) + 1 FROM ai.prompt_templates WHERE code = active.code),
    CASE
        WHEN position('учитывая описания' in system_prompt) > 0 THEN system_prompt
        WHEN position('Выбери ровно одну наиболее подходящую ветку и один номер КИМ из списка кандидатов этой ветки.' in system_prompt) > 0 THEN
            replace(
                system_prompt,
                'Выбери ровно одну наиболее подходящую ветку и один номер КИМ из списка кандидатов этой ветки.',
                'Выбери ровно одну наиболее подходящую ветку и один номер КИМ из списка кандидатов этой ветки, учитывая описания номеров КИМ-кандидатов.'
            )
        ELSE system_prompt || ' При выборе учитывай описания номеров КИМ-кандидатов.'
    END,
    CASE
        WHEN position('{{kim_descriptions}}' in user_prompt) > 0 THEN user_prompt
        WHEN position('Кандидаты номеров КИМ по связям ФОП: {{candidate_kims}}' in user_prompt) > 0 THEN
            replace(
                user_prompt,
                'Кандидаты номеров КИМ по связям ФОП: {{candidate_kims}}',
                E'Кандидаты номеров КИМ по связям ФОП: {{candidate_kims}}\n\nОписания номеров КИМ-кандидатов:\n{{kim_descriptions}}'
            )
        ELSE user_prompt || E'\n\nОписания номеров КИМ-кандидатов:\n{{kim_descriptions}}'
    END,
    response_schema,
    'draft',
    now(),
    now()
FROM ai.prompt_templates AS active
WHERE active.status = 'active'
  AND active.code = 'determine_task_kim'
ON CONFLICT (code, version) DO NOTHING;

UPDATE ai.prompt_templates
SET status = 'archived', updated_at = now()
WHERE code = 'determine_task_kim'
  AND status = 'active';

UPDATE ai.prompt_templates
SET status = 'active', updated_at = now()
WHERE id = '01900000-0000-7000-8000-000000000028';

COMMIT;
