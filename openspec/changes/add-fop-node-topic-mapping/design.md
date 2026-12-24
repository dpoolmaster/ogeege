## Context

См. `proposal.md` — зачем нужна разметка. В `content` уже есть дерево ФОП (`content.fop_documents`, `content.fop_nodes`), рубрикатор тем с обязательной трёхуровневой иерархией (`content.topics`, `node_type = section|topic|subtopic`) и связи номеров КИМ с кодами ФОП (`content.kim_content_elements`). Связь `content.kim_topics` описывает долю номера КИМ, покрытую учебной единицей, и не подходит для уровня абзаца.

Один и тот же абзац ФОП встречается в нескольких номерах КИМ: для `oge_math`, 2027 из 168 связей «КИМ — код» получается 28 уникальных кодов, 868 вхождений абзацев и 126 уникальных абзацев. Поэтому разметка привязана к абзацу, а не к КИМ.

Промпт — операционный файл для LLM-агента с доступом к БД, как `prompts/kim-fop-topics-mapping.md`: агент читает БД только на чтение и пишет JSON-отчёт. Приложение не вызывает этот промпт во время работы.

## Goals / Non-Goals

**Goals:**

- Хранить каноническое покрытие абзацев ФОП листовыми подтемами без дублей между КИМ.
- Задать воспроизводимый контракт промпта и JSON-отчёта, который можно валидировать до вставки.
- Переиспользовать уже сохранённую разметку при запуске для другого номера КИМ.

**Non-Goals:**

- Автоматическая вставка JSON в БД из веб-приложения или админки.
- Разработка нового Go-модуля или API для разметки.
- Заполнение или изменение существующих тем, теории и связей `content.kim_topics`.
- Переклассификация ранее размеченных абзацев.

## Decisions

### Схема таблицы `content.fop_node_topics`

Новая миграция `000050_fop_node_topics.up.sql` создаёт таблицу в схеме `content` (все ссылки находятся в одном модуле, поэтому внешние ключи допустимы):

```sql
CREATE TABLE content.fop_node_topics (
    id                  uuid PRIMARY KEY,
    fop_document_id     uuid NOT NULL REFERENCES content.fop_documents (id) ON DELETE CASCADE,
    fop_node_id         uuid NOT NULL REFERENCES content.fop_nodes (id) ON DELETE CASCADE,
    fop_node_source_id  text NOT NULL,
    parent_source_id    text NOT NULL DEFAULT '',
    topic_id            uuid NOT NULL REFERENCES content.topics (id) ON DELETE CASCADE,
    coverage_weight     numeric(4,2) NOT NULL,
    reason              text NOT NULL DEFAULT '',
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT fop_node_topics_weight_check
        CHECK (coverage_weight IN (1.00, 0.75, 0.50, 0.25)),
    CONSTRAINT fop_node_topics_source_id_check
        CHECK (btrim(fop_node_source_id) <> ''),
    UNIQUE (fop_node_id, topic_id)
);

CREATE INDEX fop_node_topics_topic_idx
    ON content.fop_node_topics (topic_id);
CREATE INDEX fop_node_topics_document_idx
    ON content.fop_node_topics (fop_document_id, fop_node_id);
```

- `fop_node_source_id` и `parent_source_id` хранят стабильные читаемые идентификаторы из файла ФОП (`146.4.2.1.p3` и `146.4.2.1`), чтобы отчёт и строки таблицы можно было сверять без join.
- Миграция `000051_fop_node_topics_topic_code` добавляет в таблицу `topic_code text NOT NULL` (с заполнением из `content.topics.code` для существующих строк и проверкой непустоты): человекочитаемый код подтемы хранится рядом с `topic_id`, чтобы просматривать связи без join с рубрикатором.
- `fop_document_id` денормализует редакцию ФОП для выборок по документу; согласованность с `fop_nodes.document_id` проверяется при валидации JSON.
- `topic_id NOT NULL` и `CHECK` по весам исключают нулевые и фиктивные связи.
- `ON DELETE CASCADE` по абзацу и подтеме очищает связи при удалении; удаление главы ФОП и так удаляет её абзацы, поэтому отдельного запрета на перезапись главы эта таблица не вводит.
- Альтернатива с `kim_number_id` в ключе отклонена: один и тот же абзац получал бы разные веса в разных КИМ, а объём разметки рос бы в разы.
- Альтернатива хранить `topic_code` без `topic_id` отклонена: код темы меняется при массовой замене, а ссылочная целостность через внешний ключ важнее.

### Промпт и порядок работы агента

Новый файл `prompts/kim-fop-node-topics.md` содержит параметры запуска (`exam_code`, `exam_year`, `kim_number`, `output_file`) и шаги:

