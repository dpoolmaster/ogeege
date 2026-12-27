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

CSRF включается глобально в `httpserver.NewRouter` для всех маршрутов. Единственное исключение — `POST /webhooks/yookassa`: внешний вебхук не может передать токен, его подлинность подтверждается запросом к API YooKassa и записью в `billing.webhook_events`. HTML-форма заказа на экране тарифов передаёт токен, поэтому поток «выбрал тариф — оплатил — получил подписку» проходит защиту.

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

- Установлены `texlive-metapost`, `texlive-latex-base`, `texlive-lang-cyrillic` и `cm-super`:
  `sudo apt install texlive-metapost texlive-latex-base texlive-lang-cyrillic cm-super`.
  `texlive-latex-base` нужен для `btex ... etex`, `texlive-lang-cyrillic` — для `T2A`, `babel russian` и метрик кириллических шрифтов, `cm-super` — для масштабируемых контуров глифов в `prologues := 3`.
- Окружение проверяется командами `kpsewhich larm1000.tfm` и `grep larm1000 "$(kpsewhich psfonts.map)"`: обе должны находить файл и карту шрифта. Без них LaTeX не собирает `.mpx`, MetaPost возвращает `Unable to read mpx file`, а русские подписи и не-ASCII формулы не отрисовываются.
- Бинарник `mpost` установлен и доступен сервису; проверки при старте нет, отсутствие бинарника даёт ошибку при первой генерации.
- Сервер запускает `mpost --tex=latex` и подставляет LaTeX-преамбулу в `verbatimtex ... etex` перед кодом рисунка.
- Запуск идёт во временном каталоге и удаляется после операции; правка рабочего каталога сервера не требуется.
- Готовые рисунки хранятся в объектном хранилище под префиксом `drawings/` и отдаются публично по `GET /drawings/<uuid>.svg`.
- Если каталог временных файлов (`TMPDIR`) заполнен или недоступен, генерация завершится ошибкой без сохранения рисунка.

Срок записи ответа для `POST /api/admin/tools/drawings` равен `AI_TIMEOUT_SECONDS + MPOST_TIMEOUT_SECONDS` плюс запас: синхронный сценарий ждёт модель и MetaPost.

## Растеризация SVG для генерации решений (Chromium)

При генерации эталонного решения задания рисунки `/drawings/<uuid>.svg` из условия и вариантов ответа растеризуются сервером в PNG через headless Chromium и передаются модели вместе с растровыми изображениями. Настройки:

| Переменная | По умолчанию | Назначение |
| --- | --- | --- |
| `CHROME_PATH` | `chromium` | Путь к бинарнику Chromium/Chrome для нестандартной установки. |
| `CHROME_TIMEOUT_SECONDS` | `15` | Предельное время растеризации одного рисунка; по истечении процесс завершается. |

Требования к окружению:

- Установлен Chromium или Google Chrome и шрифты с кириллицей. Шрифты нужны для подписей и формул в `<text>` внутри SVG.
- Бинарник из `CHROME_PATH` доступен пользователю сервиса; проверки при старте нет.
- Dockerfile не добавляется: сервер разворачивается бинарём на хосте, браузер и шрифты ставятся системно.

Установка:

- Google Chrome: установите пакет Chrome (`.deb`), затем задайте `CHROME_PATH=google-chrome` или абсолютный путь, например `CHROME_PATH=/usr/bin/google-chrome`. Шрифты: `sudo apt install fonts-dejavu-core fonts-liberation`.
- Chromium: `sudo apt install chromium fonts-dejavu-core fonts-liberation`.
- По умолчанию `CHROME_PATH=chromium`. Если в системе установлен только Google Chrome, а `CHROME_PATH` не задан, первая генерация решения с SVG-рисунком завершится ошибкой: укажите `CHROME_PATH=google-chrome` или абсолютный путь к бинарнику.
- В Ubuntu пакет `chromium` из `apt` может ставиться как snap-обёртка (`/snap/bin/chromium`). Snap-обёртка зависит от `snapd` и ограничений confinement и может не запускаться под пользователем сервиса или не иметь доступа к временному каталогу. В этом случае установите Google Chrome или Chromium не из snap и укажите фактический бинарник в `CHROME_PATH`.
- Бинарник должен запускаться от того же пользователя, под которым работает сервис; проверьте это командами ниже через `sudo -u <service_user>`.

