# Эксплуатация

Документ описывает метрики, алерты, нагрузочные проверки и восстановление из резервной копии.

## Метрики Prometheus

- Маршрут: `GET /metrics`.
- Включается переменной `METRICS_ENABLED=true`.
- В production при `METRICS_ENABLED=true` обязателен `METRICS_TOKEN`; токен передаётся в `X-Metrics-Token` или `Authorization: Bearer <token>`.
- В local/staging токен может быть пустым.
- Метки не содержат идентификаторов пользователей, email, ответов учеников и содержимого заданий.

Публикуемые метрики:

| Метрика | Тип | Смысл |
| --- | --- | --- |
| `http_requests_total{method,route,status}` | counter | Запросы по методу, шаблону маршрута и классу статуса (`2xx`…`5xx`). |
| `http_request_duration_seconds{method,route}` | histogram | Длительность запросов. |
| `http_requests_in_flight` | gauge | Запросы в обработке. |
| `notify_outbox_pending` | gauge | Письма, ожидающие отправки. |
| `review_queue_pending` | gauge | Работы в очереди ручной проверки. |
| `ai_daily_cost` | gauge | Стоимость AI за текущие сутки. |
| `ai_daily_budget` | gauge | Суточный бюджет AI. |

Ошибка источника бизнес-метрики не ломает scraping: значение пропускается, ошибка пишется в журнал без персональных данных.

## Алерты

Правила поставляются в `docker/prometheus/alerts.yml` и ссылаются на метрики выше. Приложение не отправляет алерты само; доставку выполняет Prometheus/Alertmanager.

Реакция:

- **OgeEgeHigh5xxRate** — проверить журналы приложения и доступность PostgreSQL/S3/SMTP; при необходимости откатить последний релиз.
- **OgeEgeReviewQueueBacklog** — назначить методистов, проверить рост низкой уверенности AI и апелляций.
- **OgeEgeOutboxBacklog** — проверить SMTP и воркер отправки, разобрать письма с исчерпанными попытками.
- **OgeEgeAIDailyBudgetExceeded** — проверить журнал AI, ограничить AI или снизить `AI_DAILY_BUDGET`.

## Нагрузочные проверки

Инструмент: `go run ./cmd/loadtest`.

Профили:

- `public` — 500 одновременных читателей `/`, `/bank`, `/tracks/{exam}`, `/articles`.
- `student` — 100 одновременных учеников: `/app`, `/app/plan`, `/app/gaps`, `/app/progress`, старт практики и сохранение ответа.

Подготовка ученика:

1. Создать подтверждённую учётную запись ученика с активной подпиской на трек.
2. Убедиться, что у ученика есть учебная цель и активный план.
3. Передать email, пароль и UUID темы флагами.

Примеры:

```bash
go run ./cmd/loadtest -profile public -concurrency 500 -duration 30s -exam oge_math -base http://localhost:8093

go run ./cmd/loadtest -profile student -concurrency 100 -duration 30s \
  -base http://localhost:8093 \
  -email student@example.ru -password 'secret' \
  -topic 00000000-0000-7000-8000-000000000000
```

Для повторного запуска без логина используйте `-session <cookie>`.

Ограничения методики:

- Все запросы идут с одного IP, поэтому для профиля `student` на стенде нужно поднять `RATE_LIMIT_API_PER_MIN`; в production лимит считается по IP клиента.
- Ученики используют одну подготовленную учётную запись, поэтому старт сессии конкурирует за одну активную практику.
- Профиль не входит в CI: нужны работающий сервер, PostgreSQL и подготовленные данные.
- `-ai-disabled` фиксирует в отчёте, что сервер запущен с `AI_ENABLED=false`; учебный цикл должен работать в ограниченном режиме.

### Результаты на локальном стенде

Условия: локальный сервер `:8093`, PostgreSQL 16, `DB_MAX_CONNS=40`, `RATE_LIMIT_API_PER_MIN=100000`, длительность 5 секунд, один прогон, dev-машина. Значения зависят от железа и не являются SLA production.

Публичный профиль, 500 читателей:

| Маршрут | Запросов | Ошибок | p50 | p95 | p99 |
| --- | --- | --- | --- | --- | --- |
| `GET /` | 1153 | 0 | 196 мс | 791 мс | 838 мс |
| `GET /articles` | 718 | 0 | 166 мс | 467 мс | 499 мс |
| `GET /bank` | 1040 | 0 | 832 мс | 1013 мс | 1032 мс |
| `GET /tracks/oge_math` | 1000 | 0 | 1382 мс | 1734 мс | 1767 мс |

Учебный профиль, 100 учеников:

| Операция | Запросов | Ошибок | p50 | p95 | p99 |
| --- | --- | --- | --- | --- | --- |
| `GET /app` | 100 | 0 | 565 мс | 1024 мс | 1176 мс |
| `GET /app/plan` | 100 | 0 | 519 мс | 1103 мс | 1314 мс |
| `GET /app/gaps` | 100 | 0 | 513 мс | 1164 мс | 1701 мс |
| `GET /app/progress` | 100 | 0 | 780 мс | 1392 мс | 1836 мс |
| `POST /api/sessions` (старт) | 100 | 0 | 422 мс | 858 мс | 1094 мс |
| `PATCH /api/sessions/:id/items/:itemId` (ответ) | 100 | 0 | 372 мс | 659 мс | 847 мс |

