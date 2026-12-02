## 1. Read-model в learning

- [x] 1.1 Добавить в `internal/learning/entity.go` типы `SessionInspection` и `SessionSummary`; проверить сборку `go build ./...`
- [x] 1.2 Добавить в repository интерфейс и реализацию выборки последних сессий ученика (`ListSessionsByUser`) с лимитом; проверить unit-тестом repository или существующим интеграционным тестом learning
- [x] 1.3 Реализовать `InspectSession`, `InspectSessionByAnswer` и `ListUserSessions` в сервисе `learning` без побочных эффектов; проверить table-driven тестом на завершённую, незавершённую и несуществующую сессию

## 2. Admin-сервис и API

- [x] 2.1 Объявить интерфейс `SessionInspector`, поле и сеттер `SetSessionInspector` в `internal/admin/service.go`; проверить сборку
- [x] 2.2 Реализовать `InspectSession`, `InspectReviewSession` и `ListUserSessions` с проверкой роли (`requireContent` / `requireAdmin`) и строгой записью аудита `view_session`; проверить unit-тестами: методист и админ допускаются, ученик отклоняется, аудит пишется
- [x] 2.3 Добавить DTO инспектора и списка сессий в `internal/admin/dto.go`, включая снимок задания и результат; проверить unit-тестом маппинга
- [x] 2.4 Зарегистрировать `GET /api/admin/sessions/:id`, `GET /api/admin/reviews/:id/session` и `GET /api/admin/users/:id/sessions`, отдавать `Cache-Control: no-store`; проверить handler-тестами коды 200/403/404
- [x] 2.5 Добавить `learning.ErrNotFound` в маппинг `writeError`; проверить handler-тестом ответа 404 для неизвестной сессии
- [x] 2.6 Связать `adminService.SetSessionInspector(learningService)` в `cmd/server/main.go`; проверить сборку `go build ./...`

## 3. SPA инспектора

- [x] 3.1 Создать `web/admin/src/views/SessionInspectView.vue`: шапка сессии, задания со снимком и ответом, результат, состояния загрузки/ошибки/«не найдено»; проверить `npm run build` в `web/admin`
- [x] 3.2 Добавить маршрут `/sessions/:id` в `web/admin/src/router.js`; проверить сборку SPA
- [x] 3.3 Изменить `HelpButton.sectionId` на первый сегмент пути, чтобы `/sessions/:id` открывал `admin-sessions`; проверить вручную или unit-тестом, если он появится
- [x] 3.4 Добавить в `ReviewsView.vue` кнопку «Открыть сессию» через `GET /admin/reviews/:id/session` с переходом на `/sessions/:sessionId`; проверить сборку SPA
- [x] 3.5 Добавить в `UsersView.vue` кнопку «Сессии» с диалогом списка последних сессий и ссылками на инспектор; проверить сборку SPA

## 4. Справка

- [x] 4.1 Добавить раздел `admin-sessions` в `internal/help/registry.go` с ролями методиста и администратора и документ `internal/help/docs/admin-sessions.md`; проверить `go test ./internal/help`
- [x] 4.2 Обновить ожидаемое число разделов в `internal/help/registry_test.go`; проверить `go test ./internal/help`

## 5. Проверка

- [x] 5.1 Прогнать `go test ./...` и убедиться, что новые тесты зелёные
- [x] 5.2 Прогнать `npm run build` в `web/admin` и проверить отсутствие ошибок сборки
- [x] 5.3 Проверить вручную: методист открывает сессию из review, администратор — из карточки пользователя, ученик получает 403, просмотр появляется в аудите
