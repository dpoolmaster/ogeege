-- Добавляет описание номера КИМ в шаблоны определения темы и генерации
-- эталонного решения. Прежние активные версии остаются в истории. Для новых
-- баз те же подстановки создаёт seed.
BEGIN;

INSERT INTO ai.prompt_templates (
    id, code, subject, answer_kind, version, system_prompt, user_prompt,
    response_schema, status, created_at, updated_at
)
SELECT
    CASE code
        WHEN 'determine_task_topic' THEN '01900000-0000-7000-8000-000000000024'
        WHEN 'determine_task_topic_branch' THEN '01900000-0000-7000-8000-000000000025'
        WHEN 'determine_task_topic_subtopic' THEN '01900000-0000-7000-8000-000000000026'
        WHEN 'generate_task_solution' THEN '01900000-0000-7000-8000-000000000027'
    END::uuid,
    code,
    subject,
    answer_kind,
    (SELECT max(version) + 1 FROM ai.prompt_templates WHERE code = active.code),
    system_prompt,
    CASE code
        WHEN 'determine_task_topic' THEN
            CASE
                WHEN position('{{kim_description}}' in user_prompt) > 0 THEN user_prompt
                WHEN position('Тип ответа КИМ: {{kim_answer_type}}' in user_prompt) > 0 THEN
                    replace(
                        user_prompt,
                        'Тип ответа КИМ: {{kim_answer_type}}',
                        E'Тип ответа КИМ: {{kim_answer_type}}\nОписание номера КИМ: {{kim_description}}'
                    )
                ELSE user_prompt || E'\nОписание номера КИМ: {{kim_description}}'
            END
        WHEN 'generate_task_solution' THEN
            CASE
                WHEN position('{{kim_description}}' in user_prompt) > 0 THEN user_prompt
                WHEN position('Название номера КИМ: {{kim_title}}' in user_prompt) > 0 THEN
                    replace(
                        user_prompt,
                        'Название номера КИМ: {{kim_title}}',
                        E'Название номера КИМ: {{kim_title}}\nОписание номера КИМ: {{kim_description}}'
                    )
                ELSE user_prompt || E'\nОписание номера КИМ: {{kim_description}}'
            END
        ELSE
            CASE
                WHEN position('{{kim_description}}' in user_prompt) > 0 THEN user_prompt
                WHEN position('Учебный год: {{exam_year}}' in user_prompt) > 0 THEN
                    replace(
                        user_prompt,
                        'Учебный год: {{exam_year}}',
                        E'Учебный год: {{exam_year}}\nОписание номера КИМ: {{kim_description}}'
                    )
                ELSE user_prompt || E'\nОписание номера КИМ: {{kim_description}}'
            END
    END,
    response_schema,
    'draft',
    now(),
    now()
FROM ai.prompt_templates AS active
WHERE active.status = 'active'
  AND active.code IN (
      'determine_task_topic',
      'determine_task_topic_branch',
      'determine_task_topic_subtopic',
      'generate_task_solution'
  )
ON CONFLICT (code, version) DO NOTHING;

UPDATE ai.prompt_templates
SET status = 'archived', updated_at = now()
WHERE status = 'active'
  AND code IN (
      'determine_task_topic',
      'determine_task_topic_branch',
      'determine_task_topic_subtopic',
      'generate_task_solution'
  );

UPDATE ai.prompt_templates
SET status = 'active', updated_at = now()
WHERE id IN (
    '01900000-0000-7000-8000-000000000024',
    '01900000-0000-7000-8000-000000000025',
    '01900000-0000-7000-8000-000000000026',
    '01900000-0000-7000-8000-000000000027'
);

COMMIT;