Проверка при отключённом AI (`AI_ENABLED=false`, 10 учеников, 5 секунд): ошибок нет, p95 старта сессии 117 мс, сохранения ответа 69 мс. Учебный цикл работает в ограниченном режиме.

Вывод: на dev-машине при 500/100 одновременных клиентах p95 выше целей NFR-01 (300 мс), NFR-03 (500 мс) и NFR-04 (150 мс). Для приёмки профиль нужно повторить на staging с production-подобным железом; результаты фиксируются здесь.

## Аудит маршрутов

Проверка задачи 14.3: изменяющие и чувствительные маршруты защищены CSRF и лимитом.

CSRF включается глобально в `httpserver.NewRouter` для всех маршрутов. Единственное исключение — `POST /webhooks/yookassa`: внешний вебхук не может передать токен, его подлинность подтверждается запросом к API YooKassa и записью в `billing.webhook_events`.

Лимиты по IP клиента:

| Лимитер | Переменная | Маршруты |
| --- | --- | --- |
| Вход | `RATE_LIMIT_LOGIN_PER_MIN` | `POST /login`, `POST /register`, `POST /api/auth/login`, `POST /api/auth/register` |
| API | `RATE_LIMIT_API_PER_MIN` | все маршруты группы `/api`, `GET /media/*key` |
| Чувствительные | `RATE_LIMIT_SENSITIVE_PER_MIN` | `GET/POST /verify-email`, `POST /resend-verification`, `GET/POST /password/reset`, `POST /password/reset-request`, `POST /api/auth/verify-email`, `POST /api/auth/resend-verification`, `POST /api/auth/password/reset-request`, `POST /api/auth/password/reset`, `POST /api/auth/password/change`, `POST /app/parent-invites`, `POST /parent/invites/:token/accept`, `GET /parent/invites/:token`, `GET /api/admin/users` (поиск) |
| Публичные формы | тот же API-лимитер | `POST /bank/:taskId/check`, `POST /hx/tasks/:taskId/check`, `POST /diagnostics/demo/*`, `POST /leads`, `POST /hx/leads` |

Публичные GET-страницы чтения (`/`, `/bank`, `/tracks/{exam}`, `/articles`, `/articles/{slug}`) лимитером не ограничиваются и остаются доступными для индексации.

Проверки: `internal/auth/ratelimit_test.go`, `internal/admin/handler_test.go` (`TestAdminUsersSearchRateLimited`), `internal/parent/ratelimit_test.go`, `internal/publicsite/ratelimit_test.go`, `internal/shared/httpserver/*_test.go`.

## Инструмент рисунков (MetaPost)

Вкладка «Инструменты → Рисунки» в админке запускает `mpost` на сервере. Настройки:

| Переменная | По умолчанию | Назначение |
| --- | --- | --- |
| `MPOST_PATH` | `mpost` | Путь к бинарнику MetaPost для нестандартной установки TeX. |
| `MPOST_TIMEOUT_SECONDS` | `30` | Предельное время одного запуска; по истечении процесс прерывается. |

Требования к окружению:

- Бинарник `mpost` установлен и доступен сервису; проверки при старте нет, отсутствие бинарника даёт ошибку при первой генерации.
- Запуск идёт во временном каталоге и удаляется после операции; правка рабочего каталога сервера не требуется.
- Готовые рисунки хранятся в объектном хранилище под префиксом `drawings/` и отдаются публично по `GET /drawings/<uuid>.svg`.
- Если каталог временных файлов (`TMPDIR`) заполнен или недоступен, генерация завершится ошибкой без сохранения рисунка.

Срок записи ответа для `POST /api/admin/tools/drawings` равен `AI_TIMEOUT_SECONDS + MPOST_TIMEOUT_SECONDS` плюс запас: синхронный сценарий ждёт модель и MetaPost.

## Проверка восстановления из резервной копии

Скрипт: `scripts/verify-restore.sh`, точка входа `make verify-restore`.

Что делает:

1. Берёт дамп из аргумента или последний `*.dump`/`*.sql` в `BACKUP_DIR`.
2. Создаёт временную БД `oge_restore_check_*`.
3. Восстанавливает дамп (`pg_restore` для custom, `psql` для plain).
4. Сверяет версию `schema_migrations` с последней миграцией и проверяет ключевые таблицы.
5. Удаляет временную БД даже при ошибке.
6. Возвращает ненулевой код при любой ошибке.

Требования:

- `psql` и `pg_restore` в `PATH`.
- Пользователь БД с правом `CREATEDB`.
- `DATABASE_URL` в окружении или `.env`.
- Production-база не изменяется: создаётся и удаляется только временная БД.

Ежемесячная процедура (NFR-41):

1. Убедиться, что свежий дамп есть в `BACKUP_DIR`.
2. Запустить `make verify-restore` (или `make verify-restore ARGS=/path/to/dump`).
3. Убедиться, что скрипт завершился успешно и напечатал версию миграций.
4. При ошибке зафиксировать причину, проверить дамп и повторить; повреждённый дамп не использовать.
5. Проверить, что временных баз `oge_restore_check_*` не осталось.