1. Найти учебный год по `content.exams.code` и `content.exam_years.year`; при неоднозначности или отсутствии — остановиться и запросить уточнение.
2. Получить связи `content.kim_content_elements` для года и номера КИМ.
3. Для каждого `content_code` найти целевой узел по правилу `ORDER BY order_index, id LIMIT 1`, восстановить путь предков и собрать абзацы-потомки (`node_type = 'paragraph'`); если целевой узел сам абзац — включить его.
4. Однократно загрузить каталог листовых подтем трека (`content.topics`, `node_type = 'subtopic'`, с `code`, `title`, `description`, `content`).
5. Для каждого абзаца проверить наличие связей в `content.fop_node_topics`. Если связи есть — переиспользовать их без обращения к модели. Иначе собрать вход: путь иерархии (heading/title/text предков), собственный `text`/`heading`/`caption` абзаца и передать модель-классификатору пакетом по `content_code`.
6. Модель возвращает для каждого абзаца независимый список `{topic_code, coverage_weight, reason}` либо отсутствие подходящей темы. Вес только из `{1.0, 0.75, 0.5, 0.25}`.
7. Разрешить `topic_code` в `topic_id` запросом к `content.topics`; для `unmatched` оставить `topic: null`, `weight: 0`.
8. Собрать JSON, провалидировать и сохранить по `output_file` (по умолчанию `docs/kim/{{exam_code}}/{{exam_year}}/kim-{{kim_number}}-fop-node-topics.json`).

SQL-запросы агент строит по образцу `internal/content/repository_kim_fop.go` и `web/admin/src/views/KimNumbersView.vue` (функции раскрытия иерархии), только SELECT и `PGOPTIONS='-c default_transaction_read_only=on'`.

### Контракт JSON-отчёта

```json
{
  "schema_version": 1,
  "meta": {
    "exam_code": "oge_math",
    "exam_year": 2027,
    "exam_year_id": "...",
    "kim_number": 1,
    "kim_number_id": "...",
    "fop_document_id": "...",
    "content_codes": ["146.4.2.1", "..."]
  },
  "content_codes": [
    {
      "content_code": "146.4.2.1",
      "target_node_id": "...",
      "path": [{"code": "146.4", "title": "..."}],
      "paragraphs": [
        {
          "fop_node_id": "...",
          "fop_node_source_id": "146.4.2.1.p1",
          "parent_source_id": "146.4.2.1",
          "text": "...",
          "matches": [
            {
              "topic_code": "1.1.1",
              "topic_id": "...",
              "coverage_weight": 0.75,
              "reason": "..."
            }
          ]
        }
      ],
      "unmatched": [
        {
          "fop_node_id": "...",
          "fop_node_source_id": "...",
          "text": "...",
          "reason": "..."
        }
      ]
    }
  ],
  "rows": [
    {
      "fop_document_id": "...",
      "fop_node_id": "...",
      "fop_node_source_id": "...",
      "parent_source_id": "...",
      "topic_id": "...",
      "topic_code": "1.1.1",
      "coverage_weight": 0.75,
      "reason": "..."
    }
  ]
}
```

- `rows` — единственный источник для вставки; `content_codes` хранит иерархию и `unmatched` для методиста.
- Поле `reason` обязательно для положительной связи; для `unmatched` — краткое объяснение.

### Валидация до сохранения

Проверки выполняются агентом после классификации и до записи файла: все `content_code` покрыты, каждый абзац ровно один раз, веса только дискретные, `topic_id` существует и имеет `node_type='subtopic'` нужного трека, `topic_code` совпадает с `content.topics.code`, `fop_node_id` принадлежит редакции и имеет `node_type='paragraph'`, `fop_node_source_id` и `parent_source_id` совпадают с БД, нет дублей `(fop_node_id, topic_id)`, количество и содержимое `rows` соответствует положительным `matches`. Невалидная строка не попадает в `rows`; ошибки перечисляются в ответе агента.

## Risks / Trade-offs

- **Перезапись главы ФОП меняет текст абзаца, а связь остаётся** → глава перезаписывается только после подтверждения; абзацы с изменённым текстом остаются с прежним весом. После перезаписи нужно перепроверять затронутые `content_code`; в отчёте агент показывает существующие связи как переиспользованные, поэтому расхождение заметно.
- **Модель возвращает код подтемы другого трека или опечатку** → код разрешается SQL-запросом только среди подтем выбранного трека; неразрешённые коды отбрасываются с ошибкой валидации.
- **Разные веса одного абзаца в разных прогонах** → канонический ключ и переиспользование готовых связей исключают повторную классификацию; для обновления нужен явный ручной сброс связей.
- **Большой каталог подтем в контексте** → для `oge_math` это 296 подтем; каталог грузится один раз на запуск, а классификация идёт пакетами по `content_code`, обычно 3–8 абзацев.
- **Каскадное удаление связей при удалении подтемы** → это ожидаемое поведение: ссылка на удалённый узел не имеет смысла; перед удалением подтемы администратор видит связанные данные через существующие проверки модуля.

## Migration Plan

1. Добавить миграцию `000050_fop_node_topics` с UP и DOWN (`DROP TABLE content.fop_node_topics`) и миграцию `000051_fop_node_topics_topic_code` с колонкой `topic_code` и её откатом.
2. Добавить `prompts/kim-fop-node-topics.md` и тест в `prompts/embed_test.go` на подстановки и отсутствие абсолютных путей.
3. Добавить интеграционный тест схемы: допустимый вес, недопустимый вес, уникальность пары, каскад при удалении абзаца и подтемы.
4. Прогонять промпт для нужного КИМ и вставлять `rows` в `content.fop_node_topics` отдельно от приложения.
5. Откат: откатить миграцию (удаление таблицы) и убрать промпт; существующие таблицы и `content.kim_topics` не затрагиваются.
