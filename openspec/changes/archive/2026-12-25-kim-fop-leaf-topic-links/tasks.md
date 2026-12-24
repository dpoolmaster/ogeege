## 1. Content: листья и связи тем

- [x] 1.1 Добавить в `KimFopHierarchyNode` поля `IsLeaf` и `TopicLinks` с типом связи темы (`topic_id`, `code`, `theory_state`), расширить `listKimFopHierarchyQuery` и `listKimFopDescendantsQuery` вычислением `is_leaf` по отсутствию дочерних узлов в том же документе ФОП и обновить сканирование; проверить `go test ./internal/content`.
- [x] 1.2 Добавить запрос загрузки связей `content.fop_node_topics` по батчу `fop_node_id` с вычислением `theory_state` действующей опубликованной теории (последняя `published` по версии, пустота через `content_md ~ '[^[:space:]]'`, иначе `unpublished`/`missing`) и подключить его одним вызовом в `ListKimFopCodes` с группировкой по узлам и пустым списком для нелистовых узлов; проверить `go test ./internal/content`.
- [x] 1.3 Покрыть unit-тестом сборку связей тем по узлам: порядок по коду, отсутствие дублей, пустой список для нелиста и для листа без связей; проверить `go test ./internal/content`.
- [x] 1.4 Добавить интеграционный тест на реальной БД: листовые и нелистовой узлы, связи тем из `fop_node_topics`, состояния `published`, `empty`, `unpublished`, `missing` и приоритет последней опубликованной версии при более новом черновике; проверить `TEST_DATABASE_URL=... go test ./internal/content -run KimFopLeaf`.

## 2. Admin: DTO и постоянное число запросов

- [x] 2.1 Добавить в `kimFopHierarchyNodeResponse` поля `is_leaf` и `topic_links` (переиспользовать `kimTopicLinkResponse` или общий тип) и заполнять их в `attachKimFopCodes`; покрыть unit-тестом сборку ответа с листьями, связями и пустым списком; проверить `go test ./internal/admin`.
- [x] 2.2 Обновить handler-тесты списка номеров КИМ под новый формат узлов и добавить интеграционный тест на реальной БД, подтверждающий, что число SQL-запросов списка с кодами и иерархией ФОП постоянно и не растёт с числом листьев и связанных тем; проверить `TEST_DATABASE_URL=... go test ./internal/admin -run KimNumbers`.

## 3. Frontend: ссылки у листовых элементов

- [x] 3.1 В `web/admin/src/views/KimNumbersView.vue` под каждым листовым узлом иерархии ФОП выводить связанные коды тем ссылками на `/theory?topic_id=<topic_id>` с `target="_blank"`, `rel="noopener noreferrer"` и `@click.stop`, переиспользуя `topicLinkClass` и `topicLinkTitle`; для листа с пустым списком выводить «Нет связанных тем», для нелистовых узлов блок не выводить; проверить `npm run build` в `web/admin`.
- [x] 3.2 При необходимости добавить/уточнить стили отступа блока ссылок под листом в `web/admin/src/style.css` на существующих токенах и проверить сборку `npm run build` в `web/admin`.

## 4. Справка и финальная проверка

- [x] 4.1 Обновить `internal/help/docs/admin-kim-numbers.md`: у листовых элементов ФОП выводятся связанные коды тем ссылками с подсветкой и подсказками состояния теории, при их отсутствии — «Нет связанных тем»; проверить `go test ./internal/help`.
- [x] 4.2 Прогнать `openspec validate kim-fop-leaf-topic-links --strict`, `go test ./...` и проверить, что миграции не требуются, учебный цикл не затронут, а количество SQL-запросов списка номеров КИМ остаётся постоянным.