Если бинарник не найден, первая генерация решения с SVG-рисунком завершается ошибкой: в интерфейсе показывается общее сообщение «не удалось растеризовать SVG-рисунок в PNG», а конкретная причина вида `не найден Chromium по пути "chromium"` пишется в лог сервера (`slog.Warn` с полями `error` и `number`), поэтому диагностика ведётся по логу сервера.

Проверка после установки (команды выполняются на сервере без запуска приложения от пользователя сервиса, например через `sudo -u <service_user>`):

```bash
# 1. Бинарник по CHROME_PATH: путь и версия
command -v "${CHROME_PATH:-chromium}"
"${CHROME_PATH:-chromium}" --version
readlink -f "$(command -v "${CHROME_PATH:-chromium}")"

# 2. Шрифты с кириллицей
fc-list | grep -Ei 'dejavu|liberation'
dpkg -l fonts-dejavu-core fonts-liberation

# 3. Временный каталог TMPDIR доступен на запись
echo "TMPDIR=${TMPDIR:-/tmp}"
test -w "${TMPDIR:-/tmp}" && tmp=$(mktemp -d) && echo "temp ok: $tmp" && rmdir "$tmp"

# 4. Smoke-проверка headless-запуска и растеризации SVG в PNG
tmp=$(mktemp -d)
mkdir -p "$tmp/profile"
printf '<svg xmlns="http://www.w3.org/2000/svg" width="200" height="100"><rect width="200" height="100" fill="#ffffff"/><text x="10" y="60" font-family="DejaVu Sans" font-size="24">Проверка</text></svg>' > "$tmp/in.svg"
printf '<!DOCTYPE html><html><body style="margin:0"><img src="in.svg" width="200" height="100"></body></html>' > "$tmp/capture.html"
"${CHROME_PATH:-chromium}" --headless=new --no-sandbox --disable-gpu --disable-dev-shm-usage --hide-scrollbars --default-background-color=FFFFFFFF --allow-file-access-from-files --no-first-run --no-default-browser-check --user-data-dir="$tmp/profile" --window-size=200,100 --screenshot="$tmp/out.png" "file://$tmp/capture.html"
file "$tmp/out.png"
rm -rf "$tmp"
```

Ожидаемый результат smoke-проверки: файл `out.png` создан, `file` сообщает `PNG image data`, команда завершается без ошибок быстрее `CHROME_TIMEOUT_SECONDS`. Если сервис запускается с собственным `TMPDIR`, подставьте его значение в проверки: приложение создаёт в `TMPDIR` (по умолчанию `/tmp`) каталог `chromium-svg-*` с профилем и временными файлами и удаляет его после запуска.

Ограничения и поведение:

- На каждый рисунок запускается отдельный процесс Chromium во временном каталоге с `in.svg`, HTML-обёрткой и отдельным `--user-data-dir`; каталог и профиль удаляются после запуска.
- Используются флаги `--headless=new --no-sandbox --disable-gpu --disable-dev-shm-usage --hide-scrollbars` и белый фон `--default-background-color=FFFFFFFF`; размер окна берётся из `width`/`height` или `viewBox` SVG, длинная сторона масштабируется до 1280 px с сохранением пропорций.
- Одновременно выполняется не более двух растеризаций; при таймауте процесс прерывается.
- В модель передаются только PNG, JPEG, GIF и WebP; SVG как изображение не отправляется. Внешние URL из Markdown не загружаются.
- Ограничения на генерацию решения: не более 10 изображений и не более 10 МиБ суммарно; ошибка чтения, растеризации или лимита возвращается до обращения к AI.
- Срок записи ответа для `POST /api/admin/tasks/solution` равен двум бюджетам AI плюс `CHROME_TIMEOUT_SECONDS` на каждый из максимум 10 рисунков и запас.

