## 1. Запрос списка банка и регрессионный тест

- [x] 1.1 В `internal/content/fipi/pipeline.go` в `listURL` явно задавать `search=1` для запроса списка банка (с комментарием, что банк хранит поиск по `qid` в сессии) и обновить ожидания `TestListURL` в `internal/content/fipi/pipeline_test.go`; проверить прохождением `go test ./internal/content/fipi -run TestListURL`.
- [x] 1.2 Добавить в `internal/content/fipi` регрессионный тест на `httptest`-сервере, имитирующем банк с сохранением поиска по `qid` в сессии через cookie: после POST-поиска задания запрос `HTTPLister.List` следующей страницы возвращает полный список и `exhausted=false`; проверить прохождением нового теста.

## 2. Полная проверка

- [x] 2.1 Прогнать `go test ./internal/content/fipi ./internal/content` и `openspec validate import-list-session-search --strict`; убедиться, что миграции, фронтенд и справка не требуют изменений.
