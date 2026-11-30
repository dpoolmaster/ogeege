## Context

См. `proposal.md` — Why. Текущее состояние, важное для подхода:

- `learning.sessions` и `learning.session_items` уже хранят всё нужное: шапку сессии, неизменяемый `task_snapshot`, ответы (`learning.answers`) и результат (`learning.session_results`).
- `learning.Service.SessionView` собирает похожее представление, но требует `userID` и для пробника может завершить просроченную сессию. Для инспектора это недопустимо: просмотр обязан быть только чтением.
- `admin` уже знает про `learning` через интерфейс `LearningAdmin`; зависимости собираются в `cmd/server/main.go`.
- Очередь review хранит в `RefID` идентификатор ответа, а не сессии.
- Админка — Vue SPA с маршрутами в `web/admin/src/router.js`; справка разделов строится по первому сегменту пути и реестру `internal/help`.
- Реестр справки тестируется на точное число разделов.

## Goals / Non-Goals

**Goals:**

- Дать методисту и администратору read-only инспектор одной сессии с минимальным числом запросов.
- Не дать инспектору менять учебный цикл: никаких `completeIfExpired`, `UpsertAnswer`, пересчёта результата.
- Соблюсти приватность: доступ по роли, аудит каждого просмотра, отказ при невозможности записать аудит, запрет кеширования ответа.
- Переиспользовать существующие repository-запросы `learning`, добавив только список сессий ученика.

**Non-Goals:**

- Не делать раздел «все сессии» и поиск по сессиям.
- Не менять схему БД и миграции.
- Не менять существующее поведение ученика и очередь review.
- Не показывать платёжные данные, пароли и токены.

## Decisions

### Отдельный read-only read-model в `learning`

Добавляется `SessionInspection{Session, Items []SessionItemView, Result *SessionResult}` и методы:

- `InspectSession(ctx, sessionID)` — `GetSession` без фильтра владельца, затем `ListSessionItems`, `ListAnswers`, при `completed` — `GetSessionResult` (отсутствие результата не ошибка).
- `InspectSessionByAnswer(ctx, answerID)` — `GetAnswer` → `GetSessionItemByID` → `InspectSession`.
- `ListUserSessions(ctx, userID, limit)` — новая выборка последних сессий ученика (id, kind, status, started_at, finished_at, score_primary, created_at).

Альтернатива — переиспользовать `SessionView`: отклонена, потому что он привязан к владельцу и может завершать просроченный пробник, то есть нарушает read-only.

### Интерфейс объявляет `admin`, реализует `learning`

В `admin` добавляется потребительский интерфейс:

```go
type SessionInspector interface {
    InspectSession(ctx context.Context, sessionID uuid.UUID) (*learning.SessionInspection, error)
    InspectSessionByAnswer(ctx context.Context, answerID uuid.UUID) (*learning.SessionInspection, error)
    ListUserSessions(ctx context.Context, userID uuid.UUID, limit int) ([]learning.SessionSummary, error)
}
```

Подключается отдельным сеттером `SetSessionInspector`, чтобы не менять сигнатуру `ConfigureIntegrations` и не ломать существующие тесты. Сборка — в `cmd/server/main.go`.

### API и маршруты

- `GET /api/admin/sessions/:id` — инспектор по сессии; методист и администратор.
- `GET /api/admin/reviews/:id/session` — инспектор по работе review: admin получает `review.QueueItem`, берёт `RefID` и вызывает `InspectSessionByAnswer`; методист и администратор.
- `GET /api/admin/users/:id/sessions?limit=...` — последние сессии ученика; только администратор (раздел пользователей уже admin-only).

Отдельный маршрут для review выбран вместо `GET /api/admin/sessions/by-answer/:answerId`, чтобы не создавать конфликт статического и параметрического сегментов в gin и не раздувать ответ списка review.

### Аудит и приватность

- Просмотр по сессии и по review пишет аудит `action=view_session`, `entity=session`, `entity_id=<session_id>` через строгий вариант записи: если аудит не записался, запрос завершается ошибкой (fail-closed для персональных данных).
- Список сессий ученика доступен только администратору и не содержит ответов.
- Ответы инспектора отдаются с `Cache-Control: no-store`; тело ответа не логируется.
- В ответе нет email и иных данных, кроме `user_id`; имя/почту администратор смотрит в разделе пользователей.

### SPA

- Новый маршрут `/sessions/:id` и компонент `SessionInspectView.vue`; состояния: загрузка, ошибка, «не найдено», недоступно.
- `HelpButton` определяет раздел по первому сегменту пути, поэтому `/sessions/:id` → `admin-sessions`; это же исправляет поведение для любых будущих вложенных маршрутов.
- Из `ReviewsView` кнопка «Открыть сессию» вызывает `/admin/reviews/:id/session`, затем переходит на `/sessions/:sessionId`.
- Из `UsersView` кнопка «Сессии» открывает диалог со списком последних сессий и ссылками на инспектор.

## Risks / Trade-offs

- **Персональные данные в SPA** → доступ по роли на сервере, аудит просмотра, `no-store`, минимум полей, ссылки только из ограниченных разделов.
- **Аудит как точка отказа** → при недоступности аудита просмотр запрещается; это осознанный выбор в пользу приватности, поддержка увидит ошибку и повторит запрос.
- **Список сессий по пользователю расширяет видимость** → доступен только администратору и ограничен последними N сессиями без содержимого ответов.
- **Разные форматы `task_snapshot` в старых сессиях** → снимок разбирается тем же `TaskSnapshot`, что и в учебном цикле; ошибка разбора возвращается как ошибка данных, без паники.
- **Дублирование read-model** → `SessionInspection` частично повторяет `SessionView`; принято ради read-only и отсутствия побочных эффектов.

## Migration Plan

Миграций нет. Выкатка: backend-эндпоинты и провайдер, затем SPA и справка. Откат — удалить маршруты и пункты входа; данные и существующие сценарии не затрагиваются.

## Open Questions

Нет.