## AI-контур: настройка после деплоя и откат

Провайдеры и модели AI перенесены из `.env` в базу данных. Миграция `000052_ai_model_routing` создаёт таблицы `ai.providers`, `ai.models`, `ai.model_routes` и `ai.operation_routes` и заполняет три роли (`standard`, `complex`, `image`) с пустой моделью и девять операций с назначениями по умолчанию (`check_extended_answer` → `complex`, `generate_illustration` → `image`, остальные → `standard`).

Удалённые переменные `.env`: `AI_BASE_URL`, `AI_API_KEY`, `AI_MODEL`, `AI_TEMPERATURE`, `AI_MAX_TOKENS`, `AI_COST_PER_1K_TOKENS`. Они больше не читаются и могут временно оставаться в окружении без эффекта. Глобальные `AI_ENABLED`, `AI_TIMEOUT_SECONDS`, `AI_MAX_RETRIES`, `AI_DAILY_BUDGET`, `AI_CONFIDENCE_AUTO_APPROVE`, `AI_CONFIDENCE_HUMAN`, `AI_AUDIT_SHARE` остаются в конфигурации.

API управления каталогом (только администратор, CSRF обязателен на изменяющих запросах):

- `GET/POST /api/admin/ai/providers`, `GET/PATCH/DELETE /api/admin/ai/providers/{id}`, `POST /api/admin/ai/providers/{id}/status`;
- `GET/POST /api/admin/ai/models`, `GET/PATCH/DELETE /api/admin/ai/models/{id}`, `POST /api/admin/ai/models/{id}/status`;
- `GET/PUT /api/admin/ai/model-routes`;
- `GET /api/admin/ai/operation-routes`, `PUT /api/admin/ai/operation-routes/{operation}`.

Ключ провайдера не возвращается API (только `has_api_key`), не пишется в аудит и журнал AI; при изменении провайдера пустое поле `api_key` сохраняет прежний ключ. Конфликты ссылочной целостности при отключении и удалении возвращают HTTP 409 с перечнем связанных моделей или ролей.

Порядок настройки после деплоя:

1. Применить миграции (`go run ./cmd/migrate up`) и выкатить код. До настройки каталога AI считается ненастроенным: учебный цикл работает без обращения к провайдеру, развёрнутые ответы уходят в очередь методиста.
2. Убедиться, что `AI_ENABLED=true` и при необходимости задать `AI_TIMEOUT_SECONDS`, `AI_MAX_RETRIES`, `AI_DAILY_BUDGET`.
3. Войти администратором и открыть `/admin/ai-models`.
4. Создать провайдера: имя, абсолютный `base_url` OpenAI-совместимого endpoint, ключ доступа.
5. Создать модели с отображаемым именем, именем модели, температурой, лимитом токенов и стоимостью за 1K токенов.
6. Назначить активную модель роли `standard` (обязательно). При необходимости назначить отдельные модели ролям `complex` и `image`; если они не заданы, используется модель `standard`. Проверить таблицу операций.
7. Проверить генерацию теории/подтем/рисунка и журнал AI: в записи должны появиться фактическое имя модели и стоимость по её тарифу. Изменения действуют без перезапуска.

Откат:

