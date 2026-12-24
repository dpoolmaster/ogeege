## 1. Модуль content

- [x] 1.1 Расширить `listKimTopicCodesQuery` и модель `KimTopicCode` полями `topic_id` и `theory_state` с вычислением действующей опубликованной версии через `LEFT JOIN LATERAL` и признаками `empty`/`unpublished`/`missing`; проверить сборку и unit-тесты `go test ./internal/content`.
- [x] 1.2 Обновить сканирование результата в `ListKimTopicCodes` и покрыть unit-тестом разбор строк с каждым состоянием; проверить `go test ./internal/content`.
- [x] 1.3 Добавить интеграционный тест на реальной БД для состояний `published`, `empty`, `unpublished`, `missing` и приоритета последней опубликованной версии при наличии более нового черновика; проверить `TEST_DATABASE_URL=... go test ./internal/content -run KimTopicTheory`.

## 2. Модуль admin

- [x] 2.1 Заменить в `kimNumberResponse` поле `topic_codes` на `topic_links` с `topic_id`, `code`, `theory_state` и переписать `attachKimTopicCodes`; покрыть unit-тестами сборку ссылок и отсутствие лишних запросов в обработчике списка; проверить `go test ./internal/admin`.
- [x] 2.2 Проверить существующие handler- и integration-тесты списка номеров КИМ после смены DTO; обновить их под новый формат ответа и убедиться, что список по-прежнему делает три запроса.

## 3. Админка

- [x] 3.1 В `web/admin/src/views/KimNumbersView.vue` вывести каждый элемент `topic_links` ссылкой на `/theory?topic_id=<topic_id>` с `target="_blank"`, `rel="noopener noreferrer"` и `@click.stop`; проверить сборку `npm run build` в `web/admin`.
- [x] 3.2 Добавить в стили админки зелёный и красный фон ссылок с использованием существующих токенов и состояний наведения/фокуса, а также `title` для всех четырёх состояний («Теория опубликована», «Теория пустая», «Теория не опубликована», «Теории нет»); проверить отображение и доступность вручную.

## 4. Справка и проверка

- [x] 4.1 Обновить `internal/help/docs/admin-kim-numbers.md`: коды тем — ссылки на теорию в новой вкладке, правила зелёного/красного фона и тексты подсказок; проверить `go test ./internal/help`.
- [x] 4.2 Прогнать `openspec validate kim-topic-theory-links --strict` и `go test ./internal/content ./internal/admin`; убедиться, что миграции не требуются и учебный цикл не затронут.
