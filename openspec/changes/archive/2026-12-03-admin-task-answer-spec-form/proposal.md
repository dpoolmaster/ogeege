## Why

Сейчас методист вводит правила проверки ответа как сырой JSON в textarea. Это требует помнить схему каждого `kind`, вручную переписывать UUID правильных вариантов в `option_ids` и легко потерять незнакомые настройки при правке. Ошибки всплывают только после сохранения, а часть полей (`rubric_id`, `normalize_order`) в документации обещана, но не используется.

## What Changes

- Поле `answer_spec` заменяется типизированной формой: селектор `kind` и поля, соответствующие выбранному типу.
- `answer_type=extended` жёстко задаёт `kind=extended` без полей; `answer_type=short` даёт выбор из `number`, `text`, `digits`, `interval`, `choice`.
- Для `choice` блок правил скрыт, а `option_ids` собираются из отмеченных «Правильный» вариантов; переключение с `choice` на другой тип очищает варианты после подтверждения.
- Поля по типам: `number` — `accepted`, `tolerance`, `units`; `text` — `accepted`, `case_sensitive`, `ignore_yo`, `ignore_hyphen`; `digits` — `accepted`, `length`, `order_matters`; `interval` — `accepted`.
- Незнакомые ключи `answer_spec` сохраняются при редактировании (merge вместо замены), а их наличие показывается предупреждением.
- `rubric_id` и `normalize_order` убираются из формы и из справки раздела «Задания» как неиспользуемые.
- Справка `internal/help/docs/admin-tasks.md` описывает новую форму.

## Capabilities

### New Capabilities

Нет.

### Modified Capabilities

Нет. Меняется только эргономика SPA-формы поверх неизменного серверного контракта: API, валидация `answer_spec` и реестр `grading` не меняются. Поэтому спеки не затрагиваются, change помечен `skip_specs: true`.

## Impact

- `web/admin/src/views/TasksView.vue` — форма правил проверки, сборка `answer_spec`, предупреждение о незнакомых ключах.
- `web/admin/src/style.css` — стили полей формы правил проверки.
- `internal/help/docs/admin-tasks.md` — описание формы и удаление неиспользуемых полей.
- Бэкенд, API, миграции, `internal/grading` и зависимости не меняются.