1. Вернуть в `.env` прежние `AI_BASE_URL`, `AI_API_KEY`, `AI_MODEL` и параметры `AI_TEMPERATURE`, `AI_MAX_TOKENS`, `AI_COST_PER_1K_TOKENS` (при `AI_ENABLED=true` старая версия требует их при старте). Ключи и параметры моделей предварительно сохранить из раздела «Модели AI».
2. Откатить код сервера.
3. Применить `go run ./cmd/migrate down 1`: удаляются таблицы `ai.operation_routes`, `ai.model_routes`, `ai.models`, `ai.providers` (каталог провайдеров и моделей теряется). Журнал `ai.requests`, черновики `ai.reviews` и суточная статистика `ai.usage_daily` сохраняются.

## Платёжные окружения и провайдеры

Платёжный сценарий работает в трёх окружениях, которые должны быть разделены базами данных:

| Окружение | `APP_ENV` | База | Провайдер | Назначение |
| --- | --- | --- | --- | --- |
| Разработка | `local`, `development` | отдельная dev-база | `offline` | Полный прогон оплаты без сети и без внешних аккаунтов. |
| Тестовый магазин | `staging`, `test` | отдельная тестовая база | `yookassa` с тестовым ключом | Приёмка реального клиента ЮKassa на тестовых картах. |
| Production | `production` | боевая база | `yookassa` с боевым ключом | Реальные платежи и подписки. |

Разделение обеспечивается только значением `DATABASE_URL` и окружением. Признака «тестовый платёж» в доменной модели нет: тестовый платёж в боевой базе породит настоящую подписку и письмо. Поэтому боевая база для тестовых платежей не используется.

Выбор провайдера — `BILLING_PROVIDER` со значениями `yookassa` (по умолчанию) и `offline`.

### Офлайн-провайдер

- `BILLING_ENABLED=true`, `BILLING_PROVIDER=offline`. Ключи ЮKassa не нужны.
- Существует только в процессе приложения: платежи хранятся в памяти и теряются при перезапуске. Заказ при этом остаётся в базе, оплату можно повторить.
- Тот же путь исполнения, что у реального провайдера: создание платежа, уведомление, сверка суммы, идемпотентность, активация подписки, письмо, разблокировка части 2.
- После заказа ученик попадает на экран подтверждения `/app/billing/offline/<order_id>` с кнопками «Подтвердить оплату» и «Отменить». Экран доступен только ученику и только для своего заказа.
- Офлайн-провайдер запрещён при `APP_ENV=production`: приложение не запустится.
- Демонстрационные тарифы с ценой публикуются отдельным флагом сидирования `go run ./cmd/seed -publish-demo-plans` (цена по умолчанию задаётся `-demo-price-kopecks`). Без флага тарифы создаются черновиками с нулевой ценой.

### Тестовый магазин ЮKassa

- `BILLING_PROVIDER=yookassa`, тестовый секретный ключ (префикс `test_`) и `YOOKASSA_TEST_MODE=true`.
- Боевой ключ при `YOOKASSA_TEST_MODE=false`. Несовпадение префикса ключа и режима останавливает запуск.
- Тестовый ключ запрещён при `APP_ENV=production`.

Вебхук ЮKassa требует публичного HTTPS на порт 443 или 8443, поэтому локальный HTTP-сервер его не получит. Два варианта доставки уведомления:

1. Туннель наружу (например, `make ngrok` или `cloudflared tunnel --url http://localhost:8092`) и указание адреса туннеля в кабинете магазина. Порт берётся из `HTTP_ADDR`, токен — из `NGROK_AUTHTOKEN` в `.env`; свой порт можно передать первым аргументом: `make ngrok ARGS=8092`.
2. Локальная отправка уведомления тем же путём, что делает магазин: тело `{"event":"payment.succeeded","object":{"id":"<payment_id>","metadata":{"order_id":"<order_id>"}}}` отправляется на `POST /webhooks/yookassa`. Подлинность проверяется запросом к API ЮKassa, а не доверием телу.

Тестовые карты и сценарии оплаты берутся из документации ЮKassa. После оплаты тестовой картой проверяются: подписка активна, письмо об оплате в outbox, платные возможности трека доступны, полный возврат отменяет подписку.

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
